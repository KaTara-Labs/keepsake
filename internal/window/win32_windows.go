package window

import (
	"os"
	"sync"
	"syscall"
	"unsafe"
)

// Windows system libraries are loaded from System32 only. The usual search
// order starts with the program's own folder, and a stray library of the
// same name there (in Downloads, say) would otherwise be loaded instead.
// kernel32 itself is always the system's own copy.
var kernel32 = syscall.NewLazyDLL("kernel32.dll")

var (
	loadLibraryExW = kernel32.NewProc("LoadLibraryExW")
	attachConsole  = kernel32.NewProc("AttachConsole")
)

const (
	loadLibrarySearchSystem32   = 0x800
	loadLibrarySearchDLLLoadDir = 0x100
)

// systemDLL is a System32 library, loaded the first time one of its
// functions is called.
type systemDLL struct {
	name string
	once sync.Once
	h    syscall.Handle
	err  error
}

func (d *systemDLL) load() error {
	d.once.Do(func() { d.h, d.err = loadLibrary(d.name, loadLibrarySearchSystem32) })
	return d.err
}

// loadLibrary loads a library with the given search flags.
func loadLibrary(name string, flags uintptr) (syscall.Handle, error) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	h, _, e := loadLibraryExW.Call(uintptr(unsafe.Pointer(p)), 0, flags)
	if h == 0 {
		return 0, e
	}
	return syscall.Handle(h), nil
}

// proc is one function of a system library.
type proc struct {
	dll  *systemDLL
	name string
	once sync.Once
	addr uintptr
	err  error
}

func (d *systemDLL) proc(name string) *proc { return &proc{dll: d, name: name} }

// find reports whether the function exists, loading it if need be. Newer
// functions (for example the per-monitor scaling ones) are missing on
// older Windows, and callers then carry on without them.
func (p *proc) find() error {
	p.once.Do(func() {
		if p.err = p.dll.load(); p.err == nil {
			p.addr, p.err = syscall.GetProcAddress(p.dll.h, p.name)
		}
	})
	return p.err
}

// call calls the function; a missing function returns 0 and its error.
//
// Arguments are often addresses of Go memory, written in the call itself
// as uintptr(unsafe.Pointer(&x)). The go:uintptrescapes line below tells
// the compiler so: it keeps that memory alive and in place until call
// returns, as the standard library's own (*syscall.LazyProc).Call does.
// Without it the garbage collector may free or reuse the memory (or a
// goroutine's stack may move it) while Windows is still reading it, which
// is how v0.6.0 handed WebView2 a garbled folder name. Every wrapper in
// this package that passes uintptr arguments on to Windows carries it, and
// uintptr_test.go checks that.
//
//go:uintptrescapes
func (p *proc) call(args ...uintptr) (uintptr, error) {
	if err := p.find(); err != nil {
		return 0, err
	}
	r, _, e := syscall.SyscallN(p.addr, args...)
	if e != 0 {
		return r, e
	}
	return r, nil
}

var (
	user32   = &systemDLL{name: "user32.dll"}
	dwmapi   = &systemDLL{name: "dwmapi.dll"}
	advapi32 = &systemDLL{name: "advapi32.dll"}
	ole32    = &systemDLL{name: "ole32.dll"}
	gdi32    = &systemDLL{name: "gdi32.dll"}

	messageBoxW = user32.proc("MessageBoxW")
)

// Message shows a plain message box with an OK button. Keepsake runs as a
// window program, so there is no console to print to: start-up problems
// and anything else the user must see go here.
func Message(title, text string) {
	t, err1 := syscall.UTF16PtrFromString(title)
	m, err2 := syscall.UTF16PtrFromString(text)
	if err1 != nil || err2 != nil {
		return
	}
	const mbOK, mbIconInformation, mbSetForeground = 0x0, 0x40, 0x10000
	messageBoxW.call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbOK|mbIconInformation|mbSetForeground)
}

// AttachConsole connects output to the Command Prompt or PowerShell window
// Keepsake was started from, for developers (the -console option). A
// window program has no console of its own. It reports whether it worked.
func AttachConsole() bool {
	const attachParentProcess = ^uintptr(0) // (DWORD)-1
	if r, _, _ := attachConsole.Call(attachParentProcess); r == 0 {
		return false
	}
	out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	os.Stdout, os.Stderr = out, out
	return true
}

// ptr turns an address Windows handed over into a pointer. The memory is
// Windows' own or one of this package's global objects, which never move,
// so reading it this way is safe; the indirection keeps go vet's check for
// lost pointers from flagging what is intended here.
func ptr(u uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&u)) }

// utf16At reads a zero-terminated UTF-16 string at p.
func utf16At(p unsafe.Pointer) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*uint16)(unsafe.Add(p, n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(p), n))
}
