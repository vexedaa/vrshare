package main

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestLoopback(t *testing.T) {
	if os.Getenv("VRSHARE_LOOPBACK") != "1" {
		t.Skip("set VRSHARE_LOOPBACK=1 for real FFmpeg encode and decode")
	}
	o := options{encoder: "cpu", size: "640x360", fps: 30, bitrate: 1500, duration: 10 * time.Second, viewers: 2, tolerance: 65, delay: 30 * time.Millisecond}
	r, err := run(context.Background(), o)
	if err != nil {
		t.Fatalf("%v: %+v", err, r)
	}
	if len(r.Viewers) != 2 || r.Segments < 12 {
		t.Fatalf("missing traffic: %+v", r)
	}
	if r.MeanViewerMbps <= 0 || r.ServedMbps != 2*r.MeanViewerMbps {
		t.Fatalf("bad traffic rate: %+v", r)
	}
	if r.EncoderUsage.PeakWorkingMiB <= 0 || r.EncoderUsage.CPUCores <= 0 {
		t.Errorf("missing host samples: %+v", r)
	}
	for _, v := range r.Viewers {
		if v.DecoderUsage.PeakWorkingMiB <= 0 || v.DecoderUsage.CPUCores <= 0 {
			t.Errorf("missing decoder samples: %+v", v)
		}
		if v.Pairs < 2 || v.FPS < 29 || v.Size != o.size {
			t.Fatalf("bad decode: %+v", v)
		}
	}
}
