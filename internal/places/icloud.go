package places

import (
	"os"
	"path/filepath"
	"runtime"
)

// inICloud asks macOS; a test puts its own in.
var inICloud = askICloud

// macCloud finds the one synced place on a Mac that its path does not
// show (v1.1.0): with "Desktop & Documents Folders" switched on, iCloud
// Drive looks after both, and they stay where they are.
//
// Only a path inside one of the two is ever asked about. Keepsake puts
// nothing there by itself on a Mac, so this happens only for a folder the
// user picked, and never makes macOS ask for permission out of the blue.
func macCloud(path string) (string, bool) {
	if runtime.GOOS != "darwin" {
		return "", false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	path = filepath.Clean(path)
	for _, name := range []string{"Documents", "Desktop"} {
		top := filepath.Join(home, name)
		if !Inside(path, top) {
			continue
		}
		// The folder itself may not be there yet: then the nearest one
		// above it says.
		for p := path; Inside(p, top); p = filepath.Dir(p) {
			if inICloud(p) {
				return "iCloud Drive", true
			}
		}
	}
	return "", false
}
