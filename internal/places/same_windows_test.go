//go:build windows

package places

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// junction makes a Windows junction, as the Windows test's OC9 cases do; it
// needs no administrator.
func junction(t *testing.T, target, at string) {
	t.Helper()
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /c mklink /J "` + at + `" "` + target + `"`}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v %s", err, out)
	}
	t.Cleanup(func() { os.Remove(at) })
}

func TestExamineJunctions(t *testing.T) { linkShapes(t, junction) }

// Two junctions that lead to each other (the Windows test's RP5 shape):
// "The name of the file cannot be resolved by the system."
func TestExamineFailsClosed(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "loop a"), filepath.Join(root, "loop b")
	os.Mkdir(b, 0o755)
	junction(t, b, a)
	os.Remove(b)
	junction(t, a, b)
	failClosed(t, a)
}
