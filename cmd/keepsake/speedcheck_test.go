package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/debugreport"
	"keepsake/internal/index"
	"keepsake/internal/instance"
)

// stdout is what f prints.
func stdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	prev := os.Stdout
	os.Stdout = w
	got := make(chan string)
	go func() { b, _ := io.ReadAll(r); got <- string(b) }()
	f()
	os.Stdout = prev
	w.Close()
	return <-got
}

// -speedcheck on a made-up archive prints the report and saves the same
// text, and refuses plainly when it can't run.
func TestSpeedCheck(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	o := options{data: filepath.Join(dir, "data"), state: filepath.Join(dir, "state"), logs: []string{filepath.Join("..", "..", "testdata", "logs")}}

	if err := speedCheck(o, home); !errors.Is(err, index.ErrNoIndex) {
		t.Errorf("with no archive: %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) > 0 {
		t.Errorf("with no archive it made %d things", len(left))
	}

	cfg, err := config(o.logs, o.data, o.state, home)
	if err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.StartUpdate(true)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for st, err := a.Status(); err == nil && st.Running; st, err = a.Status() {
		time.Sleep(10 * time.Millisecond)
	}
	if err := a.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	a.Close()

	lock, err := instance.Acquire(o.state)
	if err != nil {
		t.Fatal(err)
	}
	if err := speedCheck(o, home); err == nil || !strings.Contains(err.Error(), "Keepsake is open. Close it and try again") {
		t.Errorf("while Keepsake is open: %v", err)
	}
	lock.Unlock()

	file := filepath.Join(o.state, debugreport.FileName)
	if _, err := os.Stat(file); err == nil {
		t.Error("a refused run saved a file")
	}
	printed := stdout(t, func() {
		if err := speedCheck(o, home); err != nil {
			t.Error(err)
		}
	})
	b, err := os.ReadFile(file)
	if err != nil || string(b) != printed || !debugreport.Check(printed) {
		t.Errorf("the file and what was printed are not one good report: %v", err)
	}
}

// -help lists it, in plain words.
func TestHelpNamesSpeedCheck(t *testing.T) {
	prev := flag.CommandLine
	defer func() { flag.CommandLine = prev }()
	flag.CommandLine = flag.NewFlagSet("keepsake", flag.ContinueOnError)
	var out bytes.Buffer
	flag.CommandLine.SetOutput(&out)
	flag.Bool("speedcheck", false, speedHelp)
	usage()
	for _, want := range []string{"-speedcheck", debugreport.FileName, "no chats, names, file names or paths", "Keepsake must be closed"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("-help does not say %q:\n%s", want, out.String())
		}
	}
}
