package ffmpeg

import (
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/vexedaa/vrshare/internal/config"
)

func isGPUEncoder(encoder string) bool {
	return encoder == "nvenc" || encoder == "qsv" || encoder == "amf"
}

// pcmPacketSeconds is how much audio FFmpeg's raw PCM demuxer reads from the
// pipe per packet (4096 samples at 48kHz). A wall-clock stamped packet is
// stamped when its last byte arrives, so its first sample was captured this
// much earlier.
const pcmPacketSeconds = 4096.0 / 48000.0

// tsBaseMargin keeps a session's first output timestamps above zero even with
// the largest audio correction (±5s) applied.
const tsBaseMargin = 10 * time.Second

// BuildArgs returns FFmpeg's arguments. tsBase is the stream session's start:
// every FFmpeg launched during the session must get the same one, so output
// timestamps keep counting up across capture restarts. A zero tsBase leaves
// timestamps absolute.
func BuildArgs(cfg config.Config, resolvedEncoder string, segmentDir string, useDDAgrab bool, tsBase time.Time) []string {
	return BuildDesktopArgs(cfg, resolvedEncoder, segmentDir, useDDAgrab, tsBase, false)
}

func BuildDesktopArgs(cfg config.Config, encoder, dir string, dd bool, base time.Time, gpuScale bool) []string {
	if len(cfg.RedactProcesses) != 0 {
		// Never allow a fallback to direct desktop capture with masks enabled.
		return nil
	}
	return buildArgs(cfg, encoder, dir, dd, base, nil, gpuScale)
}

// BuildRedactedArgs takes only the already masked pixels from the host.
func BuildRedactedArgs(cfg config.Config, encoder, dir string, base time.Time, path string, bounds image.Rectangle) []string {
	return buildArgs(cfg, encoder, dir, false, base, []string{
		"-f", "rawvideo", "-pixel_format", "bgra", "-video_size", fmt.Sprintf("%dx%d", bounds.Dx(), bounds.Dy()),
		"-framerate", fmt.Sprint(cfg.FPS), "-i", path,
	}, false)
}

// BuildLavfiArgs uses a paced software source instead of screen capture.
// Audio, timestamps, encoding and segmentation follow the desktop pipeline.
func BuildLavfiArgs(cfg config.Config, encoder, dir string, base time.Time, source string) []string {
	return buildArgs(cfg, encoder, dir, false, base, []string{"-f", "lavfi", "-i", source}, false)
}

func buildArgs(cfg config.Config, resolvedEncoder string, segmentDir string, useDDAgrab bool, tsBase time.Time, source []string, gpuScale bool) []string {
	// Keep progress at FFmpeg's default cadence for the 1 Hz dashboard.
	// Suppress per-segment info lines that otherwise cause disk writes and
	// force the full log tail to be resent to the GUI on every tick.
	args := []string{"-loglevel", "warning", "-stats"}

	// Both inputs are stamped with the wall-clock time each packet arrives, and
	// -copyts keeps those absolute so audio and video share one clock. Audio
	// used to be timed by its sample count instead: any audio lost on the way
	// in (a capture hiccup, or chunks dropped while FFmpeg stalled) left it
	// permanently behind the wall-clock video, so sync drifted and FFmpeg's
	// interleaver throttled video capture to wait for audio that never caught
	// up. Now a gap in arriving audio is just a gap, which aresample fills.
	args = append(args, "-copyts")

	useDD := useDDAgrab && runtime.GOOS == "windows"
	captureFPS := cfg.FPS

	if source != nil {
		args = append(args, "-use_wallclock_as_timestamps", "1")
		args = append(args, source...)
	} else if useDD {
		// ddagrab is a lavfi source filter, not an input device.
		// Framerate and monitor index are set as filter options.
		// The grab rate is a ceiling. At high FPS the wait for desktop
		// updates can leave capture just below the output cadence, forcing
		// repeated frames. Allow two extra acquisitions per second.
		if cfg.FPS >= 60 {
			captureFPS += 2
		}
		lavfiSrc := fmt.Sprintf("ddagrab=output_idx=%d:framerate=%d", cfg.Monitor, captureFPS)
		args = append(args, "-use_wallclock_as_timestamps", "1", "-f", "lavfi", "-i", lavfiSrc)
	} else {
		args = append(args, "-use_wallclock_as_timestamps", "1")
		switch runtime.GOOS {
		case "linux":
			args = append(args, "-f", "x11grab")
		case "darwin":
			args = append(args, "-f", "avfoundation")
		default:
			args = append(args, "-f", "gdigrab")
		}

		args = append(args, "-framerate", fmt.Sprintf("%d", cfg.FPS))

		switch runtime.GOOS {
		case "linux":
			args = append(args, "-i", fmt.Sprintf(":%d.0", cfg.Monitor))
		case "darwin":
			args = append(args, "-i", fmt.Sprintf("%d", cfg.Monitor))
		default:
			if cfg.Monitor == 0 {
				args = append(args, "-i", "desktop")
			} else {
				args = append(args, "-i", "desktop")
				args = append(args, "-offset_x", "0", "-offset_y", "0")
			}
		}
	}

	// Audio input (raw PCM from WASAPI capturer via stdin). It is moved back by
	// the demuxer's packet-stamping delay, plus the user's sync correction:
	// a positive AudioOffsetMs means audio lags video, so audio moves earlier.
	if cfg.Audio {
		shift := -(pcmPacketSeconds + float64(cfg.AudioOffsetMs)/1000.0)
		args = append(args, "-itsoffset", fmt.Sprintf("%.4f", shift), "-use_wallclock_as_timestamps", "1",
			"-f", "s16le", "-ar", "48000", "-ac", "2", "-i", "pipe:0")
	}

	switch resolvedEncoder {
	case "nvenc":
		args = append(args, "-c:v", "h264_nvenc", "-preset", "p4", "-tune", "ll")
	case "qsv":
		args = append(args, "-c:v", "h264_qsv", "-preset", "veryfast")
	case "amf":
		args = append(args, "-c:v", "h264_amf", "-quality", "speed")
	default:
		args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-tune", "zerolatency")
	}

	args = append(args, "-b:v", fmt.Sprintf("%dk", cfg.Bitrate))

	// Keep high-motion bursts within a short video buffer. Audio and
	// transport overhead still require extra network headroom.
	args = append(args, "-maxrate:v", fmt.Sprintf("%dk", cfg.Bitrate*5/4), "-bufsize:v", fmt.Sprintf("%dk", cfg.Bitrate/2))

	// Video filter chain: ddagrab outputs D3D11 hardware frames.
	// GPU encoders (nvenc/amf/qsv) accept D3D11 frames directly — no
	// hwdownload needed. CPU encoders require hwdownload to get software frames.
	if gpuScale && useDD && isGPUEncoder(resolvedEncoder) && cfg.Resolution != "" {
		args = append(args, "-vf", scaleFilter(cfg.Resolution))
	} else if !useDD || !isGPUEncoder(resolvedEncoder) || cfg.Resolution != "" {
		vf := ""
		if useDD {
			vf = "hwdownload,format=bgra,"
		}
		// Resize and convert in one pass, before chroma subsampling.
		if cfg.Resolution != "" {
			vf += "scale=" + strings.Replace(cfg.Resolution, "x", ":", 1) + ","
		}
		args = append(args, "-vf", vf+"format=yuv420p")
	}

	// Audio encoding. aresample keeps the samples on their wall-clock
	// timestamps: a gap or burst over 50ms (lost capture, or a backlog read all
	// at once after a stall) is filled with silence or trimmed at once, and a
	// smaller lasting error over 20ms is absorbed by stretching at most 0.5%,
	// which is inaudible. Below 20ms it leaves arrival jitter alone. An optional
	// volume filter is chained ahead of it. Force resampling from sample zero
	// even at equal rates. Lazy initialization on the first soft correction
	// resets the timestamp accumulator and introduces a gap or overlap.
	if cfg.Audio {
		af := "aresample=async=1:min_comp=0.02:min_hard_comp=0.05:max_soft_comp=0.005:flags=res"
		if cfg.AudioGain != 0 {
			af = fmt.Sprintf("volume=%ddB,%s", cfg.AudioGain, af)
		}
		args = append(args, "-af", af, "-c:a", "aac", "-b:a", "128k")
	}

	gop := fmt.Sprintf("%d", cfg.FPS)
	if captureFPS != cfg.FPS {
		args = append(args, "-r:v", gop)
	}
	segment, history, extra := "1", "6", "3"
	// Use whole GOPs. Keep the rounded HLS target duration at least 1s,
	// and retain at least six seconds plus three seconds of retired files.
	if cfg.LowLatency && cfg.FPS >= 10 {
		frames := (cfg.FPS*3 + 4) / 5
		gop = fmt.Sprint(frames)
		segment = strconv.FormatFloat(float64(frames*1_000_000/cfg.FPS)/1e6, 'f', -1, 64)
		history, extra = "10", "5"
	}
	args = append(args, "-g", gop, "-keyint_min", gop)

	// Rebase the absolute timestamps to just before the session started, so
	// they start small rather than wrapping the 33-bit MPEG-TS clock at some
	// arbitrary moment, and keep counting up across capture restarts.
	if !tsBase.IsZero() {
		base := tsBase.Add(-tsBaseMargin)
		args = append(args, "-output_ts_offset", fmt.Sprintf("%.6f", -float64(base.UnixMicro())/1e6))
	}

	// Segment responses are cacheable for an hour. The playlist URL stays
	// stable but sequence zero must not point to a previous session's bytes.
	pattern := "segment_%d.ts"
	if !tsBase.IsZero() {
		pattern = fmt.Sprintf("segment_%d_%%d.ts", tsBase.UnixNano())
	}

	// Preserve roughly nine seconds of availability including the retired
	// segments, so slow clients can finish fetching a previous playlist.
	args = append(args,
		"-f", "hls",
		"-hls_time", segment,
		"-hls_list_size", history,
		"-hls_flags", "append_list+delete_segments",
		"-hls_delete_threshold", extra,
		"-hls_segment_filename", filepath.Join(segmentDir, pattern),
		filepath.Join(segmentDir, "stream.m3u8"),
	)

	return args
}
