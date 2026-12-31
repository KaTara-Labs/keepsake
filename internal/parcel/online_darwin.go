package parcel

import (
	"io/fs"
	"syscall"
)

// sfDataless marks a file macOS shows but has not downloaded (sys/stat.h,
// SF_DATALESS): iCloud Drive, Dropbox, OneDrive and Google Drive all use it.
const sfDataless = 0x40000000

// onlineOnly reports whether a file's contents are not on this computer.
func onlineOnly(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Flags&sfDataless != 0
}
