package fsretry

import (
	"errors"
	"syscall"
)

// Windows' error numbers.
const (
	errorWriteProtect     = 19
	errorSharingViolation = 32
	errorLockViolation    = 33
	errorHandleDiskFull   = 39
	errorDiskFull         = 112
	errorUserMappedFile   = 1224
)

func number(err error) syscall.Errno {
	var e syscall.Errno
	errors.As(err, &e)
	return e
}

// Full reports whether err says the drive is full.
func Full(err error) bool {
	e := number(err)
	return e == errorDiskFull || e == errorHandleDiskFull
}

// ReadOnly reports whether err says the drive itself is read-only.
func ReadOnly(err error) bool { return number(err) == errorWriteProtect }

func inUse(err error) bool {
	e := number(err)
	return e == errorSharingViolation || e == errorLockViolation || e == errorUserMappedFile
}
