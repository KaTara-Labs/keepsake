package instance

import (
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	user32                   = syscall.NewLazyDLL("user32.dll")
	createMutexW             = kernel32.NewProc("CreateMutexW")
	closeHandle              = kernel32.NewProc("CloseHandle")
	allowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
)

const errorAlreadyExists = 183

// lock takes a named mutex in this user's session. Windows releases it when
// the process ends, however it ends.
func lock(dir, lockName string) (func(), error) {
	name, err := syscall.UTF16PtrFromString(`Local\` + lockName)
	if err != nil {
		return nil, err
	}
	h, _, e := createMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return nil, e
	}
	if e == syscall.Errno(errorAlreadyExists) {
		closeHandle.Call(h)
		return nil, ErrRunning
	}
	return func() { closeHandle.Call(h) }, nil
}

func allowForeground(pid int) {
	if pid > 0 {
		allowSetForegroundWindow.Call(uintptr(pid))
	}
}
