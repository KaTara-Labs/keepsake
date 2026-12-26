package selftest

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The whole self-test passes on this computer, writes its report, and
// refuses a folder that is not empty.
func TestSelfTest(t *testing.T) {
	if testing.Short() {
		t.Skip("runs every risky feature end to end")
	}
	dir := filepath.Join(t.TempDir(), "selftest")
	ok, err := Run(dir, io.Discard)
	b, _ := os.ReadFile(filepath.Join(dir, ReportName))
	if err != nil || !ok || !strings.Contains(string(b), "RESULT: PASS") {
		t.Fatalf("self-test: %v %v\n%s", ok, err, b)
	}
	if strings.Contains(string(b), dir) {
		t.Error("the report names a path")
	}
	if _, err := Run(dir, io.Discard); err == nil {
		t.Error("ran in a folder that is not empty")
	}
	if _, err := Run("relative", io.Discard); err == nil {
		t.Error("ran in a relative folder")
	}
}

// brokenScreen is a screen that cannot be written to, as when Keepsake is
// started with no console on Windows.
type brokenScreen struct{}

func (brokenScreen) Write([]byte) (int, error) { return 0, os.ErrInvalid }

// With no screen to write to, the report file still gets the whole
// report (v0.13.3: it used to stay empty).
func TestReportWithNoConsole(t *testing.T) {
	if testing.Short() {
		t.Skip("runs every risky feature end to end")
	}
	dir := filepath.Join(t.TempDir(), "selftest")
	ok, err := Run(dir, brokenScreen{})
	b, _ := os.ReadFile(filepath.Join(dir, ReportName))
	report := string(b)
	if err != nil || !ok {
		t.Fatalf("self-test with no console: %v %v\n%s", ok, err, report)
	}
	if !strings.Contains(report, "self-test, ") || !strings.Contains(report, "RESULT: PASS") || !strings.HasSuffix(report, "\n") {
		t.Fatalf("report is not whole with no console:\n%s", report)
	}
}

// The report writer gives the file every line even when the screen fails,
// and still says when the file itself fails.
func TestReportWriter(t *testing.T) {
	var file strings.Builder
	w := reportWriter{file: &file, screen: brokenScreen{}}
	if n, err := w.Write([]byte("one\n")); n != 4 || err != nil || file.String() != "one\n" {
		t.Fatalf("screen failure lost the line: %d %v %q", n, err, file.String())
	}
	if _, err := (reportWriter{file: brokenScreen{}, screen: io.Discard}).Write([]byte("x")); err == nil {
		t.Error("a file that cannot be written was not reported")
	}
}
