package server

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/brand"
	"keepsake/internal/export"
	"keepsake/internal/profiles"
	"keepsake/internal/query"
	"keepsake/internal/travel"
	"keepsake/internal/version"
)

// The Travel tab (v0.19.0). Reading it reads Firestorm's teleport files
// (only ever read) and adds what is new to travel.json; everything else it
// reads is Keepsake's own. Saves go to travel.json and the pictures
// folder only.

// travelFilter reads the Trips list's filters from the address.
func travelFilter(r *http.Request) travel.Filter {
	q := r.URL.Query()
	return travel.Filter{Text: q.Get("q"), Since: q.Get("since"), Until: q.Get("until"),
		Pinned: q.Get("pinned") == "1", Hidden: q.Get("hidden")}
}

// travelList is one page of the Trips list.
func (s *Server) travelList(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	q := r.URL.Query()
	v, err := s.app.Travel(app.TravelQuery{Avatar: q.Get("avatar"), Filter: travelFilter(r),
		Offset: intParam(r, "offset", 0, 0, 1<<30), Limit: intParam(r, "limit", 100, 0, app.MaxTravelPage),
		Now: time.Now(), PinnedAll: q.Get("pinnedAll") == "1"})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"travel": v, "ms": time.Since(start).Milliseconds()})
}

// travelStats is the Stats view.
func (s *Server) travelStats(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	q := r.URL.Query()
	st, since, err := s.app.TravelStats(q.Get("avatar"), q.Get("since"), q.Get("until"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"stats": st, "since": since, "ms": time.Since(start).Milliseconds()})
}

// travelSuggest is what the Edit dialog offers: tags and friends' names.
func (s *Server) travelSuggest(w http.ResponseWriter, r *http.Request) {
	v, err := s.app.TravelSuggestions()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

// maxTripBody is the largest Edit dialog save: notes up to 4,000
// characters (each perhaps 4 bytes, escaped) plus the rest.
const maxTripBody = 64 << 10

// travelSave is the Edit dialog's Save.
func (s *Server) travelSave(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "bad request", http.StatusUnsupportedMediaType)
		return
	}
	var e app.TripEdit
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTripBody)).Decode(&e); err != nil {
		failPlain(w, &query.Error{Msg: "That is too long to save. Nothing was saved, and your text is still in the box."})
		return
	}
	added, err := s.app.SaveTrip(e, time.Now())
	if err != nil {
		failTrip(w, err)
		return
	}
	writeJSON(w, map[string]any{"added": added})
}

// failTrip reports a refused trip save in plain words.
func failTrip(w http.ResponseWriter, err error) {
	var locked travel.ErrLocked
	if errors.As(err, &locked) {
		failPlain(w, err)
		return
	}
	fail(w, err)
}

// travelPicture keeps a trip-sized copy of the picture file the page
// sends (its bytes are the request's body) and adds it to the trip. The
// user's own file is never touched.
func (s *Server) travelPicture(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		http.Error(w, "bad request", http.StatusUnsupportedMediaType)
		return
	}
	if r.ContentLength > profiles.MaxSource {
		failPlain(w, profiles.ErrTooBig)
		return
	}
	src, err := io.ReadAll(http.MaxBytesReader(w, r.Body, profiles.MaxSource))
	if err != nil {
		failPlain(w, profiles.ErrTooBig)
		return
	}
	added, err := s.app.AddTripPicture(r.URL.Query().Get("key"), src, time.Now())
	if err != nil {
		failTrip(w, err)
		return
	}
	writeJSON(w, map[string]any{"added": added})
}

// travelAct is a row's Pin or Hide, Remove picture, or Undo or Redo from
// Change History.
func (s *Server) travelAct(w http.ResponseWriter, r *http.Request) {
	var m struct {
		Action  string `json:"action"` // pin, unpin, hide, unhide, removepicture, with, notwith, undo, redo
		Key     string `json:"key"`
		Picture string `json:"picture"`
		Person  string `json:"person"` // with, notwith
		ID      int    `json:"id"`
	}
	if !readJSON(w, r, &m) {
		return
	}
	var added []travel.Entry
	var err error
	now := time.Now()
	switch m.Action {
	case "pin", "unpin":
		added, err = s.app.SaveTripFlag(m.Key, travel.KindPin, m.Action == "pin", now)
	case "hide", "unhide":
		added, err = s.app.SaveTripFlag(m.Key, travel.KindHide, m.Action == "hide", now)
	case "removepicture":
		added, err = s.app.RemoveTripPicture(m.Key, m.Picture, now)
	case "with":
		added, err = s.app.AcceptGuess(m.Key, m.Person, now)
	case "notwith":
		added, err = s.app.DismissGuess(m.Key, m.Person, now)
	case "undo", "redo":
		added, err = s.app.UndoTravel(m.ID, m.Action == "redo", now)
	default:
		err = &query.Error{Msg: "Unknown action."}
	}
	if err != nil {
		failTrip(w, err)
		return
	}
	writeJSON(w, map[string]any{"added": added})
}

// travelAround finds the chat line nearest a trip's time, for "Chats
// around then". none is true when no chat was saved around that time.
func (s *Server) travelAround(w http.ResponseWriter, r *http.Request) {
	l, ok, err := s.app.AroundTrip(r.URL.Query().Get("key"))
	if err != nil {
		fail(w, err)
		return
	}
	if !ok {
		writeJSON(w, map[string]any{"none": true})
		return
	}
	writeJSON(w, map[string]any{"line": l})
}

// travelNearby lists who spoke in nearby chat during a trip's stay ("also
// nearby", guessing using logs). chat is false when no nearby chat was
// saved for that time at all.
func (s *Server) travelNearby(w http.ResponseWriter, r *http.Request) {
	g, chat, err := s.app.NearbyGuesses(r.URL.Query().Get("key"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"nearby": g, "chat": chat})
}

// travelNearbyChat is a stay's nearby chat for "Show nearby chat"
// (v0.24.0): the lines from a few minutes before the arrival to a few
// minutes after the stay, at most a few hundred, with the user's own
// lines and the people of the first two groups marked. It only reads.
func (s *Server) travelNearbyChat(w http.ResponseWriter, r *http.Request) {
	c, err := s.app.NearbyChatOf(r.URL.Query().Get("key"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, c)
}

// setFirestorm chooses Firestorm's own folder for Travel ("" for the
// default).
func (s *Server) setFirestorm(w http.ResponseWriter, r *http.Request) {
	var req struct{ Path string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.app.SetFirestormFolder(strings.TrimSpace(req.Path)); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// travelExport saves the Trips list (as filtered, or only the pinned
// trips) as a file. count=1 answers how many trips it holds instead, as
// the Export window asks. It only reads.
//
// Query parameters: scope (shown | pinned | all), format (md | csv |
// html), names (full | initials), look (html), avatar and the Trips
// list's filters (q, since, until, pinned, hidden).
func (s *Server) travelExport(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	q := r.URL.Query()
	format := q.Get("format")
	if format == "" {
		format = export.Markdown
	}
	if !export.Valid(format) {
		fail(w, &query.Error{Msg: "Unknown file type."})
		return
	}
	initials := false
	switch q.Get("names") {
	case "", "full":
	case "initials":
		initials = true
	default:
		fail(w, &query.Error{Msg: "Unknown names choice."})
		return
	}
	look := q.Get("look")
	if !export.ValidLook(look) {
		fail(w, &query.Error{Msg: "Unknown look."})
		return
	}
	f := travelFilter(r)
	what := "The trips shown"
	switch q.Get("scope") {
	case "", "shown":
	case "pinned":
		f.Pinned, what = true, "Pinned trips"
	case "all":
		f, what = travel.Filter{}, "Every trip"
	default:
		fail(w, &query.Error{Msg: "Unknown export."})
		return
	}
	avatar := q.Get("avatar")
	trips, err := s.app.TravelExport(avatar, f)
	if err != nil {
		fail(w, err)
		return
	}
	title := "Travel"
	if avatar != "" && !initials {
		title = "Travel of " + avatar
	}
	shortName := brand.Get().ShortName
	today := time.Now().Format("2006-01-02")
	file := export.FileName(shortName, title, today, format)
	if q.Get("count") == "1" {
		writeJSON(w, map[string]any{"lines": len(trips), "file": file, "ms": time.Since(start).Milliseconds()})
		return
	}
	avatars := map[string]bool{}
	rows := make([]export.Trip, len(trips))
	var names []string
	for i, t := range trips {
		avatars[t.Avatar] = true
		row := export.Trip{Day: t.Day, Time: t.Time, Avatar: t.Avatar, Name: t.Details.Name, Parcel: t.Parcel, Region: t.Region,
			Position: strconv.Itoa(t.Pos[0]) + ", " + strconv.Itoa(t.Pos[1]) + ", " + strconv.Itoa(t.Pos[2]),
			Tags:     t.Details.Tags, With: t.Details.With, Notes: t.Details.Notes, Pinned: t.Pinned, Pictures: len(t.Pictures), Link: t.Link}
		for _, g := range t.Guess {
			row.Guessed = append(row.Guessed, g.Name)
		}
		if t.From != nil {
			row.From = t.From.Region
		}
		if t.StaySec >= 0 {
			row.Stay = stayWords(t.StaySec)
		}
		rows[i] = row
		names = append(append(append(names, t.Avatar), t.Details.With...), row.Guessed...)
	}
	o := export.TripOptions{Format: format, Product: shortName, Version: version.Version, Title: title, What: what,
		Today: today, Look: look, Avatars: len(avatars) > 1}
	if initials {
		o.Names = export.NewNames(names)
	}
	h := w.Header()
	h.Set("Content-Type", export.ContentType(format))
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file}))
	if err := export.WriteTrips(w, o, rows); err != nil {
		log.Printf("export: trips stopped, %s, %d ms", exportWords[format], time.Since(start).Milliseconds())
		return
	}
	// Counts and time only: never places or names.
	log.Printf("export: %d trips, %s, %d ms", len(rows), exportWords[format], time.Since(start).Milliseconds())
}

// stayWords is an approximate stay in words.
func stayWords(sec int) string {
	m := (sec + 30) / 60
	switch {
	case m < 1:
		return "about a moment"
	case m < 60:
		return "about " + strconv.Itoa(m) + " min"
	case m < 48*60:
		h, mm := m/60, m%60
		if mm == 0 {
			return "about " + strconv.Itoa(h) + " h"
		}
		return "about " + strconv.Itoa(h) + " h " + strconv.Itoa(mm) + " min"
	}
	return "about " + strconv.Itoa(m/(24*60)) + " days"
}
