//go:build !windows && !(darwin && cgo)

package region

import "os"

// read takes the region from the locale variables.
func read() Info {
	for _, v := range []string{"LC_ALL", "LC_TIME", "LANG"} {
		if s := os.Getenv(v); s != "" && s != "C" && s != "POSIX" {
			return Info{Order: fromTag(s), Locale: s}
		}
	}
	return Info{}
}
