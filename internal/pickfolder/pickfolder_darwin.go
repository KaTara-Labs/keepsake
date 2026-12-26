package pickfolder

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// macScript asks for a folder with the standard Choose Folder window. The
// title and start folder arrive as arguments, never pasted into the script,
// so no path can change what the script does. "activate" brings the window
// in front of the browser.
const macScript = `on run argv
	set t to item 1 of argv
	set s to item 2 of argv
	activate
	if s is "" then
		set f to choose folder with prompt t
	else
		set f to choose folder with prompt t default location (POSIX file s)
	end if
	return POSIX path of f
end run`

// openNative runs the system's osascript tool, which comes with every Mac.
// It shows no Terminal window.
func openNative(title, start string) (string, error) {
	cmd := exec.Command("osascript", "-e", macScript, title, start)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	return macResult(out.String(), errOut.String(), cmd.Run())
}

// macResult turns what osascript printed into a path or an error. Cancel
// in the window is AppleScript error -128.
func macResult(out, errOut string, err error) (string, error) {
	if err != nil {
		if strings.Contains(errOut, "-128") {
			return "", ErrCancelled
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) || errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf("%w: %s", ErrUnavailable, strings.TrimSpace(errOut))
		}
		return "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	// "POSIX path" ends a folder with "/"; keep the root itself as "/".
	p := strings.TrimRight(strings.TrimSpace(out), "/")
	if p == "" && strings.TrimSpace(out) == "/" {
		p = "/"
	}
	return p, nil
}
