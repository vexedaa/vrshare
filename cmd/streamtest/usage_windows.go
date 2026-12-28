package main

import (
	"syscall"
	"time"
	"unsafe"
)

// CPUCores is the average number of logical cores consumed between
// the first and most recent samples. The working set excludes GPU VRAM.
type usage struct {
	CPUCores, FirstWorkingMiB, LastWorkingMiB, PeakWorkingMiB float64
	first                                                     time.Time
	firstCPU                                                  uint64
}

var getMemoryInfo = syscall.NewLazyDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

// PROCESS_MEMORY_COUNTERS contains two DWORDs and eight SIZE_T fields.
type memoryCounters struct {
	size, pageFaults     uint32
	peakWorking, working uintptr
	other                [6]uintptr
}

func (u *usage) sample(pid int64) {
	if pid == 0 {
		return
	}
	h, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(pid))
	if err != nil {
		return
	} // Can race process exit.
	defer syscall.CloseHandle(h)
	var mem memoryCounters
	mem.size = uint32(unsafe.Sizeof(mem))
	if ok, _, _ := getMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&mem)), uintptr(mem.size)); ok != 0 {
		u.LastWorkingMiB = float64(mem.working) / (1 << 20)
		if u.FirstWorkingMiB == 0 {
			u.FirstWorkingMiB = u.LastWorkingMiB
		}
		u.PeakWorkingMiB = float64(mem.peakWorking) / (1 << 20)
	}
	var start, exit, kernel, user syscall.Filetime
	if syscall.GetProcessTimes(h, &start, &exit, &kernel, &user) != nil {
		return
	}
	ticks := func(ft syscall.Filetime) uint64 { return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime) }
	total := ticks(kernel) + ticks(user)
	if u.first.IsZero() {
		u.first, u.firstCPU = time.Now(), total
		return
	}
	u.CPUCores = float64(total-u.firstCPU) / 1e7 / time.Since(u.first).Seconds()
}
