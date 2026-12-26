//go:build windows

package runfrom

import (
	"log"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	shGetKnownFolderPath = syscall.NewLazyDLL("shell32.dll").NewProc("SHGetKnownFolderPath")
	coTaskMemFree        = syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree")
	getLongPathNameW     = syscall.NewLazyDLL("kernel32.dll").NewProc("GetLongPathNameW")
)

type guid struct {
	d1     uint32
	d2, d3 uint16
	d4     [8]byte
}

// folderDownloads is FOLDERID_Downloads (KnownFolders.h): where the
// Downloads folder really is, also when it was moved to another drive.
var folderDownloads = guid{0x374DE290, 0x123F, 0x4565, [8]byte{0x91, 0x64, 0x39, 0xC4, 0x92, 0x5E, 0x46, 0x7B}}

// kfDontVerify is KF_FLAG_DONT_VERIFY: only say where the folder is, never
// look at it.
const kfDontVerify = 0x4000

func here(exe string) string {
	var downloads []string
	if d := knownDownloads(); d != "" {
		downloads = append(downloads, spellings(d)...)
	}
	var temps []string
	for _, t := range []string{os.TempDir(), os.Getenv("TEMP"), os.Getenv("TMP")} {
		if t != "" {
			temps = append(temps, spellings(t)...)
		}
	}
	if win := os.Getenv("SystemRoot"); win != "" {
		temps = append(temps, filepath.Join(win, "Temp"))
	}
	found := OK
	for _, e := range spellings(exe) {
		if w := Where(e, downloads, temps); w == Temp || found == OK {
			found = w
		}
	}
	return found
}

// spellings are the ways one path may be written: as given, with short
// names written out (TEMP often has one, such as LONGNA~1), and with links
// followed (a Downloads folder that is a link to another drive).
func spellings(p string) []string {
	out := []string{p}
	add := func(q string) {
		for _, o := range out {
			if o == q {
				return
			}
		}
		out = append(out, q)
	}
	if l := longPath(p); l != "" {
		add(l)
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		add(r)
	}
	return out
}

func longPath(p string) string {
	in, err := syscall.UTF16PtrFromString(p)
	if err != nil || getLongPathNameW.Find() != nil {
		return ""
	}
	buf := make([]uint16, 1024)
	for range 2 {
		n, _, _ := getLongPathNameW.Call(uintptr(unsafe.Pointer(in)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		switch {
		case n == 0:
			return ""
		case int(n) < len(buf):
			return syscall.UTF16ToString(buf[:n])
		}
		buf = make([]uint16, n+1)
	}
	return ""
}

// knownDownloads asks Windows where the user's Downloads folder is; "" when
// it can't say.
func knownDownloads() string {
	if shGetKnownFolderPath.Find() != nil {
		return ""
	}
	var p *uint16
	hr, _, _ := shGetKnownFolderPath.Call(uintptr(unsafe.Pointer(&folderDownloads)), kfDontVerify, 0, uintptr(unsafe.Pointer(&p)))
	if p != nil {
		// Windows' memory, given back whether or not the call worked.
		defer coTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	}
	if hr != 0 || p == nil {
		log.Printf("Windows did not say where the Downloads folder is (0x%x)", uint32(hr))
		return ""
	}
	var s []uint16
	for i := uintptr(0); i < 32768; i++ {
		c := *(*uint16)(unsafe.Add(unsafe.Pointer(p), i*2))
		if c == 0 {
			break
		}
		s = append(s, c)
	}
	return syscall.UTF16ToString(s)
}
