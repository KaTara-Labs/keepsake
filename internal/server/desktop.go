package server

import (
	"os/exec"
	"path/filepath"
	"runtime"
)

// OpenBrowser opens a web address in the default browser.
func OpenBrowser(url string) error {
	switch runtime.GOOS {
	case "windows":
		// rundll32 opens the URL without a console window and without
		// passing it through cmd.exe, which would mangle "&".
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

// revealFile shows a file selected in the system file manager. Each command
// gets the path as a single argument, never through a shell.
func revealFile(path string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", "/select,", path).Start()
	case "darwin":
		return exec.Command("open", "-R", path).Start()
	default:
		return exec.Command("xdg-open", filepath.Dir(path)).Start()
	}
}

// openFolder is how Show in folder opens one; a test puts its own in, so
// no window opens.
var openFolder = revealFolder

// SwapOpenFolder puts f in place of how folders are opened, for the
// self-test, so no File Explorer or Finder window opens; the returned
// func puts it back.
func SwapOpenFolder(f func(string) error) func() {
	prev := openFolder
	openFolder = f
	return func() { openFolder = prev }
}

// revealFolder opens a folder in the system file manager.
func revealFolder(path string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", path).Start()
	case "darwin":
		return exec.Command("open", path).Start()
	default:
		return exec.Command("xdg-open", path).Start()
	}
}
