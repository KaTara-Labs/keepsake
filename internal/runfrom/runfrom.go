// Package runfrom says whether Keepsake is running from a folder people
// empty or lose without thinking about it (v0.99.3): the Downloads folder,
// or a temporary folder, which is where Windows puts a program opened from
// inside its zip.
//
// It only compares folder names. Nothing is opened, moved, copied or
// deleted, and nothing is ever blocked because of the answer: the page
// shows a box with advice, no more.
package runfrom

import (
	"log"
	"os"
	"strings"
)

// The answers. OK is every other folder, and every system but Windows.
const (
	OK        = ""
	Downloads = "downloads" // in the Downloads folder, or a folder inside it
	Temp      = "temp"      // in a temporary folder: probably opened inside the zip
)

// Valid says whether s is one of the answers.
func Valid(s string) bool { return s == OK || s == Downloads || s == Temp }

// Here says where this running program is. Only Windows gives anything but
// OK: the zip and Downloads habits this is about are Windows ones.
func Here() string {
	exe, err := os.Executable()
	if err != nil {
		log.Print("could not tell which folder Keepsake runs from: ", err)
		return OK
	}
	return here(exe)
}

// Where compares a program's full path with the Downloads folders and the
// temporary folders, all written the Windows way. Temporary wins when both
// match: extracting the zip is then the first thing to do.
//
// It follows Windows' rules on every system, so the tests check the same
// comparison everywhere: letter case and the two slashes make no
// difference, and a folder only counts whole ("Downloads2" is not inside
// "Downloads"). A whole drive given as either folder is left out: with
// Downloads moved to D:\ every program on D: would count.
func Where(exe string, downloads, temps []string) string {
	if insideAny(exe, temps) {
		return Temp
	}
	if insideAny(exe, downloads) {
		return Downloads
	}
	return OK
}

func insideAny(exe string, dirs []string) bool {
	p := plain(exe)
	for _, d := range dirs {
		d = plain(d)
		if wholeDrive(d) {
			continue
		}
		if strings.HasPrefix(p, d+`\`) {
			return true
		}
	}
	return false
}

// plain writes a Windows path one way: small letters, back slashes, no
// \\?\ in front, no "." parts and no slash at the end.
func plain(p string) string {
	p = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(p), "/", `\`))
	switch {
	case strings.HasPrefix(p, `\\?\unc\`):
		p = `\\` + p[len(`\\?\unc\`):]
	case strings.HasPrefix(p, `\\?\`):
		p = p[len(`\\?\`):]
	}
	share := strings.HasPrefix(p, `\\`)
	var parts []string
	for _, s := range strings.Split(p, `\`) {
		switch s {
		case "", ".":
		case "..":
			if len(parts) > 1 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, s)
		}
	}
	p = strings.Join(parts, `\`)
	if share {
		p = `\\` + p
	}
	return p
}

// wholeDrive says whether a path (from plain) is empty, a drive ("d:") or a
// whole network share (\\computer\share) rather than a folder.
func wholeDrive(p string) bool {
	if s, ok := strings.CutPrefix(p, `\\`); ok {
		return strings.Count(s, `\`) < 2
	}
	return !strings.Contains(p, `\`)
}
