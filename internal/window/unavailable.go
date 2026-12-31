//go:build !(windows && amd64) && !(darwin && cgo)

package window

// Keepsake's own window exists for 64-bit Intel and AMD Windows (the
// WebView2 loader it carries is the x64 one) and for the Mac. Everywhere
// else, and in a Mac build made without Apple's compiler (CGO_ENABLED=0),
// Keepsake opens in the browser.

// Available reports why the window cannot open here.
func Available(home string) error { return ErrUnavailable }

// Run cannot open a window here.
func Run(o Options) (Bounds, error) { return Bounds{}, ErrUnavailable }

// Focus, Close and SetTheme do nothing without a window.
func Focus()                {}
func Close()                {}
func SetTheme(theme string) {}
