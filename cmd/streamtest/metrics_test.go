package main

import (
	"math"
	"testing"
	"time"
)

func TestDecodedMarkersAndGaps(t *testing.T) {
	var m measurement
	now := time.Now()
	for _, line := range []string{
		"[Parsed_showinfo_0 @ x] n: 0 pts: 100 pts_time:10.0 duration: 1 fmt:yuv420p sar:1/1 s:1280x720 i:P",
		"[Parsed_showinfo_0 @ x] n: 1 pts: 101 pts_time:10.02 duration: 1 fmt:yuv420p sar:1/1 s:1280x720 i:P",
		"[Parsed_blackframe_2 @ x] frame:1 pblack:100 pts:101 t:10.020000 type:P",
		"[Parsed_blackframe_2 @ x] frame:2 pblack:100 pts:102 t:10.040000 type:P",
		"[silencedetect @ x] silence_end: 10.10 | silence_duration: 1.8",
		"[Parsed_ashowinfo_0 @ x] n:0 pts:10 pts_time:10.0 fmt:fltp",
		"[Parsed_ashowinfo_0 @ x] n:1 pts:11 pts_time:10.15 fmt:fltp",
		"[silencedetect @ x] silence_end: 12.00 | silence_duration: 1.8",
		"[Parsed_blackframe_2 @ x] frame:101 pblack:100 pts:201 t:12.02 type:P",
	} {
		m.line(line, now)
	}
	if m.Frames != 2 || m.Size != "1280x720" || m.AudioFrames != 2 || math.Abs(m.MaxAudioGapMS-150) > 0.01 {
		t.Fatalf("frame accounting: %+v", m)
	}
	if m.Pairs != 2 || math.Abs(m.MaxSyncMS-80) > 0.01 || math.Abs(m.LastSyncMS+20) > 0.01 || math.Abs(m.FirstSyncMS-80) > 0.01 {
		t.Fatalf("marker pairing: %+v", m)
	}
}

func TestRejectBadPlayback(t *testing.T) {
	good := measurement{Frames: 600, AudioFrames: 470, Size: "1920x1080", Pairs: 5, MaxSyncMS: 14,
		video: timeline{first: 12, last: 21.983}, audio: timeline{first: 12, last: 21.99}}
	check := func(m measurement) bool {
		return m.evaluate(options{fps: 60, size: "1920x1080", tolerance: 60, duration: 10 * time.Second}) == nil
	}
	if !check(good) {
		t.Fatal("healthy stream rejected")
	}
	for name, change := range map[string]func(*measurement){
		"low fps":        func(m *measurement) { m.Frames = 410 },
		"too short":      func(m *measurement) { m.video.last = 14 },
		"resolution":     func(m *measurement) { m.Size = "960x540" },
		"no audio":       func(m *measurement) { m.AudioFrames = 0 },
		"missing pulses": func(m *measurement) { m.Pairs = 1 },
		"sync":           func(m *measurement) { m.MaxSyncMS = 150 },
		"stall":          func(m *measurement) { m.MaxWaitMS = 4800 },
		"video jump":     func(m *measurement) { m.MaxVideoGapMS = 500 },
		"audio jump":     func(m *measurement) { m.MaxAudioGapMS = 500 },
		"backwards":      func(m *measurement) { m.Regressions = 1 },
	} {
		m := good
		change(&m)
		if check(m) {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestMissingPulseDoesNotShiftNextPair(t *testing.T) {
	m := measurement{Frames: 10} // playback already in progress
	for _, line := range []string{
		"[Parsed_blackframe_2 @ x] frame:1 pblack:100 pts:1 t:11 type:P",
		"[Parsed_blackframe_2 @ x] frame:101 pblack:100 pts:2 t:13 type:P",
		"[silencedetect @ x] silence_end: 13.02 | silence_duration: 3.8",
	} {
		m.line(line, time.Now())
	}
	if m.Pairs != 1 || math.Abs(m.MaxSyncMS-20) > 0.01 {
		t.Fatalf("wrong pair: %+v", m)
	}
}

func TestNativeDesktopChecksContinuityWithoutSyntheticMarkers(t *testing.T) {
	m := measurement{Frames: 600, AudioFrames: 470, Size: "3440x1440", video: timeline{first: 12, last: 21.983}, audio: timeline{first: 12, last: 21.99}}
	o := options{desktop: true, size: "native", fps: 60, duration: 10 * time.Second}
	if err := m.evaluate(o); err != nil {
		t.Fatal(err)
	}
	if math.Abs(m.AudioEndMinusVideoMS-7) > 0.01 || m.AudioStartMinusVideoMS != 0 {
		t.Errorf("unexpected track boundaries: %+v", m)
	}
	m.Size = "changed"
	if err := m.evaluate(o); err == nil {
		t.Fatal("resolution changed during playback")
	}
}

func TestSyntheticOffsetsCannotAliasAnotherPulse(t *testing.T) {
	_, err := run(t.Context(), options{fps: 60, viewers: 1, encoder: "cpu", binary: "missing.exe", bitrate: 4000, size: "1920x1080", duration: 10 * time.Second, offset: 2000})
	if err == nil || err.Error() != "synthetic audio correction must be within ±500 ms" {
		t.Fatalf("ambiguous pulse offset accepted: %v", err)
	}
}
