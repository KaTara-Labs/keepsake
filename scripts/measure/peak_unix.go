//go:build !windows

package main

import (
	"runtime"
	"syscall"
)

// peakRSS is the most memory this process used, in megabytes.
func peakRSS() int64 {
	var ru syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	if runtime.GOOS == "darwin" {
		return ru.Maxrss >> 20 // macOS reports bytes
	}
	return ru.Maxrss >> 10 // Linux reports kilobytes
}
