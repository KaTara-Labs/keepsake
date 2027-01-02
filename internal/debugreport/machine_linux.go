package debugreport

import (
	"fmt"
	"os"
	"syscall"
)

func osVersion() string {
	b, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return string(b)
}

func totalMemory() int64 {
	var si syscall.Sysinfo_t
	if syscall.Sysinfo(&si) != nil {
		return 0
	}
	return int64(si.Totalram) * int64(si.Unit)
}

func peakMemory() int64 {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	return int64(ru.Maxrss) << 10 // kilobytes on Linux
}

func fileBytes() (read, written int64, ok bool) {
	b, _ := os.ReadFile("/proc/self/io")
	n, _ := fmt.Sscanf(string(b), "rchar: %d\nwchar: %d", &read, &written)
	return read, written, n == 2
}
