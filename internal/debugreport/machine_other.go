//go:build !darwin && !linux && !windows

package debugreport

func osVersion() string  { return "" }
func totalMemory() int64 { return 0 }
func peakMemory() int64  { return 0 }

func fileBytes() (read, written int64, ok bool) { return 0, 0, false }
