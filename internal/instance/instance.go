// Package instance keeps Keepsake to one running copy per settings folder,
// and lets a second launch bring the running copy to the front instead of
// starting another.
//
// Two copies with the same settings folder would both write this
// computer's notebook and search index. The lock is the system's own (a
// named mutex on Windows, a file lock elsewhere), so it is released even
// if Keepsake crashes. Copies with different settings folders (test runs
// with -state) do not affect each other.
//
// The running copy writes its port and a "show" key to a small file in the
// settings folder. A second launch reads it and asks the running copy's
// local server to show itself: bring its window to the front, or open the
// browser tab again. The key only allows that one request; it is separate
// from the page's per-run token.
package instance

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrRunning means another copy of Keepsake is using this settings folder.
var ErrRunning = errors.New("Keepsake is already running")

// FileName is the file in the settings folder that tells a second launch
// how to reach the running copy.
const FileName = "running.json"

// ShowHeader is the request header that carries the show key.
const ShowHeader = "X-Keepsake-Show"

// ShowPath is the local server's address for "show yourself".
const ShowPath = "/api/show"

// Lock is held while Keepsake runs.
type Lock struct {
	dir     string
	release func()
}

// lockPrefix starts the lock's name; the rest comes from the folder.
const lockPrefix = "Keepsake-"

// Acquire takes the lock for the settings folder dir, or returns
// ErrRunning if another copy holds it.
func Acquire(dir string) (*Lock, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	release, err := lock(dir, lockName(dir))
	if err != nil {
		return nil, err
	}
	return &Lock{dir: dir, release: release}, nil
}

// lockName is the same for every spelling of the same folder.
func lockName(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(abs))))
	return lockPrefix + hex.EncodeToString(sum[:16])
}

type running struct {
	PID  int    `json:"pid"`
	Port int    `json:"port"`
	Key  string `json:"key"`
}

// NewKey makes a random show key.
func NewKey() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Publish writes how to reach this copy, readable by this user only.
func (l *Lock) Publish(port int, key string) error {
	b, err := json.Marshal(running{PID: os.Getpid(), Port: port, Key: key})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(l.dir, ".running-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(l.dir, FileName)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// Release removes the file and lets the next launch run.
func (l *Lock) Release() {
	os.Remove(filepath.Join(l.dir, FileName))
	l.release()
}

// Unlock lets the lock go without touching any file: for a lock held only
// to keep other copies out while a folder is renamed, which never
// published anything and whose folder may have a new name by then.
func (l *Lock) Unlock() { l.release() }

// Show asks the copy running with settings folder dir to show itself. The
// running copy may still be starting, so it tries for up to wait.
func Show(dir string, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	client := &http.Client{Timeout: 3 * time.Second}
	for {
		err := showOnce(client, dir)
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func showOnce(client *http.Client, dir string) error {
	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		return err
	}
	var r running
	if err := json.Unmarshal(b, &r); err != nil || r.Port <= 0 || r.Port > 65535 || r.Key == "" {
		return errors.New("the running copy's details are not readable yet")
	}
	// Windows only lets the program in front hand the front to another;
	// this launch was just started by the user, so it may.
	allowForeground(r.PID)
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(r.Port)+ShowPath, nil)
	if err != nil {
		return err
	}
	req.Header.Set(ShowHeader, r.Key)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("the running copy answered %s", resp.Status)
	}
	return nil
}
