package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/pickfolder"
	"keepsake/internal/places"
)

// readJSON decodes a small JSON request body. Only JSON is accepted, so a
// plain HTML form on another site could not post here even if it somehow
// had the session cookie.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	return readJSONUpTo(w, r, v, 8192)
}

// maxTicks is the most a request with ticked lists may hold: a row's ref
// each, for every avatar and folder of every chat folder picked (v0.99.3).
const maxTicks = 1 << 20

func readJSONUpTo(w http.ResponseWriter, r *http.Request, v any, most int64) bool {
	if r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "bad request", http.StatusUnsupportedMediaType)
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, most)).Decode(v); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

// failPlain reports a mistake the user can fix (a wrong folder, a busy
// app) as a 400 with a plain message.
func failPlain(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	if errors.Is(err, app.ErrBusy) {
		code = http.StatusConflict
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	v, err := s.app.Settings()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) setPrefs(w http.ResponseWriter, r *http.Request) {
	var p app.Prefs
	if !readJSON(w, r, &p) {
		return
	}
	if err := s.app.SetPrefs(p); err != nil {
		failPlain(w, err)
		return
	}
	if s.OnLook != nil {
		s.OnLook(s.app.Config().Settings.Look())
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// setTab remembers the Settings tab in use.
func (s *Server) setTab(w http.ResponseWriter, r *http.Request) {
	var req struct{ Tab string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.app.SetTab(req.Tab); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// pageState returns what the Search page remembers between runs (v0.18.0).
func (s *Server) pageState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.app.Page())
}

// setPage remembers whether the search filters are opened out, the
// notices the bell has shown, whether Travel's Pinned group is folded and
// which Settings sections are open (v0.23.3). Any of them can be left out.
func (s *Server) setPage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FiltersOpen  *bool     `json:"filtersOpen"`
		NoticesSeen  *[]string `json:"noticesSeen"`
		PinnedFolded *bool     `json:"travelPinnedFolded"`
		SettingsOpen *[]string `json:"settingsOpen"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.SettingsOpen != nil {
		if err := s.app.SetSettingsOpen(*req.SettingsOpen); err != nil {
			failPlain(w, err)
			return
		}
	}
	if req.PinnedFolded != nil {
		if err := s.app.SetPinnedFolded(*req.PinnedFolded); err != nil {
			failPlain(w, err)
			return
		}
	}
	if req.FiltersOpen != nil {
		if err := s.app.SetFiltersOpen(*req.FiltersOpen); err != nil {
			failPlain(w, err)
			return
		}
	}
	if req.NoticesSeen != nil {
		if err := s.app.SetNoticesSeen(*req.NoticesSeen); err != nil {
			failPlain(w, err)
			return
		}
	}
	writeJSON(w, s.app.Page())
}

// setSearchMode keeps the choice between searching while typing and when
// Enter is pressed (v1.2.7).
func (s *Server) setSearchMode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.app.SetSearchMode(req.Mode); err != nil {
		failPlain(w, err)
		return
	}
	st, err := s.app.Status()
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, st.Search)
}

// setLogs adds or removes a chat log folder.
func (s *Server) setLogs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action, Path string
		// Deep: added with Find my chat logs myself, so read with its
		// subfolders (v0.22.1). Settings' typed Add folder reads flat.
		Deep bool
		// Ref and On tick or untick one folder of a folder read with
		// its subfolders (v0.22.2, action "folder").
		Ref string
		On  bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	var avatars int
	var err error
	switch req.Action {
	case "add":
		avatars, err = s.app.AddLogFolder(req.Path, req.Deep)
	case "remove":
		err = s.app.RemoveLogFolder(req.Path)
	case "folder":
		var res app.PickAdded
		if res, err = s.app.SetFolder(req.Path, req.Ref, req.On); err == nil {
			writeJSON(w, res)
			return
		}
	default:
		err = errors.New("unknown action")
	}
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "avatars": avatars})
}

// folders lists the folders inside one folder, for the folder picker. It
// shows folder names only, never files.
func (s *Server) folders(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	out := map[string]any{"shortcuts": places.Shortcuts()}
	if path != "" {
		l, err := places.List(path)
		if err != nil {
			failPlain(w, errors.New("that folder cannot be opened"))
			return
		}
		out["listing"] = l
		out["cloud"], _ = places.Cloud(l.Path)
	}
	writeJSON(w, out)
}

// pickTitles are the system folder window's titles, by what the folder is
// for. The page names the purpose; it never sends a title.
var pickTitles = map[string]string{
	"log":      "Choose a Firestorm chat log folder",
	"data":     "Choose a new folder for your Keepsake archive",
	"index":    "Choose a new folder for the search index",
	"identity": "Choose a new folder for the computer ID",
	"backup":   "Choose a folder for your Keepsake backups",
	// Travel (v0.19.0): only ever read.
	"firestorm": "Choose Firestorm's own folder (for Travel)",
	// Import chats (v0.20.0): only ever read.
	"import": "Choose a folder of chat logs to import",
	// Find my chat logs myself (v0.21.2): only ever read.
	"manual": "Choose the folder where your viewer saves chat logs",
	// The viewer picker (v0.22.2): only ever read.
	"vp-path": "Choose the folder where your viewer saves chat logs",
	// The first-run guide (v0.21.1).
	"welcome-archive-path": "Choose a folder for your Keepsake archive",
	"parcel-path":          "Choose the drop-off folder for your parcels",
	"welcome-backup-path":  "Choose a folder for your Keepsake backups",
	"welcome-parcel-path":  "Choose the drop-off folder for your parcels",
}

// pickFolder opens the operating system's own folder window, starting at
// the folder the page has in its box, and answers with the folder chosen.
// The request waits while the window is open. It answers "cancelled" when
// the window was closed without a choice, and "unavailable" when no system
// window could be opened, so the page can use its own folder list.
func (s *Server) pickFolder(w http.ResponseWriter, r *http.Request) {
	var req struct{ Purpose, Start string }
	if !readJSON(w, r, &req) {
		return
	}
	title, ok := pickTitles[req.Purpose]
	if !ok {
		failPlain(w, errors.New("unknown folder"))
		return
	}
	path, err := s.pick(title, req.Start)
	switch {
	case err == nil:
		writeJSON(w, map[string]string{"path": path})
	case errors.Is(err, pickfolder.ErrCancelled):
		writeJSON(w, map[string]bool{"cancelled": true})
	case errors.Is(err, pickfolder.ErrBusy):
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
	default:
		writeJSON(w, map[string]any{"unavailable": true, "reason": err.Error()})
	}
}

// move starts moving one of Keepsake's folders. When the new place is in a
// cloud-synced folder where it should not be, it answers with the warning
// and moves nothing until the page asks again with allowCloud.
func (s *Server) move(w http.ResponseWriter, r *http.Request) {
	var req struct {
		What, To   string
		AllowCloud bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	// A move pressed during an automatic update waits for it to end (a few
	// seconds at most, normally) instead of being refused as busy.
	release := s.app.WaitForAuto(r.Context())
	defer release()
	err := s.app.StartMove(req.What, req.To, req.AllowCloud)
	var ce *app.CloudError
	if errors.As(err, &ce) {
		writeJSON(w, map[string]any{"started": false, "cloud": ce.Service, "warning": ce.Error()})
		return
	}
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"started": true})
}

// rebuild throws the search index away and builds it again from the
// archive, as the -rebuild option does. One that an older reader filled is
// kept until the new one is ready (v1.2.10).
func (s *Server) rebuild(w http.ResponseWriter, r *http.Request) {
	release := s.app.WaitForAuto(r.Context()) // as for a move
	defer release()
	start := s.app.StartRebuild
	if s.app.Index().Older {
		start = s.app.StartReindex
	}
	if err := start(); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"started": true})
}

// askIndex is the question about a search index that another version made,
// or the rebuild after it; null when there is none. The page asks it before
// anything else, so it never waits for the index.
func (s *Server) askIndex(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"index": s.app.AskIndex()})
}

// answerIndex is the user's answer: "rebuild" or "later". Cancel is the
// same as for every job, /api/stop.
func (s *Server) answerIndex(w http.ResponseWriter, r *http.Request) {
	var req struct{ Do string }
	if !readJSON(w, r, &req) {
		return
	}
	err := errors.New("unknown answer")
	switch req.Do {
	case "rebuild":
		err = s.app.StartReindex()
	case "later":
		err = s.app.KeepOldIndex()
	}
	if err != nil {
		failPlain(w, err)
		return
	}
	s.askIndex(w, r)
}

// revealFolder shows one of Keepsake's folders in Finder or Explorer. The
// page names the folder by key; the path always comes from the app.
// Key "chat" is Show me this folder (v0.22.4): a chat log folder by its
// ref, only one Keepsake knows. One not there now answers gone, so the
// page can say so kindly; nothing is written, moved or deleted.
func (s *Server) revealFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string
		N   int
		Ref string
	}
	if !readJSON(w, r, &req) {
		return
	}
	var path string
	var ok bool
	if req.Key == "chat" {
		var gone bool
		path, gone, ok = s.app.ChatFolder(req.Ref)
		if !ok {
			log.Printf("show folder: refused 1 unknown folder")
			failPlain(w, errors.New("unknown folder"))
			return
		}
		if gone {
			log.Printf("show folder: 1 folder not there now")
			writeJSON(w, map[string]bool{"ok": false, "gone": true})
			return
		}
	} else if req.Key == "oldcopy" {
		// An old copy of the archive (v0.23.6), by its record's id.
		path, ok = s.app.OldCopyFolder(req.Ref)
	} else {
		path, ok = s.app.Folder(req.Key, req.N)
	}
	if !ok {
		failPlain(w, errors.New("unknown folder"))
		return
	}
	if err := openFolder(path); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// check starts Check Archive Health, which only reads the archive.
func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	release := s.app.WaitForAuto(r.Context()) // as for a move
	defer release()
	if err := s.app.StartCheck(); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"started": true})
}

// backup starts a backup into the chosen backup folder.
func (s *Server) backup(w http.ResponseWriter, r *http.Request) {
	release := s.app.WaitForAuto(r.Context()) // as for a move
	defer release()
	if err := s.app.StartBackup(false); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"started": true})
}

// backupFolder chooses the backup folder. A folder in a cloud-synced
// folder gets the warning first, and is only saved when the page asks
// again with allowCloud.
func (s *Server) backupFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path       string
		AllowCloud bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	path, err := s.app.SetBackupFolder(req.Path, req.AllowCloud)
	var ce *app.CloudError
	if errors.As(err, &ce) {
		writeJSON(w, map[string]any{"saved": false, "cloud": ce.Service, "warning": ce.Error()})
		return
	}
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]any{"saved": true, "path": path})
}

// backupEvery chooses how often to back up by itself.
func (s *Server) backupEvery(w http.ResponseWriter, r *http.Request) {
	var req struct{ Every string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.app.SetBackupEvery(req.Every); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// parcelFolder chooses the drop-off folder of the parcel drop (v1.2.0), or
// with no path turns it off. A folder in a cloud-synced folder gets the
// warning first, and is only saved when the page asks again with
// allowCloud. Once saved, the first parcel is dropped off.
func (s *Server) parcelFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path            string
		AllowCloud, Off bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Off {
		if err := s.app.StopParcels(); err != nil {
			failPlain(w, err)
			return
		}
		writeJSON(w, map[string]bool{"saved": true})
		return
	}
	path, err := s.app.SetParcelFolder(req.Path, req.AllowCloud)
	var ce *app.CloudError
	if errors.As(err, &ce) {
		writeJSON(w, map[string]any{"saved": false, "cloud": ce.Service, "warning": ce.Error()})
		return
	}
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]any{"saved": true, "path": path, "started": s.syncNow(r) == nil})
}

func (s *Server) syncNow(r *http.Request) error {
	release := s.app.WaitForAuto(r.Context()) // as for a move
	defer release()
	return s.app.SyncNow()
}

// parcelSync is Sync now.
func (s *Server) parcelSync(w http.ResponseWriter, r *http.Request) {
	if err := s.syncNow(r); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"started": true})
}

// parcelAnswer is the user's answer about another computer: pick up from it
// or not. After a yes its parcel is picked up at once.
func (s *Server) parcelAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID  string
		Yes bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.app.AnswerParcel(req.ID, req.Yes); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true, "started": req.Yes && s.syncNow(r) == nil})
}

// closingWait is how long a question about closing waits for an answer
// before the page asks again.
var closingWait = 25 * time.Second

// closingState answers when Keepsake starts closing, and at each step of the
// drop-off then, so the page can show the splash the moment it is needed.
// n is the state the page has.
func (s *Server) closingState(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	ctx, stop := context.WithTimeout(r.Context(), closingWait)
	defer stop()
	go func() {
		select {
		case <-s.end:
			stop()
		case <-ctx.Done():
		}
	}()
	writeJSON(w, s.app.Closing(ctx, n))
}

// closingSkip is Skip for now.
func (s *Server) closingSkip(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"ok": true})
	go s.app.SkipParcel()
}

// tidyPreview says what Tidy archive would do now. It only reads.
func (s *Server) tidyPreview(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.app.PreviewTidy())
}

// tidy starts Tidy archive, with the user's answers to the preview's
// warnings.
func (s *Server) tidy(w http.ResponseWriter, r *http.Request) {
	var ask app.TidyAsk
	if !readJSON(w, r, &ask) {
		return
	}
	release := s.app.WaitForAuto(r.Context()) // as for a move
	defer release()
	if err := s.app.StartTidy(ask); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"started": true})
}

// resetPreview says exactly what one level of Delete all data would delete
// now. It only reads.
func (s *Server) resetPreview(w http.ResponseWriter, r *http.Request) {
	v, err := s.app.PreviewReset(r.URL.Query().Get("level"))
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, v)
}

// reset starts one level of Delete all data. The word the user typed is
// checked again by the app: nothing but the typed word unlocks it.
func (s *Server) reset(w http.ResponseWriter, r *http.Request) {
	var req struct{ Level, Word string }
	if !readJSON(w, r, &req) {
		return
	}
	release := s.app.WaitForAuto(r.Context()) // as for a move
	defer release()
	if err := s.app.StartReset(req.Level, req.Word); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"started": true})
}

// importPreview says what importing a folder would add (v0.20.0). It
// only reads the folder and the search index.
func (s *Server) importPreview(w http.ResponseWriter, r *http.Request) {
	var req struct{ Path, Look string }
	if !readJSON(w, r, &req) {
		return
	}
	report, done := s.app.WatchLook(req.Look)
	defer done()
	v, err := s.app.PreviewImport(r.Context(), req.Path, report)
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, v)
}

// importRun starts importing a folder's new lines (v0.20.0). Its progress
// and result are in /api/status, like Tidy archive's.
func (s *Server) importRun(w http.ResponseWriter, r *http.Request) {
	var req struct{ Path string }
	if !readJSON(w, r, &req) {
		return
	}
	release := s.app.WaitForAuto(r.Context()) // as for a move
	defer release()
	if err := s.app.StartImport(req.Path); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"started": true})
}

// avatars is Settings, Avatars (v0.21.0): every avatar Keepsake knows on
// this computer, with its chat files, newest chat and whether it is used.
func (s *Server) avatars(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.app.Avatars())
}

// useAvatar turns one avatar on or off (Settings' switch), or answers the
// bell's "Found chats from another avatar of yours" (via "bell" for Use it, "notnow" for
// Not now). Turning one on reads it in at once.
func (s *Server) useAvatar(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		On   bool   `json:"on"`
		Via  string `json:"via"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	res, err := s.app.UseAvatar(req.Name, req.On, req.Via, time.Now())
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, res)
}

// warnNearby turns one avatar's nearby chat warning off or on again.
func (s *Server) warnNearby(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		On   bool   `json:"on"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.app.WarnNearby(req.Name, req.On); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// parcelsAsked notes that the question about the parcel drop was answered.
func (s *Server) parcelsAsked(w http.ResponseWriter, r *http.Request) {
	if err := s.app.ParcelsAsked(); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// undoAvatar undoes or redoes one avatar switch from Change History.
func (s *Server) undoAvatar(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   int  `json:"id"`
		Redo bool `json:"redo"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	res, err := s.app.UndoAvatar(req.ID, req.Redo, time.Now())
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, res)
}

// labelAvatar is Name this account (v0.21.2): the user's own name for an
// account named with a key (Aurora's), or with an empty label the default
// back. It is a label only: no folder or chat file is touched. The page
// names the account by its name or its ref (viewers.Ref).
func (s *Server) labelAvatar(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ref   string `json:"ref"`
		Label string `json:"label"`
		Via   string `json:"via"` // where it was named (v0.23.1): "bell", "chip", "profile" (v1.2.3) or "" (Settings)
	}
	if !readJSON(w, r, &req) {
		return
	}
	via := req.Via
	if via != "bell" && via != "chip" && via != "profile" {
		via = ""
	}
	res, err := s.app.SetAvatarLabel(req.Ref, req.Label, via, time.Now())
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, res)
}

// undoLabel undoes or redoes an account's name from Change History
// (v0.23.1).
func (s *Server) undoLabel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   int  `json:"id"`
		Redo bool `json:"redo"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	res, err := s.app.UndoLabel(req.ID, req.Redo, time.Now())
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, res)
}

// logFolderPreview is Find my chat logs myself's look first (v0.21.2): it
// reads the folder and says what it holds. Nothing is added or written;
// the page adds the folder with /api/settings/logs only when the user
// confirms.
func (s *Server) logFolderPreview(w http.ResponseWriter, r *http.Request) {
	var req struct{ Path, Look string }
	if !readJSON(w, r, &req) {
		return
	}
	report, done := s.app.WatchLook(req.Look)
	defer done()
	v, err := s.app.PreviewLogFolder(r.Context(), req.Path, report)
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, v)
}

// looking says how far a folder being read has got (v0.99.3): chat files
// read so far and how many there are, real counts, for the look the page
// named. Zeros before the files are listed and once it is over.
func (s *Server) looking(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.app.Looking(r.URL.Query().Get("id")))
}

// hideNotice puts away the box about the Downloads folder, or "All your
// chats are in", for the rest of this run (v0.99.3). Nothing is saved.
func (s *Server) hideNotice(w http.ResponseWriter, r *http.Request) {
	var req struct{ What string }
	if !readJSON(w, r, &req) {
		return
	}
	if !s.app.HideNotice(req.What) {
		failPlain(w, errors.New("unknown notice"))
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// pickerViewers is the viewer picker's first screen (v0.22.2): the four
// rows, always, with what was found in the usual places (labels and
// counts only). ?look=1 looks again first.
func (s *Server) pickerViewers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.app.PickerViewers(r.URL.Query().Get("look") == "1"))
}

// pickerLook is one step's ticked list: the viewer's usual place, or a
// folder the user chose. It reads folder listings only.
func (s *Server) pickerLook(w http.ResponseWriter, r *http.Request) {
	var req struct{ Viewer, Path string }
	if !readJSON(w, r, &req) {
		return
	}
	st, err := s.app.PickerLook(req.Viewer, req.Path)
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, st)
}

// pickerAdd is "Add the ticked ones" outside the first-run guide.
func (s *Server) pickerAdd(w http.ResponseWriter, r *http.Request) {
	var req app.PickChoice
	if !readJSONUpTo(w, r, &req, maxTicks) {
		return
	}
	res, err := s.app.PickerAdd(req)
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, res)
}

// pickerNotNow is the bell's Not now for "Found a new chat folder": the
// new folders in that chat log folder stay unread and are not asked
// about again.
func (s *Server) pickerNotNow(w http.ResponseWriter, r *http.Request) {
	var req struct{ Root int }
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.app.NotNowFolders(req.Root); err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// viewers answers what viewer folders were found and which are confirmed
// (v0.21.1). ?look=1 looks again first (Settings' Look for viewers
// again). Only names, counts and dates are read, never a chat.
func (s *Server) viewers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.app.Viewers(r.URL.Query().Get("look") == "1"))
}

// viewerAnswer answers the bell's "Found a new viewer folder" (v0.21.1):
// action "add" (Add it) adds it like Settings, Chat log folders (Aurora's
// too since v0.21.2); "seen" remembers it without adding. The page names
// the viewer by its id, never by a path.
func (s *Server) viewerAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     string `json:"id"`
		Action string `json:"action"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	switch req.Action {
	case "add":
		res, err := s.app.AddViewer(req.ID)
		if err != nil {
			failPlain(w, err)
			return
		}
		writeJSON(w, res)
	case "seen":
		if err := s.app.SeenViewer(req.ID); err != nil {
			failPlain(w, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	default:
		failPlain(w, errors.New("unknown action"))
	}
}

// welcome answers whether the first-run guide is open, with the current
// choices to fill it with (v0.21.1).
func (s *Server) welcome(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.app.Welcome())
}

// welcomeAct opens the guide again ("open": Settings' Run setup again),
// closes one opened again ("close"), or looks at a folder picked for the
// archive ("folder") or the parcel drop ("parcels"): only read, nothing made.
func (s *Server) welcomeAct(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
		Path   string `json:"path"`
		// The guide's archive and backup folders so far, for "parcels".
		DataDir   string `json:"dataDir"`
		BackupDir string `json:"backupDir"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	switch req.Action {
	case "open":
		s.app.OpenWelcome()
		writeJSON(w, s.app.Welcome())
	case "close":
		if err := s.app.CloseWelcome(); err != nil {
			failPlain(w, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	case "look":
		res, err := s.app.LookInFolder(req.Path)
		if err != nil {
			failPlain(w, err)
			return
		}
		writeJSON(w, res)
	case "folder":
		res, err := s.app.CheckArchiveFolder(req.Path)
		if err != nil {
			failPlain(w, err)
			return
		}
		writeJSON(w, res)
	case "parcels":
		res, err := s.app.CheckParcelFolder(req.Path, req.DataDir, req.BackupDir)
		if err != nil {
			failPlain(w, err)
			return
		}
		writeJSON(w, res)
	case "cloud":
		// Is the backup folder typed or picked in a cloud folder? By its
		// path only (v0.99.14).
		svc, _ := places.Cloud(req.Path)
		writeJSON(w, map[string]string{"cloud": svc})
	default:
		failPlain(w, errors.New("unknown action"))
	}
}

// welcomeStart is the guide's Start: it saves the choices, makes the
// avatar list and builds the first archive. An archive folder that already
// holds an archive is answered with existing, so the page can ask "Use
// it?" first.
func (s *Server) welcomeStart(w http.ResponseWriter, r *http.Request) {
	var req app.SetupChoices
	if !readJSONUpTo(w, r, &req, maxTicks) {
		return
	}
	res, err := s.app.FinishSetup(req)
	if errors.Is(err, app.ErrExistingArchive) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "existing": true})
		return
	}
	if err != nil {
		failPlain(w, err)
		return
	}
	writeJSON(w, res)
}
