package pickfolder

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fake stands in for the system window.
func fake(t *testing.T, f func(title, start string) (string, error)) {
	t.Helper()
	old := native
	native = f
	t.Cleanup(func() { native = old })
}

func TestStartFolder(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "Chat logs")
	os.Mkdir(sub, 0o755)
	file := filepath.Join(sub, "chat.txt")
	os.WriteFile(file, nil, 0o644)
	for in, want := range map[string]string{
		sub:                                     sub,
		sub + string(filepath.Separator):        sub,
		"  " + sub + "  ":                       sub,
		filepath.Join(sub, "not yet", "deeper"): sub, // half-typed: nearest folder that exists
		file:                                    sub, // a file: its folder
		"":                                      "",
		"relative/path":                         "",
	} {
		if got := StartFolder(in); got != want {
			t.Errorf("StartFolder(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPickPassesTitleAndStart(t *testing.T) {
	dir := t.TempDir()
	var gotTitle, gotStart string
	fake(t, func(title, start string) (string, error) {
		gotTitle, gotStart = title, start
		return filepath.Join(dir, "Chosen") + string(filepath.Separator), nil
	})
	p, err := Pick("Choose your chat log folder", filepath.Join(dir, "missing"))
	if err != nil || p != filepath.Join(dir, "Chosen") {
		t.Errorf("got %q, %v", p, err)
	}
	if gotTitle != "Choose your chat log folder" || gotStart != dir {
		t.Errorf("window got title %q and start %q", gotTitle, gotStart)
	}
}

func TestPickErrors(t *testing.T) {
	for _, tc := range []struct {
		path string
		err  error
		want error
	}{
		{"", ErrCancelled, ErrCancelled},
		{"", ErrUnavailable, ErrUnavailable},
		{"not/absolute", nil, ErrUnavailable},
		{"   ", nil, ErrUnavailable},
	} {
		fake(t, func(string, string) (string, error) { return tc.path, tc.err })
		if _, err := Pick("t", ""); !errors.Is(err, tc.want) {
			t.Errorf("window gave %q, %v: want %v, got %v", tc.path, tc.err, tc.want, err)
		}
	}
}

// A second Browse while the window is still open is refused, not stacked,
// and the window can be opened again once it has closed.
func TestPickOneAtATime(t *testing.T) {
	open, release := make(chan bool), make(chan bool)
	abs := t.TempDir()
	fake(t, func(string, string) (string, error) {
		open <- true
		<-release
		return abs, nil
	})
	done := make(chan error)
	go func() { _, err := Pick("t", ""); done <- err }()
	<-open
	if _, err := Pick("t", ""); !errors.Is(err, ErrBusy) {
		t.Errorf("want busy while a window is open, got %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	fake(t, func(string, string) (string, error) { return abs, nil })
	select {
	case <-time.After(5 * time.Second):
		t.Fatal("hung")
	case err := <-func() chan error { c := make(chan error, 1); go func() { _, e := Pick("t", ""); c <- e }(); return c }():
		if err != nil {
			t.Errorf("a new window after the first closed: %v", err)
		}
	}
}
