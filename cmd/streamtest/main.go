// Command streamtest exercises the live stream over loopback without opening
// a public port, launching a tunnel or touching saved VRShare settings.
package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vexedaa/vrshare/internal/audio"
	"github.com/vexedaa/vrshare/internal/config"
	"github.com/vexedaa/vrshare/internal/ffmpeg"
	"github.com/vexedaa/vrshare/internal/hls"
	"github.com/vexedaa/vrshare/internal/server"
)

func main() {
	var o options
	flag.StringVar(&o.binary, "ffmpeg", "", "override VRShare FFmpeg discovery")
	flag.StringVar(&o.encoder, "encoder", "auto", "auto, cpu, nvenc, qsv or amf")
	flag.StringVar(&o.size, "resolution", "1920x1080", "output WxH or native with -desktop")
	flag.IntVar(&o.fps, "fps", 60, "target FPS")
	flag.IntVar(&o.bitrate, "bitrate", 8000, "target video kbps")
	flag.DurationVar(&o.duration, "duration", 30*time.Second, "viewer run time (at least 10s)")
	flag.IntVar(&o.viewers, "viewers", 2, "independent HLS decoders")
	flag.Float64Var(&o.mbps, "viewer-mbps", 0, "per-viewer download cap in Mbps (0 for unlimited)")
	flag.BoolVar(&o.lowLatency, "low-latency", false, "test shorter HLS segments")
	flag.DurationVar(&o.delay, "delay", 0, "extra delay per HTTP request")
	flag.IntVar(&o.offset, "offset-ms", 0, "manual audio correction, positive moves audio earlier")
	flag.Float64Var(&o.tolerance, "max-sync-ms", 60, "maximum absolute marker skew")
	flag.BoolVar(&o.desktop, "desktop", false, "capture actual desktop and WASAPI instead of test signals (no marker checks)")
	flag.IntVar(&o.monitor, "monitor", 0, "desktop monitor index")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	r, err := run(ctx, o)
	cancel()
	if err != nil {
		r.Error = err.Error()
	}
	out := json.NewEncoder(os.Stdout)
	out.SetIndent("", "  ")
	if e := out.Encode(r); e != nil {
		log.Fatal(e)
	}
	if err != nil {
		os.Exit(1)
	}
}

type report struct {
	FFmpeg, Encoder, Source, Resolution               string
	TargetFPS, TargetKbps, OffsetMS                   int
	DurationSeconds, DelayMS, StartupMS               float64
	ViewerMbpsLimit, PeakSegmentMbit, MaxPublishGapMS float64
	LowLatency, GPUScale                              bool
	Host                                              server.EncodingStats
	EncoderUsage                                      usage
	PeakSegments                                      int
	PeakGoHeapMiB, ServedMbps, MeanViewerMbps         float64
	Segments, HTTPFailures                            int64
	AudioDropsAtStartup, AudioDropsDuringRun          int64
	Viewers                                           []measurement
	Error                                             string `json:",omitempty"`
}

func run(parent context.Context, o options) (r report, err error) {
	cfg := config.Default()
	cfg.LowLatency = o.lowLatency
	if o.mbps < 0 || math.IsInf(o.mbps, 0) || math.IsNaN(o.mbps) || (o.mbps > 0 && o.mbps < 0.01) {
		return r, errors.New("viewer-mbps must be zero or at least 0.01")
	}
	cfg.FPS, cfg.Bitrate, cfg.Resolution, cfg.Monitor, cfg.AudioOffsetMs = o.fps, o.bitrate, o.size, o.monitor, o.offset
	cfg.Encoder = config.EncoderType(o.encoder)
	if o.desktop && o.size == "native" {
		cfg.Resolution = ""
	}
	if !o.desktop && (o.offset < -500 || o.offset > 500) {
		return r, errors.New("synthetic audio correction must be within ±500 ms")
	}
	if err = cfg.Validate(); err != nil {
		return r, err
	}
	if cfg.Resolution != "" {
		w, h, _ := config.ParseResolution(cfg.Resolution)
		if w < 64 || h < 64 || w%2 != 0 || h%2 != 0 {
			return r, errors.New("need even dimensions >=64")
		}
	}
	if o.viewers < 1 || o.duration < 10*time.Second || o.delay < 0 || o.tolerance < 0 || math.IsNaN(o.tolerance) || math.IsInf(o.tolerance, 0) || o.fps < 10 {
		return r, errors.New("need FPS >=10, viewers >=1, duration >=10s and nonnegative delay and sync limit")
	}
	if o.binary == "" {
		o.binary, err = ffmpeg.FindFFmpeg()
		if err != nil {
			return r, err
		}
	}
	encoder := ffmpeg.ResolveEncoder(o.encoder, ffmpeg.ProbeFFmpegEncoder(o.binary))
	if o.encoder != "auto" && encoder != o.encoder {
		return r, fmt.Errorf("requested encoder %s unavailable", o.encoder)
	}
	r = report{
		FFmpeg: o.binary, Encoder: encoder, Source: "synthetic", Resolution: o.size,
		ViewerMbpsLimit: o.mbps, LowLatency: o.lowLatency, TargetFPS: o.fps, TargetKbps: o.bitrate, OffsetMS: o.offset,
		DurationSeconds: o.duration.Seconds(), DelayMS: o.delay.Seconds() * 1000,
	}
	dir, err := os.MkdirTemp("", "vrshare-loopback-*")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(dir)
	ctx, stop := context.WithCancel(parent)
	defer stop()
	srv := hls.NewServer(dir)
	var segments, failures, bytesSent atomic.Int64
	var peakBytes atomic.Int64
	servers := make([]*httptest.Server, o.viewers)
	for i := range servers {
		budget := make(chan time.Time, 1)
		budget <- time.Time{}
		servers[i] = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if o.delay > 0 {
				select {
				case <-time.After(o.delay):
				case <-ctx.Done():
					return
				case <-req.Context().Done():
					return
				}
			}
			counter := &responseCounter{ResponseWriter: &pacedWriter{ResponseWriter: w, ctx: req.Context(), mbps: o.mbps, budget: budget}}
			srv.ServeHTTP(counter, req)
			if counter.code >= 400 {
				failures.Add(1)
			}
			if counter.code == 200 || counter.code == 206 {
				bytesSent.Add(counter.bytes)
				if strings.HasSuffix(req.URL.Path, ".ts") {
					segments.Add(1)
					for prev := peakBytes.Load(); counter.bytes > prev && !peakBytes.CompareAndSwap(prev, counter.bytes); prev = peakBytes.Load() {
					}
				}
			}
		}))
		defer servers[i].Close()
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return r, err
	}
	defer reader.Close()
	aw := audio.NewAsyncWriter(ctx, writer, audio.LiveBufferSlots)
	stats := server.NewStatsParser(nil)
	stats.LogFunc = func(line string) {
		if !strings.HasPrefix(line, "frame=") {
			log.Print(line)
		}
	}
	manager := ffmpeg.NewManager(o.binary, dir)
	var encoderPID atomic.Int64
	manager.OnStart = func(pid int) { encoderPID.Store(int64(pid)) }
	var lastPublished time.Time
	var maxGap atomic.Int64
	manager.OnPublication = func(now time.Time) {
		if !lastPublished.IsZero() {
			maxGap.Store(max(maxGap.Load(), int64(now.Sub(lastPublished))))
		}
		lastPublished = now
	}
	manager.MaxRestarts = 0
	manager.StderrWriter = stats
	useDD := o.desktop && ffmpeg.ProbeDDAgrab(o.binary)
	start := time.Now()
	var args []string
	if o.desktop {
		r.Source = "gdigrab + WASAPI"
		if useDD {
			r.Source = "ddagrab + WASAPI"
		}
		r.GPUScale = useDD && ffmpeg.ProbeGPUScale(ctx, o.binary, encoder, cfg.Resolution)
		args = ffmpeg.BuildDesktopArgs(cfg, encoder, dir, useDD, start, r.GPUScale)
		audio.NewCapturer(aw).Start(ctx)
	} else {
		// Draw the flash at capture time, before FFmpeg assigns input timestamps.
		source := fmt.Sprintf("testsrc2=size=%s:rate=%d,settb=1/1000000,realtime,drawbox=w=64:h=64:c=white:t=fill,drawbox=w=64:h=64:c=black:t=fill:enable='lt(mod(time(0),2),0.2)'", o.size, o.fps)
		args = ffmpeg.BuildLavfiArgs(cfg, encoder, dir, start, source)
		go pulses(ctx, aw)
	}
	var host sync.WaitGroup
	host.Add(2)
	var hostErr error
	go func() {
		defer host.Done()
		hostErr = manager.Run(ctx, args, reader)
		stop()
	}()
	go func() { defer host.Done(); hls.RunJanitor(ctx, dir, srv, 2*time.Second, 30*time.Second) }()
	defer func() {
		stop()
		host.Wait()
		if hostErr != nil && !errors.Is(hostErr, context.Canceled) {
			err = hostErr
		}
	}()
	// Wait for publication, not an arbitrary sleep or a stats line.
	for {
		if _, e := os.Stat(filepath.Join(dir, "stream.m3u8")); e == nil {
			break
		}
		if time.Since(start) > 15*time.Second {
			return r, errors.New("no playlist after 15s")
		}
		select {
		case <-ctx.Done():
			return r, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	r.StartupMS = time.Since(start).Seconds() * 1000
	r.AudioDropsAtStartup = aw.Dropped()
	initial := stats.Latest()
	log.Printf("Published after %.0f ms. Decoding %d viewer(s) at %s/stream.m3u8", r.StartupMS, o.viewers, servers[0].URL)
	viewers, cancel := context.WithTimeout(ctx, o.duration)
	defer cancel()
	r.Viewers = make([]measurement, o.viewers)
	decoderPIDs := make([]atomic.Int64, o.viewers)
	var group sync.WaitGroup
	for i := range r.Viewers {
		group.Add(1)
		go func() {
			defer group.Done()
			m := &r.Viewers[i]
			if e := decode(viewers, o, servers[i].URL+"/stream.m3u8", m, &decoderPIDs[i]); e != nil {
				m.Error = e.Error()
			}
		}()
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	progress := time.NewTicker(30 * time.Second)
	defer progress.Stop()
	for viewers.Err() == nil {
		select {
		case <-viewers.Done():
		case <-progress.C:
			s := stats.Latest()
			log.Printf("%s: %.1f fps, %d dup, %d dropped, %d segments served, encoder %.1f MiB", time.Since(start).Round(time.Second), s.FPS, s.DuplicatedFrames, s.DroppedFrames, segments.Load(), r.EncoderUsage.LastWorkingMiB)
		case <-ticker.C:
			r.EncoderUsage.sample(encoderPID.Load())
			for i := range r.Viewers {
				r.Viewers[i].DecoderUsage.sample(decoderPIDs[i].Load())
			}
			files, _ := filepath.Glob(filepath.Join(dir, "*.ts"))
			r.PeakSegments = max(r.PeakSegments, len(files))
			var mem runtime.MemStats
			runtime.ReadMemStats(&mem)
			r.PeakGoHeapMiB = max(r.PeakGoHeapMiB, float64(mem.HeapAlloc)/(1<<20))
			if len(files) > 40 {
				cancel()
				err = errors.New("segment retention exceeded 40 files")
			}
		}
	}
	group.Wait()
	r.Segments, r.HTTPFailures = segments.Load(), failures.Load()
	r.ServedMbps = float64(bytesSent.Load()) * 8 / 1e6 / o.duration.Seconds()
	r.MeanViewerMbps = r.ServedMbps / float64(o.viewers)
	r.PeakSegmentMbit = float64(peakBytes.Load()) * 8 / 1e6
	r.MaxPublishGapMS = float64(maxGap.Load()) / 1e6
	r.Host = stats.Latest()
	r.AudioDropsDuringRun = aw.Dropped() - r.AudioDropsAtStartup
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	if err != nil {
		return r, err
	}
	if r.HTTPFailures > 0 {
		return r, fmt.Errorf("%d HTTP failures", r.HTTPFailures)
	}
	for i, m := range r.Viewers {
		if m.Error != "" {
			return r, fmt.Errorf("viewer %d: %s", i+1, m.Error)
		}
	}
	if r.AudioDropsDuringRun > 0 {
		return r, errors.New("audio queue overflow during playback")
	}
	if n := r.Host.Frames - initial.Frames; n <= 0 || (r.Host.DuplicatedFrames-initial.DuplicatedFrames)*100 > 3*n || (r.Host.DroppedFrames-initial.DroppedFrames)*100 > 3*n {
		return r, errors.New("no host progress or more than 3% duplicated/dropped frames")
	}
	return r, nil
}

type responseCounter struct {
	http.ResponseWriter
	code  int
	bytes int64
}

func (c *responseCounter) WriteHeader(code int) { c.code = code; c.ResponseWriter.WriteHeader(code) }
func (c *responseCounter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	c.bytes += int64(n)
	return n, err
}

// Send 10ms blocks on the same wall clock as the flash. Generate a short
// 1 kHz calibration pulse every two seconds. Nothing plays on the speakers.
func pulses(ctx context.Context, w io.Writer) {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	var buf [480 * 4]byte
	next := time.Now().UnixMicro() * 48 / 1000
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			due := now.UnixMicro() * 48 / 1000
			for next+480 <= due {
				for i := range 480 {
					sample := uint16(0)
					if next%96000 < 4800 {
						sample = uint16(int16(8000 * math.Sin(2*math.Pi*float64(next%48)/48)))
					}
					binary.LittleEndian.PutUint16(buf[i*4:], sample)
					binary.LittleEndian.PutUint16(buf[i*4+2:], sample)
					next++
				}
				if _, err := w.Write(buf[:]); err != nil {
					return
				}
			}
		}
	}
}

func decode(ctx context.Context, o options, url string, m *measurement, pid *atomic.Int64) error {
	vf, af := "showinfo=checksum=0", "ashowinfo"
	if !o.desktop {
		vf += ",crop=32:32:16:16,blackframe=amount=90"
		af += ",silencedetect=noise=-30dB:d=0.3"
	}
	// Separate filter graphs can interleave partial showinfo lines on stderr.
	// Run both probes in one graph. Decoding itself remains multithreaded.
	graph := "[0:v:0]" + vf + "[v];[0:a:0]" + af + "[a]"
	cmd := exec.CommandContext(ctx, o.binary, "-hide_banner", "-nostdin", "-nostats", "-xerror", "-copyts",
		"-live_start_index", "-2", "-threads", "2", "-i", url,
		"-filter_complex_threads", "1", "-filter_complex", graph, "-map", "[v]", "-map", "[a]",
		"-fps_mode", "passthrough", "-f", "null", "-")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	m.started = time.Now()
	if err = cmd.Start(); err != nil {
		return err
	}
	pid.Store(int64(cmd.Process.Pid))
	scanner := bufio.NewScanner(stderr)
	last, problem := "", ""
	for scanner.Scan() {
		last = scanner.Text()
		m.line(last, time.Now())
		if strings.Contains(last, "Error") || strings.Contains(last, "failed") || strings.Contains(last, "skipping") || strings.Contains(last, "corrupt") {
			if last != "Conversion failed!" {
				problem = last
			}
		}
	}
	if scanner.Err() != nil {
		cmd.Process.Kill()
	}
	err = cmd.Wait()
	if scanner.Err() != nil {
		return scanner.Err()
	}
	if !m.lastFrame.IsZero() {
		m.MaxWaitMS = max(m.MaxWaitMS, time.Since(m.lastFrame).Seconds()*1000)
	}
	result := m.evaluate(o)
	if ctx.Err() == nil {
		if problem != "" {
			last = problem
		}
		return fmt.Errorf("decoder ended early (%v) after %.2fs of media: %s", err, m.MediaSeconds, last)
	}
	return result
}
