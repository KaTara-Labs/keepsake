package fsretry

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// quick makes the waits short and clears what earlier tests left.
func quick(t *testing.T) {
	waits, rest := Waits, Rest
	Waits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { Waits, Rest, Fault = waits, rest, nil })
}

// holds makes the first n tries on a path ending in name fail with err.
func holds(name string, n int, err error) *int {
	tries := new(int)
	Fault = func(_, path string) error {
		if !strings.HasSuffix(path, name) {
			return nil
		}
		if *tries++; *tries <= n {
			return err
		}
		return nil
	}
	return tries
}

func TestRenameTriedAgain(t *testing.T) {
	quick(t)
	dir := t.TempDir()
	from, to := filepath.Join(dir, "from"), filepath.Join(dir, "to")
	if err := os.WriteFile(from, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	tries := holds("to", 3, fs.ErrPermission)
	if err := Rename(from, to); err != nil || *tries != 4 {
		t.Fatalf("%v after %d tries", err, *tries)
	}
	if b, err := os.ReadFile(to); err != nil || string(b) != "x" {
		t.Error("the file did not arrive")
	}
}

// TestGivesUp: every try refused returns the refusal, the next file in the
// folder is tried once, another folder is not affected, and once a write
// works the folder is trusted again.
func TestGivesUp(t *testing.T) {
	quick(t)
	dir := t.TempDir()
	ok := func() error { return nil }
	tries := holds("a", 100, fs.ErrPermission)
	err := Do(context.Background(), "create", filepath.Join(dir, "a"), ok)
	if !errors.Is(err, fs.ErrPermission) || *tries != 4 || !strings.Contains(Why(err), "sync service") {
		t.Errorf("%v after %d tries", err, *tries)
	}
	*tries = 0
	if Do(context.Background(), "create", filepath.Join(dir, "a"), ok); *tries != 1 {
		t.Errorf("tried %d times right after a refusal", *tries)
	}
	*tries = 0
	if Do(context.Background(), "create", filepath.Join(t.TempDir(), "a"), ok); *tries != 4 {
		t.Errorf("another folder: %d tries", *tries)
	}
	if err := Do(context.Background(), "create", filepath.Join(dir, "b"), ok); err != nil {
		t.Error(err)
	}
	*tries = 0
	if Do(context.Background(), "create", filepath.Join(dir, "a"), ok); *tries != 4 {
		t.Errorf("after a write that worked: %d tries", *tries)
	}
}

func TestOthersFailAtOnce(t *testing.T) {
	quick(t)
	tries := holds("a", 100, fs.ErrNotExist)
	err := Do(context.Background(), "create", filepath.Join(t.TempDir(), "a"), func() error { return nil })
	if *tries != 1 || !strings.Contains(Why(err), "offline") {
		t.Errorf("a folder that is gone: %d tries, %q", *tries, Why(err))
	}
	if Held(nil) || Held(errors.New("other")) {
		t.Error("Held")
	}
}

func TestStopEndsTheWait(t *testing.T) {
	quick(t)
	Waits = []time.Duration{time.Minute}
	holds("a", 100, fs.ErrPermission)
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	start := time.Now()
	Do(ctx, "create", filepath.Join(t.TempDir(), "a"), func() error { return nil })
	if time.Since(start) > 10*time.Second {
		t.Error("Stop waited for the whole pause")
	}
}
