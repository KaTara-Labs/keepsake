//go:build unix

package instance

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// lock takes an exclusive lock on a file in the settings folder. The system
// releases it when the process ends, however it ends.
func lock(dir, name string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(dir, name+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrRunning
		}
		return nil, err
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

func allowForeground(pid int) {}
