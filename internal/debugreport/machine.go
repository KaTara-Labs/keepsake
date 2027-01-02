package debugreport

import (
	"runtime"
	"strings"
)

// System is the computer's system and its version, such as "macOS 15.2
// (arm64)". Only digits and dots of the version are kept: some Linux
// kernels carry a name of their own.
func System() string {
	name := map[string]string{"darwin": "macOS", "windows": "Windows", "linux": "Linux"}[runtime.GOOS]
	if name == "" {
		name = runtime.GOOS
	}
	v := osVersion()
	if i := strings.IndexFunc(v, func(r rune) bool { return r != '.' && (r < '0' || r > '9') }); i >= 0 {
		v = v[:i]
	}
	if v = strings.Trim(v, "."); v != "" {
		name += " " + v
	}
	return name + " (" + runtime.GOARCH + ")"
}

// Memory is the computer's memory in bytes, 0 when it is not known.
func Memory() int64 { return totalMemory() }

// PeakMemory is the most memory this program has used, in bytes, 0 when it
// is not known.
func PeakMemory() int64 { return peakMemory() }

// FileBytes is how much this program has read from and written to files
// since it started, in bytes; ok is false where the system does not say
// (a Mac). What the system had in memory already counts as read too.
func FileBytes() (read, written int64, ok bool) { return fileBytes() }
