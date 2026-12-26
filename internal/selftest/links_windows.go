//go:build windows

package selftest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// makeLink makes a junction at at to target with mklink /J, which needs
// no administrator (v0.23.7's link steps, the Windows test's OC9 shapes).
func makeLink(target, at string) error {
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /c mklink /J "` + at + `" "` + target + `"`, HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("mklink /J: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// unlookable is a folder that is there but cannot be looked at: two
// junctions that lead to each other (the Windows test's RP5 shape, "The name
// of the file cannot be resolved by the system.").
func unlookable(dir string) (path string, undo func(), how string, err error) {
	a, b := filepath.Join(dir, "loop a"), filepath.Join(dir, "loop b")
	if err := os.MkdirAll(b, 0o755); err != nil {
		return "", func() {}, "", err
	}
	if err := makeLink(b, a); err != nil {
		return "", func() {}, "", err
	}
	os.Remove(b)
	if err := makeLink(a, b); err != nil {
		os.Remove(a)
		return "", func() {}, "", err
	}
	return a, func() { os.Remove(a); os.Remove(b) }, "is one of two junctions that lead to each other", nil
}
