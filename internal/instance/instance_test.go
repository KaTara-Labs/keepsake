package instance

import (
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func TestOneCopyPerFolder(t *testing.T) {
	dir := t.TempDir()
	first, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(dir); !errors.Is(err, ErrRunning) {
		t.Fatalf("second Acquire: %v, want ErrRunning", err)
	}
	// Another spelling of the same folder is the same lock.
	if _, err := Acquire(filepath.Join(dir, ".")); !errors.Is(err, ErrRunning) {
		t.Fatalf("same folder, other spelling: %v, want ErrRunning", err)
	}
	// A different settings folder (a test run with -state) is separate.
	other, err := Acquire(t.TempDir())
	if err != nil {
		t.Fatalf("other folder: %v", err)
	}
	other.Release()
	first.Release()
	again, err := Acquire(dir)
	if err != nil {
		t.Fatalf("after Release: %v", err)
	}
	again.Release()
}

func TestShowReachesRunningCopy(t *testing.T) {
	dir := t.TempDir()
	l, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	shown := make(chan bool, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == ShowPath && r.Header.Get(ShowHeader) == key {
			shown <- true
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.Error(w, "no", http.StatusForbidden)
	})}
	go srv.Serve(ln)
	defer srv.Close()

	// Before the running copy has published its details, Show keeps
	// trying until its time is up.
	if err := Show(dir, 300*time.Millisecond); err == nil {
		t.Fatal("Show worked before the details were published")
	}
	if err := l.Publish(ln.Addr().(*net.TCPAddr).Port, key); err != nil {
		t.Fatal(err)
	}
	if err := Show(dir, 2*time.Second); err != nil {
		t.Fatalf("Show: %v", err)
	}
	select {
	case <-shown:
	case <-time.After(time.Second):
		t.Fatal("the running copy was not asked to show itself")
	}
}

func TestShowRefusedWithWrongKey(t *testing.T) {
	dir := t.TempDir()
	l, err := Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	})}
	go srv.Serve(ln)
	defer srv.Close()
	if err := l.Publish(ln.Addr().(*net.TCPAddr).Port, "some-key"); err != nil {
		t.Fatal(err)
	}
	if err := Show(dir, 200*time.Millisecond); err == nil {
		t.Fatal("Show should report the refusal")
	}
}
