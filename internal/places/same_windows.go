//go:build windows

package places

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// On Windows a folder is opened the way any program opens it, which goes
// through junctions and symbolic links, and the open folder itself says
// which it is (its volume and file index, as os.SameFile compares them)
// and where it really is (GetFinalPathNameByHandle). Everything is in the
// standard library and kernel32: no new library.

var procFinalPath = syscall.NewLazyDLL("kernel32.dll").NewProc("GetFinalPathNameByHandleW")

const (
	fileReadAttributes               = 0x80
	errorNotReady      syscall.Errno = 21 // "The device is not ready.": a drive with no disc or card in it
)

func notReady(err error) bool { return errors.Is(err, errorNotReady) }

// openFolder opens p to ask about it, following junctions and links.
func openFolder(p string) (syscall.Handle, error) {
	name, err := syscall.UTF16PtrFromString(long(p))
	if err != nil {
		return 0, &os.PathError{Op: "open", Path: p, Err: err}
	}
	h, err := syscall.CreateFile(name, fileReadAttributes,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil,
		syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0, &os.PathError{Op: "open", Path: p, Err: err}
	}
	return h, nil
}

// long lets a path longer than Windows' old limit be opened.
func long(p string) string {
	if len(p) < 248 || strings.HasPrefix(p, `\\?\`) {
		return p
	}
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + p[2:]
	}
	return `\\?\` + p
}

func idOf(p string) (fileID, error) {
	h, err := openFolder(p)
	if err != nil {
		return fileID{}, err
	}
	defer syscall.CloseHandle(h)
	var d syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &d); err != nil {
		return fileID{}, &os.PathError{Op: "look at", Path: p, Err: err}
	}
	return fileID{dev: uint64(d.VolumeSerialNumber), ino: uint64(d.FileIndexHigh)<<32 | uint64(d.FileIndexLow)}, nil
}

// realOf is where p really is, every junction and link on the way
// resolved, as a drive or network path.
func realOf(p string) (string, error) {
	h, err := openFolder(p)
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(h)
	buf := make([]uint16, 300)
	for {
		n, _, e := procFinalPath.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
		switch {
		case n == 0:
			if e == nil || e == syscall.Errno(0) {
				e = errors.New("Windows did not say where the folder really is")
			}
			return "", &os.PathError{Op: "find where it really is", Path: p, Err: e}
		case int(n) >= len(buf):
			buf = make([]uint16, n+1)
			continue
		}
		s := syscall.UTF16ToString(buf[:n])
		switch {
		case strings.HasPrefix(s, `\\?\UNC\`):
			s = `\\` + s[len(`\\?\UNC\`):]
		case strings.HasPrefix(s, `\\?\`) && len(s) >= 6 && s[5] == ':':
			s = s[len(`\\?\`):]
		}
		return s, nil
	}
}
