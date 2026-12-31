//go:build !windows && !darwin

package parcel

import "io/fs"

// onlineOnly reports whether a file's contents are not on this computer.
func onlineOnly(info fs.FileInfo) bool { return false }
