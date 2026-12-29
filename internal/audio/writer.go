package audio

import (
	"context"
	"io"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// LiveBufferSlots leaves room for scheduling jitter (~40 ms) while keeping
// the backlog, including the pipe, below a typical 85 ms PCM packet. Replaying
// seconds of queued samples into a wall-clock stamped input on startup can
// cause the resampler to step backwards and AAC timestamps to overlap.
const LiveBufferSlots = 4

// AsyncWriter buffers audio data between the WASAPI capturer and the OS pipe
// to FFmpeg so that capturer writes never block. Overload evicts old audio.
//
// Audio is forwarded to FFmpeg from the very first write. This is required, not
// optional: FFmpeg stalls its ENTIRE pipeline — encoding zero video frames and
// writing zero HLS segments — for as long as its mapped pipe:0 audio input
// produces nothing. (Verified empirically: with the audio pipe open but unfed,
// FFmpeg emits no "frame=" progress lines and writes no output.) Any scheme
// that withholds audio until some downstream signal therefore deadlocks the
// stream, so this writer must never gate delivery.
//
// A background goroutine drains buffered data to the underlying writer. The
// writer is closed when the context is cancelled or a pipe write fails.
type AsyncWriter struct {
	ch      chan []byte
	free    chan []byte
	w       io.WriteCloser
	done    chan struct{}
	werr    error
	mu      sync.Mutex
	starved atomic.Bool
	dropped atomic.Int64 // chunks dropped due to full channel
}

// NewAsyncWriter wraps w with a buffered channel of bufSlots entries. Each
// entry holds one audio chunk (~1920 bytes at 10ms / 48kHz stereo 16-bit).
// The underlying writer is closed when ctx is cancelled or a write fails.
func NewAsyncWriter(ctx context.Context, w io.WriteCloser, bufSlots int) *AsyncWriter {
	aw := &AsyncWriter{
		ch:   make(chan []byte, bufSlots),
		free: make(chan []byte, bufSlots+1),
		w:    w,
		done: make(chan struct{}),
	}
	go aw.drain(ctx)
	go aw.logDrops(ctx)
	return aw
}

// Write copies p into the internal buffer. It never blocks. Returns an error
// only if the drain goroutine has encountered a fatal pipe failure.
func (aw *AsyncWriter) Write(p []byte) (int, error) {
	aw.mu.Lock()
	err := aw.werr
	aw.mu.Unlock()
	if err != nil {
		return 0, err
	}

	// WASAPI owns p until ReleaseBuffer. Reuse only chunks that have
	// completed their pipe write or were evicted before being written.
	var buf []byte
	select {
	case buf = <-aw.free:
	default:
	}
	buf = append(buf[:0], p...)

	select {
	case aw.ch <- buf:
	default:
		select {
		case old := <-aw.ch:
			aw.recycle(old)
			aw.dropped.Add(1)
		default:
		}
		select {
		case aw.ch <- buf:
		default:
			aw.recycle(buf)
			aw.dropped.Add(1)
		}
	}
	return len(p), nil
}

func (aw *AsyncWriter) recycle(buf []byte) {
	select {
	case aw.free <- buf:
	default:
	}
}

// Dropped reports all chunks evicted by backpressure since creation.
func (aw *AsyncWriter) Dropped() int64 { return aw.dropped.Load() }

// Discard drops every chunk still waiting in the buffer and returns how many
// were dropped. Call it right before (re)starting FFmpeg: anything buffered
// while no FFmpeg was reading is stale, and feeding it to the new process
// would put audio permanently behind video by that much. The single chunk the
// drain goroutine may already be writing (~10ms) can't be recalled.
func (aw *AsyncWriter) Discard() int {
	n := 0
	for {
		select {
		case buf := <-aw.ch:
			aw.recycle(buf)
			n++
		default:
			return n
		}
	}
}

// Starved means no PCM arrived, including silent packets. Silence itself
// is valid input and must never trigger capture recovery.
func (aw *AsyncWriter) Starved() bool { return aw.starved.Load() }

func (aw *AsyncWriter) drain(ctx context.Context) {
	defer close(aw.done)
	defer aw.w.Close()
	// Keep a mapped audio input alive even when WASAPI returns no packets
	// without reporting an error. Never replay a backlog of synthetic audio.
	const grace = 150 * time.Millisecond
	timer := time.NewTimer(grace)
	var nextSilence time.Time
	defer timer.Stop()
	var silence [480 * 4]byte // 10 ms of stereo s16le at 48 kHz
	for {
		var buf []byte
		select {
		case <-ctx.Done():
			return
		case buf = <-aw.ch:
			if aw.starved.Swap(false) {
				log.Print("Audio: capture packets resumed")
			}
		case <-timer.C:
			if !aw.starved.Swap(true) {
				nextSilence = time.Now()
				log.Print("Audio: no capture packets for 150 ms, supplying silence")
			}
		}
		data := buf
		if buf == nil {
			data = silence[:]
		}
		_, err := aw.w.Write(data)
		if err != nil {
			aw.mu.Lock()
			aw.werr = err
			aw.mu.Unlock()
			log.Printf("Audio: pipe write error: %v — audio delivery stopped", err)
			return
		}
		if buf != nil {
			aw.recycle(buf)
			timer.Reset(grace)
		} else {
			nextSilence = nextSilence.Add(10 * time.Millisecond)
			if time.Until(nextSilence) < -10*time.Millisecond {
				nextSilence = time.Now()
			}
			timer.Reset(time.Until(nextSilence))
		}
	}
}

// logDrops periodically reports how many audio chunks were dropped due to the
// channel being full (i.e. FFmpeg reading too slowly).
func (aw *AsyncWriter) logDrops(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var reported int64
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n := aw.Dropped() - reported; n > 0 {
				reported += n
				log.Printf("Audio: dropped %d chunks (FFmpeg not reading fast enough)", n)
			}
		}
	}
}
