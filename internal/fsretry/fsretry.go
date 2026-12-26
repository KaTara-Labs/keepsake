// Package fsretry tries a refused write or rename again (v0.99.14).
//
// A sync service, a virus scanner or a search indexer opens a file the
// moment it appears, and while it does, Windows refuses to rename or replace
// it: "Access is denied", or "being used by another process". That lasts a
// fraction of a second, so a write to the archive or a backup waits a
// little and tries again before it gives up.
//
// Only a refusal that may pass is tried again. A full drive, a drive that
// is read-only and a folder that is gone fail at once, as before.
package fsretry

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Waits are the pauses between tries, about five seconds in all. Tests
// make them short.
var Waits = []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond, 800 * time.Millisecond, 1500 * time.Millisecond, 2 * time.Second}

// Rest is how long, after every try in a folder was refused, others there
// are tried only once. Without it a folder that refuses for good would
// cost the whole wait again for each of thousands of files.
var Rest = 30 * time.Second

// Fault is nil except in tests, where it stands in for another program
// holding a file: it is asked before each try, and an error it returns is
// the try's.
var Fault func(op, path string) error

var (
	mu      sync.Mutex
	refused = map[string]time.Time{} // folder -> when it last refused every try
)

// Do runs op, which works on path, and runs it again while it is refused.
// Its last error is returned as it is. It stops waiting when ctx ends.
func Do(ctx context.Context, op, path string, run func() error) error {
	dir := filepath.Dir(path)
	mu.Lock()
	at, bad := refused[dir]
	mu.Unlock()
	waits := Waits
	if bad && time.Since(at) < Rest {
		waits = nil
	}
	for i := 0; ; i++ {
		err := try(op, path, run)
		if !Held(err) {
			if bad && err == nil {
				mu.Lock()
				delete(refused, dir)
				mu.Unlock()
			}
			return err
		}
		if i >= len(waits) {
			if waits != nil {
				mu.Lock()
				refused[dir] = time.Now()
				mu.Unlock()
			}
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(waits[i]):
		}
	}
}

func try(op, path string, run func() error) error {
	if Fault != nil {
		if err := Fault(op, path); err != nil {
			return &fs.PathError{Op: op, Path: path, Err: err}
		}
	}
	return run()
}

// Rename is os.Rename, tried again while it is refused.
func Rename(from, to string) error { return RenameContext(context.Background(), from, to) }

// RenameContext is Rename that stops waiting when ctx ends.
func RenameContext(ctx context.Context, from, to string) error {
	return Do(ctx, "rename", to, func() error { return os.Rename(from, to) })
}

// CreateTemp is os.CreateTemp, tried again while it is refused.
func CreateTemp(dir, pattern string) (f *os.File, err error) {
	err = Do(context.Background(), "create", filepath.Join(dir, pattern), func() (err error) {
		f, err = os.CreateTemp(dir, pattern)
		return err
	})
	return f, err
}

// MkdirAll is os.MkdirAll, tried again while it is refused.
func MkdirAll(path string, perm os.FileMode) error {
	return Do(context.Background(), "mkdir", path, func() error { return os.MkdirAll(path, perm) })
}

// Held reports whether err is a refusal that may pass: another program may
// have the file open. A folder that never lets Keepsake write says the
// same, so the words for it name both.
func Held(err error) bool {
	return err != nil && !ReadOnly(err) && !Full(err) && (errors.Is(err, fs.ErrPermission) || inUse(err))
}

// Why is the likely reason a write failed, in words that follow "could not
// be written: ".
func Why(err error) string {
	switch {
	case Full(err):
		return "the drive is full"
	case ReadOnly(err):
		return "the drive is read-only"
	case Held(err):
		return HeldWords
	case errors.Is(err, fs.ErrNotExist):
		return "the folder cannot be found, and its drive may be offline"
	}
	return "the drive may be full or offline"
}

// HeldWords is Why for a refusal that lasted through every try.
const HeldWords = "another program, such as a sync service, may be holding the file, or this folder does not let Keepsake write"
