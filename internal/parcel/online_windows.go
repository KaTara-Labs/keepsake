package parcel

import (
	"io/fs"
	"syscall"
)

// Windows' file attributes (winnt.h) for a file whose contents are not on
// this computer: sync services use the two "recall" ones.
const (
	attributeOffline            = 0x1000
	attributeRecallOnOpen       = 0x40000
	attributeRecallOnDataAccess = 0x400000
)

// onlineOnly reports whether a file's contents are not on this computer.
func onlineOnly(info fs.FileInfo) bool {
	d, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && d.FileAttributes&(attributeOffline|attributeRecallOnOpen|attributeRecallOnDataAccess) != 0
}
