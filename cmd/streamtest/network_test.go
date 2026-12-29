package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBandwidthBudgetAndCancel(t *testing.T) {
	if transferTime(125000, 1) != time.Second || transferTime(1, 0) != 0 {
		t.Fatal("expected decimal megabits, zero disables")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dst := httptest.NewRecorder()
	w := pacedWriter{ResponseWriter: dst, ctx: ctx, mbps: 1}
	if n, err := w.Write(make([]byte, 16384)); n != 0 || err == nil || dst.Body.Len() != 0 {
		t.Fatalf("cancelled transfer wrote %d", n)
	}
}

func TestPacedDelivery(t *testing.T) {
	dst := httptest.NewRecorder()
	budget := make(chan time.Time, 1)
	budget <- time.Time{}
	w := pacedWriter{ResponseWriter: dst, ctx: t.Context(), mbps: 8, budget: budget}
	start := time.Now()
	n, err := w.Write(make([]byte, 48000))
	if err != nil || n != 48000 || dst.Body.Len() != n || time.Since(start) < 48*time.Millisecond {
		t.Fatalf("unexpected delivery: %d bytes, %v", n, err)
	}
}
