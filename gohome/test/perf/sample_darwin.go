package main

import (
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Layout of rusage_info_v2 in sys/resource.h.
type rusageInfoV2 struct {
	UUID               [16]byte
	UserTime           uint64
	SystemTime         uint64
	_                  [4]uint64
	ResidentSize       uint64
	_                  [9]uint64
	DiskIOBytesRead    uint64
	DiskIOBytesWritten uint64
}

const (
	sysProcInfo           = 336
	procInfoCallPIDRusage = 9
	rusageInfoV2Flavor    = 2
)

func readUsage(pid int) (usage, error) {
	var info rusageInfoV2
	_, _, errno := syscall.Syscall6(sysProcInfo, procInfoCallPIDRusage, uintptr(pid),
		rusageInfoV2Flavor, 0, uintptr(unsafe.Pointer(&info)), 0)
	if errno != 0 {
		return usage{}, errno
	}
	ticksPerSecond, err := unix.SysctlUint64("hw.tbfrequency")
	if err != nil {
		return usage{}, err
	}
	seconds := float64(info.UserTime+info.SystemTime) / float64(ticksPerSecond)
	return usage{
		cpu:     time.Duration(seconds * float64(time.Second)),
		rss:     int64(info.ResidentSize),
		written: int64(info.DiskIOBytesWritten),
	}, nil
}
