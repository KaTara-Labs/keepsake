package window

// Keepsake's window on Windows: an ordinary top-level window with the
// WebView2 control filling it, called through the standard syscall package
// like the folder dialog in package pickfolder. Only 64-bit Intel and AMD
// Windows is covered: some WebView2 methods take small structures by
// value, which this file passes the x64 way, and the loader it carries is
// the x64 one.
//
// Everything here runs on one thread, the program's main thread, which
// main locks: the window, the COM objects and their events all belong to
// it. Other goroutines only post messages to the window (Focus, Close,
// SetTheme), which the thread then handles in its message loop.

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

//go:embed webview2/WebView2Loader.dll
var loaderBytes []byte

var (
	registerClassExW      = user32.proc("RegisterClassExW")
	createWindowExW       = user32.proc("CreateWindowExW")
	destroyWindow         = user32.proc("DestroyWindow")
	defWindowProcW        = user32.proc("DefWindowProcW")
	showWindow            = user32.proc("ShowWindow")
	getMessageW           = user32.proc("GetMessageW")
	translateMessage      = user32.proc("TranslateMessage")
	dispatchMessageW      = user32.proc("DispatchMessageW")
	postMessageW          = user32.proc("PostMessageW")
	postQuitMessage       = user32.proc("PostQuitMessage")
	getClientRect         = user32.proc("GetClientRect")
	setWindowPos          = user32.proc("SetWindowPos")
	getWindowPlacement    = user32.proc("GetWindowPlacement")
	setWindowPlacement    = user32.proc("SetWindowPlacement")
	isIconic              = user32.proc("IsIconic")
	setForegroundWindow   = user32.proc("SetForegroundWindow")
	loadImageW            = user32.proc("LoadImageW")
	loadCursorW           = user32.proc("LoadCursorW")
	getSystemMetrics      = user32.proc("GetSystemMetrics")
	getDpiForWindow       = user32.proc("GetDpiForWindow")
	getDpiForSystem       = user32.proc("GetDpiForSystem")
	setClassLongPtrW      = user32.proc("SetClassLongPtrW")
	invalidateRect        = user32.proc("InvalidateRect")
	enumDisplayMonitors   = user32.proc("EnumDisplayMonitors")
	getMonitorInfoW       = user32.proc("GetMonitorInfoW")
	monitorFromPoint      = user32.proc("MonitorFromPoint")
	dwmSetWindowAttribute = dwmapi.proc("DwmSetWindowAttribute")
	regGetValueW          = advapi32.proc("RegGetValueW")
	coInitializeEx        = ole32.proc("CoInitializeEx")
	coTaskMemFree         = ole32.proc("CoTaskMemFree")
	createSolidBrush      = gdi32.proc("CreateSolidBrush")
	deleteObject          = gdi32.proc("DeleteObject")
	getModuleHandleW      = kernel32.NewProc("GetModuleHandleW")
	createFileW           = kernel32.NewProc("CreateFileW")
	getFileSize           = kernel32.NewProc("GetFileSizeEx")
	closeHandle           = kernel32.NewProc("CloseHandle")
)

// Windows message numbers and other constants, from the Windows SDK
// headers (winuser.h, dwmapi.h, winerror.h, objbase.h).
const (
	wmDestroy         = 0x0002
	wmMove            = 0x0003
	wmSize            = 0x0005
	wmSetFocus        = 0x0007
	wmClose           = 0x0010
	wmSettingChange   = 0x001A
	wmGetMinMaxInfo   = 0x0024
	wmDpiChanged      = 0x02E0
	wmApp             = 0x8000
	wmAppFocus        = wmApp + 1
	wmAppClose        = wmApp + 2
	wmAppTheme        = wmApp + 3
	wsOverlappedWin   = 0x00CF0000
	cwUseDefault      = 0x80000000
	swShowNormal      = 1
	swShowMaximized   = 3
	swRestore         = 9
	swShowDefault     = 10
	swpNoSize         = 0x0001
	swpNoMove         = 0x0002
	swpNoZOrder       = 0x0004
	swpNoActivate     = 0x0010
	swpFrameChanged   = 0x0020
	imageIcon         = 1
	smCxIcon          = 11
	smCyIcon          = 12
	smCxSmIcon        = 49
	smCySmIcon        = 50
	idcArrow          = 32512
	gclpHbrBackground = ^uintptr(9) // -10
	monitorPrimary    = 1
	csHRedraw         = 0x0002
	csVRedraw         = 0x0001

	dwmwaUseImmersiveDarkModeOld = 19
	dwmwaUseImmersiveDarkMode    = 20
	dwmwaCaptionColor            = 35

	sOK             = 0
	eNoInterface    = 0x80004002
	rpcEChangedMode = 0x80010106

	coinitApartmentThreaded = 0x2
	coinitDisableOLE1DDE    = 0x4

	moveFocusProgrammatic = 0 // COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC

	processFailedBrowserExited = 0 // COREWEBVIEW2_PROCESS_FAILED_KIND_BROWSER_PROCESS_EXITED
	processFailedRenderExited  = 1 // COREWEBVIEW2_PROCESS_FAILED_KIND_RENDER_PROCESS_EXITED

	// The icon in the program's resources (scripts/winres puts it there).
	iconResourceID = 1
)

// The window's state. It is only touched on the window's thread, except
// hwnd and the pending theme, which other goroutines read to post
// messages.
var (
	hwnd    atomic.Uintptr
	themeMu sync.Mutex
	pending string // the theme SetTheme last asked for

	run struct {
		opts       Options
		origin     string  // http://127.0.0.1:<port>, the page's own address
		profile    *uint16 // the profile folder's path as handed to WebView2, kept until the window is gone
		profileDir string
		env        unsafe.Pointer
		controller unsafe.Pointer
		webview    unsafe.Pointer
		brush      uintptr
		theme      string
		sure       bool  // Close was called: Options.Closing is not asked
		closing    bool  // the window is closing: failures from now on are part of that
		failed     error // why the window could not open or stopped working
		closed     Bounds
		minW, minH int
	}
)

// Available reports whether this computer can show Keepsake's own window:
// the WebView2 runtime must be installed and the loader must load. home is
// Keepsake's own folder, where the loader is kept.
func Available(home string) error {
	if err := loadLoader(home); err != nil {
		return err
	}
	var v unsafe.Pointer
	hr, err := getVersion.call(0, uintptr(unsafe.Pointer(&v)))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer coTaskMemFree.call(uintptr(v))
	if failed(hr) || v == nil || utf16At(v) == "" {
		return fmt.Errorf("%w: Microsoft Edge WebView2 is not installed (code 0x%08X)", ErrUnavailable, uint32(hr))
	}
	return nil
}

// The loader and its two functions, once loaded.
var (
	loaderOnce sync.Once
	loaderErr  error
	getVersion = &loaderProc{name: "GetAvailableCoreWebView2BrowserVersionString"}
	createEnv  = &loaderProc{name: "CreateCoreWebView2EnvironmentWithOptions"}
)

type loaderProc struct {
	name string
	addr uintptr
}

// call calls a loader function. Like (*proc).call it keeps Go memory passed
// as uintptr(unsafe.Pointer(...)) alive and in place until it returns.
//
//go:uintptrescapes
func (p *loaderProc) call(args ...uintptr) (uintptr, error) {
	if p.addr == 0 {
		return 0, errors.New("the WebView2 loader is not loaded")
	}
	r, _, _ := syscall.SyscallN(p.addr, args...)
	return r, nil
}

// loadLoader puts Microsoft's loader in Keepsake's own folder (if it is
// missing or different), opens it so that nothing can change it, checks
// its SHA-256 and loads it by its full path.
func loadLoader(home string) error {
	loaderOnce.Do(func() { loaderErr = loadLoaderOnce(home) })
	return loaderErr
}

func loadLoaderOnce(home string) error {
	if got := fmt.Sprintf("%x", sha256.Sum256(loaderBytes)); got != loaderSHA256 {
		return fmt.Errorf("%w: the WebView2 loader inside Keepsake is not the expected one", ErrUnavailable)
	}
	if home == "" {
		return fmt.Errorf("%w: no folder for the WebView2 loader", ErrUnavailable)
	}
	path := filepath.Join(home, loaderFileName)
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, loaderBytes) {
		if err := writeLoader(home, path); err != nil {
			return fmt.Errorf("%w: could not save the WebView2 loader: %v", ErrUnavailable, err)
		}
	}
	// Hold the file open, sharing it for reading only, from the check
	// until it is loaded: no other program can change or replace it in
	// between.
	h, err := openShareRead(path)
	if err != nil {
		return fmt.Errorf("%w: could not open the WebView2 loader: %v", ErrUnavailable, err)
	}
	defer closeHandle.Call(uintptr(h))
	b, err := readAll(h)
	if err != nil || hex.EncodeToString(sumOf(b)) != loaderSHA256 {
		return fmt.Errorf("%w: the WebView2 loader in Keepsake's folder failed its check", ErrUnavailable)
	}
	dll, err := loadLibrary(path, loadLibrarySearchDLLLoadDir|loadLibrarySearchSystem32)
	if err != nil {
		return fmt.Errorf("%w: could not load the WebView2 loader: %v", ErrUnavailable, err)
	}
	for _, p := range []*loaderProc{getVersion, createEnv} {
		if p.addr, err = syscall.GetProcAddress(dll, p.name); err != nil {
			return fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
	}
	return nil
}

func sumOf(b []byte) []byte { s := sha256.Sum256(b); return s[:] }

// writeLoader saves the loader atomically: a crash leaves the old file or
// the new one, never half of one.
func writeLoader(home, path string) error {
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(home, ".loader-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(loaderBytes)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

func openShareRead(path string) (syscall.Handle, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	const genericRead, fileShareRead, openExisting = 0x80000000, 0x1, 3
	h, _, e := createFileW.Call(uintptr(unsafe.Pointer(p)), genericRead, fileShareRead, 0, openExisting, 0, 0)
	if syscall.Handle(h) == syscall.InvalidHandle {
		return 0, e
	}
	return syscall.Handle(h), nil
}

func readAll(h syscall.Handle) ([]byte, error) {
	var size int64
	if r, _, e := getFileSize.Call(uintptr(h), uintptr(unsafe.Pointer(&size))); r == 0 {
		return nil, e
	}
	if size <= 0 || size > 16<<20 {
		return nil, errors.New("unexpected size")
	}
	b := make([]byte, size)
	n := 0
	for n < len(b) {
		var got uint32
		if err := syscall.ReadFile(h, b[n:], &got, nil); err != nil {
			return nil, err
		}
		if got == 0 {
			return nil, errors.New("short read")
		}
		n += int(got)
	}
	return b, nil
}

// Run shows the window with the page and returns when the user closes it,
// with the window's last position and size. An error means the window
// could not open, or the web view stopped working; Keepsake then carries
// on in the browser. Call it on the main thread.
func Run(o Options) (Bounds, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := Available(o.HomeDir); err != nil {
		return Bounds{}, err
	}
	hr, err := coInitializeEx.call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
	if err != nil || (failed(hr) && uint32(hr) != rpcEChangedMode) {
		return Bounds{}, fmt.Errorf("%w: could not start COM (code 0x%08X)", ErrUnavailable, uint32(hr))
	}

	run.opts, run.theme, run.closing, run.sure, run.failed = o, o.Theme, false, false, nil
	run.minW, run.minH = o.MinW, o.MinH
	run.origin = originOf(o.URL)
	themeMu.Lock()
	pending = o.Theme
	themeMu.Unlock()
	prepareEnvironment(background(o.Theme, systemDark()))

	h, err := createWindow(o)
	if err != nil {
		return Bounds{}, err
	}
	hwnd.Store(h)
	defer hwnd.Store(0)

	// The web view's profile folder, made here first so that a folder
	// that cannot be made sends Keepsake to the browser before WebView2
	// starts. The path stays in run.profile, referenced, until the window
	// is gone: WebView2 starts in the background and its start-up finishes
	// later, in environmentReady, so the text must outlive the call that
	// hands it over. (v0.6.0 dropped it straight after the call, and
	// WebView2 sometimes read freed memory as a garbled folder name and
	// made that folder beside the exe.)
	profile, err := ProfileDir(o.HomeDir)
	if err == nil {
		err = os.MkdirAll(profile, 0o755)
	}
	if err == nil {
		run.profileDir = profile
		run.profile, err = syscall.UTF16PtrFromString(profile)
	}
	if err != nil {
		destroyWindow.call(h)
		pump()
		return Bounds{}, fmt.Errorf("%w: could not make the window's web view profile folder: %v", ErrUnavailable, err)
	}
	defer func() { run.profile, run.profileDir = nil, "" }()
	hr, _ = createEnv.call(0, uintptr(unsafe.Pointer(run.profile)), 0, uintptr(unsafe.Pointer(&envDone)))
	if failed(hr) {
		destroyWindow.call(h)
		pump()
		return Bounds{}, fmt.Errorf("%w: WebView2 did not start (code 0x%08X)", ErrUnavailable, uint32(hr))
	}
	pump()
	runtime.KeepAlive(run.profile)
	noteStrayProfiles(profile)
	if run.failed != nil {
		return run.closed, run.failed
	}
	return run.closed, nil
}

// noteStrayProfiles writes to Keepsake's log if a web view profile turned up
// beside the exe or in the folder Keepsake was started from, where only
// v0.6.0's garbled-name slip ever put one. It only reads and only counts.
func noteStrayProfiles(own string) {
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, wd)
	}
	if n := StrayProfiles(own, dirs...); n > 0 {
		log.Printf("window: %d web view profile folder(s) found beside the exe or in the start folder; Keepsake's own is in its settings folder, and the others can be deleted", n)
	}
}

// pump handles the window's messages until it is gone.
func pump() {
	var msg [48]byte // MSG
	for {
		r, _ := getMessageW.call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 { // WM_QUIT, or an error
			return
		}
		translateMessage.call(uintptr(unsafe.Pointer(&msg)))
		dispatchMessageW.call(uintptr(unsafe.Pointer(&msg)))
	}
}

// prepareEnvironment sets what the WebView2 runtime reads from the
// environment before it starts. Its background colour avoids a white flash
// while it starts. The other settings it would read from the environment
// (another runtime, other start-up options, a debugger pipe) are cleared,
// so nothing outside Keepsake can change how its web view starts.
func prepareEnvironment(c rgb) {
	os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", fmt.Sprintf("FF%02X%02X%02X", c.R, c.G, c.B))
	for _, k := range []string{"WEBVIEW2_BROWSER_EXECUTABLE_FOLDER", "WEBVIEW2_USER_DATA_FOLDER",
		"WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "WEBVIEW2_RELEASE_CHANNEL_PREFERENCE",
		"WEBVIEW2_PIPE_FOR_SCRIPT_DEBUGGER", "WEBVIEW2_WAIT_FOR_SCRIPT_DEBUGGER"} {
		os.Unsetenv(k)
	}
}

// originOf returns "http://host:port" of the page's address.
func originOf(u string) string {
	const scheme = "http://"
	if len(u) < len(scheme) || u[:len(scheme)] != scheme {
		return u
	}
	rest := u[len(scheme):]
	for i, c := range rest {
		if c == '/' || c == '?' || c == '#' {
			return scheme + rest[:i]
		}
	}
	return u
}

// ---------- the window ----------

var (
	className = mustUTF16("KeepsakeWindow")
	wndProcCB = syscall.NewCallback(wndProc)
	monitorCB = syscall.NewCallback(collectMonitor)
	monitors  []Bounds // filled by collectMonitor on the window's thread
)

func mustUTF16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		panic(err)
	}
	return p
}

type rect struct{ left, top, right, bottom int32 }

type windowPlacement struct {
	length, flags, showCmd uint32
	minPos, maxPos         [2]int32
	normal                 rect
}

// createWindow registers the window class and makes the window, placed
// where it was last time when that still fits on a screen, else at the
// first-run size centred on the main screen (FirstRun).
func createWindow(o Options) (uintptr, error) {
	inst, _, _ := getModuleHandleW.Call(0)
	sysDark := systemDark()
	dark, bg := IsDark(o.Theme, sysDark), background(o.Theme, sysDark)
	run.brush = newBrush(bg)
	cursor, _ := loadCursorW.call(0, idcArrow)
	big := loadIcon(inst, smCxIcon, smCyIcon)
	small := loadIcon(inst, smCxSmIcon, smCySmIcon)
	wc := struct {
		size, style                  uint32
		proc                         uintptr
		clsExtra, wndExtra           int32
		inst, icon, cursor, bg, menu uintptr
		name                         *uint16
		iconSm                       uintptr
	}{style: csHRedraw | csVRedraw, proc: wndProcCB, inst: inst, icon: big, cursor: cursor, bg: run.brush, name: className, iconSm: small}
	wc.size = uint32(unsafe.Sizeof(wc))
	// Registering twice (a second Run) reports "class already exists",
	// which is fine.
	registerClassExW.call(uintptr(unsafe.Pointer(&wc)))

	scale := systemScale()
	w, h := scaled(FirstRunW, scale), scaled(FirstRunH, scale)
	title, err := syscall.UTF16PtrFromString(o.Title)
	if err != nil {
		return 0, err
	}
	win, err := createWindowExW.call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)),
		wsOverlappedWin, cwUseDefault, cwUseDefault, uintptr(w), uintptr(h), 0, 0, inst, 0)
	if win == 0 {
		return 0, fmt.Errorf("%w: could not make the window: %v", ErrUnavailable, err)
	}
	applyTitleBar(win, dark, bg)

	minW, minH := scaled(o.MinW, scale), scaled(o.MinH, scale)
	b := Fit(o.Bounds, minW, minH, workAreas())
	if b == nil {
		// Nothing saved, or the saved place is on a screen that is no
		// longer there: the first-run size, centred on the main screen.
		if first := FirstRun(primaryWorkArea(), w, h, minW, minH); first.W > 0 {
			b = &first
		}
	}
	if b == nil {
		showWindow.call(win, swShowDefault)
		return win, nil
	}
	wp := windowPlacement{showCmd: swShowNormal,
		normal: rect{int32(b.X), int32(b.Y), int32(b.X + b.W), int32(b.Y + b.H)}}
	if b.Maximised {
		wp.showCmd = swShowMaximized
	}
	wp.length = uint32(unsafe.Sizeof(wp))
	setWindowPlacement.call(win, uintptr(unsafe.Pointer(&wp)))
	return win, nil
}

func loadIcon(inst uintptr, wMetric, hMetric uintptr) uintptr {
	w, _ := getSystemMetrics.call(wMetric)
	h, _ := getSystemMetrics.call(hMetric)
	icon, _ := loadImageW.call(inst, iconResourceID, imageIcon, w, h, 0)
	return icon
}

func newBrush(c rgb) uintptr {
	b, _ := createSolidBrush.call(uintptr(c.R) | uintptr(c.G)<<8 | uintptr(c.B)<<16)
	return b
}

// systemScale is the screen scaling before the window exists (96 is 100%).
func systemScale() int {
	if d, err := getDpiForSystem.call(); err == nil && d > 0 {
		return int(d)
	}
	return 96
}

func windowScale(w uintptr) int {
	if d, err := getDpiForWindow.call(w); err == nil && d > 0 {
		return int(d)
	}
	return systemScale()
}

func scaled(v, dpi int) int { return v * dpi / 96 }

// workAreas lists the screens' work areas (without the taskbar) in the
// coordinates window placements use, which start at the main screen's work
// area rather than its corner.
func workAreas() []Bounds {
	monitors = monitors[:0]
	enumDisplayMonitors.call(0, 0, monitorCB, 0)
	var offX, offY int
	if m, _ := monitorFromPoint.call(0, monitorPrimary); m != 0 {
		if mon, work, ok := monitorInfo(m); ok {
			offX, offY = int(work.left-mon.left), int(work.top-mon.top)
		}
	}
	out := make([]Bounds, 0, len(monitors))
	for _, m := range monitors {
		out = append(out, Bounds{X: m.X - offX, Y: m.Y - offY, W: m.W, H: m.H})
	}
	return out
}

// primaryWorkArea is the main screen's work area (without the taskbar) in
// the coordinates window placements use: they start at the corner of the
// main screen's work area, so it is the work area's size at the main
// screen's corner. An empty Bounds if Windows does not say.
func primaryWorkArea() Bounds {
	m, _ := monitorFromPoint.call(0, monitorPrimary)
	if m == 0 {
		return Bounds{}
	}
	mon, work, ok := monitorInfo(m)
	if !ok {
		return Bounds{}
	}
	return Bounds{X: int(mon.left), Y: int(mon.top), W: int(work.right - work.left), H: int(work.bottom - work.top)}
}

func collectMonitor(m, dc, r, data uintptr) uintptr {
	if _, work, ok := monitorInfo(m); ok {
		monitors = append(monitors, Bounds{X: int(work.left), Y: int(work.top),
			W: int(work.right - work.left), H: int(work.bottom - work.top)})
	}
	return 1
}

func monitorInfo(m uintptr) (mon, work rect, ok bool) {
	var mi struct {
		size      uint32
		mon, work rect
		flags     uint32
	}
	mi.size = uint32(unsafe.Sizeof(mi))
	r, _ := getMonitorInfoW.call(m, uintptr(unsafe.Pointer(&mi)))
	return mi.mon, mi.work, r != 0
}

// placement reads the window's normal position and size and whether it is
// maximised, for saving.
func placement(w uintptr) (Bounds, bool) {
	var wp windowPlacement
	wp.length = uint32(unsafe.Sizeof(wp))
	if r, _ := getWindowPlacement.call(w, uintptr(unsafe.Pointer(&wp))); r == 0 {
		return Bounds{}, false
	}
	// A window minimised from maximised comes back maximised.
	const wpfRestoreToMaximized = 0x2
	n := wp.normal
	return Bounds{X: int(n.left), Y: int(n.top), W: int(n.right - n.left), H: int(n.bottom - n.top),
		Maximised: wp.showCmd == swShowMaximized || wp.flags&wpfRestoreToMaximized != 0}, true
}

// applyTitleBar makes the title bar dark or light to match the theme, on
// Windows versions that allow it (Windows 10 2004 and later), and on
// Windows 11 gives it the page's own background colour. Older versions
// ignore the request.
func applyTitleBar(w uintptr, dark bool, c rgb) {
	on := uint32(0)
	if dark {
		on = 1
	}
	if hr, err := dwmSetWindowAttribute.call(w, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&on)), 4); err != nil || failed(hr) {
		dwmSetWindowAttribute.call(w, dwmwaUseImmersiveDarkModeOld, uintptr(unsafe.Pointer(&on)), 4)
	}
	color := uint32(c.R) | uint32(c.G)<<8 | uint32(c.B)<<16
	dwmSetWindowAttribute.call(w, dwmwaCaptionColor, uintptr(unsafe.Pointer(&color)), 4)
}

// systemDark reads whether Windows is set to dark mode for apps.
func systemDark() bool {
	key := mustUTF16(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	name := mustUTF16("AppsUseLightTheme")
	// HKEY_CURRENT_USER is (HKEY)(LONG)0x80000001: sign-extended to the
	// full width of a handle on 64-bit Windows.
	const hkeyCurrentUser, rrfRtRegDword = uintptr(0xFFFFFFFF80000001), 0x10
	var v, size uint32 = 1, 4
	r, err := regGetValueW.call(hkeyCurrentUser, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(name)),
		rrfRtRegDword, 0, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&size)))
	return err == nil && r == 0 && v == 0
}

// Focus brings the window to the front, restoring it if it is minimised. A
// second launch of Keepsake calls it through the running copy.
func Focus() { post(wmAppFocus) }

// Close closes the window without asking Options.Closing.
func Close() { post(wmAppClose) }

// SetTheme changes the title bar and background to match a new theme.
func SetTheme(theme string) {
	themeMu.Lock()
	pending = theme
	themeMu.Unlock()
	post(wmAppTheme)
}

func post(msg uintptr) {
	if w := hwnd.Load(); w != 0 {
		postMessageW.call(w, msg, 0, 0)
	}
}

// applyTheme switches the window to the theme SetTheme asked for (or, for
// "system", to the computer's mode now).
func applyTheme(w uintptr) {
	themeMu.Lock()
	run.theme = pending
	themeMu.Unlock()
	sysDark := systemDark()
	dark, bg := IsDark(run.theme, sysDark), background(run.theme, sysDark)
	applyTitleBar(w, dark, bg)
	old := run.brush
	run.brush = newBrush(bg)
	setClassLongPtrW.call(w, gclpHbrBackground, run.brush)
	if old != 0 {
		deleteObject.call(old)
	}
	setBackground(bg)
	setWindowPos.call(w, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	invalidateRect.call(w, 0, 1)
}

func wndProc(w, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmSize:
		resize(w)
	case wmMove:
		if run.controller != nil {
			call(run.controller, ctlNotifyParentWindowPositionChanged)
		}
	case wmSetFocus:
		if run.controller != nil {
			call(run.controller, ctlMoveFocus, moveFocusProgrammatic)
		}
	case wmGetMinMaxInfo:
		// MINMAXINFO's ptMinTrackSize is its fourth POINT.
		dpi := windowScale(w)
		mm := (*[10]int32)(ptr(lp))
		mm[6], mm[7] = int32(scaled(run.minW, dpi)), int32(scaled(run.minH, dpi))
		return 0
	case wmDpiChanged:
		// Windows suggests a position and size for the new scaling.
		r := (*rect)(ptr(lp))
		setWindowPos.call(w, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), swpNoZOrder|swpNoActivate)
		return 0
	case wmSettingChange:
		if run.theme == "system" && lp != 0 && utf16At(ptr(lp)) == "ImmersiveColorSet" {
			SetTheme("system")
		}
	case wmAppFocus:
		if r, _ := isIconic.call(w); r != 0 {
			showWindow.call(w, swRestore)
		}
		setForegroundWindow.call(w)
		return 0
	case wmAppClose:
		run.sure = true
		postMessageW.call(w, wmClose, 0, 0)
		return 0
	case wmAppTheme:
		applyTheme(w)
		return 0
	case wmClose:
		// The close button, Alt+F4 or the taskbar. Logging off and shutting
		// down never come here: DefWindowProc agrees to those at once.
		if !run.sure && run.failed == nil && run.opts.mayStay() {
			return 0
		}
		run.closing = true
		if b, ok := placement(w); ok {
			run.closed = b
		}
		destroyWindow.call(w)
		return 0
	case wmDestroy:
		closeWebView()
		postQuitMessage.call(0)
		return 0
	}
	r, _ := defWindowProcW.call(w, msg, wp, lp)
	return r
}

// resize makes the web view fill the window.
func resize(w uintptr) {
	if run.controller == nil {
		return
	}
	var r rect
	getClientRect.call(w, uintptr(unsafe.Pointer(&r)))
	// put_Bounds takes a RECT by value; on x64 a 16-byte structure is
	// passed as a pointer to a copy.
	call(run.controller, ctlPutBounds, uintptr(unsafe.Pointer(&r)))
}

func closeWebView() {
	if run.controller != nil {
		call(run.controller, ctlClose)
	}
	for _, p := range []*unsafe.Pointer{&run.webview, &run.controller, &run.env} {
		if *p != nil {
			call(*p, slotRelease)
			*p = nil
		}
	}
}

// stop closes the window because the web view failed, keeping its position
// so it can be saved.
func stop(w uintptr, why error) {
	if run.closing || w == 0 {
		return
	}
	if run.failed == nil {
		run.failed = why
	}
	postMessageW.call(w, wmClose, 0, 0)
}

// ---------- WebView2 ----------

// handler is a COM object Keepsake makes for WebView2 to call back: a
// pointer to a table of four methods (IUnknown's three, then Invoke),
// followed by the interface ID it answers to. They are package-level
// variables, so they never move and are never freed.
type handler struct {
	vtbl *[4]uintptr
	iid  guid
}

var (
	cbQueryInterface = syscall.NewCallback(handlerQueryInterface)
	cbAddRef         = syscall.NewCallback(func(this uintptr) uintptr { return 1 })
	cbRelease        = syscall.NewCallback(func(this uintptr) uintptr { return 1 })

	envDoneVtbl  = [4]uintptr{cbQueryInterface, cbAddRef, cbRelease, syscall.NewCallback(environmentReady)}
	ctlDoneVtbl  = [4]uintptr{cbQueryInterface, cbAddRef, cbRelease, syscall.NewCallback(controllerReady)}
	navVtbl      = [4]uintptr{cbQueryInterface, cbAddRef, cbRelease, syscall.NewCallback(navigationStarting)}
	newWinVtbl   = [4]uintptr{cbQueryInterface, cbAddRef, cbRelease, syscall.NewCallback(newWindowRequested)}
	procFailVtbl = [4]uintptr{cbQueryInterface, cbAddRef, cbRelease, syscall.NewCallback(processFailed)}

	envDone  = handler{&envDoneVtbl, parseGUID(iidEnvironmentCompletedText)}
	ctlDone  = handler{&ctlDoneVtbl, parseGUID(iidControllerCompletedText)}
	navStart = handler{&navVtbl, parseGUID(iidNavigationStartingText)}
	newWin   = handler{&newWinVtbl, parseGUID(iidNewWindowRequestedText)}
	procFail = handler{&procFailVtbl, parseGUID(iidProcessFailedHandlerText)}

	iidUnknown     = parseGUID(iidUnknownText)
	iidController2 = parseGUID(iidController2Text)
	iidSettings4   = parseGUID(iidSettings4Text)
	iidSettings6   = parseGUID(iidSettings6Text)
	iidSettings8   = parseGUID(iidSettings8Text)
)

// handlerQueryInterface answers for IUnknown and the handler's own
// interface only. AddRef and Release do nothing: the handlers live for the
// whole run.
func handlerQueryInterface(this, riid, out uintptr) uintptr {
	h := (*handler)(ptr(this))
	want := *(*guid)(ptr(riid))
	if want == iidUnknown || want == h.iid {
		*(*uintptr)(ptr(out)) = this
		return sOK
	}
	*(*uintptr)(ptr(out)) = 0
	return eNoInterface
}

// environmentReady runs when the WebView2 runtime has started: ask it for
// the web view inside the window.
func environmentReady(this, hr, env uintptr) uintptr {
	w := hwnd.Load()
	if failed(hr) || env == 0 || w == 0 {
		stop(w, fmt.Errorf("%w: WebView2 did not start (code 0x%08X)", ErrUnavailable, uint32(hr)))
		return sOK
	}
	run.env = ptr(env)
	call(run.env, 1) // AddRef: kept beyond this call
	// Check that the profile is where Keepsake asked: the path text is
	// still intact and the folder is there. If not, close the window and
	// carry on in the browser rather than run with a profile elsewhere.
	if run.profile == nil || utf16At(unsafe.Pointer(run.profile)) != run.profileDir {
		stop(w, fmt.Errorf("%w: the web view's profile folder name changed while it started", ErrUnavailable))
		return sOK
	}
	if err := CheckProfile(run.profileDir); err != nil {
		stop(w, err)
		return sOK
	}
	log.Print("window: web view started; its profile folder is in the settings folder")
	if hr := call(run.env, envCreateController, w, uintptr(unsafe.Pointer(&ctlDone))); failed(hr) {
		stop(w, fmt.Errorf("%w: WebView2 could not make its view (code 0x%08X)", ErrUnavailable, uint32(hr)))
	}
	return sOK
}

// controllerReady runs when the web view exists: set it up and open the
// page.
func controllerReady(this, hr, controller uintptr) uintptr {
	w := hwnd.Load()
	if failed(hr) || controller == 0 || w == 0 {
		stop(w, fmt.Errorf("%w: WebView2 could not make its view (code 0x%08X)", ErrUnavailable, uint32(hr)))
		return sOK
	}
	run.controller = ptr(controller)
	call(run.controller, 1) // AddRef
	setBackground(background(run.theme, systemDark()))

	var wv unsafe.Pointer
	if hr := call(run.controller, ctlGetCoreWebView2, uintptr(unsafe.Pointer(&wv))); failed(hr) || wv == nil {
		stop(w, fmt.Errorf("%w: WebView2 has no view (code 0x%08X)", ErrUnavailable, uint32(hr)))
		return sOK
	}
	run.webview = wv
	configure(wv)
	var token int64
	call(wv, wvAddNavigationStarting, uintptr(unsafe.Pointer(&navStart)), uintptr(unsafe.Pointer(&token)))
	call(wv, wvAddNewWindowRequested, uintptr(unsafe.Pointer(&newWin)), uintptr(unsafe.Pointer(&token)))
	call(wv, wvAddProcessFailed, uintptr(unsafe.Pointer(&procFail)), uintptr(unsafe.Pointer(&token)))

	resize(w)
	call(run.controller, ctlPutIsVisible, 1)
	u, err := syscall.UTF16PtrFromString(run.opts.URL)
	if err != nil {
		stop(w, err)
		return sOK
	}
	if hr := call(wv, wvNavigate, uintptr(unsafe.Pointer(u))); failed(hr) {
		stop(w, fmt.Errorf("%w: WebView2 could not open the page (code 0x%08X)", ErrUnavailable, uint32(hr)))
		return sOK
	}
	call(run.controller, ctlMoveFocus, moveFocusProgrammatic)
	return sOK
}

// configure turns off what Keepsake does not use and what could talk to
// the network: developer tools (unless asked for), the address preview at
// the bottom, scripts talking to the program, the web view's own zoom
// (Ctrl+Plus and Ctrl+Minus change Keepsake's text size instead), saving
// passwords and form entries, swiping back, and SmartScreen's checks of
// addresses (only Keepsake's own local page is ever shown). Newer settings
// are skipped on runtimes that lack them.
func configure(wv unsafe.Pointer) {
	var s unsafe.Pointer
	if hr := call(wv, wvGetSettings, uintptr(unsafe.Pointer(&s))); failed(hr) || s == nil {
		return
	}
	defer call(s, slotRelease)
	call(s, setPutAreDevToolsEnabled, boolArg(run.opts.DevTools))
	call(s, setPutIsStatusBarEnabled, 0)
	call(s, setPutIsWebMessageEnabled, 0)
	call(s, setPutAreHostObjectsAllowed, 0)
	call(s, setPutIsZoomControlEnabled, 0)
	if s4 := query(s, &iidSettings4); s4 != nil {
		call(s4, set4PutIsPasswordAutosaveEnabled, 0)
		call(s4, set4PutIsGeneralAutofillEnabled, 0)
		call(s4, slotRelease)
	}
	if s6 := query(s, &iidSettings6); s6 != nil {
		call(s6, set6PutIsSwipeNavigationEnabled, 0)
		call(s6, slotRelease)
	}
	if s8 := query(s, &iidSettings8); s8 != nil {
		call(s8, set8PutIsReputationCheckingRequired, 0)
		call(s8, slotRelease)
	}
}

// setBackground sets the colour the web view shows before and between
// pages.
func setBackground(c rgb) {
	if run.controller == nil {
		return
	}
	c2 := query(run.controller, &iidController2)
	if c2 == nil {
		return
	}
	// COREWEBVIEW2_COLOR is four bytes A, R, G, B, passed by value: on x64
	// that is one register holding them in that order from the low byte.
	call(c2, ctl2PutDefaultBackgroundColor, 0xFF|uintptr(c.R)<<8|uintptr(c.G)<<16|uintptr(c.B)<<24)
	call(c2, slotRelease)
}

// navigationStarting keeps the window on Keepsake's own page. Any other
// address is stopped and, if it is an ordinary web link, opened in the
// default browser.
func navigationStarting(this, sender, args uintptr) uintptr {
	a := ptr(args)
	u := takeString(a, navGetURI)
	if IsOwn(u, run.origin) {
		return sOK
	}
	call(a, navPutCancel, 1)
	openOutside(u)
	return sOK
}

// newWindowRequested stops the web view opening windows of its own: a link
// meant for a new window goes to the default browser instead.
func newWindowRequested(this, sender, args uintptr) uintptr {
	a := ptr(args)
	u := takeString(a, newWinGetURI)
	call(a, newWinPutHandled, 1)
	if !IsOwn(u, run.origin) {
		openOutside(u)
	}
	return sOK
}

// processFailed handles the web view's own processes stopping. If the page
// stopped, it is loaded again; if the whole web view stopped, the window
// closes and Keepsake carries on in the browser.
func processFailed(this, sender, args uintptr) uintptr {
	var kind int32 = -1
	call(ptr(args), failGetKind, uintptr(unsafe.Pointer(&kind)))
	switch kind {
	case processFailedBrowserExited:
		stop(hwnd.Load(), errors.New("the window's web view stopped working"))
	case processFailedRenderExited:
		if run.webview != nil {
			call(run.webview, wvReload)
		}
	}
	return sOK
}

func openOutside(u string) {
	if IsWeb(u) && run.opts.OpenExternal != nil {
		go run.opts.OpenExternal(u)
	}
}

// takeString calls a getter that hands back a string the caller must free.
func takeString(obj unsafe.Pointer, slot int) string {
	var s unsafe.Pointer
	if hr := call(obj, slot, uintptr(unsafe.Pointer(&s))); failed(hr) || s == nil {
		return ""
	}
	defer coTaskMemFree.call(uintptr(s))
	return utf16At(s)
}

// query asks a COM object for another of its interfaces; nil if it has
// none (an older runtime).
func query(obj unsafe.Pointer, iid *guid) unsafe.Pointer {
	var out unsafe.Pointer
	if hr := call(obj, slotQueryInterface, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))); failed(hr) {
		return nil
	}
	return out
}

// call calls method n of a COM object. A COM object is a pointer to its
// table of method addresses; every method takes the object first. Like
// (*proc).call it keeps Go memory passed as uintptr(unsafe.Pointer(...))
// alive and in place until it returns.
//
//go:uintptrescapes
func call(obj unsafe.Pointer, n int, args ...uintptr) uintptr {
	table := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(table, uintptr(n)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

func boolArg(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

// failed reports whether an HRESULT is an error (its top bit is set). An
// HRESULT is 32 bits; the rest of the register is not part of it.
func failed(hr uintptr) bool { return int32(uint32(hr)) < 0 }
