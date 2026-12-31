//go:build !(darwin && cgo)

package window

// Finish runs f, the last work after the window has closed. Only the Mac
// needs more than that (window_darwin.go).
func Finish(f func()) { f() }

// PickFolder is for the Mac, where the folder window belongs to
// Keepsake's own. Everywhere else package pickfolder opens one itself.
func PickFolder(title, start string) (string, error) { return "", ErrUnavailable }
