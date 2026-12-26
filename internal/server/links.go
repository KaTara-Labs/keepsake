package server

import (
	"errors"
	"net/http"

	"keepsake/internal/appcheck"
)

// Visit website and Feedback (v0.99.10): Settings' About section opens
// Keepsake's two public pages in the user's own browser. Keepsake itself
// asks neither of them anything. Their addresses are here and nowhere
// else; the page only says which one.

const websitePage = "https://katara-labs.github.io/keepsake/"

// feedbackPage is where GitHub lists the feedback forms
// (.github/ISSUE_TEMPLATE), in the repository the update check looks at,
// so a TEST-ONLY build uses its rehearsal repository here too.
func feedbackPage() string { return "https://github.com/" + appcheck.Repo() + "/issues/new/choose" }

// openLink opens one of the two.
func (s *Server) openLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Page string `json:"page"` // "website" or "feedback"
	}
	if !readJSON(w, r, &req) {
		return
	}
	var address string
	switch req.Page {
	case "website":
		address = websitePage
	case "feedback":
		address = feedbackPage()
	default:
		failPlain(w, errors.New("unknown page"))
		return
	}
	if err := s.openPage(address); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, struct{}{})
}

// openPage opens a fixed address in the user's own browser. If that can't
// be done, the error gives the address to open by hand.
func (s *Server) openPage(address string) error {
	if s.OnOpenPage == nil || s.OnOpenPage(address) != nil {
		return errors.New("Keepsake could not open your browser. The page is at " + address)
	}
	return nil
}
