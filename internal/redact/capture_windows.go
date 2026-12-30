package redact

import (
	"context"
	"crypto/rand"
	"fmt"
	"image"
	"maps"
	"net"
	"runtime"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"github.com/vexedaa/vrshare/internal/config"
	"golang.org/x/sys/windows"
)

var (
	setDPI       = user32.NewProc("SetThreadDpiAwarenessContext")
	getDC        = user32.NewProc("GetDC")
	releaseDC    = user32.NewProc("ReleaseDC")
	gdi          = windows.NewLazySystemDLL("gdi32.dll")
	createDC     = gdi.NewProc("CreateCompatibleDC")
	deleteDC     = gdi.NewProc("DeleteDC")
	createDIB    = gdi.NewProc("CreateDIBSection")
	selectObject = gdi.NewProc("SelectObject")
	deleteObject = gdi.NewProc("DeleteObject")
	bitBlt       = gdi.NewProc("BitBlt")
	flush        = gdi.NewProc("GdiFlush")
)

type Source struct {
	Path     string
	Bounds   image.Rectangle
	cancel   context.CancelFunc
	done     chan struct{}
	err      error
	tracker  *tracker
	interval time.Duration
}

// Open starts a single local frame source. Each FFmpeg restart reconnects to
// the same pipe. Audio continues to use the existing stdin pipe.
func Open(ctx context.Context, cfg config.Config) (*Source, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if len(cfg.RedactProcesses) == 0 {
		return nil, fmt.Errorf("no processes selected")
	}
	s := &Source{
		Path:     "\\\\.\\pipe\\vrshare-video-" + rand.Text(),
		tracker:  newTracker(cfg.RedactProcesses),
		interval: time.Second / time.Duration(cfg.FPS),
	}
	ready := make(chan struct{})
	ctx, s.cancel = context.WithCancel(ctx)
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		// GetWindowRect and BitBlt must both use physical pixels.
		if err := setDPI.Find(); err != nil {
			s.err = err
			return
		}
		old, _, err := setDPI.Call(^uintptr(2)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE
		if old == 0 {
			s.err = err
			return
		}
		defer setDPI.Call(old)
		s.err = s.serve(ctx, cfg.Monitor, ready)
	}()
	select {
	case <-s.done:
		s.cancel()
		return nil, s.err
	case <-ready:
		return s, nil
	}
}

func (s *Source) Close() {
	s.cancel()
	<-s.done
}

// bitmapHeader is a BITMAPINFOHEADER for a top-down, uncompressed BGRA DIB.
type bitmapHeader struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	rest          [6]uint32
}

func (s *Source) serve(ctx context.Context, monitor int, ready chan<- struct{}) error {
	var dup duplicator
	bounds, err := displayBounds(monitor, &dup)
	if err != nil {
		return err
	}
	defer dup.close()
	s.Bounds = bounds
	w, h := bounds.Dx(), bounds.Dy()
	screen, _, _ := getDC.Call(0)
	if screen == 0 {
		return fmt.Errorf("desktop unavailable")
	}
	defer releaseDC.Call(0, screen)
	mem, _, _ := createDC.Call(screen)
	if mem == 0 {
		return fmt.Errorf("cannot create capture context")
	}
	defer deleteDC.Call(mem)
	var bits *byte
	header := bitmapHeader{size: 40, width: int32(w), height: -int32(h), planes: 1, bits: 32}
	bitmap, _, _ := createDIB.Call(screen, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		return fmt.Errorf("cannot allocate capture frame")
	}
	defer deleteObject.Call(bitmap)
	old, _, _ := selectObject.Call(mem, bitmap)
	if old == 0 {
		return fmt.Errorf("cannot select capture frame")
	}
	defer selectObject.Call(mem, old)
	frame := unsafe.Slice(bits, w*h*4)

	ln, err := winio.ListenPipe(s.Path, &winio.PipeConfig{OutputBufferSize: 1 << 20, SecurityDescriptor: "D:P(A;;GA;;;OW)"})
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	defer ln.Close()
	// FFmpeg opens Windows pipes like files and fails immediately if the
	// previous reader disconnected while we were capturing its next frame.
	// Keep a pipe instance waiting for the next launch. Only the locked
	// capture thread touches the desktop or sends frames.
	readers := make(chan net.Conn)
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		defer close(readers)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			select {
			case readers <- conn:
			case <-ctx.Done():
				conn.Close()
				return
			}
		}
	}()
	defer func() { <-acceptDone }()
	close(ready)

	for conn := range readers {
		closeConn := context.AfterFunc(ctx, func() { conn.Close() })
		s.stream(ctx, conn, screen, mem, frame, &dup)
		closeConn()
		conn.Close()
	}
	return ctx.Err()
}

func (s *Source) stream(ctx context.Context, conn net.Conn, screen, mem uintptr, frame []byte, dup *duplicator) {
	tick := time.NewTicker(s.interval)
	defer tick.Stop()
	b := s.Bounds
	var guard frameGuard
	for {
		// Bracket the copy so a drag during capture is covered at both ends.
		before, err1 := s.tracker.scan()
		ok := dup.grab(frame, b.Dx()*4, guard.canRepeat)
		if !ok {
			const srcCopyCaptureBlt = 0x00CC0020 | 0x40000000
			copied, _, _ := bitBlt.Call(mem, 0, 0, uintptr(b.Dx()), uintptr(b.Dy()), screen, uintptr(b.Min.X), uintptr(b.Min.Y), srcCopyCaptureBlt)
			flushed, _, _ := flush.Call()
			ok = copied != 0 && flushed != 0
		}
		after, err2 := s.tracker.scan()
		guard.mask(frame, b, before, after, ok && err1 == nil && err2 == nil, time.Now())
		if _, err := conn.Write(frame); err != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

type frameGuard struct {
	previous  map[windows.HWND]image.Rectangle
	trail     []motion
	settle    time.Time
	canRepeat bool
}

type motion struct {
	hwnd  windows.HWND
	area  image.Rectangle
	until time.Time
}

// Windows can report a new position before the compositor has painted it.
// Cover the path between samples, including the gap between captured frames.
// Only a visibility change lacks a second endpoint (e.g. minimize animation).
func (g *frameGuard) track(display image.Rectangle, from, to map[windows.HWND]image.Rectangle, now time.Time) {
	for id, old := range from {
		next, present := to[id]
		if !present {
			if old.Overlaps(display) {
				g.settle = now.Add(250 * time.Millisecond)
			}
			continue
		}
		if old == next {
			continue
		}
		area := old.Union(next).Intersect(display)
		if area.Empty() {
			continue
		}
		hold := 80 * time.Millisecond
		if old.Size() != next.Size() {
			// Snapping and maximizing can animate longer than a drag.
			hold = 250 * time.Millisecond
		}
		g.trail = append(g.trail, motion{id, area, now.Add(hold)})
	}
	for id, r := range to {
		if _, present := from[id]; !present && r.Overlaps(display) {
			g.settle = now.Add(250 * time.Millisecond)
		}
	}
}

func (g *frameGuard) mask(frame []byte, display image.Rectangle, before, after map[windows.HWND]image.Rectangle, valid bool, now time.Time) {
	if !valid || g.previous == nil {
		g.settle = now.Add(250 * time.Millisecond)
		g.trail = g.trail[:0]
	} else {
		g.track(display, g.previous, before, now)
		g.track(display, before, after, now)
	}
	g.previous = after
	// Never expand the saved positions themselves. Otherwise a mask grows
	// indefinitely. Merge recent samples per window to clear each area once.
	masks := after
	if len(g.trail) > 0 {
		masks = maps.Clone(after)
		active := g.trail[:0]
		for _, step := range g.trail {
			if now.Before(step.until) {
				active = append(active, step)
				masks[step.hwnd] = masks[step.hwnd].Intersect(display).Union(step.area)
			}
		}
		g.trail = active
	}
	if now.Before(g.settle) {
		g.canRepeat = false
		clear(frame)
		return
	}
	// Force fresh pixels as the trail shrinks, even on an idle desktop.
	g.canRepeat = len(g.trail) == 0
	for _, r := range masks {
		blackOut(frame, display, r)
	}
}

// blackOut clips in desktop coordinates before translating to the monitor.
// Row slices cover all four bytes per pixel before scaling or YUV conversion.
func blackOut(frame []byte, display, window image.Rectangle) {
	r := display.Intersect(window).Sub(display.Min)
	stride := display.Dx() * 4
	for y := r.Min.Y; y < r.Max.Y; y++ {
		clear(frame[y*stride+r.Min.X*4 : y*stride+r.Max.X*4])
	}
}
