package server

import (
	"net/http"
	"strings"
	"time"

	"keepsake/internal/region"
)

// Dates and times from anywhere (v0.23.0).

// dates lists the chat log folders whose dates like 03/04/2026 nothing in
// them settles, and the day/month answers, for the bell and Settings >
// Chats.
func (s *Server) dates(w http.ResponseWriter, r *http.Request) {
	v, err := s.app.DateOrders()
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, v)
}

// setDateOrder saves an answer to "Is that 3 April or March 4?": order is
// "dmy", "mdy" or "unsure"; via "bell" or "" (Settings).
func (s *Server) setDateOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder string `json:"folder"`
		Order  string `json:"order"`
		Via    string `json:"via"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	res, err := s.app.SetDateOrder(req.Folder, req.Order, req.Via, time.Now())
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, res)
}

// undoDateOrder undoes or redoes a day/month answer from Change History.
func (s *Server) undoDateOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   int  `json:"id"`
		Redo bool `json:"redo"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	res, err := s.app.UndoDateOrder(req.ID, req.Redo, time.Now())
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, res)
}

// regionAttrs are the <html> element's attributes that tell the page how
// this computer writes dates and times: data-region (a language tag such
// as "en-GB"), data-order ("dmy", "mdy" or "ymd") and data-hour12 ("1" or
// "0"), each only when the computer says. The page formats every date and
// time with them (app.js, REGION), so nobody picks a format.
func regionAttrs() string {
	i := region.Get()
	var b strings.Builder
	if i.Locale != "" {
		b.WriteString(` data-region="` + i.Locale + `"`) // letters, digits and "-" only (region.cleanTag)
	}
	switch i.Order {
	case "dmy", "mdy", "ymd":
		b.WriteString(` data-order="` + string(i.Order) + `"`)
	}
	if i.Hour12Known {
		if i.Hour12 {
			b.WriteString(` data-hour12="1"`)
		} else {
			b.WriteString(` data-hour12="0"`)
		}
	}
	return b.String()
}
