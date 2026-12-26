//go:build !windows && !darwin

package pickfolder

// openNative has no system window to open on this system yet; the page
// uses its own folder list instead.
func openNative(title, start string) (string, error) { return "", ErrUnavailable }
