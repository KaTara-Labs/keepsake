package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/index"
	"keepsake/internal/reset"
	"keepsake/internal/travel"
)

// avatarLogs writes made-up chat logs (and teleport lists) for the given
// avatars, each with one IM saying word.
func avatarLogs(t *testing.T, root string, avatars map[string]string) {
	t.Helper()
	for av, word := range avatars {
		dir := filepath.Join(root, av)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		line := fmt.Sprintf("[2026/11/10 20:00]  Cobalt Quill: a %s for %s\n", word, av)
		if err := os.WriteFile(filepath.Join(dir, "Cobalt Quill.txt"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
		tp := fmt.Sprintf("{'date':d\"2026-11-10T20:00:00Z\",'global_pos':[r256128,r512064,r22.5],'slurl':'','title':'Quay %s, Lantern Isle'}\n", av)
		if err := os.WriteFile(filepath.Join(dir, travel.FileName), []byte(tp), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// fingerprint is every file under root with its bytes and time.
func fingerprint(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		b, _ := os.ReadFile(p)
		info, _ := d.Info()
		h := sha256.Sum256(b)
		out[p] = hex.EncodeToString(h[:]) + "|" + info.ModTime().UTC().Format(time.RFC3339Nano)
		return nil
	})
	return out
}

func avHits(t *testing.T, a *App, q string, hidden []string) int {
	t.Helper()
	c, err := a.Index().Count(context.Background(), q, index.Filters{Hidden: hidden})
	if err != nil {
		t.Fatal(err)
	}
	return c.Total
}

func avatarRow(v AvatarsView, name string) *AvatarRow {
	for i := range v.Avatars {
		if v.Avatars[i].Name == name {
			return &v.Avatars[i]
		}
	}
	return nil
}

// Settings, Avatars (v0.21.0): OFF stops the scanner, Travel and the
// lists and hides the avatar from search; ON again reads it in with no
// doubles; Undo and Redo; nothing is ever deleted or written in the logs.
func TestAvatarsOffAndOn(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	avatarLogs(t, logs, map[string]string{"wren_holloway": "lantern", "orla_penhallow": "teapot"})
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.StartUpdate(true)
	wait(t, a)

	// The first run makes the list: both on, nothing asked.
	if _, err := os.Stat(filepath.Join(dir, "state", avatarsName)); err != nil {
		t.Fatalf("the list was not made: %v", err)
	}
	v := a.Avatars()
	if v.On != 2 || v.Off != 0 || len(a.NewAvatars()) != 0 {
		t.Fatalf("first run: %+v, new %v", v, a.NewAvatars())
	}
	if r := avatarRow(v, "orla_penhallow"); r == nil || r.Files != 1 || r.Newest == nil || !r.Here || r.Lines != 1 {
		t.Fatalf("orla's row: %+v", r)
	}
	if avHits(t, a, "teapot", nil) != 1 || avHits(t, a, "lantern", nil) != 1 {
		t.Fatal("first update did not read both avatars")
	}
	before := fingerprint(t, logs)

	// Off: hidden from the Avatar row, search and the Friends list.
	ch, err := a.UseAvatar("orla_penhallow", false, "", time.Now())
	if err != nil || !ch.Changed || ch.On {
		t.Fatalf("turn off: %+v %v", ch, err)
	}
	if h := a.HiddenAvatars(); len(h) != 1 || h[0] != "orla_penhallow" {
		t.Fatalf("hidden: %v", h)
	}
	st, _ := a.Status()
	if len(st.Stats.Avatars) != 1 || st.Stats.Avatars[0].Name != "wren_holloway" || len(st.HiddenAvatars) != 1 {
		t.Fatalf("Avatar row: %+v hidden %v", st.Stats.Avatars, st.HiddenAvatars)
	}
	if st.Stats.Lines != 2 {
		t.Fatalf("the archive's own count changed: %d", st.Stats.Lines)
	}
	if avHits(t, a, "teapot", a.HiddenAvatars()) != 0 || avHits(t, a, "lantern", a.HiddenAvatars()) != 1 {
		t.Fatal("search should leave the avatar turned off out")
	}
	l, err := a.Lists("")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range l.Rows {
		for _, av := range r.Avatars {
			if av == "orla_penhallow" {
				t.Fatalf("the Friends list still counts the avatar turned off: %+v", r)
			}
		}
	}

	// Off: new lines and teleports are not read.
	f, _ := os.OpenFile(filepath.Join(logs, "orla_penhallow", "Cobalt Quill.txt"), os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString("[2026/11/11 20:00]  Cobalt Quill: a harbour for orla\n")
	f.Close()
	before = fingerprint(t, logs)
	a.StartUpdate(true)
	if s := wait(t, a); s.Last.LinesAdded != 0 {
		t.Fatalf("an avatar turned off was read: %+v", s.Last)
	}
	if avHits(t, a, "harbour", nil) != 0 {
		t.Fatal("a line of an avatar turned off was archived")
	}
	avs, err := a.SyncTravel()
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range avs {
		if at.Name == "orla_penhallow" {
			t.Fatal("Travel read the teleport list of an avatar turned off")
		}
	}
	if tf, _, _ := a.travelStore().Read(); len(tf.Seen["orla_penhallow"]) != 0 || len(tf.Seen["wren_holloway"]) != 1 {
		t.Fatalf("travel.json: %+v", tf.Seen)
	}

	// The last one on can't be turned off.
	if _, err := a.UseAvatar("wren_holloway", false, "", time.Now()); !errors.Is(err, errLastAvatar) && (err == nil || err.Error() != errLastAvatar.Error()) {
		t.Fatalf("turning off every avatar: %v", err)
	}
	if v := a.Avatars(); !avatarRow(v, "wren_holloway").Locked {
		t.Fatal("the last avatar on should be locked")
	}

	// On again: read in at once, with no doubles.
	ch, err = a.UseAvatar("orla_penhallow", true, "", time.Now())
	if err != nil || !ch.Changed || !ch.On {
		t.Fatalf("turn on: %+v %v", ch, err)
	}
	wait(t, a)
	if avHits(t, a, "harbour", nil) != 1 || avHits(t, a, "teapot", nil) != 1 {
		t.Fatalf("on again: harbour %d teapot %d", avHits(t, a, "harbour", nil), avHits(t, a, "teapot", nil))
	}

	// Change History: two switches, Undo and Redo.
	h, err := a.SortingHistory()
	if err != nil {
		t.Fatal(err)
	}
	var mine []HistoryEntry
	for _, e := range h.Entries {
		if e.Store == "avatars" {
			mine = append(mine, e)
		}
	}
	if len(mine) != 2 || mine[0].To != "on" || !mine[0].Current || mine[1].To != "off" || mine[1].Current {
		t.Fatalf("history: %+v", mine)
	}
	if _, err := a.UndoAvatar(mine[0].ID, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !deriveAvatars(a.loadAvatars().file).isOff("orla_penhallow") {
		t.Fatal("undo of turning on should leave it off")
	}
	if _, err := a.UndoAvatar(mine[0].ID, false, time.Now()); err == nil {
		t.Fatal("undo twice should be refused")
	}
	if _, err := a.UndoAvatar(mine[0].ID, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	if !deriveAvatars(a.loadAvatars().file).isOn("orla_penhallow") {
		t.Fatal("redo should turn it on again")
	}

	// Nothing in the logs changed, and nothing was deleted.
	if after := fingerprint(t, logs); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatal("the chat logs changed")
	}
	if st, _ := a.Status(); st.Stats.Lines != 3 {
		t.Fatalf("lines in the archive: %d", st.Stats.Lines)
	}
}

// A new avatar folder is never read by itself: the bell asks; Not now
// keeps it off (and lists it in Settings); Use it reads it in.
func TestNewAvatarFolder(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	avatarLogs(t, logs, map[string]string{"wren_holloway": "lantern"})
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.StartUpdate(true)
	wait(t, a)

	avatarLogs(t, logs, map[string]string{"nell_quarry": "marmalade"})
	a.StartUpdate(true)
	st := wait(t, a)
	if avHits(t, a, "marmalade", nil) != 0 {
		t.Fatal("a new avatar folder was read without asking")
	}
	if len(st.NewAvatars) != 1 || st.NewAvatars[0].Name != "nell_quarry" || st.NewAvatars[0].ID != "avatar-nell_quarry" {
		t.Fatalf("the bell: %+v", st.NewAvatars)
	}
	if r := avatarRow(a.Avatars(), "nell_quarry"); r == nil || !r.New || r.On {
		t.Fatalf("Settings row: %+v", r)
	}

	if _, err := a.UseAvatar("nell_quarry", true, "notnow", time.Now()); err == nil {
		t.Fatal("Not now must keep it off")
	}
	if _, err := a.UseAvatar("nell_quarry", false, "notnow", time.Now()); err != nil {
		t.Fatal(err)
	}
	st, _ = a.Status()
	if len(st.NewAvatars) != 0 {
		t.Fatalf("still asked after Not now: %+v", st.NewAvatars)
	}
	if r := avatarRow(a.Avatars(), "nell_quarry"); r == nil || r.New || r.On {
		t.Fatalf("after Not now: %+v", r)
	}
	a.StartUpdate(true)
	wait(t, a)
	if avHits(t, a, "marmalade", nil) != 0 {
		t.Fatal("read after Not now")
	}
	h, _ := a.SortingHistory()
	if len(h.Entries) == 0 || h.Entries[0].Via != "notnow" || h.Entries[0].Kind != KindAvatar {
		t.Fatalf("history: %+v", h.Entries)
	}

	ch, err := a.UseAvatar("nell_quarry", true, "bell", time.Now())
	if err != nil || !ch.Reading {
		t.Fatalf("Use it: %+v %v", ch, err)
	}
	wait(t, a)
	if avHits(t, a, "marmalade", nil) != 1 {
		t.Fatal("Use it did not read the new avatar")
	}

	// A folder added later keeps the choices already made: an avatar
	// turned off there stays off, a new one is asked about.
	if _, err := a.UseAvatar("nell_quarry", false, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	more := filepath.Join(dir, "more")
	avatarLogs(t, more, map[string]string{"nell_quarry": "quayside", "juno_brightwell": "scones"})
	if _, err := a.AddLogFolder(more, false); err != nil {
		t.Fatal(err)
	}
	a.StartUpdate(true)
	st = wait(t, a)
	if avHits(t, a, "quayside", nil) != 0 || avHits(t, a, "scones", nil) != 0 {
		t.Fatal("a folder added later did not keep the choices")
	}
	if len(st.NewAvatars) != 1 || st.NewAvatars[0].Name != "juno_brightwell" {
		t.Fatalf("the bell after adding a folder: %+v", st.NewAvatars)
	}
}

// A locked folder (-logs) reads what it is told, but the list still
// applies to the avatars inside it.
func TestAvatarsWithLockedLogs(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	avatarLogs(t, logs, map[string]string{"wren_holloway": "lantern", "orla_penhallow": "teapot"})
	state := filepath.Join(dir, "state")
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: state})
	if err != nil {
		t.Fatal(err)
	}
	a.StartUpdate(true)
	wait(t, a)
	if _, err := a.UseAvatar("orla_penhallow", false, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	a.Close()

	other := filepath.Join(dir, "other")
	avatarLogs(t, other, map[string]string{"orla_penhallow": "harbour", "wren_holloway": "kettle"})
	b, err := Open(Config{LogRoots: []string{other}, DataDir: filepath.Join(dir, "data"), StateDir: state, Locked: map[string]string{"logs": "-logs"}})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.StartUpdate(true)
	wait(t, b)
	if avHits(t, b, "kettle", nil) != 1 || avHits(t, b, "harbour", nil) != 0 {
		t.Fatalf("-logs: kettle %d, harbour %d", avHits(t, b, "kettle", nil), avHits(t, b, "harbour", nil))
	}
}

// Reset settings keeps the list; Delete everything lists it to delete;
// a damaged list reads every avatar and is set aside, never overwritten.
func TestAvatarsResetAndDamage(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	avatarLogs(t, logs, map[string]string{"wren_holloway": "lantern", "orla_penhallow": "teapot"})
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"), DefaultLogRoots: []string{logs}})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.StartUpdate(true)
	wait(t, a)
	if _, err := a.UseAvatar("orla_penhallow", false, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "state", avatarsName)
	keep, _ := os.ReadFile(path)

	if err := a.StartReset(reset.Settings, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	wait(t, a)
	if b, _ := os.ReadFile(path); string(b) != string(keep) {
		t.Fatal("Reset settings changed the avatar list")
	}
	plan, err := a.PreviewReset(reset.Everything)
	if err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, p := range plan.Paths() {
		listed = listed || p == path
	}
	if !listed {
		t.Fatal("Delete everything does not list the avatar list")
	}
	if p, _ := a.PreviewReset(reset.Settings); strings.Contains(strings.Join(p.Paths(), "\n"), avatarsName) {
		t.Fatal("Reset settings would delete the avatar list")
	}

	// Damaged: the last good list stands in this run.
	os.WriteFile(path, []byte("{not json"), 0o644)
	if v := a.Avatars(); v.Warn == "" || avatarRow(v, "orla_penhallow").On {
		t.Fatalf("damaged with a good list read before: %+v", v)
	}
	// A new run with no good list to go by reads every avatar.
	a.avMu.Lock()
	a.av = avatarsCache{}
	a.avMu.Unlock()
	if v := a.Avatars(); v.Warn == "" || !avatarRow(v, "orla_penhallow").On {
		t.Fatalf("damaged with nothing to go by: %+v", v)
	}
	if _, err := a.UseAvatar("orla_penhallow", false, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	aside, _ := filepath.Glob(path + ".damaged-*")
	if len(aside) != 1 {
		t.Fatalf("the damaged list was not set aside: %v", aside)
	}
	if b, _ := os.ReadFile(aside[0]); string(b) != "{not json" {
		t.Fatal("the damaged list was changed")
	}
	if !deriveAvatars(a.loadAvatars().file).isOff("orla_penhallow") {
		t.Fatal("the new list does not hold the switch")
	}
}

func TestAvatarNoticeID(t *testing.T) {
	for name, want := range map[string]string{
		"wren_holloway": "avatar-wren_holloway",
		"Wren_Holloway": "avatar-wren_holloway",
		"zoë_ashgrove":  avatarNoticeID("zoë_ashgrove"),
	} {
		got := avatarNoticeID(name)
		if got != want || !noticeID.MatchString(got) {
			t.Errorf("%q: %q", name, got)
		}
	}
	if id := avatarNoticeID("zoë_ashgrove"); !strings.HasPrefix(id, "avatar-") || len(id) != len("avatar-")+8 {
		t.Errorf("accented name: %q", id)
	}
	if id := avatarNoticeID(strings.Repeat("a", 60)); !noticeID.MatchString(id) {
		t.Errorf("long name: %q", id)
	}
}

// Change History names the person added to or taken off a trip's With
// (v0.21.0), and still never the notes.
func TestTripHistoryNamesPeople(t *testing.T) {
	dir := t.TempDir()
	a, err := Open(Config{DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	key := "wren_holloway/somewhere"
	add := func(d travel.Details, from string) {
		t.Helper()
		if _, err := a.travelStore().Add(time.Now(), nil, travel.Entry{Kind: travel.KindTrip, Trip: key, Name: "Quay (2026-11-10)", Details: &d, From: from}); err != nil {
			t.Fatal(err)
		}
	}
	add(travel.Details{Notes: "secret words"}, "")
	add(travel.Details{Notes: "secret words", With: []string{"Maple Fairweather"}}, "details")
	add(travel.Details{Notes: "secret words", With: []string{"Maple Fairweather", "Juno Brightwell"}}, "details")
	add(travel.Details{Notes: "other words", With: []string{"Juno Brightwell"}}, "details")
	h, _, err := a.travelHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 4 {
		t.Fatalf("%d entries", len(h))
	}
	if len(h[0].WithAdded) != 0 || h[0].OtherToo != true {
		t.Errorf("first notes: %+v", h[0])
	}
	if fmt.Sprint(h[1].WithAdded) != "[Maple Fairweather]" || h[1].OtherToo || len(h[1].WithRemoved) != 0 {
		t.Errorf("Add: %+v", h[1])
	}
	if fmt.Sprint(h[2].WithAdded) != "[Juno Brightwell]" || h[2].OtherToo {
		t.Errorf("second Add: %+v", h[2])
	}
	if fmt.Sprint(h[3].WithRemoved) != "[Maple Fairweather]" || !h[3].OtherToo || len(h[3].WithAdded) != 0 {
		t.Errorf("Remove with a notes change: %+v", h[3])
	}
	for _, e := range h {
		if strings.Contains(fmt.Sprintf("%+v", e.Entry), "words") {
			t.Fatal("the notes reached Change History")
		}
	}
}

// Undo of a Not now puts the avatar back in the bell at once, even after
// a check ran in between; Redo takes it out again (v0.21.1).
func TestUndoNotNowAsksAgain(t *testing.T) {
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	avatarLogs(t, logs, map[string]string{"wren_holloway": "lantern"})
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.StartUpdate(true)
	wait(t, a)
	avatarLogs(t, logs, map[string]string{"nell_quarry": "marmalade"})
	a.StartUpdate(true)
	wait(t, a)
	if _, err := a.UseAvatar("nell_quarry", false, "notnow", time.Now()); err != nil {
		t.Fatal(err)
	}
	a.StartUpdate(true) // the check that used to forget it
	wait(t, a)
	h, _ := a.SortingHistory()
	if len(h.Entries) == 0 || h.Entries[0].Via != "notnow" {
		t.Fatalf("history: %+v", h.Entries)
	}
	if _, err := a.UndoAvatar(h.Entries[0].ID, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	st, _ := a.Status()
	if len(st.NewAvatars) != 1 || st.NewAvatars[0].Name != "nell_quarry" {
		t.Fatalf("the bell after Undo: %+v", st.NewAvatars)
	}
	if avHits(t, a, "marmalade", nil) != 0 {
		t.Fatal("read after Undo of Not now")
	}
	if _, err := a.UndoAvatar(h.Entries[0].ID, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if st, _ := a.Status(); len(st.NewAvatars) != 0 {
		t.Fatalf("the bell after Redo: %+v", st.NewAvatars)
	}
}
