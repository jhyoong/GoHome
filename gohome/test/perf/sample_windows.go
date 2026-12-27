package main

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	getProcessMemoryInfo = kernel32.NewProc("K32GetProcessMemoryInfo")
	getProcessIoCounters = kernel32.NewProc("GetProcessIoCounters")
)

type processMemoryCounters struct {
	Size               uint32
	PageFaultCount     uint32
	PeakWorkingSetSize uintptr
	WorkingSetSize     uintptr
	_                  [6]uintptr
}

func readUsage(pid int) (usage, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return usage{}, err
	}
	defer func() { _ = windows.CloseHandle(h) }()

	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return usage{}, err
	}
	var mem processMemoryCounters
	mem.Size = uint32(unsafe.Sizeof(mem))
	if ok, _, err := getProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&mem)), uintptr(mem.Size)); ok == 0 {
		return usage{}, err
	}
	var io windows.IO_COUNTERS
	if ok, _, err := getProcessIoCounters.Call(uintptr(h), uintptr(unsafe.Pointer(&io))); ok == 0 {
		return usage{}, err
	}
	return usage{
		cpu:     elapsed(kernel) + elapsed(user),
		rss:     int64(mem.WorkingSetSize),
		written: int64(io.WriteTransferCount),
	}, nil
}

func elapsed(t windows.Filetime) time.Duration {
	hundredNanos := int64(t.HighDateTime)<<32 | int64(t.LowDateTime)
	return time.Duration(hundredNanos * 100)
}
