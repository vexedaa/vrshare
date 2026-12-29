package main

import (
	"context"
	"io"
	"net/http"
	"time"
)

func transferTime(bytes int, mbps float64) time.Duration {
	if mbps == 0 {
		return 0
	}
	return time.Duration(float64(bytes) * 8000 / mbps)
}

// One budget per viewer across playlist and media requests, including
// concurrent connections. Charge time before sending each chunk.
type pacedWriter struct {
	http.ResponseWriter
	ctx    context.Context
	mbps   float64
	budget chan time.Time
}

func (w *pacedWriter) Write(p []byte) (int, error) {
	if w.mbps == 0 {
		return w.ResponseWriter.Write(p)
	}
	total := 0
	for len(p) > 0 {
		n := min(len(p), 32*1024)
		var next time.Time
		select {
		case <-w.ctx.Done():
			return total, w.ctx.Err()
		case next = <-w.budget:
		}
		now := time.Now()
		if next.Before(now) {
			next = now
		}
		next = next.Add(transferTime(n, w.mbps))
		w.budget <- next
		timer := time.NewTimer(time.Until(next))
		select {
		case <-w.ctx.Done():
			timer.Stop()
			return total, w.ctx.Err()
		case <-timer.C:
		}
		sent, err := w.ResponseWriter.Write(p[:n])
		total += sent
		if err != nil {
			return total, err
		}
		if sent != n {
			return total, io.ErrShortWrite
		}
		p = p[sent:]
	}
	return total, nil
}
