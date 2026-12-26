package app

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/parser"
	"keepsake/internal/query"
	"keepsake/internal/region"
	"keepsake/internal/textnorm"
)

// Dates and times from anywhere (v0.23.0): the day/month question.
//
// Keepsake works out a date like 03/04/2026 by itself (parser.decideOrder
// for one file; then the avatar folder, and this computer's region, in the
// index: see index/dates.go). Only when none of that settles it does the
// bell ask, once per viewer folder (a chat log folder in Settings > Chats),
// never per file and never in a popup at start: "We found dates like
// 03/04/2026. Is that 3 April 2026 or March 4, 2026?". "I am not sure"
// keeps those lines without a date, and asks again only when the folder
// has more of them.
//
// The answer is this computer's own (dateorder.json in the settings
// folder), kept for ever like the other hand decisions, so Change History
// can undo and redo it; Settings > Chats shows it and can change it. It
// never touches the archive or a fingerprint: only the search index's
// dates of the lines it decides change (index.Redate).
//
// Log lines say counts only, never a folder or a date.

const dateOrderName = "dateorder.json"

// The Change History kind of a day/month answer.
const KindDateOrder = "dateorder"

// The answers. OrderUnsure is "I am not sure". OrderAuto (v0.23.1,
// Settings' Automatic) takes the folder's answer away: Keepsake works the
// order out by itself again, as before any answer.
const (
	OrderUnsure = "unsure"
	OrderAuto   = "auto"
)

type dateOrderEntry struct {
	ID     int       `json:"id"`
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`             // KindDateOrder, "undo" or "redo"
	Folder string    `json:"folder,omitempty"` // the chat log folder, as in Settings
	Order  string    `json:"order,omitempty"`  // "dmy", "mdy", OrderUnsure or OrderAuto
	// Lines is how many lines needed the order when the answer was
	// given: "I am not sure" asks again only when there are more.
	Lines int    `json:"lines,omitempty"`
	Via   string `json:"via,omitempty"` // "bell" or "" (Settings)
	Ref   int    `json:"ref,omitempty"` // for undo and redo: the entry
	By    string `json:"by"`
}

type dateOrderFile struct {
	Version int              `json:"version"`
	Entries []dateOrderEntry `json:"entries"`
}

// dateOrderState is what the answers add up to now.
type dateOrderState struct {
	undone map[int]bool
	latest map[string]dateOrderEntry // folder key -> the answer in effect
	byID   map[int]dateOrderEntry
}

func deriveDateOrders(f dateOrderFile) dateOrderState {
	st := dateOrderState{undone: map[int]bool{}, latest: map[string]dateOrderEntry{}, byID: map[int]dateOrderEntry{}}
	for _, e := range f.Entries {
		st.byID[e.ID] = e
		switch e.Kind {
		case "undo":
			st.undone[e.Ref] = true
		case "redo":
			delete(st.undone, e.Ref)
		}
	}
	for _, e := range f.Entries {
		if e.Kind == KindDateOrder && !st.undone[e.ID] {
			if e.Order == OrderAuto {
				delete(st.latest, folderKey(e.Folder))
				continue
			}
			st.latest[folderKey(e.Folder)] = e
		}
	}
	return st
}

func (a *App) dateOrderPath() string { return filepath.Join(a.Config().StateDir, dateOrderName) }

// loadDateOrders reads the answers. A damaged file is reported and counts
// as no answers (the lines then keep no date, or the region's), and is set
// aside, never overwritten, at the next answer.
func (a *App) loadDateOrders() (dateOrderFile, string) {
	var f dateOrderFile
	b, err := os.ReadFile(a.dateOrderPath())
	if errors.Is(err, os.ErrNotExist) {
		return f, ""
	}
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		log.Print("dates: the list of day/month answers could not be read; going without it until it is fixed")
		return dateOrderFile{}, "Keepsake could not read its list of day/month answers (" + dateOrderName + " in the settings folder), so it goes without them until you answer again."
	}
	return f, ""
}

func (a *App) saveDateOrders(f dateOrderFile) error {
	path := a.dateOrderPath()
	if b, err := os.ReadFile(path); err == nil {
		var probe dateOrderFile
		if json.Unmarshal(b, &probe) != nil {
			if err := os.Rename(path, path+".damaged-"+time.Now().Format("20060102-150405")); err != nil {
				return err
			}
		}
	}
	if f.Version == 0 {
		f.Version = 1
	}
	if f.Entries == nil {
		f.Entries = []dateOrderEntry{}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".dateorder-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(append(b, '\n'))
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// dateReading is what the index is told: each avatar folder's answer, by
// the chat log folder it is read from, and the region.
func (a *App) dateReading() index.DateReading {
	r := index.DateReading{Region: region.Get().DayMonth()}
	f, _ := a.loadDateOrders()
	st := deriveDateOrders(f)
	if len(st.latest) == 0 {
		return r
	}
	cfg := a.Config()
	byAvatar := map[string]parser.Order{}
	for _, root := range cfg.LogRoots {
		e, ok := st.latest[folderKey(root)]
		if !ok || e.Order == OrderUnsure {
			continue
		}
		avs, _ := cfg.findAvatars(root)
		for _, av := range avs {
			byAvatar[textnorm.Key(av.Name)] = parser.Order(e.Order)
		}
	}
	r.Answer = func(avatar string) parser.Order { return byAvatar[textnorm.Key(avatar)] }
	return r
}

// tellDates gives the index the current date reading, before a Sync.
func (a *App) tellDates(ix *index.Index) { ix.SetDateReading(a.dateReading()) }

// DateFolder is one chat log folder with dates its own logs do not settle,
// for the bell and Settings > Chats.
type DateFolder struct {
	Folder string `json:"folder"` // as in Settings > Chats
	Name   string `json:"name"`   // its last part
	Lines  int    `json:"lines"`
	// Sample is one such date as written ("03/04/2026"): digits and
	// separators only. DayFirst and MonthFirst are its two readings
	// spelled out ("3 April 2026", "March 4, 2026").
	Sample     string `json:"sample"`
	DayFirst   string `json:"dayFirst"`
	MonthFirst string `json:"monthFirst"`
	// Order is how the lines are read now ("dmy", "mdy" or "" for not at
	// all) and By why: "answer", "region" or "".
	Order string `json:"order"`
	By    string `json:"by"`
	// Answer is the user's answer in effect ("dmy", "mdy", "unsure" or
	// ""), and AnswerID its Change History entry.
	Answer   string `json:"answer,omitempty"`
	AnswerID int    `json:"answerId,omitempty"`
	// AnswerVia is where the answer was given: "bell" or "" (Settings).
	AnswerVia string `json:"answerVia,omitempty"`
	// Why says, for Settings > Chats' Dates in your chats (v0.23.1, every
	// folder, always shown), how the dates that need a day/month order are
	// read now: "files" (the chats themselves settle every one, or have
	// none), "answer" (the user chose), "region" (this computer's region)
	// or "open" (nothing does: those lines keep no date).
	Why string `json:"why"`
	// Ask is the bell's question due: nothing settles the lines, and the
	// user has not answered (or said "I am not sure" when there were
	// fewer of them). NoticeID is its id, a short word.
	Ask      bool   `json:"ask"`
	NoticeID string `json:"noticeId"`
}

// DatesView is the day/month answers: every chat log folder that needs or
// has one.
type DatesView struct {
	Folders []DateFolder `json:"folders"`
	// Region is this computer's date order ("dmy", "mdy", "ymd" or "").
	Region string `json:"region"`
	Warn   string `json:"warn,omitempty"`
}

// spell writes a date "YYYY-MM-DD" day first ("3 April 2026") or month
// first ("March 4, 2026").
func spell(day string, dayFirst bool) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return ""
	}
	if dayFirst {
		return t.Format("2 January 2006")
	}
	return t.Format("January 2, 2006")
}

// DateOrders lists every chat log folder (v0.23.1: always, so the order
// can be changed even where Keepsake never asked), with how its dates
// that need a day/month order are read and why.
func (a *App) DateOrders() (DatesView, error) {
	v := DatesView{Folders: []DateFolder{}, Region: string(region.Get().Order)}
	f, warn := a.loadDateOrders()
	v.Warn = warn
	st := deriveDateOrders(f)
	ix := a.Index()
	a.tellDates(ix)
	un, err := ix.UnsettledDates()
	if err != nil {
		return v, err
	}
	byAvatar := map[string]index.UnsettledFolder{}
	for _, u := range un {
		byAvatar[textnorm.Key(u.Avatar)] = u
	}
	cfg := a.Config()
	for _, root := range cfg.LogRoots {
		df := DateFolder{Folder: root, Name: filepath.Base(root), NoticeID: bellID("dates-", root)}
		if e, ok := st.latest[folderKey(root)]; ok {
			df.Answer, df.AnswerID, df.AnswerVia = e.Order, e.ID, e.Via
		}
		if len(byAvatar) > 0 {
			avs, _ := cfg.findAvatars(root)
			for _, av := range avs {
				u, ok := byAvatar[textnorm.Key(av.Name)]
				if !ok {
					continue
				}
				df.Lines += u.Lines
				if df.Sample == "" {
					df.Sample = u.Sample
				}
				if df.Order == "" {
					df.Order, df.By = string(u.Order), u.By
				}
			}
		}
		switch {
		case df.Lines == 0:
			df.Why = "files"
		case df.By == index.OrderByAnswer:
			df.Why = "answer"
		case df.By == index.OrderByRegion:
			df.Why = "region"
		default:
			df.Why = "open"
		}
		if df.Sample == "" {
			df.Sample = "03/04/2026" // a made-up example: none of its lines needs the order now
		}
		if d, ok := parser.ReadStampDate(df.Sample + " 00:00"); ok {
			dmy, _ := d.In(parser.OrderDMY)
			mdy, _ := d.In(parser.OrderMDY)
			df.DayFirst, df.MonthFirst = spell(dmy, true), spell(mdy, false)
		}
		e := st.latest[folderKey(root)]
		df.Ask = df.Lines > 0 && df.By == "" && (df.Answer == "" || (df.Answer == OrderUnsure && df.Lines > e.Lines))
		v.Folders = append(v.Folders, df)
	}
	sort.SliceStable(v.Folders, func(i, j int) bool { return v.Folders[i].Name < v.Folders[j].Name })
	a.logAsks(v)
	return v, nil
}

// clockLayout picks a time layout by this computer's clock (v0.23.0):
// h12 where it is 12-hour, else h24.
func clockLayout(h24, h12 string) string {
	if i := region.Get(); i.Hour12Known && i.Hour12 {
		return h12
	}
	return h24
}

// DateOrderChange is what an answer did.
type DateOrderChange struct {
	Changed bool `json:"changed"`
	// Redating is the search index being brought up to date with it now
	// (an index-only update); false when an update is running already,
	// which then does it, or the next one does.
	Redating bool `json:"redating"`
}

// SetDateOrder saves the answer for a chat log folder: "dmy", "mdy",
// "unsure", or "auto" (Settings' Automatic: no answer, as at first). via
// is "bell" or "" (Settings).
func (a *App) SetDateOrder(folder, order, via string, now time.Time) (DateOrderChange, error) {
	if order != string(parser.OrderDMY) && order != string(parser.OrderMDY) && order != OrderUnsure && order != OrderAuto {
		return DateOrderChange{}, &query.Error{Msg: "That answer is not one Keepsake knows."}
	}
	if via != "bell" {
		via = ""
	}
	cfg := a.Config()
	var root string
	for _, r := range cfg.LogRoots {
		if same(r, folder) {
			root = r
		}
	}
	if root == "" {
		return DateOrderChange{}, &query.Error{Msg: "That chats folder is not in Settings > Chats any more."}
	}
	v, err := a.DateOrders()
	if err != nil {
		return DateOrderChange{}, err
	}
	lines := 0
	for _, df := range v.Folders {
		if same(df.Folder, root) {
			lines = df.Lines
		}
	}
	a.doMu.Lock()
	f, _ := a.loadDateOrders()
	st := deriveDateOrders(f)
	e, ok := st.latest[folderKey(root)]
	if (ok && e.Order == order && (order != OrderUnsure || e.Lines == lines)) || (!ok && order == OrderAuto) {
		a.doMu.Unlock()
		return DateOrderChange{}, nil
	}
	f.Entries = append(append([]dateOrderEntry{}, f.Entries...), dateOrderEntry{ID: nextDateOrderID(f), At: now, Kind: KindDateOrder,
		Folder: root, Order: order, Lines: lines, Via: via, By: "you"})
	err = a.saveDateOrders(f)
	a.doMu.Unlock()
	if err != nil {
		return DateOrderChange{}, err
	}
	log.Printf("dates: day/month answer saved (%s, %d lines)", order, lines)
	return DateOrderChange{Changed: true, Redating: a.redateNow()}, nil
}

// UndoDateOrder undoes (or, redo true, redoes) a day/month answer from
// Change History.
func (a *App) UndoDateOrder(id int, redo bool, now time.Time) (DateOrderChange, error) {
	a.doMu.Lock()
	f, _ := a.loadDateOrders()
	st := deriveDateOrders(f)
	e, ok := st.byID[id]
	if !ok || e.Kind != KindDateOrder {
		a.doMu.Unlock()
		return DateOrderChange{}, &query.Error{Msg: "That change is not in Change History any more."}
	}
	if redo != st.undone[id] {
		a.doMu.Unlock()
		if redo {
			return DateOrderChange{}, &query.Error{Msg: "That change is in effect already."}
		}
		return DateOrderChange{}, &query.Error{Msg: "That change is undone already."}
	}
	kind := "undo"
	if redo {
		kind = "redo"
	}
	f.Entries = append(append([]dateOrderEntry{}, f.Entries...), dateOrderEntry{ID: nextDateOrderID(f), At: now, Kind: kind, Ref: id, By: "you"})
	err := a.saveDateOrders(f)
	a.doMu.Unlock()
	if err != nil {
		return DateOrderChange{}, err
	}
	log.Printf("dates: day/month answer %s", map[bool]string{true: "redone", false: "undone"}[redo])
	return DateOrderChange{Changed: true, Redating: a.redateNow()}, nil
}

func nextDateOrderID(f dateOrderFile) int {
	id := 0
	for _, e := range f.Entries {
		id = max(id, e.ID)
	}
	return id + 1
}

// redateNow brings the index's dates up to date with the answers: the
// next Sync re-dates (index.WantRedate), and an index-only update starts
// now if none is running.
func (a *App) redateNow() bool {
	ix := a.Index()
	a.tellDates(ix)
	ix.WantRedate()
	return a.StartUpdate(false)
}

// dateOrderHistory is the day/month answers for Change History (Store
// "dates"). Name is the chat log folder's last part; To the answer.
func (a *App) dateOrderHistory() ([]HistoryEntry, string) {
	f, warn := a.loadDateOrders()
	st := deriveDateOrders(f)
	var out []HistoryEntry
	for _, e := range f.Entries {
		if e.Kind != KindDateOrder {
			continue
		}
		he := HistoryEntry{Store: "dates", Undone: st.undone[e.ID], Current: st.latest[folderKey(e.Folder)].ID == e.ID}
		he.ID, he.At, he.Kind, he.Name, he.To, he.Via, he.By = e.ID, e.At, KindDateOrder, filepath.Base(e.Folder), e.Order, e.Via, e.By
		out = append(out, he)
	}
	return out, warn
}

// logAsks notes, counts only, how many folders the bell asks about, when
// that number changes.
func (a *App) logAsks(v DatesView) {
	n := 0
	for _, f := range v.Folders {
		if f.Ask {
			n++
		}
	}
	a.doMu.Lock()
	changed := n != a.doAsked
	a.doAsked = n
	a.doMu.Unlock()
	if changed {
		log.Printf("dates: the bell asks about the day/month order of %d chat log folders", n)
	}
}
