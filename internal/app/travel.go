package app

import (
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
	"keepsake/internal/index"
	"keepsake/internal/profiles"
	"keepsake/internal/query"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
	"keepsake/internal/travel"
	"keepsake/internal/viewers"
)

// The Travel tab (v0.19.0). Each avatar's teleport_history.txt is read
// from Firestorm's own folder (Settings, Chats: "Firestorm's own folder
// (for Travel)"; by default Firestorm's usual folder), or else from the
// avatar's folder in a chat log folder. It is only ever read. What it
// lists is added to travel.json (see package travel), which keeps every
// trip Keepsake has seen even after Firestorm prunes its own list. The
// "from" of a hop comes from nearby chat's "Teleport completed from"
// lines, matched by time, and only when the match is sure.
//
// Logs say counts and times only: never place names, avatar names,
// positions or paths.

// travelCache is what was last read, so opening the tab again reads
// nothing that has not changed.
type travelCache struct {
	files   map[string]travelFile     // avatar -> its file as last read
	origins map[string]originsRead    // avatar -> its chat origin lines as last read
	others  map[string]othersNotebook // another computer's travel.json -> as last read
	offers  map[string]offersRead     // avatar -> its IM teleport offers as last read (v0.19.1)
	guesses map[string]guessesMade    // avatar -> its "With" guesses as last worked out
	imRows  map[string]*nearbyRows    // avatar -> its private chats for "also nearby" (v0.24.0)
}

// offersRead are an avatar's teleport offers, read from the index again
// only when it changed. Nothing of the offers' text is kept.
type offersRead struct {
	gen    int64
	offers []travel.Offer
}

// guessesMade are an avatar's guesses, worked out again only when the
// offers or the trips changed.
type guessesMade struct {
	gen     int64
	visits  int
	last    time.Time
	guesses map[string][]travel.Guess // by trip key
}

type travelFile struct {
	path  string
	size  int64
	mod   time.Time
	lines int
	bad   int
	where string // "firestorm" or "logs"
}

type originsRead struct {
	gen   int64
	lines []travel.OriginLine
}

type othersNotebook struct {
	size int64
	mod  time.Time
	seen map[string][]travel.Visit
}

// travelStore is this computer's travel.json. The archive folder can be
// moved, so it is looked up each time.
func (a *App) travelStore() *travel.Store {
	cfg := a.Config()
	a.mu.Lock()
	defer a.mu.Unlock()
	path := travel.Path(cfg.DataDir, a.Computer.ID)
	if a.travStore == nil || path != a.travPath {
		a.travStore, a.travPath = travel.OpenAll(cfg.DataDir, a.Computer.ID), path
	}
	return a.travStore
}

// FirestormFolder is the folder Travel reads, for Settings and the tab.
type FirestormFolder struct {
	Path    string `json:"path"`
	Default string `json:"default"`
	Chosen  bool   `json:"chosen"` // the user chose it (else: the default)
	Exists  bool   `json:"exists"`
}

func (a *App) firestormFolder() FirestormFolder {
	cfg := a.Config()
	f := FirestormFolder{Default: cfg.DefaultFirestormDir, Path: cfg.Settings.FirestormDir}
	f.Chosen = f.Path != ""
	if !f.Chosen {
		f.Path = f.Default
	}
	if f.Path != "" {
		if info, err := os.Stat(f.Path); err == nil && info.IsDir() {
			f.Exists = true
		}
	}
	return f
}

// SetFirestormFolder chooses Firestorm's own folder for Travel; an empty
// path goes back to the default. It is only ever read.
func (a *App) SetFirestormFolder(path string) error {
	if path != "" {
		if !filepath.IsAbs(path) {
			return &query.Error{Msg: "Give the whole path to the folder, starting from the drive or the top folder."}
		}
		path = filepath.Clean(path)
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			return &query.Error{Msg: "That folder does not exist."}
		}
		if cfg := a.Config(); same(path, cfg.DefaultFirestormDir) {
			path = ""
		}
	}
	if a.Config().Settings.FirestormDir == path {
		return nil
	}
	err := a.switchTo(func(c *Config) { c.Settings.FirestormDir = path })
	a.travMu.Lock()
	a.trav.files = nil // read again from the new place
	a.travMu.Unlock()
	return err
}

// findTeleportFile finds an avatar's teleport_history.txt in root's
// avatar folder of the same name (case and accents aside), or "".
func findTeleportFile(root, avatar string) string {
	if root == "" {
		return ""
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	want := textnorm.Key(avatar)
	for _, e := range entries {
		if !e.IsDir() || textnorm.Key(e.Name()) != want {
			continue
		}
		p := filepath.Join(root, e.Name(), travel.FileName)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// AvatarTravel is how Travel did for one avatar.
type AvatarTravel struct {
	Name  string `json:"name"`
	Found bool   `json:"found"`           // its teleport_history.txt was found
	Where string `json:"where,omitempty"` // "firestorm" or "logs"
	Bad   int    `json:"bad"`             // lines of it that could not be read
	Kept  int    `json:"kept"`            // trips travel.json keeps
	// Account: an avatar named with a key (Aurora's accounts, v0.21.2).
	// Travel does not read Aurora's teleports yet (its teleport list is
	// never opened), so a missing one is not a problem to report for it;
	// Label is what the page shows.
	Account bool   `json:"account,omitempty"`
	Label   string `json:"label,omitempty"`
}

// travelAvatars are the avatars Travel looks for: every avatar the index
// knows, and every one travel.json already has trips for.
//
// Avatars turned off in Settings, Avatars (v0.21.0) are left out: their
// teleport_history.txt is not read.
func (a *App) travelAvatars(f *travel.File) []string {
	seen := map[string]bool{}
	for _, n := range a.HiddenAvatars() {
		seen[textnorm.Key(n)] = true
	}
	var out []string
	if st, err := a.Index().Stats(); err == nil {
		for _, av := range st.Avatars {
			k := textnorm.Key(av.Name)
			if !seen[k] {
				seen[k] = true
				out = append(out, av.Name)
			}
		}
	}
	if f != nil {
		for av := range f.Seen {
			k := textnorm.Key(av)
			if !seen[k] {
				seen[k] = true
				out = append(out, av)
			}
		}
	}
	sort.Strings(out)
	return out
}

// canonical gives travel.json's own spelling of an avatar's name when it
// already has one, so trips stay under one name.
func canonical(f *travel.File, avatar string) string {
	k := textnorm.Key(avatar)
	for av := range f.Seen {
		if textnorm.Key(av) == k {
			return av
		}
	}
	return avatar
}

// SyncTravel reads each avatar's teleport_history.txt that changed since
// it was last read and adds what is new to travel.json. A file that
// cannot be read is left alone; a line that cannot be read is counted.
func (a *App) SyncTravel() ([]AvatarTravel, error) {
	start := time.Now()
	store := a.travelStore()
	f, _, err := store.Read()
	if err != nil {
		return nil, err
	}
	fs := a.firestormFolder()
	cfg := a.Config()
	a.travMu.Lock()
	defer a.travMu.Unlock()
	if a.trav.files == nil {
		a.trav.files = map[string]travelFile{}
	}
	var out []AvatarTravel
	lines, bad, added, read := 0, 0, 0, 0
	l := a.labeler()
	for _, av := range a.travelAvatars(&f) {
		name := canonical(&f, av)
		at := AvatarTravel{Name: name, Account: viewers.IsAccount(name), Label: l.label(name)}
		if at.Account {
			// Aurora's teleports are not read in this build (v0.21.2):
			// Help says Travel for Aurora is not supported yet.
			out = append(out, at)
			continue
		}
		path, where := "", ""
		if fs.Exists {
			path, where = findTeleportFile(fs.Path, av), "firestorm"
		}
		for _, root := range cfg.LogRoots {
			if path != "" {
				break
			}
			path, where = findTeleportFile(root, av), "logs"
		}
		if path != "" {
			at.Found, at.Where = true, where
			info, err := os.Stat(path)
			last, had := a.trav.files[name]
			switch {
			case err != nil:
			case had && last.path == path && last.size == info.Size() && last.mod.Equal(info.ModTime()):
				at.Bad = last.bad
			case info.Size() > travel.MaxFile:
				log.Printf("travel: a teleport file is too big to be one Firestorm wrote (%d bytes); not read", info.Size())
			default:
				data, err := readLimited(path, travel.MaxFile)
				if err != nil {
					break
				}
				p := travel.ParseHistory(data)
				n, err := store.Merge(name, p.Visits)
				if err != nil && !errors.As(err, new(travel.ErrLocked)) {
					return nil, err
				}
				read++
				lines, bad, added = lines+p.Lines, bad+p.Bad, added+n
				at.Bad = p.Bad
				if err == nil {
					a.trav.files[name] = travelFile{path: path, size: info.Size(), mod: info.ModTime(), lines: p.Lines, bad: p.Bad, where: where}
				}
			}
		}
		out = append(out, at)
	}
	if read > 0 {
		// Counts and a time only: never names, places or paths.
		log.Printf("travel: read %d teleport files, %d lines (%d could not be read), %d new trips kept, %d ms",
			read, lines, bad, added, time.Since(start).Milliseconds())
	}
	if f2, _, err := store.Read(); err == nil {
		for i := range out {
			out[i].Kept = len(f2.Seen[out[i].Name])
		}
	}
	return out, nil
}

// readLimited reads a file, at most limit bytes. The file is opened for
// reading only.
func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// allSeen is every trip kept: this computer's travel.json, plus what other
// computers' travel.json files kept (read only; each computer writes its
// own), joined by time and position.
func (a *App) allSeen(own *travel.File) map[string][]travel.Visit {
	out := map[string][]travel.Visit{}
	have := map[string]bool{}
	add := func(av string, vs []travel.Visit) {
		name := canonical(own, av)
		for _, v := range vs {
			k := travel.TripKey(name, v)
			if !have[k] {
				have[k] = true
				out[name] = append(out[name], v)
			}
		}
	}
	for av, vs := range own.Seen {
		add(av, vs)
	}
	cfg := a.Config()
	books, _ := os.ReadDir(filepath.Join(cfg.DataDir, archive.NotebooksDir))
	a.travMu.Lock()
	if a.trav.others == nil {
		a.trav.others = map[string]othersNotebook{}
	}
	for _, b := range books {
		if !b.IsDir() || b.Name() == a.Computer.ID {
			continue
		}
		p := travel.Path(cfg.DataDir, b.Name())
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		o, ok := a.trav.others[p]
		if !ok || o.size != info.Size() || !o.mod.Equal(info.ModTime()) {
			f, _, err := travel.ReadFile(p)
			if err != nil {
				continue // damaged or half-synced: tried again next time
			}
			o = othersNotebook{size: info.Size(), mod: info.ModTime(), seen: f.Seen}
			a.trav.others[p] = o
		}
		for av, vs := range o.seen {
			add(av, vs)
		}
	}
	a.travMu.Unlock()
	for av := range out {
		sort.SliceStable(out[av], func(i, j int) bool { return out[av][i].At.Before(out[av][j].At) })
	}
	return out
}

// origins matches each avatar's "Teleport completed from" lines to its
// trips. The lines are read from the index again only when it changed.
func (a *App) origins(seen map[string][]travel.Visit) map[string]travel.Origin {
	ix := a.Index()
	gen := ix.Gen()
	out := map[string]travel.Origin{}
	for av, vs := range seen {
		a.travMu.Lock()
		if a.trav.origins == nil {
			a.trav.origins = map[string]originsRead{}
		}
		o, ok := a.trav.origins[av]
		a.travMu.Unlock()
		if !ok || o.gen != gen {
			raw, err := ix.TeleportLines(av, travel.OriginSpeaker, travel.OriginPrefix)
			if err != nil {
				continue
			}
			o = originsRead{gen: gen}
			for _, l := range raw {
				if org, ok := travel.ParseOrigin(l.Text); ok {
					o.lines = append(o.lines, travel.OriginLine{Day: l.Day, Time: l.Time, Origin: org})
				}
			}
			a.travMu.Lock()
			a.trav.origins[av] = o
			a.travMu.Unlock()
		}
		for i, org := range travel.MatchOrigins(vs, o.lines, time.Local) {
			out[travel.TripKey(av, vs[i])] = org
		}
	}
	return out
}

// TravelData is everything the tab works from: every trip of every
// avatar, newest first, with the region counts per avatar choice made
// later.
type TravelData struct {
	Trips   []travel.Trip
	Seen    map[string][]travel.Visit
	Avatars []AvatarTravel
	Folder  FirestormFolder
	Warn    string
	Locked  bool
}

// travelData reads what is new from Firestorm, then builds the trips of
// avatar ("" for every avatar).
func (a *App) travelData(avatar string) (TravelData, map[string]travel.RegionSum, error) {
	var avs []AvatarTravel
	if !a.lookOnly { // reading the viewer's files adds to travel.json
		var err error
		if avs, err = a.SyncTravel(); err != nil {
			return TravelData{}, nil, err
		}
	}
	store := a.travelStore()
	f, warn, err := store.Read()
	if err != nil {
		return TravelData{}, nil, err
	}
	locked, _ := store.Locked()
	seen := a.allSeen(&f)
	var names []string
	for av := range seen {
		if avatar == "" || textnorm.Key(av) == textnorm.Key(avatar) {
			names = append(names, av)
		}
	}
	sort.Strings(names)
	trips, regions := travel.Build(seen, names, travel.Derive(f.Entries), a.origins(seen), time.Local)
	travel.ApplyGuesses(trips, a.withGuesses(seen, names))
	return TravelData{Trips: trips, Seen: seen, Avatars: avs, Folder: a.firestormFolder(), Warn: warn, Locked: locked != ""}, regions, nil
}

// TravelQuery is one page of the Trips list.
type TravelQuery struct {
	Avatar string
	Filter travel.Filter
	Offset int
	Limit  int
	// Now is when the list is asked for, for its day groups (zero: now).
	Now time.Time
	// PinnedAll lists every pinned trip in the Pinned group, not only
	// the first travel.PinnedShown.
	PinnedAll bool
}

// TravelView is what the Trips list shows.
type TravelView struct {
	Trips   []travel.Trip               `json:"trips"`
	Total   int                         `json:"total"` // trips the filters keep
	All     int                         `json:"all"`   // trips of the avatars chosen, hidden ones too
	Hidden  int                         `json:"hidden"`
	Since   string                      `json:"since"`   // the first trip kept, local day ("history starts")
	Regions map[string]travel.RegionSum `json:"regions"` // by the region's name as shown
	Avatars []AvatarTravel              `json:"avatars"`
	Folder  FirestormFolder             `json:"folder"`
	Bad     int                         `json:"bad"`              // lines Firestorm's files had that could not be read
	Notice  string                      `json:"notice,omitempty"` // for the bell: Travel can't find Firestorm's file
	Warn    string                      `json:"warn,omitempty"`
	Locked  bool                        `json:"locked,omitempty"`
	// Groups are the list's day groups over every trip the filters keep,
	// not only this page, so a header counts right across pages. Today
	// is the local day they were worked out from.
	Groups []travel.Group `json:"groups"`
	Today  string         `json:"today"`
	// Pinned is the Pinned group at the top of the list (first page
	// only, and not while the list itself shows pinned trips only): the
	// pinned trips the filters keep, newest first, PinnedTotal of them.
	Pinned      []travel.Trip `json:"pinned"`
	PinnedTotal int           `json:"pinnedTotal"`
}

// MaxTravelPage is the most trips one page may hold.
const MaxTravelPage = 500

// Travel returns one page of trips.
func (a *App) Travel(q TravelQuery) (TravelView, error) {
	d, regions, err := a.travelData(q.Avatar)
	if err != nil {
		return TravelView{}, err
	}
	v := TravelView{All: len(d.Trips), Avatars: d.Avatars, Folder: d.Folder, Warn: d.Warn, Locked: d.Locked, Regions: map[string]travel.RegionSum{}}
	for _, t := range d.Trips {
		if t.Hidden {
			v.Hidden++
		}
	}
	if n := len(d.Trips); n > 0 {
		v.Since = d.Trips[n-1].Day
	}
	for _, av := range d.Avatars {
		v.Bad += av.Bad
	}
	v.Notice = travelNotice(d.Avatars, d.Folder)
	kept := q.Filter.Apply(d.Trips)
	v.Total = len(kept)
	now := q.Now
	if now.IsZero() {
		now = time.Now()
	}
	v.Today = travel.Today(now, time.Local)
	v.Groups = travel.GroupTrips(kept, v.Today, q.Filter.Active())
	v.Pinned = []travel.Trip{}
	if q.Offset <= 0 && !q.Filter.Pinned {
		limit := travel.PinnedShown
		if q.PinnedAll {
			limit = 0
		}
		v.Pinned, v.PinnedTotal = travel.Pinned(kept, limit)
	}
	lim := q.Limit
	if lim <= 0 || lim > MaxTravelPage {
		lim = 100
	}
	off := min(max(q.Offset, 0), len(kept))
	v.Trips = kept[off:min(off+lim, len(kept))]
	// Keyed by the region's name as each trip shows it, so the page can
	// look it up; spellings that fold together share one count.
	for _, list := range [][]travel.Trip{v.Trips, v.Pinned} {
		for _, t := range list {
			if r, ok := regions[travel.RegionKey(t.Region)]; ok {
				v.Regions[t.Region] = r
			}
		}
	}
	if v.Trips == nil {
		v.Trips = []travel.Trip{}
	}
	return v, nil
}

// travelNotice is the bell's words when Travel finds no teleport file for
// any avatar ("" when it finds one, or when there is no avatar yet).
func travelNotice(avs []AvatarTravel, f FirestormFolder) string {
	// Aurora's accounts are left out (v0.21.2): Travel does not read
	// their teleports yet, and Help says so.
	firestorm := 0
	for _, av := range avs {
		if av.Found {
			return ""
		}
		if !av.Account {
			firestorm++
		}
	}
	if firestorm == 0 {
		return ""
	}
	if f.Path == "" || !f.Exists {
		return "Travel can't find Firestorm's own folder, so it can't read where you teleported. Choose it in Settings, Chats: “Firestorm's own folder (for Travel)”."
	}
	return "Travel can't find Firestorm's teleport file (teleport_history.txt) for any of your avatars. Check Settings, Chats: “Firestorm's own folder (for Travel)”."
}

// TravelStats counts the trips of avatar between since and until (local
// days, "" for no limit).
func (a *App) TravelStats(avatar, since, until string) (travel.Stats, string, error) {
	d, _, err := a.travelData(avatar)
	if err != nil {
		return travel.Stats{}, "", err
	}
	start := ""
	if n := len(d.Trips); n > 0 {
		start = d.Trips[n-1].Day
	}
	kept := travel.Filter{Since: since, Until: until, Hidden: "all"}.Apply(d.Trips)
	return travel.MakeStats(kept, time.Now()), start, nil
}

// TravelExport is the trips an export holds: those the filters keep, in
// time order, oldest first.
func (a *App) TravelExport(avatar string, f travel.Filter) ([]travel.Trip, error) {
	d, _, err := a.travelData(avatar)
	if err != nil {
		return nil, err
	}
	kept := f.Apply(d.Trips)
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	return kept, nil
}

// trip finds one trip by its key.
func (a *App) trip(key string) (travel.Trip, error) {
	d, _, err := a.travelData("")
	if err != nil {
		return travel.Trip{}, err
	}
	for _, t := range d.Trips {
		if t.Key == key {
			return t, nil
		}
	}
	return travel.Trip{}, errNoTrip
}

var errNoTrip = &query.Error{Msg: "That trip is not in your Travel list any more."}

// tripLabel is how Change History names a trip: its own name, else the
// place, with the day.
func tripLabel(t travel.Trip) string {
	place := t.Details.Name
	if place == "" {
		place = t.Region
		if t.Parcel != "" {
			place = t.Parcel + ", " + t.Region
		}
	}
	if place == "" {
		place = "a trip"
	}
	return place + " (" + t.Day + ")"
}

// Limits on what the user types about a trip. More is refused with a
// plain message, never cut.
const (
	MaxTripPeople = 20
)

// CleanTrip tidies what the user typed about a trip and refuses, in
// plain words, anything over the limits.
func CleanTrip(d travel.Details) (travel.Details, error) {
	one := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }
	line := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	out := travel.Details{Name: line(d.Name), Notes: one(d.Notes), Origin: line(d.Origin)}
	if c := len([]rune(out.Name)); c > MaxNoteField {
		return out, tooLong("The name", c, MaxNoteField)
	}
	if c := len([]rune(out.Notes)); c > MaxNotes {
		return out, tooLong("The notes", c, MaxNotes)
	}
	if c := len([]rune(out.Origin)); c > MaxNoteField {
		return out, tooLong("Where it started", c, MaxNoteField)
	}
	list := func(in []string, what string, limit int) ([]string, error) {
		seen := map[string]bool{}
		var res []string
		for _, t := range in {
			t = line(t)
			if t == "" || seen[strings.ToLower(t)] {
				continue
			}
			if c := len([]rune(t)); c > MaxNoteField {
				return nil, tooLong(what, c, MaxNoteField)
			}
			seen[strings.ToLower(t)] = true
			res = append(res, t)
		}
		if len(res) > limit {
			return nil, &query.Error{Msg: "A trip can have at most " + num(limit) + " of those, and this has " + num(len(res)) + ". Remove some first. Nothing was saved."}
		}
		return res, nil
	}
	var err error
	if out.Tags, err = list(d.Tags, "A tag", MaxTags); err != nil {
		return out, err
	}
	if out.With, err = list(d.With, "A name", MaxTripPeople); err != nil {
		return out, err
	}
	return out, nil
}

func sameDetails(a, b travel.Details) bool {
	return a.Name == b.Name && a.Notes == b.Notes && a.Origin == b.Origin &&
		strings.Join(a.Tags, "\x00") == strings.Join(b.Tags, "\x00") && strings.Join(a.With, "\x00") == strings.Join(b.With, "\x00")
}

// TripEdit is the Edit dialog's Save: the details, and pinned and hidden.
type TripEdit struct {
	Key     string         `json:"key"`
	Details travel.Details `json:"details"`
	Pinned  *bool          `json:"pinned,omitempty"`
	Hidden  *bool          `json:"hidden,omitempty"`
	// NotWith (v0.19.1) is the people the user said were not on the trip
	// (nil: unchanged).
	NotWith *[]string `json:"notWith,omitempty"`
}

// SaveTrip saves what the Edit dialog changed, one entry per kind of
// change. Saving what is already there adds nothing.
func (a *App) SaveTrip(e TripEdit, now time.Time) ([]travel.Entry, error) {
	d, err := CleanTrip(e.Details)
	if err != nil {
		return nil, err
	}
	t, err := a.trip(e.Key)
	if err != nil {
		return nil, err
	}
	label := tripLabel(t)
	var want []travel.Entry
	if !sameDetails(t.Details, d) {
		x := travel.Entry{Kind: travel.KindTrip, Trip: t.Key, Name: label, Details: &d}
		if !t.Details.Empty() {
			x.From = "details"
		}
		want = append(want, x)
	}
	if e.Pinned != nil && *e.Pinned != t.Pinned {
		want = append(want, travel.Entry{Kind: travel.KindPin, Trip: t.Key, Name: label, On: *e.Pinned})
	}
	if e.Hidden != nil && *e.Hidden != t.Hidden {
		want = append(want, travel.Entry{Kind: travel.KindHide, Trip: t.Key, Name: label, On: *e.Hidden})
	}
	next, err := nextNotWith(t, e.NotWith, d.With)
	if err != nil {
		return nil, err
	}
	if x, err := notWithEntry(t, label, next); err != nil {
		return nil, err
	} else if x != nil {
		want = append(want, *x)
	}
	if len(want) == 0 {
		return []travel.Entry{}, nil
	}
	out, err := a.travelStore().Add(now, nil, want...)
	if err != nil {
		return nil, err
	}
	// Counts only: never the trip, its notes or its place.
	log.Printf("travel: trip saved (%d changes, %d tags, %d people)", len(out), len(d.Tags), len(d.With))
	return out, nil
}

// SaveTripFlag pins or unpins (kind travel.KindPin), or hides or shows
// (travel.KindHide), a trip: the row's buttons.
func (a *App) SaveTripFlag(key, kind string, on bool, now time.Time) ([]travel.Entry, error) {
	t, err := a.trip(key)
	if err != nil {
		return nil, err
	}
	cur := t.Pinned
	if kind == travel.KindHide {
		cur = t.Hidden
	}
	if cur == on {
		return []travel.Entry{}, nil
	}
	return a.travelStore().Add(now, nil, travel.Entry{Kind: kind, Trip: t.Key, Name: tripLabel(t), On: on})
}

// AddTripPicture keeps a trip-sized copy of a picture file's bytes (see
// profiles.ImportTrip) and adds it to the trip. The user's file is never
// kept, moved or changed.
func (a *App) AddTripPicture(key string, src []byte, now time.Time) ([]travel.Entry, error) {
	start := time.Now()
	t, err := a.trip(key)
	if err != nil {
		return nil, err
	}
	store := a.travelStore()
	if why, err := store.Locked(); err != nil {
		return nil, err
	} else if why != "" {
		return nil, travel.ErrLocked{Why: why}
	}
	if len(t.Pictures) >= travel.MaxPictures {
		return nil, errTooManyPictures
	}
	pic, err := profiles.ImportTrip(src)
	if err != nil {
		return nil, &query.Error{Msg: err.Error()}
	}
	for _, p := range t.Pictures {
		if p == pic.Name {
			return []travel.Entry{}, nil // already there
		}
	}
	if err := a.profilesStore().Keep(pic); err != nil {
		return nil, travel.ErrLocked{Why: travel.ErrUnwritable, Cause: fsretry.Why(err)}
	}
	if err := a.keepOwn(t.Pictures); err != nil {
		return nil, err
	}
	pics := append(append([]string{}, t.Pictures...), pic.Name)
	added, err := store.Add(now, func(st travel.State, add []travel.Entry) error {
		if len(st.Pictures[t.Key]) >= travel.MaxPictures {
			return errTooManyPictures
		}
		add[0].From = num(len(st.Pictures[t.Key]))
		return nil
	}, travel.Entry{Kind: travel.KindPictures, Trip: t.Key, Name: tripLabel(t), Pictures: pics})
	if err != nil {
		return nil, err
	}
	log.Printf("travel: picture kept in %d ms (%s, %d bytes from %d)", time.Since(start).Milliseconds(), pic.Format, len(pic.Data), len(src))
	return added, nil
}

var errTooManyPictures = &query.Error{Msg: "A trip can have at most 2 pictures. Remove one first. Nothing was saved."}

// RemoveTripPicture takes one picture off a trip. The file stays in the
// pictures folder, so Undo brings it back.
func (a *App) RemoveTripPicture(key, name string, now time.Time) ([]travel.Entry, error) {
	t, err := a.trip(key)
	if err != nil {
		return nil, err
	}
	var pics []string
	found := false
	for _, p := range t.Pictures {
		if p == name {
			found = true
			continue
		}
		pics = append(pics, p)
	}
	if !found {
		return nil, &query.Error{Msg: "That picture is not on this trip any more."}
	}
	if err := a.keepOwn(pics); err != nil {
		return nil, err
	}
	return a.travelStore().Add(now, func(st travel.State, add []travel.Entry) error {
		add[0].From = num(len(st.Pictures[t.Key]))
		return nil
	}, travel.Entry{Kind: travel.KindPictures, Trip: t.Key, Name: tripLabel(t), Pictures: pics})
}

// UndoTravel undoes (or, redo true, redoes) one entry of travel.json.
func (a *App) UndoTravel(id int, redo bool, now time.Time) ([]travel.Entry, error) {
	kind := travel.KindUndo
	if redo {
		kind = travel.KindRedo
	}
	return a.travelStore().Add(now, func(st travel.State, _ []travel.Entry) error {
		var err error
		if redo {
			err = st.CheckRedo(id)
		} else {
			err = st.CheckUndo(id)
		}
		if err != nil {
			return &query.Error{Msg: err.Error()}
		}
		return nil
	}, travel.Entry{Kind: kind, Ref: id})
}

// travelHistory is travel.json's changes for Change History, in the same
// shape as sorting decisions (Store "travel"). To says what the change
// did: "added", "changed", "cleared", "removed" for details and pictures,
// "on" or "off" for a pin or a hide.
func (a *App) travelHistory() ([]HistoryEntry, string, error) {
	f, warn, err := a.travelStore().Read()
	if err != nil {
		return nil, "", err
	}
	st := travel.Derive(f.Entries)
	var out []HistoryEntry
	// Each trip's details as the entry before set them, so a change can
	// say who it added to or took off With (v0.21.0).
	prev := map[string]travel.Details{}
	// Each trip's "not with" list as the entry before left it, so a
	// "not with" change names who it was about (v0.24.1). The entries
	// always held the whole list, so older ones are named too; when the
	// list before does not match the count the entry saved (From), the
	// generic words stay. Only entries still in effect set the list
	// before: an undone one is skipped, so the next change is compared
	// with what was really there (v0.24.2).
	prevNot := map[string][]string{}
	for _, e := range f.Entries {
		if !travel.IsDecision(e.Kind) {
			continue
		}
		var added, removed []string
		other := false
		if e.Kind == travel.KindTrip {
			var now travel.Details
			if e.Details != nil {
				now = *e.Details
			}
			before := prev[e.Trip]
			added, removed = peopleDiff(before.With, now.With)
			other = !sameDetails(travel.Details{Name: before.Name, Notes: before.Notes, Origin: before.Origin, Tags: before.Tags},
				travel.Details{Name: now.Name, Notes: now.Notes, Origin: now.Origin, Tags: now.Tags})
			prev[e.Trip] = now
		}
		what := "changed"
		switch e.Kind {
		case travel.KindPin, travel.KindHide:
			what = "off"
			if e.On {
				what = "on"
			}
		case travel.KindTrip:
			switch {
			case e.Details == nil || e.Details.Empty():
				what = "cleared"
			case e.From == "":
				what = "added"
			}
		case travel.KindNotWith:
			before := 0
			if n, ok := parseCount(e.From); ok {
				before = n
			}
			var list []string
			if e.Details != nil {
				list = e.Details.With
			}
			now := len(list)
			switch {
			case now > before:
				what = "added"
			case now < before:
				what = "removed"
			}
			if was := prevNot[e.Trip]; len(was) == before {
				added, removed = peopleDiff(was, list)
			}
			if !st.Undone[e.ID] {
				prevNot[e.Trip] = list
			}
		case travel.KindPictures:
			before := 0
			if n, ok := parseCount(e.From); ok {
				before = n
			}
			switch {
			case len(e.Pictures) > before:
				what = "added"
			case len(e.Pictures) < before:
				what = "removed"
			}
		}
		out = append(out, HistoryEntry{
			Entry:   sorting.Entry{ID: e.ID, At: e.At, Kind: e.Kind, Key: e.Trip, Name: e.Name, To: what, By: e.By, Where: e.Where},
			Store:   "travel",
			Undone:  st.Undone[e.ID],
			Current: st.IsCurrent(e),

			WithAdded: added, WithRemoved: removed, OtherToo: other,
		})
	}
	return out, warn, nil
}

// peopleDiff lists who is in now and not in before, and the other way
// round, comparing names without case.
func peopleDiff(before, now []string) (added, removed []string) {
	for _, n := range now {
		if !hasPerson(before, n) {
			added = append(added, n)
		}
	}
	for _, n := range before {
		if !hasPerson(now, n) {
			removed = append(removed, n)
		}
	}
	return added, removed
}

func parseCount(s string) (int, bool) {
	n := 0
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

// AroundTrip finds the chat line of the trip's avatar nearest to the
// trip's time, if one is within AroundWithin; ok is false when there is
// none, and the page says so honestly.
func (a *App) AroundTrip(key string) (index.Line, bool, error) {
	t, err := a.trip(key)
	if err != nil {
		return index.Line{}, false, err
	}
	at, err := time.Parse(time.RFC3339Nano, t.At)
	if err != nil {
		return index.Line{}, false, err
	}
	return a.Index().NearestLine(t.Avatar, at, time.Local, AroundWithin)
}

// AroundWithin is how far from a trip's time "Chats around then" looks.
const AroundWithin = 30 * time.Minute

// TravelSuggest is what the Edit dialog offers to pick from: tags already
// used (on friends' notes and on trips) and friends' names.
type TravelSuggest struct {
	Tags    []string `json:"tags"`
	Friends []string `json:"friends"`
}

// TravelSuggestions lists the tags and friends the Edit dialog offers.
func (a *App) TravelSuggestions() (TravelSuggest, error) {
	out := TravelSuggest{Tags: []string{}, Friends: []string{}}
	tags := map[string]string{}
	if entries, _, err := a.profilesStore().Entries(); err == nil {
		for _, n := range profiles.Derive(entries).Notes {
			for _, t := range n.Tags {
				tags[strings.ToLower(t)] = t
			}
		}
	}
	if f, _, err := a.travelStore().Read(); err == nil {
		for _, d := range travel.Derive(f.Entries).Details {
			for _, t := range d.Tags {
				tags[strings.ToLower(t)] = t
			}
		}
	}
	for _, t := range tags {
		out.Tags = append(out.Tags, t)
	}
	sort.Slice(out.Tags, func(i, j int) bool { return strings.ToLower(out.Tags[i]) < strings.ToLower(out.Tags[j]) })
	if lists, err := a.Lists(""); err == nil {
		seen := map[string]bool{}
		for _, r := range lists.Rows {
			if r.Place == sorting.Friends && !seen[r.Name] {
				seen[r.Name] = true
				out.Friends = append(out.Friends, r.Name)
			}
		}
	}
	sort.Slice(out.Friends, func(i, j int) bool { return strings.ToLower(out.Friends[i]) < strings.ToLower(out.Friends[j]) })
	return out, nil
}

// PicturesBytes is how much room this computer's kept pictures take
// (friends' and trips'), for Settings.
func (a *App) PicturesBytes() int64 {
	var n int64
	files, _ := os.ReadDir(a.profilesStore().PicturesDir())
	for _, f := range files {
		if _, ok := archive.PictureSum(f.Name()); !ok {
			continue
		}
		if info, err := f.Info(); err == nil {
			n += info.Size()
		}
	}
	return n
}
