package app

import (
	"errors"
	"log"
	"os"
	"path/filepath"

	"keepsake/internal/places"
	"keepsake/internal/query"
	"keepsake/internal/viewers"
)

// Viewer detection (v0.21.1, see package viewers). Keepsake looks for the
// known viewer folders under the base folder (Roaming AppData on Windows;
// the -viewers option replaces it, for tests). Detection only suggests:
// the folders the user confirms become the usual chat log folders, and a
// viewer folder found later is never read until the user says Add it in
// the bell. Known folders are looked for at launch, at Check for new
// chats and when Settings asks (Look for viewers again), never by the
// automatic timer.
//
// The answers are this computer's own: the folders in Settings, Chat log
// folders are confirmed, and Settings.ViewersSeen holds the ones the user
// already answered (unticked at setup, Add it). Since v0.21.2 Aurora's
// accounts folder is read like Firestorm's (Beta), so the bell offers Add
// it for it too. Log lines say counts only.

// ViewerRow is one viewer folder found, with what the user said about it.
type ViewerRow struct {
	viewers.Viewer
	Confirmed bool `json:"confirmed"` // in the chat log folders (or holding one)
	Seen      bool `json:"seen"`      // answered before: never asked about again
	New       bool `json:"new"`       // found, never answered: the bell asks
}

// GoneFolder is a confirmed chat log folder that is not there any more.
type GoneFolder struct {
	Name string `json:"name"` // the folder's own name, not its path
	ID   string `json:"id"`   // the bell's id
}

// ViewersView is what GET /api/viewers answers: what was found and what
// is confirmed.
type ViewersView struct {
	Viewers   []ViewerRow  `json:"viewers"`
	Found     int          `json:"found"`
	Confirmed int          `json:"confirmed"`
	Looked    bool         `json:"looked"` // there is a place to look in (no -logs run without -viewers)
	Gone      []GoneFolder `json:"gone"`
}

// NewViewer is a new viewer folder for the bell.
type NewViewer struct {
	ID       string `json:"id"` // the viewer's id, sent back with Add it
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Beta     bool   `json:"beta,omitempty"`
	Avatars  int    `json:"avatars"`
	NoticeID string `json:"notice"`
}

// scanViewers looks for the known viewer folders now and keeps what it
// found. It reads folder listings only.
func (a *App) scanViewers() []viewers.Viewer {
	cfg := a.Config()
	vs := viewers.Detect(cfg.ViewerBases)
	a.vwMu.Lock()
	a.vw, a.vwLooked = vs, true
	a.vwMu.Unlock()
	if len(cfg.ViewerBases) > 0 {
		rows := a.viewerRows(cfg, vs)
		confirmed := 0
		for _, r := range rows {
			if r.Confirmed {
				confirmed++
			}
		}
		// Counts only, never a name, key or path.
		log.Printf("viewers: %d found, %d confirmed", len(vs), confirmed)
	}
	return vs
}

// lastViewers is what the last look found; it looks once if it never has.
func (a *App) lastViewers() []viewers.Viewer {
	a.vwMu.Lock()
	vs, looked := a.vw, a.vwLooked
	a.vwMu.Unlock()
	if !looked {
		return a.scanViewers()
	}
	return vs
}

func (a *App) viewerRows(cfg Config, vs []viewers.Viewer) []ViewerRow {
	rows := make([]ViewerRow, 0, len(vs))
	for _, v := range vs {
		r := ViewerRow{Viewer: v}
		for _, root := range cfg.LogRoots {
			if places.Inside(root, v.Folder) || places.Inside(v.Folder, root) {
				r.Confirmed = true
			}
		}
		for _, f := range cfg.Settings.ViewersSeen {
			if same(f, v.Folder) {
				r.Seen = true
			}
		}
		r.New = !r.Confirmed && !r.Seen && !v.Unreadable && v.Supported
		rows = append(rows, r)
	}
	return rows
}

// Viewers is what was found and what is confirmed; rescan looks again
// first (Settings' Look for viewers again).
func (a *App) Viewers(rescan bool) ViewersView {
	vs := a.lastViewers()
	if rescan {
		vs = a.scanViewers()
	}
	cfg := a.Config()
	v := ViewersView{Viewers: a.viewerRows(cfg, vs), Looked: len(cfg.ViewerBases) > 0, Gone: a.goneFolders(cfg)}
	// An account shows the name the user gave it (v0.21.2), or its
	// number (v0.23.1), on a copy: the last look's own list is left as
	// found.
	l := a.labeler()
	for i := range v.Viewers {
		avs := append([]viewers.Avatar(nil), v.Viewers[i].Avatars...)
		for j := range avs {
			if viewers.IsAccount(avs[j].Folder) {
				acct := l.avatar(avs[j].Folder, v.Viewers[i].Kind == viewers.KindAurora)
				acct.Files, acct.Newest = avs[j].Files, avs[j].Newest
				avs[j] = acct
			}
		}
		v.Viewers[i].Avatars = avs
	}
	for _, r := range v.Viewers {
		v.Found++
		if r.Confirmed {
			v.Confirmed++
		}
	}
	return v
}

// newViewers are the viewer folders the bell asks about. None while the
// first-run guide is open: the guide asks itself.
func (a *App) newViewers() []NewViewer {
	a.mu.Lock()
	open := a.welcome
	a.mu.Unlock()
	if open {
		return nil
	}
	a.vwMu.Lock()
	vs, looked := a.vw, a.vwLooked
	a.vwMu.Unlock()
	if !looked {
		return nil
	}
	var out []NewViewer
	for _, r := range a.viewerRows(a.Config(), vs) {
		if r.New {
			out = append(out, NewViewer{ID: r.ID, Name: r.Name, Kind: r.Kind, Beta: r.Beta, Avatars: len(r.Avatars), NoticeID: bellID("viewer-", r.ID)})
		}
	}
	return out
}

// goneFolders are the chat log folders that are not there any more. The
// archive is never touched; the bell says so.
func (a *App) goneFolders(cfg Config) []GoneFolder {
	out := []GoneFolder{}
	for _, root := range cfg.LogRoots {
		if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
			out = append(out, GoneFolder{Name: filepath.Base(root), ID: bellID("folder-gone-", root)})
		}
	}
	return out
}

// ViewerAdded is what Add it did.
type ViewerAdded struct {
	Added   bool `json:"added"`   // the folder joined the chat log folders
	Avatars int  `json:"avatars"` // avatar folders in it (each is asked about in the bell)
	Reading bool `json:"reading"`
}

// AddViewer answers the bell's "Found a new viewer folder: … Add it?".
// The folder joins the chat log folders (as in Settings), and the new
// avatar rules (v0.21.0) apply to its avatars: each one not on the list
// is asked about in the bell, never read by itself. Aurora's accounts
// folder is added the same way (v0.21.2, Beta): each account is one
// avatar. Only a folder the last look found can be added, never a path
// sent by the page.
func (a *App) AddViewer(id string) (ViewerAdded, error) {
	var v *viewers.Viewer
	for _, x := range a.lastViewers() {
		if x.ID == id {
			x := x
			v = &x
		}
	}
	if v == nil {
		return ViewerAdded{}, &query.Error{Msg: "That viewer folder is not there any more. Press Look for viewers again in Settings, Chats."}
	}
	out := ViewerAdded{}
	if v.Supported {
		confirmed := false
		for _, r := range a.viewerRows(a.Config(), []viewers.Viewer{*v}) {
			confirmed = r.Confirmed
		}
		if !confirmed {
			n, err := a.AddLogFolder(v.Folder, false)
			if err != nil {
				return out, err
			}
			out.Added, out.Avatars = true, n
		}
	}
	if err := a.markViewersSeen(v.Folder); err != nil {
		return out, err
	}
	if out.Added {
		// Read now, so the bell can ask about its avatars at once.
		out.Reading = a.StartUpdate(true)
	}
	return out, nil
}

// SeenViewer remembers a viewer folder as answered without adding it.
func (a *App) SeenViewer(id string) error {
	for _, v := range a.lastViewers() {
		if v.ID == id {
			return a.markViewersSeen(v.Folder)
		}
	}
	return &query.Error{Msg: "That viewer folder is not there any more."}
}

// markViewersSeen adds folders to Settings.ViewersSeen.
func (a *App) markViewersSeen(folders ...string) error {
	return a.switchTo(func(c *Config) {
		for _, f := range folders {
			known := false
			for _, s := range c.Settings.ViewersSeen {
				if same(s, f) {
					known = true
				}
			}
			if !known {
				c.Settings.ViewersSeen = append(append([]string(nil), c.Settings.ViewersSeen...), f)
			}
		}
	})
}
