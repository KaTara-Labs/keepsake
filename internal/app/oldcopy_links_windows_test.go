//go:build windows

package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// junction makes a Windows junction with mklink /J, which needs no
// administrator, exactly as the Windows test's OC9 cases do.
func junction(t *testing.T, target, at string) {
	t.Helper()
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /c mklink /J "` + at + `" "` + target + `"`}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v %s", err, out)
	}
	t.Cleanup(func() { os.Remove(at) })
}

// The OC9 shapes with junctions, on Windows (v0.23.7). The folder in use
// that cannot be looked at is two junctions that lead to each other.
func TestOldCopyJunctions(t *testing.T) {
	oldCopyLinkShapes(t, junction, func(t *testing.T) string {
		root := t.TempDir()
		a, b := filepath.Join(root, "loop a"), filepath.Join(root, "loop b")
		os.Mkdir(b, 0o755)
		junction(t, b, a)
		os.Remove(b)
		junction(t, a, b)
		return a
	})
}
