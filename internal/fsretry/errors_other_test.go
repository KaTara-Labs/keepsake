//go:build !windows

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
		{syscall.EROFS, false, "the drive is read-only"},
		{syscall.ENOSPC, false, "the drive is full"},
		{syscall.EACCES, true, HeldWords},
		{syscall.EPERM, true, HeldWords},
		{syscall.EBUSY, true, HeldWords},
	} {
		err := &fs.PathError{Op: "rename", Path: "x", Err: c.err}
		if Held(err) != c.held || Why(err) != c.why {
			t.Errorf("%v: held %v, %q", c.err, Held(err), Why(err))
		}
	}
}
