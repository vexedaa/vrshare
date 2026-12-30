// Package redact captures desktop frames with selected windows blacked out.
package redact

import (
	"fmt"
	"image"
	"maps"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32        = windows.NewLazySystemDLL("user32.dll")
	isIconic      = user32.NewProc("IsIconic")
	getWindowRect = user32.NewProc("GetWindowRect")
	dwmAttribute  = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
)

// Toolhelp includes processes we may lack permission to open. Refresh on
// unfamiliar window owners so newly launched apps are masked immediately.
func processNames() (map[uint32]string, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var p windows.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	names := make(map[uint32]string)
	for err = windows.Process32First(snap, &p); err == nil; err = windows.Process32Next(snap, &p) {
		names[p.ProcessID] = strings.ToLower(windows.UTF16ToString(p.ExeFile[:]))
	}
	if err != windows.ERROR_NO_MORE_FILES {
		return nil, err
	}
	return names, nil
}

// Allocate one callback for all scans. NewCallback entries are never released.
var collectWindow = windows.NewCallback(func(hwnd windows.HWND, data unsafe.Pointer) uintptr {
	if windows.IsWindowVisible(hwnd) {
		list := (*[]windows.HWND)(data)
		*list = append(*list, hwnd)
	}
	return 1
})

func visibleWindows() ([]windows.HWND, error) {
	var list []windows.HWND
	// The callback may grow the goroutine stack. Keep its destination stable
	// while Windows holds the address as an opaque LPARAM.
	var pin runtime.Pinner
	pin.Pin(&list)
	defer pin.Unpin()
	err := windows.EnumWindows(collectWindow, unsafe.Pointer(&list))
	if err == nil && len(list) == 0 {
		return nil, fmt.Errorf("no visible desktop windows")
	}
	return list, err
}

// Processes includes minimized apps and collapses multiple windows and PIDs.
func Processes() ([]string, error) {
	list, err := visibleWindows()
	if err != nil {
		return nil, err
	}
	names, err := processNames()
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, hwnd := range list {
		var pid uint32
		windows.GetWindowThreadProcessId(hwnd, &pid)
		if name := names[pid]; strings.HasSuffix(name, ".exe") {
			found[name] = true
		}
	}
	return slices.Sorted(maps.Keys(found)), nil
}

type tracker struct {
	selected map[string]bool
	// Only reuse a match while the same window and PID are still present.
	owners  map[windows.HWND]uint32
	matched map[windows.HWND]bool
}

func newTracker(names []string) *tracker {
	t := &tracker{selected: map[string]bool{}}
	for _, name := range names {
		t.selected[strings.ToLower(name)] = true
	}
	return t
}

func (t *tracker) scan() (map[windows.HWND]image.Rectangle, error) {
	list, err := visibleWindows()
	if err != nil {
		return nil, err
	}
	owners := make(map[windows.HWND]uint32, len(list))
	matched := make(map[windows.HWND]bool)
	rects := make(map[windows.HWND]image.Rectangle)
	var names map[uint32]string
	for _, hwnd := range list {
		if minimized, _, _ := isIconic.Call(uintptr(hwnd)); minimized != 0 {
			continue
		}
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid == 0 {
			return nil, fmt.Errorf("window owner unavailable")
		}
		owners[hwnd] = pid
		if pid == t.owners[hwnd] {
			matched[hwnd] = t.matched[hwnd]
		} else {
			if names == nil {
				names, err = processNames()
				if err != nil {
					return nil, err
				}
			}
			name, ok := names[pid]
			if !ok {
				return nil, fmt.Errorf("window process unavailable")
			}
			matched[hwnd] = t.selected[name]
		}
		if !matched[hwnd] {
			continue
		}

		var cloaked uint32
		const dwmwaCloaked = 14
		dwmAttribute.Call(uintptr(hwnd), dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
		if cloaked != 0 {
			continue
		}
		var r windows.Rect
		if ok, _, err := getWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&r))); ok == 0 {
			return nil, fmt.Errorf("reading window bounds: %w", err)
		}
		// Keep off-screen windows so crossing a monitor edge counts as a
		// move, not a newly opened or closed window. Clip at masking time.
		if bounds := rectangle(r); !bounds.Empty() {
			rects[hwnd] = bounds
		}
	}
	t.owners, t.matched = owners, matched
	return rects, nil
}

func rectangle(r windows.Rect) image.Rectangle {
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
}
