package server

import (
	"errors"
	"net/http"

	"keepsake/internal/appcheck"
)

// appCheck is Settings' App updates section (v0.99.9). Showing it never
// goes online.
func (s *Server) appCheck(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.app.AppCheck()) }

// appCheckAct is its button, its switch and the release page's button.
func (s *Server) appCheckAct(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"` // "check", "on", "off" or "open"
	}
	if !readJSON(w, r, &req) {
		return
	}
	var err error
	switch req.Action {
	case "check":
		if _, err = s.app.CheckApp(r.Context()); r.Context().Err() != nil {
			return // the page is gone
		}
	case "on", "off":
		err = s.app.SetAppCheckAuto(req.Action == "on")
	case "open":
		// Always the one address made here, never one the page or GitHub
		// sent.
		err = s.openPage(appcheck.Page())
	default:
		err = errors.New("unknown action")
	}
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, s.app.AppCheck())
}
