package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

type options struct {
	fps, bitrate, viewers, monitor, offset int
	duration, delay                        time.Duration
	tolerance, mbps                        float64
	lowLatency                             bool
	size, encoder, binary                  string
	desktop                                bool
}

type timeline struct {
	first, last float64
}

// Retain aggregates only. A soak test can decode millions of frames.
type measurement struct {
	DecoderUsage                                           usage
	Size                                                   string
	Frames, AudioFrames, Regressions                       int
	FPS, MediaSeconds, DeliveryRatio, StartupMS, MaxWaitMS float64
	MaxVideoGapMS, MaxAudioGapMS                           float64
	AudioStartMinusVideoMS, AudioEndMinusVideoMS           float64
	Pairs                                                  int
	FirstSyncMS, LastSyncMS, MaxSyncMS                     float64
	Error                                                  string `json:",omitempty"`

	video, audio       timeline
	started, lastFrame time.Time
	flash, pulse       float64
	lastBlack          float64
}

func field(line, key string) string {
	_, rest, ok := strings.Cut(line, key)
	if !ok {
		return ""
	}
	value, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
	return value
}

func (m *measurement) line(line string, now time.Time) {
	switch {
	case strings.Contains(line, "silence_end:"):
		if v, err := strconv.ParseFloat(field(line, "silence_end:"), 64); err == nil {
			m.pulse = v
		}
	case strings.Contains(line, "pblack:"):
		v, err := strconv.ParseFloat(field(line, " t:"), 64)
		if err != nil {
			return
		}
		// A 200 ms flash spans multiple frames. Ignore a partial flash
		// already present when playback starts.
		if v-m.lastBlack > 0.5 && m.Frames > 1 {
			m.flash = v
		}
		m.lastBlack = v
	case strings.Contains(line, "pts_time:"):
		v, err := strconv.ParseFloat(field(line, "pts_time:"), 64)
		if err != nil {
			return
		}
		switch {
		case strings.Contains(line, "Parsed_showinfo"):
			size := field(line, " s:")
			if m.Frames == 0 {
				m.Size = size
				m.StartupMS = now.Sub(m.started).Seconds() * 1000
			} else {
				if size != m.Size {
					m.Size = "changed"
				}
				m.MaxWaitMS = max(m.MaxWaitMS, now.Sub(m.lastFrame).Seconds()*1000)
			}
			m.lastFrame = now
			m.record(&m.video, &m.Frames, &m.MaxVideoGapMS, v)
		case strings.Contains(line, "Parsed_ashowinfo"):
			m.record(&m.audio, &m.AudioFrames, &m.MaxAudioGapMS, v)
		}
		return
	default:
		return
	}

	// Either filter can report first. Don't match across a missed two-second cycle.
	if m.flash == 0 || m.pulse == 0 || math.Abs(m.pulse-m.flash) >= 1 {
		return
	}
	m.LastSyncMS = (m.pulse - m.flash) * 1000
	if m.Pairs == 0 {
		m.FirstSyncMS = m.LastSyncMS
	}
	m.MaxSyncMS = max(m.MaxSyncMS, math.Abs(m.LastSyncMS))
	m.Pairs++
	m.flash, m.pulse = 0, 0
}

func (m *measurement) record(t *timeline, count *int, gap *float64, pts float64) {
	if *count == 0 {
		t.first = pts
	} else {
		if pts <= t.last {
			m.Regressions++
		}
		*gap = max(*gap, (pts-t.last)*1000)
	}
	t.last = pts
	*count++
}

func (m *measurement) evaluate(o options) error {
	m.AudioStartMinusVideoMS = (m.audio.first - m.video.first) * 1000
	m.AudioEndMinusVideoMS = (m.audio.last - m.video.last) * 1000
	m.MediaSeconds = m.video.last - m.video.first
	if o.duration > 0 {
		m.DeliveryRatio = m.MediaSeconds / o.duration.Seconds()
	}
	if m.MediaSeconds > 0 {
		m.FPS = float64(m.Frames-1) / m.MediaSeconds
	}
	switch {
	case m.Size == "" || m.Size == "changed" || (m.Size != o.size && !(o.desktop && o.size == "native")):
		return fmt.Errorf("expected %s, decoded %q", o.size, m.Size)
	case m.MediaSeconds < o.duration.Seconds()-2.5:
		return fmt.Errorf("insufficient video delivered")
	case m.FPS < 0.97*float64(o.fps):
		return fmt.Errorf("decoded FPS below 97%% of target")
	case m.AudioFrames == 0 || m.audio.last-m.audio.first < m.MediaSeconds-0.5:
		return fmt.Errorf("missing or truncated audio")
	case m.Regressions != 0:
		return fmt.Errorf("non-increasing presentation timestamps")
	case m.MaxVideoGapMS > max(100, 3000/float64(o.fps)) || m.MaxAudioGapMS > 100:
		return fmt.Errorf("media timestamp gap")
	case m.MaxWaitMS > 3000:
		return fmt.Errorf("decoder stalled for over 3s")
	case !o.desktop && m.Pairs < max(2, int(m.MediaSeconds/2)-1):
		return fmt.Errorf("too few matched A/V markers")
	case !o.desktop && m.MaxSyncMS > o.tolerance:
		return fmt.Errorf("A/V skew exceeds %.1f ms", o.tolerance)
	}
	return nil
}
