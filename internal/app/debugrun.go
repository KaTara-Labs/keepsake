package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"keepsake/internal/debugreport"
	"keepsake/internal/places"
	"keepsake/internal/viewers"
)

// Make a debug report, the button in Settings, About (v1.2.4): one press
// makes one report, in the background, and writes it to one file. There is
// no setting and nothing goes on afterwards.
//
// A check for new chats may run at the same time, so a report can be made
// during a long first read. Jobs that move, delete or rebuild something
// wait until the report is done, as it has the index open.

var (
	errDebugBusy    = errors.New("Keepsake is making a debug report. Wait for it to finish, or cancel it in Settings, About")
	errDebugNone    = errors.New("There is no debug report yet. Press Make a debug report first")
	errDebugGone    = errors.New("The debug report is not there any more. Press Make a debug report again")
	errDebugFolder  = errors.New("Choose a folder that is there")
	errDebugPrivate = errors.New("That folder is in your archive or your chat logs, and Keepsake puts nothing else there. Choose another folder")
)

// debugRun is the report being made, or the last one. App.mu guards it.
type debugRun struct {
	running bool
	stop    context.CancelFunc
	view    DebugView
}

// DebugView is the report as the page shows it.
type DebugView struct {
	Running   bool   `json:"running"`
	Stopping  bool   `json:"stopping,omitempty"`
	Step      string `json:"step,omitempty"` // what it is doing, in plain words
	Percent   int    `json:"percent"`
	Cancelled bool   `json:"cancelled,omitempty"`
	Error     string `json:"error,omitempty"`
	Text      string `json:"text,omitempty"`
	Path      string `json:"path,omitempty"` // where it was saved last
}

// Debug is the report being made, or the last one of this run.
func (a *App) Debug() DebugView {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.debug.view
}

// StartDebug starts making a report.
func (a *App) StartDebug() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case a.closing:
		return ErrClosing
	case a.waits():
		return ErrAsk
	case a.debug.running:
		return errDebugBusy
	case a.running && !(a.job == "update" || a.job == "rebuild" || a.job == "check" || a.job == "backup" || a.job == "parcel"):
		return a.busy()
	}
	ctx, stop := context.WithCancel(context.Background())
	m := &debugMaker{ctx: ctx, cfg: a.cfg, comp: a.Computer, live: true, say: a.debugStep,
		facts: debugFacts{open: true, running: a.running, firstRead: a.firstCopy == firstCopyRunning || a.building && a.running,
			checks: append([]checkRun(nil), a.checks...), health: a.lastCheck}}
	a.debug = debugRun{running: true, stop: stop, view: DebugView{Running: true, Step: "Starting"}}
	go func() {
		defer stop()
		text, err := m.make()
		path := ""
		if err == nil {
			path, err = a.writeDebug(a.Config().StateDir, text, true)
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		v := DebugView{Text: text, Path: path, Percent: 100}
		switch {
		case errors.Is(err, context.Canceled):
			v = DebugView{Cancelled: true}
		case errors.Is(err, errDebugPrivate):
			v.Error = "The report is ready below, but it was not saved: your settings folder is inside your archive or chat logs. Press Save as… and choose another folder."
		case err != nil && text != "":
			v.Error = "The report is ready below, but it could not be saved in the settings folder. Press Save as… and choose another folder."
		case err != nil:
			v.Error = "The report could not be made: " + debugKind(err) + "."
		}
		a.debug = debugRun{view: v}
	}()
	return nil
}

func (a *App) debugStep(done, total int, label string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.debug.running {
		a.debug.view.Step, a.debug.view.Percent = label, done*100/max(total, 1)
	}
}

// CancelDebug stops the report being made. Nothing is saved.
func (a *App) CancelDebug() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.debug.running {
		a.debug.view.Stopping = true
		a.debug.stop()
	}
}

// SaveDebug saves the last report in a folder the user picked too. A file
// already there is never written over: the new one gets a number.
func (a *App) SaveDebug(dir string) (DebugView, error) {
	v := a.Debug()
	if v.Text == "" {
		return v, errDebugNone
	}
	path, err := a.writeDebug(dir, v.Text, false)
	if errors.Is(err, errDebugPrivate) || errors.Is(err, errDebugFolder) {
		return v, err
	}
	if err != nil {
		return v, errors.New("The report could not be saved there: " + debugKind(err))
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.debug.running && a.debug.view.Text == v.Text {
		a.debug.view.Path, a.debug.view.Error = path, ""
	}
	return a.debug.view, nil
}

// DebugFile is where the last report was saved, for Show in folder.
func (a *App) DebugFile() (string, error) {
	p := a.Debug().Path
	if p == "" {
		return "", errDebugNone
	}
	if _, err := os.Stat(p); err != nil {
		return "", errDebugGone
	}
	return p, nil
}

func (a *App) writeDebug(dir, text string, replace bool) (string, error) {
	return WriteDebugReport(a.Config(), dir, text, replace)
}

// WriteDebugReport writes the report into dir and says where. It refuses a
// folder inside the archive, a chat log folder or a viewer's folder.
func WriteDebugReport(cfg Config, dir, text string, replace bool) (string, error) {
	if !filepath.IsAbs(dir) || !places.Exists(dir) {
		return "", errDebugFolder
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}
	keep := append([]string{cfg.DataDir, cfg.DefaultFirestormDir, cfg.Settings.FirestormDir}, cfg.LogRoots...)
	for _, v := range viewers.Detect(cfg.ViewerBases) {
		keep = append(keep, v.Folder)
	}
	for _, k := range keep {
		if k != "" && (places.Inside(dir, k) || places.Inside(real(dir), real(k))) {
			return "", errDebugPrivate
		}
	}
	path := filepath.Join(dir, debugreport.FileName)
	if !replace {
		stem := strings.TrimSuffix(debugreport.FileName, ".txt")
		for n := 2; ; n++ {
			if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
				break
			} else if err != nil {
				return "", err
			}
			path = filepath.Join(dir, stem+"-"+strconv.Itoa(n)+".txt")
		}
	}
	tmp, err := os.CreateTemp(dir, ".keepsake-debug-*.tmp")
	if err != nil {
		return "", err
	}
	_, err = tmp.WriteString(text)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return path, nil
}

// WaitDebug waits until no report is being made, for tests and the
// self-test.
func (a *App) WaitDebug(ctx context.Context) DebugView {
	for {
		v := a.Debug()
		if !v.Running || ctx.Err() != nil {
			return v
		}
		time.Sleep(10 * time.Millisecond)
	}
}
