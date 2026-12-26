package fsretry

import (
	"io/fs"
	"syscall"
	"testing"
)

func TestKinds(t *testing.T) {
	for _, c := range []struct {
		err  syscall.Errno
		held bool
		why  string
	}{
		{errorWriteProtect, false, "the drive is read-only"},
		{errorDiskFull, false, "the drive is full"},
		{syscall.ERROR_ACCESS_DENIED, true, HeldWords},
		{errorSharingViolation, true, HeldWords},
		{errorLockViolation, true, HeldWords},
		{errorUserMappedFile, true, HeldWords},
	} {
		err := &fs.PathError{Op: "rename", Path: "x", Err: c.err}
		if Held(err) != c.held || Why(err) != c.why {
			t.Errorf("%d: held %v, %q", uint(c.err), Held(err), Why(err))
		}
	}
}
