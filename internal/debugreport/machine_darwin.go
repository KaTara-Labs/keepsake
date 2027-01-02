package debugreport

import (
	"encoding/binary"
	"syscall"
)

func osVersion() string {
	v, _ := syscall.Sysctl("kern.osproductversion")
	return v
}

func totalMemory() int64 {
	s, err := syscall.Sysctl("hw.memsize")
	if err != nil {
		return 0
	}
	// Sysctl reads text, so it drops a last zero byte of the number.
	b := make([]byte, 8)
	copy(b, s)
	return int64(binary.LittleEndian.Uint64(b))
}

func peakMemory() int64 {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	return ru.Maxrss // bytes on a Mac
}

func fileBytes() (read, written int64, ok bool) { return 0, 0, false }
