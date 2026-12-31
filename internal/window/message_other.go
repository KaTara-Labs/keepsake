//go:build !windows && !(darwin && cgo)

package window

import (
	"fmt"
	"os"
)

// Message prints a message: on these systems Keepsake still runs from a
// terminal or a launcher that shows its output.
func Message(title, text string) { fmt.Fprintf(os.Stderr, "%s: %s\n", title, text) }

// AttachConsole does nothing here: output already goes to the terminal.
func AttachConsole() bool { return true }
