package server

import (
	"errors"
	"net/http"

	"keepsake/internal/pickfolder"
)

// showFile is how Show in folder shows the debug report; a test puts its
// own in, so no window opens.
var showFile = revealFile

// SwapShowFile puts f in its place for the self-test; the returned func
// puts it back.
func SwapShowFile(f func(string) error) func() {
	prev := showFile
	showFile = f
	return func() { showFile = prev }
}

// debug is the debug report in Settings, About (v1.2.4): the one being
// made, or the last one of this run.
func (s *Server) debug(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.app.Debug()) }

// debugAct is its buttons. The report's own path is never taken from the
// page; a folder for Save as… comes from the system's folder window here.
func (s *Server) debugAct(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"` // "start", "cancel", "show" or "save"
	}
	if !readJSON(w, r, &req) {
		return
	}
	var err error
	switch req.Action {
	case "start":
		err = s.app.StartDebug()
	case "cancel":
		s.app.CancelDebug()
	case "show":
		var path string
		if path, err = s.app.DebugFile(); err == nil {
			err = showFile(path)
		}
	case "save":
		var dir string
		dir, err = s.pick("Choose a folder for the debug report", "")
		switch {
		case errors.Is(err, pickfolder.ErrCancelled):
			err = nil
		case errors.Is(err, pickfolder.ErrBusy):
		case err != nil:
			err = errors.New("The folder window could not be opened. The report is in the folder shown above: press Show in folder and copy it from there")
		default:
			_, err = s.app.SaveDebug(dir)
		}
	default:
		err = errors.New("unknown action")
	}
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, s.app.Debug())
}
