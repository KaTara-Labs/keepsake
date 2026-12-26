package server

import "net/http"

// Clean up (v0.23.6): the small files Tidy archive set aside, and the old
// copies moves of the archive left behind. The page names an old copy by
// its record's id, never by a path; the app works out every folder itself
// and checks everything again inside the job.

// leftovers is what Settings lists: merged-originals and the old copies,
// with their sizes and whether Clean up is available. It only reads.
func (s *Server) leftovers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"setAside": s.app.SetAside(), "oldCopies": s.app.OldCopies()})
}

// cleanSetAside starts the clean-up of merged-originals (a plain confirm
// on the page).
func (s *Server) cleanSetAside(w http.ResponseWriter, r *http.Request) {
	release := s.app.WaitForAuto(r.Context()) // as for a move
	defer release()
	if err := s.app.StartCleanSetAside(); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"started": true})
}

// cleanOldCopy starts the clean-up of one old copy. The word the user
// typed is checked again by the app: nothing but Delete unlocks it.
func (s *Server) cleanOldCopy(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID, Word string }
	if !readJSON(w, r, &req) {
		return
	}
	release := s.app.WaitForAuto(r.Context())
	defer release()
	if err := s.app.StartCleanOldCopy(req.ID, req.Word); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"started": true})
}
