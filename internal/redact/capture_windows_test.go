package redact

import (
	"bytes"
	"context"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"github.com/vexedaa/vrshare/internal/config"
	"golang.org/x/sys/windows"
)

func TestFrameGuard(t *testing.T) {
	display := image.Rect(0, 0, 4, 1)
	start := time.Now()
	var g frameGuard
	type windowsByID = map[windows.HWND]image.Rectangle
	both := windowsByID{1: image.Rect(0, 0, 1, 1), 2: image.Rect(2, 0, 3, 1)}
	moved := windowsByID{1: image.Rect(1, 0, 2, 1), 2: image.Rect(2, 0, 3, 1)}
	none := windowsByID{}
	check := func(ms int, before, after windowsByID, valid bool, expected string) {
		t.Helper()
		frame := bytes.Repeat([]byte{1}, 16)
		g.mask(frame, display, before, after, valid, start.Add(time.Duration(ms)*time.Millisecond))
		got := ""
		for i := 0; i < len(frame); i += 4 {
			if frame[i] == 0 {
				got += "X"
			} else {
				got += "."
			}
		}
		if got != expected {
			t.Errorf("at %d ms got %s, want %s", ms, got, expected)
		}
	}
	check(0, both, both, true, "XXXX")
	check(300, both, both, true, "X.X.")
	check(320, both, moved, true, "XXX.")
	check(340, moved, moved, true, "XXX.")
	check(600, moved, moved, true, ".XX.")
	check(620, none, none, true, "XXXX")
	check(900, none, none, true, "....")
	check(920, nil, nil, false, "XXXX")
	check(940, none, none, true, "XXXX")
	check(1200, none, none, true, "....")
}

func TestDragKeepsDesktopLive(t *testing.T) {
	// A drag longer than the old 250 ms blackout timer. Sample a moving
	// window on both sides of the capture and a second, stationary one.
	display := image.Rect(-120, 0, 0, 8)
	at := func(x int) map[windows.HWND]image.Rectangle {
		return map[windows.HWND]image.Rectangle{
			1: image.Rect(x, 1, x+6, 4),
			2: image.Rect(-10, 1, -6, 4),
		}
	}
	var g frameGuard
	start := time.Now()
	frame := make([]byte, display.Dx()*display.Dy()*4)
	g.mask(frame, display, at(-112), at(-112), true, start)
	for i := 0; i < 20; i++ {
		x := -108 + 4*i
		fresh := byte(i + 1)
		for j := range frame {
			frame[j] = fresh
		}
		g.mask(frame, display, at(x), at(x+2), true, start.Add(time.Duration(300+20*i)*time.Millisecond))
		for y := 0; y < 8; y++ {
			for col := -120; col < 0; col++ {
				pixel := frame[4*(y*120+col+120)]
				covered := y >= 1 && y < 4 && ((col >= x-4 && col < x+8) || (col >= -10 && col < -6))
				if covered && pixel != 0 {
					t.Fatalf("frame %d exposed (%d,%d)", i, col, y)
				}
				if (y == 6 || col == -20 || col < x-32) && pixel != fresh {
					t.Fatalf("frame %d lost live desktop at (%d,%d)", i, col, y)
				}
			}
		}
	}
}

// Exercise the actual window tracker, capture and pipe. Move a small test
// window without taking focus or touching any existing windows.
func TestDesktopDrag(t *testing.T) {
	if os.Getenv("VRSHARE_TEST_REDACT_FFMPEG") == "" {
		t.Skip("requires an interactive desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	old, _, _ := setDPI.Call(^uintptr(2))
	defer setDPI.Call(old)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cfg := config.Default()
	cfg.RedactProcesses = []string{filepath.Base(os.Args[0])}
	s, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const w, h = 96, 64
	class, _ := windows.UTF16PtrFromString("STATIC")
	// WS_EX_NOACTIVATE | WS_EX_TOOLWINDOW, WS_POPUP | SS_WHITERECT.
	hwnd, _, err := user32.NewProc("CreateWindowExW").Call(0x08000080,
		uintptr(unsafe.Pointer(class)), 0, 0x80000006, 0, 0, w, h, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	move := user32.NewProc("SetWindowPos")
	conn, err := winio.DialPipeContext(ctx, s.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	conn.SetReadDeadline(deadline)
	stride := s.Bounds.Dx() * 4
	frame := make([]byte, stride*s.Bounds.Dy())
	for i := -15; i < 24; i++ {
		x, y := 32+max(i, 0)*12, 64
		// HWND_BOTTOM, SWP_NOACTIVATE | SWP_SHOWWINDOW.
		if ok, _, err := move.Call(hwnd, 1, uintptr(x), uintptr(y), w, h, 0x50); ok == 0 {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(conn, frame); err != nil {
			t.Fatal(err)
		}
		if i < 0 {
			continue
		}
		if bytes.Count(frame, []byte{0}) == len(frame) {
			t.Fatalf("frame %d turned black", i)
		}
		// Stay inside the overlap with the previous position in case the
		// capture already started while we were reading the previous frame.
		for row := y; row < y+h; row++ {
			region := frame[row*stride+x*4 : row*stride+(x+w-12)*4]
			if bytes.Count(region, []byte{0}) != len(region) {
				t.Fatalf("mask missed the moving window at frame %d", i)
			}
		}
	}
}

func TestBlackOutClipsAndTranslates(t *testing.T) {
	display := image.Rect(-5, -1, 0, 2)
	frame := bytes.Repeat([]byte{255}, display.Dx()*display.Dy()*4)
	for _, r := range []image.Rectangle{image.Rect(-6, -3, -3, 1), image.Rect(-4, 0, 3, 1), image.Rect(3, 0, 6, 1)} {
		blackOut(frame, display, r)
	}
	for i, b := range frame {
		want := byte(255)
		if i < 8 || (i >= 20 && i < 40) {
			want = 0
		}
		if b != want {
			t.Fatalf("byte %d: got %d want %d", i, b, want)
		}
	}
}

// Opt in on an interactive desktop with a stationary, non-maximized app.
// Check the pixels in memory only, with no files or HTTP server.
func TestDesktopPipe(t *testing.T) {
	exe := os.Getenv("VRSHARE_TEST_REDACT_FFMPEG")
	if exe == "" {
		t.Skip("set VRSHARE_TEST_REDACT_FFMPEG to a local ffmpeg.exe")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	old, _, _ := setDPI.Call(^uintptr(2))
	defer setDPI.Call(old)
	names, err := Processes()
	if err != nil || len(names) == 0 {
		t.Fatalf("no window owners: %v", err)
	}
	display, err := displayBounds(0, nil)
	if err != nil {
		t.Fatal(err)
	}
	all, err := newTracker(names).scan()
	if err != nil {
		t.Fatal(err)
	}
	procs, err := processNames()
	if err != nil {
		t.Fatal(err)
	}
	var target image.Rectangle
	var name string
	for hwnd, r := range all {
		r = r.Intersect(display)
		if r.Dx() < 50 || r.Dy() < 50 || r.Dx()*r.Dy() > display.Dx()*display.Dy()/2 {
			continue
		}
		var pid uint32
		windows.GetWindowThreadProcessId(hwnd, &pid)
		if procs[pid] == "explorer.exe" {
			continue
		}
		if r.Dx()*r.Dy() > target.Dx()*target.Dy() {
			target = r
			name = procs[pid]
		}
	}
	if target.Empty() {
		t.Fatal("open a non-maximized window on the primary display")
	}
	cfg := config.Default()
	cfg.RedactProcesses = []string{strings.ToUpper(name), "nonexistent.exe"}
	s, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	t.Logf("display %v, checking %v", s.Bounds, target)
	size := strconv.Itoa(s.Bounds.Dx()) + "x" + strconv.Itoa(s.Bounds.Dy())
	for range 2 {
		cmd := exec.CommandContext(ctx, exe, "-hide_banner", "-loglevel", "error", "-f", "rawvideo",
			"-pixel_format", "bgra", "-framerate", "30", "-video_size", size, "-i", s.Path,
			"-frames:v", "1", "-vf", "select='eq(n,15)'", "-f", "rawvideo", "pipe:1")
		out, err := cmd.Output()
		if e, ok := err.(*exec.ExitError); ok {
			t.Fatalf("ffmpeg: %s", e.Stderr)
		}
		if err != nil || len(out) != display.Dx()*display.Dy()*4 {
			t.Fatalf("frame bytes %d: %v", len(out), err)
		}
		if bytes.Equal(out, make([]byte, len(out))) {
			t.Fatal("entire frame was black")
		}
		original := bytes.Clone(out)
		blackOut(out, display, target)
		if !bytes.Equal(original, out) {
			t.Fatal("unmasked pixels inside selected window")
		}
	}
}
