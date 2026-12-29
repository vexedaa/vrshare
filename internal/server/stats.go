package server

import (
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// EncodingStats holds parsed FFmpeg encoding statistics.
type EncodingStats struct {
	Frames           int
	DuplicatedFrames int
	FPS              float64
	Bitrate          int `json:",omitempty"` // kbps, unavailable for HLS
	DroppedFrames    int
	Speed            float64 // encoding speed multiplier (1.0 = realtime)
}

// StatsParser wraps an io.Writer and parses FFmpeg progress output.
// Handles both the classic stderr format and -progress pipe:2 key=value format.
// If inner is nil, output is discarded after parsing.
// Non-progress lines (errors, warnings) are forwarded to LogFunc if set.
type StatsParser struct {
	inner               io.Writer
	LogFunc             func(string) // called with non-progress stderr lines
	mu                  sync.Mutex
	latest              EncodingStats
	history             []progressSample
	published, launched time.Time
	audioStarved        func() bool
	buf                 []byte
	// Accumulate key=value pairs between "progress=" lines
	pending EncodingStats
}

func NewStatsParser(inner io.Writer) *StatsParser {
	return &StatsParser{inner: inner}
}

func (p *StatsParser) Write(data []byte) (int, error) {
	p.buf = append(p.buf, data...)
	for {
		idx := indexOfAny(p.buf, '\n', '\r')
		if idx < 0 {
			break
		}
		line := string(p.buf[:idx])
		p.buf = p.buf[idx+1:]
		if line == "" {
			continue
		}

		// Try key=value format first (-progress pipe:2)
		if strings.Contains(line, "=") && !strings.Contains(line, " ") {
			p.parseProgressLine(line)
			continue
		}

		// Try classic stderr format
		stats := parseStatsLine(line)
		if stats.Frames > 0 || stats.FPS > 0 || stats.Bitrate > 0 {
			p.record(stats, time.Now())
		} else if p.LogFunc != nil && line != "" {
			// Non-progress line (error, warning, info from FFmpeg)
			p.LogFunc(line)
		}
	}

	// The passthrough is best-effort, so its failure is never reported:
	// os/exec stops copying FFmpeg's stderr (closing the pipe) at the first
	// failed Write, and in the windowsgui build os.Stderr is an invalid handle.
	if p.inner != nil {
		p.inner.Write(data)
	}
	return len(data), nil
}

func (p *StatsParser) parseProgressLine(line string) {
	parts := strings.SplitN(line, "=", 2)
	if len(parts) != 2 {
		return
	}
	key, val := parts[0], parts[1]

	switch key {
	case "frame":
		p.pending.Frames, _ = strconv.Atoi(val)
	case "dup_frames":
		p.pending.DuplicatedFrames, _ = strconv.Atoi(val)
	case "fps":
		p.pending.FPS, _ = strconv.ParseFloat(val, 64)
	case "bitrate":
		val = strings.TrimSuffix(val, "kbits/s")
		val = strings.TrimSpace(val)
		f, _ := strconv.ParseFloat(val, 64)
		p.pending.Bitrate = int(f)
	case "speed":
		val = strings.TrimSuffix(val, "x")
		val = strings.TrimSpace(val)
		p.pending.Speed, _ = strconv.ParseFloat(val, 64)
	case "drop_frames":
		p.pending.DroppedFrames, _ = strconv.Atoi(val)
	case "progress":
		// "continue" or "end" — flush accumulated stats
		if p.pending.FPS > 0 || p.pending.Bitrate > 0 {
			p.record(p.pending, time.Now())
		}
		p.pending = EncodingStats{}
	}
}

func (p *StatsParser) Latest() EncodingStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.latest
}

var (
	reFrame   = regexp.MustCompile(`frame=\s*(\d+)`)
	reDup     = regexp.MustCompile(`dup=\s*(\d+)`)
	reFPS     = regexp.MustCompile(`fps=\s*([\d.]+)`)
	reBitrate = regexp.MustCompile(`bitrate=\s*([\d.]+)kbits/s`)
	reSpeed   = regexp.MustCompile(`speed=\s*([\d.]+)x`)
	reDrop    = regexp.MustCompile(`drop=\s*(\d+)`)
)

func parseStatsLine(line string) EncodingStats {
	if !strings.Contains(line, "frame=") {
		return EncodingStats{}
	}
	var s EncodingStats
	if m := reFrame.FindStringSubmatch(line); len(m) > 1 {
		s.Frames, _ = strconv.Atoi(m[1])
	}
	if m := reDup.FindStringSubmatch(line); len(m) > 1 {
		s.DuplicatedFrames, _ = strconv.Atoi(m[1])
	}
	if m := reFPS.FindStringSubmatch(line); len(m) > 1 {
		s.FPS, _ = strconv.ParseFloat(m[1], 64)
	}
	if m := reBitrate.FindStringSubmatch(line); len(m) > 1 {
		f, _ := strconv.ParseFloat(m[1], 64)
		s.Bitrate = int(f)
	}
	if m := reSpeed.FindStringSubmatch(line); len(m) > 1 {
		s.Speed, _ = strconv.ParseFloat(m[1], 64)
	}
	if m := reDrop.FindStringSubmatch(line); len(m) > 1 {
		s.DroppedFrames, _ = strconv.Atoi(m[1])
	}
	return s
}

func indexOfAny(b []byte, c1, c2 byte) int {
	for i, v := range b {
		if v == c1 || v == c2 {
			return i
		}
	}
	return -1
}

type progressSample struct {
	at                 time.Time
	frames, duplicates int
}

func (p *StatsParser) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.history = nil
	p.latest = EncodingStats{}
	p.launched = time.Now()
	p.published = time.Time{}
	p.buf = nil
	p.pending = EncodingStats{}
}

func (p *StatsParser) publication(now time.Time) {
	p.mu.Lock()
	p.published = now
	p.mu.Unlock()
}

func (p *StatsParser) record(s EncodingStats, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s.Frames < p.latest.Frames {
		p.history = nil
	}
	p.latest = s
	for len(p.history) > 0 && (now.Sub(p.history[0].at) > 10*time.Second || len(p.history) >= 32) {
		p.history = p.history[1:]
	}
	p.history = append(p.history, progressSample{now, s.Frames, s.DuplicatedFrames})
}

// Distinguish wall-clock progress at the host from headset playback.
// Retries start a new counter window and a fresh publication deadline.
func (p *StatsParser) populate(state *StreamState, target int, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.audioStarved != nil {
		state.AudioStarved = p.audioStarved()
	}
	state.Bitrate = p.latest.Bitrate
	state.DroppedFrames = p.latest.DroppedFrames
	if !p.published.IsZero() {
		state.SegmentAgeMS = max(0, now.Sub(p.published).Milliseconds())
		state.Stalled = state.SegmentAgeMS >= 3000
	} else {
		state.SegmentAgeMS = -1
		state.Stalled = !p.launched.IsZero() && now.Sub(p.launched) >= 5*time.Second
	}
	if len(p.history) < 2 || state.Stalled {
		return
	}
	first, last := p.history[0], p.history[len(p.history)-1]
	seconds := last.at.Sub(first.at).Seconds()
	if seconds < 2 || now.Sub(last.at) > 2*time.Second {
		return
	}
	state.FPS = float64(last.frames-first.frames) / seconds
	if target > 0 {
		state.Speed = state.FPS / float64(target)
	}
	state.RecentDuplicates = max(0, last.duplicates-first.duplicates)
}
