//go:build !windows

package fsretry

import (
	"errors"
	"syscall"
)

// Full reports whether err says the drive is full.
func Full(err error) bool { return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) }

// ReadOnly reports whether err says the drive itself is read-only.
func ReadOnly(err error) bool { return errors.Is(err, syscall.EROFS) }

func inUse(err error) bool {
	return errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.ETXTBSY) || errors.Is(err, syscall.EDEADLK)
}
