//go:build darwin && cgo

package window

/*
#cgo CFLAGS: -fobjc-arc -Wall
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework UniformTypeIdentifiers
#include <stdlib.h>
#include "window_darwin.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"keepsake/internal/brand"
)

// Keepsake's own window on a Mac (v1.1.0): an ordinary Mac window with
// Apple's WebKit web view in it, both part of macOS, called directly from
// the small Objective-C file window_darwin.m. No library is added.
//
// Closing the window quits Keepsake, as on Windows: it has one window, and
// an app that went on reading chats with nothing on the screen would be
// hard to notice. Cmd+Q, Quit in the Dock and shutting down the Mac all
// close the window in the same way, so a running job always stops safely.
// Only shutting down, restarting and logging out do so without asking
// Options.Closing first (v1.2.0): they are never held up.
//
// The web view keeps nothing on the disk: its cookies and cache are in
// memory only and go when the window does.

// userAgentMark is added to the web view's name, which only Keepsake's own
// page ever sees. The page looks for it to know it is in this window.
const userAgentMark = "KeepsakeWindow"

// mac is the window's state. Everything but open and picked is used on
// the main thread only.
var mac struct {
	open   atomic.Bool
	origin string
	opts   Options
	closed Bounds
	failed error

	pickMu sync.Mutex
	picked chan string
}

// Available reports why the window cannot open here: it always can, since
// WebKit is part of macOS.
func Available(home string) error { return nil }

// Run shows the window with the page and returns when the user closes it,
// with the window's last position and size. An error means the page could
// not be shown; Keepsake then carries on in the browser. Call it on the
// main thread.
func Run(o Options) (Bounds, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	u, err := url.Parse(o.URL)
	if err != nil || u.Host == "" {
		return Bounds{}, fmt.Errorf("%w: the page has no address", ErrUnavailable)
	}
	mac.opts, mac.origin = o, u.Scheme+"://"+u.Host
	mac.closed, mac.failed = Bounds{}, nil

	C.kwPrepare(cbool(o.Offscreen))
	var rects [16]C.kwRect
	n := int(C.kwScreens(&rects[0], C.int(len(rects))))
	var screens []Bounds
	for _, r := range rects[:n] {
		screens = append(screens, Bounds{X: int(r.x), Y: int(r.y), W: int(r.w), H: int(r.h)})
	}
	place := Fit(o.Bounds, o.MinW, o.MinH, screens)
	if place == nil {
		first := Bounds{W: FirstRunW, H: FirstRunH}
		if len(screens) > 0 {
			first = FirstRun(screens[0], FirstRunW, FirstRunH, o.MinW, o.MinH)
		}
		place = &first
	}

	var c C.kwOptions
	c.title, c.app = C.CString(o.Title), C.CString(brand.Get().ShortName)
	c.url, c.userAgent, c.saves = C.CString(o.URL), C.CString(userAgentMark), C.CString(o.OffscreenSaves)
	defer func() {
		for _, s := range []*C.char{c.title, c.app, c.url, c.userAgent, c.saves} {
			C.free(unsafe.Pointer(s))
		}
	}()
	c.minW, c.minH = C.int(o.MinW), C.int(o.MinH)
	c.frame = C.kwRect{x: C.int(place.X), y: C.int(place.Y), w: C.int(place.W), h: C.int(place.H)}
	c.look = look(o.Theme)
	c.devTools, c.offscreen = cbool(o.DevTools), cbool(o.Offscreen)

	mac.open.Store(true)
	C.kwRun(&c)
	mac.open.Store(false)
	endPick("")
	return mac.closed, mac.failed
}

// Finish runs f, the last work after the window has closed, and returns
// when it is done. The Mac expects an app to keep answering it until it
// ends: without that, Keepsake would show as "not responding" while a job
// stops safely.
func Finish(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	go func() {
		defer C.kwStopPump()
		f()
	}()
	C.kwPump()
}

// Focus brings the window to the front, out of the Dock if it is there. A
// second launch of Keepsake calls it through the running copy.
func Focus() {
	if mac.open.Load() {
		C.kwFocus()
	}
}

// Close closes the window without asking Options.Closing.
func Close() {
	if mac.open.Load() {
		C.kwClose()
	}
}

// SetTheme changes the title bar and background to match a new theme.
func SetTheme(theme string) {
	if mac.open.Load() {
		C.kwSetLook(look(theme))
	}
}

func look(theme string) C.kwLook {
	col := func(c rgb) C.kwColor {
		return C.kwColor{r: C.uchar(c.R), g: C.uchar(c.G), b: C.uchar(c.B)}
	}
	return C.kwLook{follow: cbool(theme == "system"), dark: cbool(IsDark(theme, true) && theme != "system"),
		inLight: col(background(theme, false)), inDark: col(background(theme, true))}
}

// PickFolder shows the Mac's own folder window on Keepsake's window and
// gives the folder chosen; "" means none was. Choosing a folder there is
// also what lets Keepsake use it: macOS then does not ask again for it.
// ErrUnavailable means Keepsake's window is not open.
func PickFolder(title, start string) (string, error) {
	mac.pickMu.Lock()
	if !mac.open.Load() || mac.opts.Offscreen || mac.picked != nil {
		mac.pickMu.Unlock()
		return "", ErrUnavailable
	}
	done := make(chan string, 1)
	mac.picked = done
	mac.pickMu.Unlock()

	t, s := C.CString(title), C.CString(start)
	defer C.free(unsafe.Pointer(t))
	defer C.free(unsafe.Pointer(s))
	C.kwPickFolder(t, s) // copies both before it returns
	return <-done, nil
}

func endPick(path string) {
	mac.pickMu.Lock()
	defer mac.pickMu.Unlock()
	if mac.picked != nil {
		mac.picked <- path
		mac.picked = nil
	}
}

// Message shows a message in a plain Mac box and waits for OK. Call it on
// the main thread.
func Message(title, text string) {
	t, s := C.CString(title), C.CString(text)
	defer C.free(unsafe.Pointer(t))
	defer C.free(unsafe.Pointer(s))
	C.kwMessage(t, s)
}

// AttachConsole does nothing here: output already goes to the terminal.
func AttachConsole() bool { return true }

func cbool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// ---------- called by window_darwin.m, on the main thread ----------

// keepsakeOwn says whether an address may load in the window. Any other
// ordinary web link opens in the default browser instead.
//
//export keepsakeOwn
func keepsakeOwn(address *C.char) C.int {
	u := C.GoString(address)
	if IsOwn(u, mac.origin) {
		return 1
	}
	if IsWeb(u) && mac.opts.OpenExternal != nil {
		go mac.opts.OpenExternal(u)
	}
	return 0
}

// keepsakeStays asks whether the window stays open for now (Options.Closing).
//
//export keepsakeStays
func keepsakeStays() C.int { return cbool(mac.opts.mayStay()) }

//export keepsakeShown
func keepsakeShown() { log.Print("window: the page is shown") }

//export keepsakePageStopped
func keepsakePageStopped() { log.Print("window: the page stopped and was loaded again") }

//export keepsakeFailed
func keepsakeFailed(why *C.char) {
	if mac.failed == nil {
		mac.failed = errors.New("the window could not show the page: " + C.GoString(why))
	}
}

//export keepsakeClosed
func keepsakeClosed(r C.kwRect) {
	mac.closed = Bounds{X: int(r.x), Y: int(r.y), W: int(r.w), H: int(r.h)}
}

//export keepsakePicked
func keepsakePicked(path *C.char) { endPick(C.GoString(path)) }
