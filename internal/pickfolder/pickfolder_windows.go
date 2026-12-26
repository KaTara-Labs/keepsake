package pickfolder

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"keepsake/internal/version"
)

// On Windows the window is the Shell's own folder picker (IFileOpenDialog
// with FOS_PICKFOLDERS): the File Explorer window with its address bar,
// search, Quick Access, OneDrive and Dropbox shortcuts and a New folder
// button. It is called through the standard library's syscall package, so
// no extra module is needed and no console or PowerShell window is used.

var (
	ole32    = syscall.NewLazyDLL("ole32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	coInitializeEx              = ole32.NewProc("CoInitializeEx")
	coUninitialize              = ole32.NewProc("CoUninitialize")
	coCreateInstance            = ole32.NewProc("CoCreateInstance")
	coTaskMemFree               = ole32.NewProc("CoTaskMemFree")
	shCreateItemFromParsingName = shell32.NewProc("SHCreateItemFromParsingName")
	createWindowExW             = user32.NewProc("CreateWindowExW")
	destroyWindow               = user32.NewProc("DestroyWindow")
	showWindow                  = user32.NewProc("ShowWindow")
	getForegroundWindow         = user32.NewProc("GetForegroundWindow")
	getWindowRect               = user32.NewProc("GetWindowRect")
	getWindowThreadProcessID    = user32.NewProc("GetWindowThreadProcessId")
	attachThreadInput           = user32.NewProc("AttachThreadInput")
	setForegroundWindow         = user32.NewProc("SetForegroundWindow")
	getCurrentThreadID          = kernel32.NewProc("GetCurrentThreadId")
)

type guid struct {
	d1     uint32
	d2, d3 uint16
	d4     [8]byte
}

var (
	clsidFileOpenDialog = guid{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidFileOpenDialog   = guid{0xD57C7288, 0xD4AD, 0x4768, [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidShellItem        = guid{0x43826D1E, 0xE718, 0x42EE, [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

// Constants from the Windows SDK headers (shobjidl_core.h, objbase.h,
// winuser.h, winerror.h).
const (
	coinitApartmentThreaded = 0x2
	coinitDisableOLE1DDE    = 0x4
	clsctxInprocServer      = 0x1
	rpcEChangedMode         = 0x80010106
	errorCancelled          = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)

	fosNoChangeDir     = 0x8
	fosPickFolders     = 0x20
	fosForceFileSystem = 0x40
	fosPathMustExist   = 0x800

	sigdnFileSysPath = 0x80058000

	wsPopup        = 0x80000000
	wsExTopmost    = 0x8
	wsExToolWindow = 0x80
	swShowNA       = 8
)

// Method numbers in the COM interfaces' tables, counting IUnknown's three.
const (
	mRelease = 2

	dlgShow       = 3  // IModalWindow::Show
	dlgSetOptions = 9  // IFileDialog::SetOptions
	dlgGetOptions = 10 // IFileDialog::GetOptions
	dlgSetFolder  = 12 // IFileDialog::SetFolder
	dlgSetTitle   = 17 // IFileDialog::SetTitle
	dlgGetResult  = 20 // IFileDialog::GetResult

	itemGetDisplayName = 5 // IShellItem::GetDisplayName
)

// openNative shows the dialog on a thread of its own. COM windows belong to
// the thread that made them, so that thread is locked for the whole dialog.
func openNative(title, start string) (string, error) {
	type result struct {
		path string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		p, err := dialog(title, start)
		done <- result{p, err}
	}()
	r := <-done
	return r.path, r.err
}

func dialog(title, start string) (string, error) {
	if err := ole32.Load(); err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	hr, _, _ := coInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
	if failed(hr) && uint32(hr) != rpcEChangedMode {
		return "", hrError(hr)
	}
	if !failed(hr) {
		defer coUninitialize.Call()
	}

	var dlg unsafe.Pointer
	hr, _, _ = coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&dlg)))
	if failed(hr) || dlg == nil {
		return "", hrError(hr)
	}
	defer call(dlg, mRelease)

	var opts uint32
	if hr = call(dlg, dlgGetOptions, uintptr(unsafe.Pointer(&opts))); failed(hr) {
		return "", hrError(hr)
	}
	opts |= fosPickFolders | fosForceFileSystem | fosPathMustExist | fosNoChangeDir
	if hr = call(dlg, dlgSetOptions, uintptr(opts)); failed(hr) {
		return "", hrError(hr)
	}
	if t, err := syscall.UTF16PtrFromString(title); err == nil {
		call(dlg, dlgSetTitle, uintptr(unsafe.Pointer(t)))
	}
	if start != "" {
		if p, err := syscall.UTF16PtrFromString(start); err == nil {
			var folder unsafe.Pointer
			hr, _, _ = shCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(p)), 0,
				uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&folder)))
			if !failed(hr) && folder != nil {
				call(dlg, dlgSetFolder, uintptr(folder))
				call(folder, mRelease)
			}
		}
	}

	owner := ownerWindow()
	if owner != 0 {
		defer destroyWindow.Call(owner)
	}
	hr = call(dlg, dlgShow, owner)
	if uint32(hr) == errorCancelled {
		return "", ErrCancelled
	}
	if failed(hr) {
		return "", hrError(hr)
	}

	var item unsafe.Pointer
	if hr = call(dlg, dlgGetResult, uintptr(unsafe.Pointer(&item))); failed(hr) || item == nil {
		return "", hrError(hr)
	}
	defer call(item, mRelease)
	var name unsafe.Pointer
	if hr = call(item, itemGetDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&name))); failed(hr) || name == nil {
		return "", hrError(hr)
	}
	defer coTaskMemFree.Call(uintptr(name))
	return utf16At(name), nil
}

// ownerWindow makes a tiny, invisible, always-on-top window over the middle
// of the window in front (the browser) and brings it to the front. The
// dialog belongs to it, so the dialog opens over the browser and in front
// of it, rather than behind it, even though the click came from another
// program. The browser itself is never made the owner: a modal dialog
// disables its owner, and the browser must stay usable whatever happens
// here.
func ownerWindow() uintptr {
	fg, _, _ := getForegroundWindow.Call()
	x, y := int32(200), int32(200)
	if fg != 0 {
		var r struct{ left, top, right, bottom int32 }
		if ok, _, _ := getWindowRect.Call(fg, uintptr(unsafe.Pointer(&r))); ok != 0 {
			x, y = (r.left+r.right)/2, (r.top+r.bottom)/3
		}
	}
	class, _ := syscall.UTF16PtrFromString("STATIC")
	name, _ := syscall.UTF16PtrFromString(version.Name)
	hwnd, _, _ := createWindowExW.Call(wsExTopmost|wsExToolWindow, uintptr(unsafe.Pointer(class)),
		uintptr(unsafe.Pointer(name)), wsPopup, uintptr(x), uintptr(y), 0, 0, 0, 0, 0, 0)
	if hwnd == 0 {
		return 0
	}
	showWindow.Call(hwnd, swShowNA)
	// Windows only lets the program in front hand over the front. Sharing
	// the browser's input for a moment is the documented way to be allowed.
	me, _, _ := getCurrentThreadID.Call()
	if fg != 0 {
		if them, _, _ := getWindowThreadProcessID.Call(fg, 0); them != 0 && them != me {
			attachThreadInput.Call(me, them, 1)
			setForegroundWindow.Call(hwnd)
			attachThreadInput.Call(me, them, 0)
			return hwnd
		}
	}
	setForegroundWindow.Call(hwnd)
	return hwnd
}

// call calls method n of a COM object. A COM object is a pointer to its
// table of method addresses; every method takes the object first.
//
// Arguments are often addresses of Go memory (the dialog's title, a
// variable the method fills in), written in the call itself as
// uintptr(unsafe.Pointer(&x)). The go:uintptrescapes line tells the
// compiler so: it keeps that memory alive and in place until call returns,
// as the standard library's (*syscall.LazyProc).Call does. Without it the
// garbage collector may free or reuse the memory while Windows reads it.
// internal/window/uintptr_test.go checks that it stays.
//
//go:uintptrescapes
func call(obj unsafe.Pointer, n int, args ...uintptr) uintptr {
	table := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(table, uintptr(n)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

// failed reports whether an HRESULT is an error (its top bit is set). An
// HRESULT is 32 bits; the rest of the register is not part of it.
func failed(hr uintptr) bool { return int32(uint32(hr)) < 0 }

func hrError(hr uintptr) error {
	return fmt.Errorf("%w (code 0x%08X)", ErrUnavailable, uint32(hr))
}

// utf16At reads a zero-terminated UTF-16 string the Shell allocated.
func utf16At(p unsafe.Pointer) string {
	n := 0
	for *(*uint16)(unsafe.Add(p, n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(p), n))
}
