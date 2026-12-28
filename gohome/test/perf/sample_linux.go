package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const clockTicksPerSecond = 100

func readUsage(pid int) (usage, error) {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return usage{}, err
	}
	_, afterName, ok := strings.Cut(string(stat), ") ")
	fields := strings.Fields(afterName)
	if !ok || len(fields) < 22 {
		return usage{}, fmt.Errorf("unexpected /proc/%d/stat", pid)
	}
	number := func(i int) int64 {
		n, _ := strconv.ParseInt(fields[i], 10, 64)
		return n
	}
	const utime, stime, rssPages = 11, 12, 21
	u := usage{
		cpu: time.Duration(number(utime)+number(stime)) * time.Second / clockTicksPerSecond,
		rss: number(rssPages) * int64(os.Getpagesize()),
	}

	io, err := os.ReadFile(fmt.Sprintf("/proc/%d/io", pid))
	if err != nil {
		return usage{}, err
	}
	for line := range strings.Lines(string(io)) {
		if v, ok := strings.CutPrefix(line, "write_bytes: "); ok {
			u.written, err = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		}
	}
	return u, err
}
