// Package window shows Keepsake's page in its own app window, using the
// web view the system already has: Microsoft Edge WebView2 on Windows,
// WebKit on a Mac.
// The window only hosts the page that the local server serves; the screens
// and the engine are the same as in the browser.
//
// There is one file per system, as in package pickfolder, behind the same
// small set of functions: Available, Run, Finish, Focus, Close, SetTheme,
// PickFolder and Message. Systems without a window (Linux) report
// ErrUnavailable from Available and Run, and Keepsake opens in the browser
// as before.
//
// Run must be called from the program's main thread (main locks it in an
// init function): Windows ties a window to the thread that made it, and the
// Mac's windows only work on the main thread.
package window

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// ErrUnavailable means this computer cannot show Keepsake's own window, so
// the browser is used instead.
var ErrUnavailable = errors.New("Keepsake's own window is not available on this computer")

// Bounds is the window's normal (not maximised) position and size in the
// system's own units, and whether it is maximised.
type Bounds struct {
	X, Y, W, H int
	Maximised  bool
}

// Options say what the window shows and how it starts.
type Options struct {
	Title string // the title bar and taskbar text
	URL   string // the local server's page, with its per-run token

	// MinW and MinH are the smallest size the window can be dragged to, at
	// normal (100%) scaling; larger scaling enlarges them to match.
	MinW, MinH int

	// Bounds is where the window was last time on this computer, or nil to
	// let the system choose.
	Bounds *Bounds

	// Theme is the page's theme ("katara", "plum", "light" or "system"),
	// for the title bar and the colour shown before the page has drawn.
	// "system" follows the computer's light or dark mode.
	Theme string

	// HomeDir is Keepsake's own folder on this computer (the settings
	// folder). The web view keeps its files (cache and storage) in a
	// WebView2 folder inside it, and the loader is written next to them.
	// It must be on this computer, never a synced folder.
	HomeDir string

	// DevTools turns on the web view's developer tools (the -console
	// option, for developers).
	DevTools bool

	// Offscreen makes the window but never shows it, for tests on a Mac
	// (v1.1.0). Windows has no use for it and ignores it.
	Offscreen bool
	// OffscreenSaves is the folder a file saved in such a window goes to,
	// since no Save panel can ask; "" answers Cancel.
	OffscreenSaves string

	// OpenExternal opens an address that is not Keepsake's own page in the
	// user's default browser.
	OpenExternal func(url string)

	// Closing is asked, on the main thread, when the user closes the window
	// (its close button, Cmd+W, Cmd+Q, Quit in the Dock). True keeps it open
	// for now: Close closes it later. It must answer at once. It is not
	// asked by Close, nor when the computer logs off or shuts down.
	Closing func() bool
}

// mayStay asks Closing.
func (o Options) mayStay() bool { return o.Closing != nil && o.Closing() }

// Background colours shown before the page has drawn, matching the page's
// --bg colour for each theme (app.css), so the window never flashes white,
// and KaTara Labs never flashes plum.
var (
	darkBackground   = rgb{0x17, 0x0c, 0x1c}
	lightBackground  = rgb{0xfb, 0xf4, 0xf1}
	kataraBackground = rgb{0x08, 0x0d, 0x1b}
)

type rgb struct{ R, G, B uint8 }

// IsDark says whether a theme draws dark, given whether the computer is in
// dark mode (which only "system" follows).
func IsDark(theme string, systemDark bool) bool {
	switch theme {
	case "light":
		return false
	case "system":
		return systemDark
	}
	return true // KaTara Labs, plum, and anything unknown
}

// background is the colour a theme shows before the page has drawn. No
// theme ("") is KaTara Labs, the look Keepsake starts in (v0.13.5).
func background(theme string, systemDark bool) rgb {
	switch {
	case theme == "katara" || theme == "":
		return kataraBackground
	case IsDark(theme, systemDark):
		return darkBackground
	}
	return lightBackground
}

// IsOwn reports whether address belongs to Keepsake's own page at origin
// (for example "http://127.0.0.1:52345"). Only those load in the window;
// anything else goes to the default browser. Blob addresses the page makes
// itself (for files it builds, such as exports) also stay, and
// "about:blank", which the web view uses while starting. Data addresses do
// not: the page never opens one, and a page that could would show content
// that did not come from Keepsake's server.
func IsOwn(address, origin string) bool {
	if address == "about:blank" {
		return true
	}
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "blob":
		// blob:http://127.0.0.1:52345/<id> belongs to the page that made it.
		return IsOwn(u.Opaque, origin)
	case "http":
		o, err := url.Parse(origin)
		return err == nil && u.User == nil && strings.EqualFold(u.Host, o.Host)
	}
	return false
}

// IsWeb reports whether address is an ordinary web or mail link that may be
// handed to the default browser. Anything else (file:, javascript:, a
// program's own scheme) is dropped rather than passed to the system.
func IsWeb(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return true
	}
	return false
}

// Fit makes saved bounds usable: at least the minimum size and, unless
// they still overlap one of the screens' work areas by a good margin, nil
// so the system places the window. A window saved on a screen that has
// since been unplugged must not open where nobody can see it.
func Fit(b *Bounds, minW, minH int, screens []Bounds) *Bounds {
	if b == nil || b.W <= 0 || b.H <= 0 {
		return nil
	}
	out := *b
	out.W, out.H = max(out.W, minW), max(out.H, minH)
	for _, s := range screens {
		// Enough of the title bar must be on screen to grab: 100 units
		// across and the top 40 units down.
		x1, x2 := max(out.X, s.X), min(out.X+out.W, s.X+s.W)
		y1, y2 := max(out.Y, s.Y), min(out.Y+40, s.Y+s.H)
		if x2-x1 >= 100 && y2-y1 >= 20 {
			return &out
		}
	}
	return nil
}

// FirstRunW and FirstRunH are the window's size, at normal (100%) scaling,
// the first time Keepsake opens on a computer, when nothing is saved yet
// (v0.18.1: was 1200 x 820, placed by the system).
const FirstRunW, FirstRunH = 1280, 860

// FirstRun places the window when nothing is saved (or the saved place no
// longer fits a screen): w x h centred in the main screen's work area,
// shrunk to at most 90 percent of it, never smaller than the minimum and
// never bigger than the work area itself. A work area of no size gives an
// empty Bounds, so the system places the window.
func FirstRun(work Bounds, w, h, minW, minH int) Bounds {
	if work.W <= 0 || work.H <= 0 {
		return Bounds{}
	}
	fit := func(want, least, room int) int {
		return min(max(min(want, room*9/10), least), room)
	}
	w, h = fit(w, minW, work.W), fit(h, minH, work.H)
	return Bounds{X: work.X + (work.W-w)/2, Y: work.Y + (work.H-h)/2, W: w, H: h}
}

// profileFolderName is the folder inside Keepsake's own folder where the web
// view keeps its profile (cache and storage; WebView2 puts an EBWebView
// folder in it).
const profileFolderName = "WebView2"

// ProfileDir is the full path of the web view's profile folder inside home,
// Keepsake's own folder. It is always absolute: the web view treats a
// relative path as relative to the folder Keepsake was started from, which
// is often the folder the exe sits in, and the profile must never land
// there.
func ProfileDir(home string) (string, error) {
	if home == "" {
		return "", fmt.Errorf("%w: no folder for the window's web view profile", ErrUnavailable)
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return filepath.Join(abs, profileFolderName), nil
}

// CheckProfile reports whether the web view's profile folder exists and is
// a folder. It is checked once the web view has started, so a profile that
// went anywhere else is caught and Keepsake opens in the browser instead.
func CheckProfile(dir string) error {
	fi, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("%w: the window's web view profile folder is missing", ErrUnavailable)
	}
	if !fi.IsDir() {
		return fmt.Errorf("%w: the window's web view profile is not a folder", ErrUnavailable)
	}
	return nil
}

// StrayProfiles counts web view profiles (folders holding an EBWebView
// folder) directly inside each of dirs, other than own, Keepsake's real
// profile folder. Keepsake looks beside the exe and in the folder it was
// started from when the window closes and notes any it finds in its log:
// v0.6.0 could leave one there under a garbled name. It only reads.
func StrayProfiles(own string, dirs ...string) int {
	seen := map[string]bool{}
	n := 0
	for _, d := range dirs {
		if d == "" || seen[filepath.Clean(d)] {
			continue
		}
		seen[filepath.Clean(d)] = true
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			sub := filepath.Join(d, e.Name())
			if !e.IsDir() || sameFolder(sub, own) {
				continue
			}
			if fi, err := os.Stat(filepath.Join(sub, "EBWebView")); err == nil && fi.IsDir() {
				n++
			}
		}
	}
	return n
}

func sameFolder(a, b string) bool {
	if b == "" {
		return false
	}
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return os.SameFile(fa, fb)
}
