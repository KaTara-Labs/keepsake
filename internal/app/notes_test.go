package app

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/archive"
	"keepsake/internal/profiles"
	"keepsake/internal/query"
	"keepsake/internal/reset"
	"keepsake/internal/sorting"
)

// madeUpPNG is a small made-up picture in one colour.
func madeUpPNG(t *testing.T, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 300, 200))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func mine(t *testing.T, a *App, key string) Mine {
	t.Helper()
	v, err := a.Profile(key, "", profileToday)
	if err != nil {
		t.Fatal(err)
	}
	return v.Mine
}

func mustSave(t *testing.T, a *App, key string, n profiles.Notes) {
	t.Helper()
	if _, err := a.SaveNotes(key, n, now); err != nil {
		t.Fatalf("save %+v: %v", n, err)
	}
}

func profileEntries(t *testing.T, a *App) []HistoryEntry {
	t.Helper()
	h, err := a.SortingHistory()
	if err != nil {
		t.Fatal(err)
	}
	var out []HistoryEntry
	for _, e := range h.Entries {
		if e.Store == "profiles" {
			out = append(out, e)
		}
	}
	return out
}

// mineFiles fingerprints profiles.json, its copy and the pictures.
func mineFiles(t *testing.T, a *App) map[string]string {
	t.Helper()
	out := map[string]string{}
	for k, v := range tree(t, a.nb.Dir()) {
		if archive.IsProfilesFile(k) || strings.HasPrefix(k, archive.PicturesDir+"/") {
			out[k] = v
		}
	}
	return out
}

// TestNotesSaveLimitsUndo: notes are saved, changed and cleared as
// entries in the Inbox Archive; saving the same adds nothing; the limits
// refuse and save nothing; Undo and Redo work; only friends have notes;
// the chat logs, the chunks and the search index stay byte for byte.
func TestNotesSaveLimitsUndo(t *testing.T) {
	a, dir := openProfileApp(t)
	logs := filepath.Join(dir, "logs")
	before, nbBefore, stateBefore := tree(t, logs), tree(t, a.nb.Dir()), tree(t, filepath.Join(dir, "state"))

	mustSave(t, a, "tamsin reed", profiles.Notes{Rezday: " Mar 5 ", Met: "Attic Box lantern talk", Notes: "Loves lighthouses.\r\nAlways online after dinner.", Tags: []string{"Attic Box crew", " lantern  talk ", "attic box CREW", ""}})
	m := mine(t, a, "tamsin reed")
	if m.Notes.Rezday != "Mar 5" || m.Notes.Notes != "Loves lighthouses.\nAlways online after dinner." || strings.Join(m.Notes.Tags, "|") != "Attic Box crew|lantern talk" {
		t.Fatalf("saved: %+v", m.Notes)
	}
	// The same again adds no entry.
	mustSave(t, a, "tamsin reed", m.Notes)
	if n := len(profileEntries(t, a)); n != 1 {
		t.Errorf("%d entries after saving the same", n)
	}
	mustSave(t, a, "tamsin reed", profiles.Notes{Rezday: "Mar 6", Tags: m.Notes.Tags})

	// Limits: refused with a plain message, nothing saved, nothing cut.
	long := strings.Repeat("é", MaxNoteField+1)
	tags := make([]string, MaxTags+1)
	for i := range tags {
		tags[i] = "tag " + strings.Repeat("x", i+1)
	}
	for name, n := range map[string]profiles.Notes{
		"rezday": {Rezday: long}, "met": {Met: long}, "notes": {Notes: strings.Repeat("n", MaxNotes+1)},
		"a tag": {Tags: []string{long}}, "13 tags": {Tags: tags},
	} {
		_, err := a.SaveNotes("tamsin reed", n, now)
		var qe *query.Error
		if !errors.As(err, &qe) || !strings.Contains(qe.Msg, "Nothing was saved") && !strings.Contains(qe.Msg, "at most") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Exactly at the limits is fine.
	mustSave(t, a, "tamsin reed", profiles.Notes{Rezday: strings.Repeat("é", MaxNoteField), Notes: strings.Repeat("n", MaxNotes), Tags: tags[:MaxTags]})
	entries := profileEntries(t, a)
	if len(entries) != 3 || entries[0].To != "changed" || entries[2].To != "added" || entries[0].Kind != profiles.KindNotes || entries[0].Name != "Tamsin Reed" {
		t.Fatalf("Change History: %+v", entries)
	}
	// Undo the last two: the first notes are back. Redo one.
	for _, e := range entries[:2] {
		if _, err := a.UndoProfile(e.ID, false, now); err != nil {
			t.Fatal(err)
		}
	}
	if got := mine(t, a, "tamsin reed").Notes; got.Rezday != "Mar 5" {
		t.Errorf("after undo: %+v", got)
	}
	if _, err := a.UndoProfile(entries[0].ID, false, now); err == nil {
		t.Error("undone twice")
	}
	if _, err := a.UndoProfile(entries[1].ID, true, now); err != nil {
		t.Fatal(err)
	}
	if got := mine(t, a, "tamsin reed").Notes; got.Rezday != "Mar 6" {
		t.Errorf("after redo: %+v", got)
	}
	// Clearing is a save too.
	mustSave(t, a, "tamsin reed", profiles.Notes{})
	if e := profileEntries(t, a)[0]; e.To != "cleared" || !e.Current {
		t.Errorf("clear: %+v", e)
	}
	// Only Friends rows.
	if _, err := a.SaveNotes("harbour folk", profiles.Notes{Notes: "x"}, now); err == nil {
		t.Error("notes saved for a group")
	}
	if _, err := a.SaveNotes("nobody here", profiles.Notes{Notes: "x"}, now); err == nil {
		t.Error("notes saved for no row")
	}

	sameTree(t, "chat logs", before, tree(t, logs))
	nbAfter := tree(t, a.nb.Dir())
	for k := range mineFiles(t, a) {
		delete(nbAfter, k)
	}
	sameTree(t, "the archive's chunks and lists", nbBefore, nbAfter)
	sameTree(t, "settings and search index", withoutJournal(stateBefore), withoutJournal(tree(t, filepath.Join(dir, "state"))))
}

// withoutJournal leaves out SQLite's own journal files, which reading the
// index may touch; the index itself must not change.
func withoutJournal(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if !strings.HasSuffix(k, "-wal") && !strings.HasSuffix(k, "-shm") && !strings.HasSuffix(k, "-journal") {
			out[k] = v
		}
	}
	return out
}

// TestPictureThroughTheApp: a picture is kept once, shows on the list row,
// can be removed and brought back with Undo; a bad file is refused and
// nothing is saved.
func TestPictureThroughTheApp(t *testing.T) {
	a, _ := openProfileApp(t)
	src := madeUpPNG(t, color.NRGBA{R: 200, G: 120, B: 40, A: 255})
	if _, err := a.SetPicture("tamsin reed", src, now); err != nil {
		t.Fatal(err)
	}
	m := mine(t, a, "tamsin reed")
	if m.Picture == "" || m.Shown != m.Picture {
		t.Fatalf("picture: %+v", m)
	}
	// The same file again: no new entry, one file.
	if added, err := a.SetPicture("tamsin reed", src, now); err != nil || len(added) != 0 {
		t.Errorf("same picture again: %v %v", added, err)
	}
	if files, _ := os.ReadDir(a.profilesStore().PicturesDir()); len(files) != 1 {
		t.Errorf("%d files in the pictures folder", len(files))
	}
	l, _ := a.Lists("")
	if pics := a.Pictures(l.Rows); pics["tamsin reed"] != m.Picture || len(pics) != 1 {
		t.Errorf("list pictures: %v", pics)
	}
	// Refused files save nothing.
	n := len(profileEntries(t, a))
	for _, bad := range [][]byte{[]byte("not a picture"), append([]byte("RIFF\x00\x00\x00\x00WEBP"), make([]byte, 30)...)} {
		if _, err := a.SetPicture("tamsin reed", bad, now); err == nil {
			t.Error("a bad file was kept")
		}
	}
	if len(profileEntries(t, a)) != n {
		t.Error("a refused picture added an entry")
	}
	// Remove, then Undo the removal.
	if _, err := a.RemovePicture("tamsin reed", now); err != nil {
		t.Fatal(err)
	}
	if got := mine(t, a, "tamsin reed"); got.Picture != "" {
		t.Errorf("still there: %+v", got)
	}
	if _, err := a.RemovePicture("tamsin reed", now); err == nil {
		t.Error("removed a picture that is not there")
	}
	e := profileEntries(t, a)[0]
	if e.To != "removed" {
		t.Fatalf("entry: %+v", e)
	}
	if _, err := a.UndoProfile(e.ID, false, now); err != nil {
		t.Fatal(err)
	}
	if got := mine(t, a, "tamsin reed"); got.Picture != m.Picture {
		t.Errorf("undo did not bring it back: %+v", got)
	}
}

// TestNotesMergeSplitUndo: merging rows never loses anything. Each row's
// notes stay its own and are shown together under the merged row, with
// how it was joined; unmerging, undoing and splitting give each row back
// what it had.
func TestNotesMergeSplitUndo(t *testing.T) {
	a, _ := openProfileApp(t)
	mustSave(t, a, "tamsin reed", profiles.Notes{Rezday: "Mar 5", Tags: []string{"lantern talk"}})
	mustSave(t, a, "bryn hale", profiles.Notes{Notes: "Owes me a boat ride.", Tags: []string{"sailing"}})
	if _, err := a.SetPicture("bryn hale", madeUpPNG(t, color.NRGBA{B: 200, A: 255}), now); err != nil {
		t.Fatal(err)
	}
	bryn := mine(t, a, "bryn hale")

	mustDecide(t, a, Decision{Action: "merge", Key: "bryn hale", To: "tamsin reed", ToName: "Tamsin Reed"})
	m := mine(t, a, "tamsin reed")
	if m.Notes.Rezday != "Mar 5" || len(m.Joined) != 1 || m.Joined[0].Key != "bryn hale" || m.Joined[0].How != "merged" ||
		m.Joined[0].Notes.Notes != "Owes me a boat ride." || m.Shown != bryn.Picture || m.ShownFrom != "Bryn Hale" || m.Picture != "" {
		t.Fatalf("merged row: %+v", m)
	}
	l, _ := a.Lists("")
	if pics := a.Pictures(l.Rows); pics["tamsin reed"] != bryn.Picture {
		t.Errorf("the merged row's list picture: %v", pics)
	}
	// Saving on the merged row changes only its own notes.
	mustSave(t, a, "tamsin reed", profiles.Notes{Rezday: "Mar 7"})
	if m := mine(t, a, "tamsin reed"); m.Joined[0].Notes.Notes != "Owes me a boat ride." {
		t.Errorf("the joined row's notes changed: %+v", m.Joined)
	}
	// Undo the merge (the newest sorting decision): Bryn has its own back.
	h, _ := a.SortingHistory()
	var mergeID int
	for _, e := range h.Entries {
		if e.Kind == sorting.KindMerge && e.Store == "" {
			mergeID = e.ID
		}
	}
	mustDecide(t, a, Decision{Action: "undo", ID: mergeID})
	if m := mine(t, a, "bryn hale"); m.Notes.Notes != "Owes me a boat ride." || m.Picture != bryn.Picture || len(m.Joined) != 0 {
		t.Errorf("after undoing the merge, Bryn: %+v", m)
	}
	if m := mine(t, a, "tamsin reed"); len(m.Joined) != 0 || m.Notes.Rezday != "Mar 7" {
		t.Errorf("after undoing the merge, Tamsin: %+v", m)
	}
	// Redo, then Unmerge: the same again.
	mustDecide(t, a, Decision{Action: "redo", ID: mergeID})
	if m := mine(t, a, "tamsin reed"); len(m.Joined) != 1 {
		t.Errorf("after redo: %+v", m)
	}
	mustDecide(t, a, Decision{Action: "unmerge", Key: "tamsin reed"})
	if m := mine(t, a, "bryn hale"); m.Notes.Notes != "Owes me a boat ride." {
		t.Errorf("after unmerge: %+v", m)
	}
}

// TestNotesSplitOff: a name that had notes of its own while it was a row
// shows them under the row it joins, and keeps them when it is split off
// again; undoing the split joins them again.
func TestNotesSplitOff(t *testing.T) {
	a, _ := openSuggest(t)
	copyRow, ok := rowIn(t, a, sorting.Friends, "Ada Quill-Attic Box")
	if !ok {
		t.Fatal("no copy row")
	}
	mustSave(t, a, copyRow.Key, profiles.Notes{Met: "on the other computer"})
	mustSave(t, a, "ada quill", profiles.Notes{Met: "at the harbour"})
	mustAnswer(t, a, Answer{Action: "yes", ID: tailCard})
	ada, name := splitRow(t, a, "Ada Quill-Attic Box")
	v, err := a.Profile(ada.Key, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if v.Mine.Notes.Met != "at the harbour" || len(v.Mine.Joined) != 1 || v.Mine.Joined[0].Notes.Met != "on the other computer" || v.Mine.Joined[0].How != "copy" {
		t.Fatalf("joined by a Yes: %+v", v.Mine)
	}
	mustDecide(t, a, Decision{Action: "split", Key: ada.Key, To: name.Key})
	split, ok := rowIn(t, a, sorting.Friends, "Ada Quill-Attic Box")
	if !ok {
		t.Fatal("not split off")
	}
	if v, _ := a.Profile(split.Key, "", now); v.Mine.Notes.Met != "on the other computer" {
		t.Errorf("the split-off name lost its notes: %+v", v.Mine)
	}
	if v, _ := a.Profile(ada.Key, "", now); v.Mine.Notes.Met != "at the harbour" || len(v.Mine.Joined) != 0 {
		t.Errorf("the row after the split: %+v", v.Mine)
	}
	mustDecide(t, a, Decision{Action: "undo", ID: lastSorting(t, a).ID})
	if v, _ := a.Profile(ada.Key, "", now); len(v.Mine.Joined) != 1 {
		t.Errorf("after undoing the split: %+v", v.Mine)
	}
}

// lastSorting is the newest sorting decision (not a picture or notes
// save).
func lastSorting(t *testing.T, a *App) HistoryEntry {
	t.Helper()
	h, _ := a.SortingHistory()
	for _, e := range h.Entries {
		if e.Store == "" {
			return e
		}
	}
	t.Fatal("no sorting decision")
	return HistoryEntry{}
}

// TestNotesBackupHealthResets: the backup copies profiles.json and the
// pictures, checked, and a second backup copies nothing; a folder restored
// from the backup shows the same notes and picture; the health check
// passes them, and a missing picture is only a note; Reset settings and
// Delete search index keep both byte for byte; Delete everything removes
// both and says so first.
func TestNotesBackupHealthResets(t *testing.T) {
	a, dir, logs := openReset(t)
	cobalt, ok := rowIn(t, a, sorting.Friends, "Cobalt Quill")
	if !ok {
		t.Fatal("no Cobalt Quill")
	}
	mustSave(t, a, cobalt.Key, profiles.Notes{Rezday: "Jul 9", Notes: "Likes kites.", Tags: []string{"kites"}})
	if _, err := a.SetPicture(cobalt.Key, madeUpPNG(t, color.NRGBA{G: 180, A: 255}), now); err != nil {
		t.Fatal(err)
	}
	files := mineFiles(t, a)
	if len(files) != 3 { // profiles.json, its .bak, one picture
		t.Fatalf("files: %v", files)
	}
	before := mine(t, a, cobalt.Key)

	backupDir := filepath.Join(dir, "usb", "backup")
	if err := a.StartBackup(false); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK || r.Backup.Copied == 0 {
		t.Fatalf("backup: %+v", r)
	}
	inBackup := tree(t, filepath.Join(backupDir, archive.NotebooksDir, a.Computer.ID))
	for k, v := range files {
		if inBackup[k] != v {
			t.Errorf("the backup lacks %s", k)
		}
	}
	if err := a.StartBackup(false); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK || r.Backup.Copied != 0 {
		t.Errorf("second backup copied %+v", r.Backup)
	}

	// The health check: intact, with the picture checked.
	if err := a.StartCheck(); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); r.Check == nil || len(r.Check.Problems) != 0 || r.Check.Pictures != 1 || len(r.Check.Notes) != 0 {
		t.Errorf("check: %+v", r.Check)
	} else {
		for _, o := range r.Check.Others {
			if strings.Contains(o.Path, archive.ProfilesName) || strings.Contains(o.Path, archive.PicturesDir) {
				t.Errorf("reported as %s: %s", o.Kind, o.Path)
			}
		}
	}

	// Reset settings and Delete search index keep both.
	for _, level := range []string{reset.Settings, reset.Index} {
		if err := a.StartReset(level, ConfirmWord); err != nil {
			t.Fatal(err)
		}
		waitJob(t, a)
		wait(t, a)
		sameTree(t, "pictures and notes after "+level, files, mineFiles(t, a))
	}
	if after := mine(t, a, cobalt.Key); after.Notes.Rezday != "Jul 9" || after.Picture != before.Picture {
		t.Errorf("after the resets: %+v", after)
	}

	// A missing picture is a plain note; nothing else is a problem.
	pic := filepath.Join(a.profilesStore().PicturesDir(), before.Picture)
	saved, _ := os.ReadFile(pic)
	os.Remove(pic)
	if err := a.StartCheck(); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); r.Check == nil || len(r.Check.Problems) != 0 || len(r.Check.Notes) != 1 || !strings.Contains(r.Check.Notes[0].What, "missing; the rest is fine") {
		t.Errorf("check with a missing picture: %+v", r.Check)
	}
	os.WriteFile(pic, saved, 0o644)

	// Delete everything says what goes, then removes both.
	v, err := a.PreviewReset(reset.Everything)
	if err != nil || v.Profiles != 2 || v.Pictures != 1 {
		t.Fatalf("preview: %d saves, %d pictures, %v", v.Profiles, v.Pictures, err)
	}
	found := false
	for _, g := range v.Groups {
		if strings.HasPrefix(g.What, "Your friends' pictures and notes") && g.Files == 3 {
			found = true
		}
	}
	if !found {
		t.Errorf("no pictures-and-notes line in the box: %+v", v.Groups)
	}
	old := a.nb.Dir()
	logsBefore := tree(t, logs)
	if err := a.StartReset(reset.Everything, ConfirmWord); err != nil {
		t.Fatal(err)
	}
	waitJob(t, a)
	left := tree(t, old)
	if len(left) != 1 || left["my notes.txt"] == "" {
		t.Errorf("left in the old notebook: %v", left)
	}
	if _, err := os.Stat(filepath.Join(old, archive.PicturesDir)); !errors.Is(err, os.ErrNotExist) {
		t.Error("the pictures folder is still there")
	}
	sameTree(t, "chat logs after Delete everything", logsBefore, tree(t, logs))
	sameTree(t, "the backup after Delete everything", inBackup, tree(t, filepath.Join(backupDir, archive.NotebooksDir, filepath.Base(old))))
}

// TestNotesFromABackupFolder: Keepsake opened on a folder restored from a
// backup (same computer) shows the same notes and picture.
func TestNotesFromABackupFolder(t *testing.T) {
	a, dir, logs := openReset(t)
	cobalt, _ := rowIn(t, a, sorting.Friends, "Cobalt Quill")
	mustSave(t, a, cobalt.Key, profiles.Notes{Met: "kite festival", Tags: []string{"kites"}})
	if _, err := a.SetPicture(cobalt.Key, madeUpPNG(t, color.NRGBA{R: 90, G: 30, B: 160, A: 255}), now); err != nil {
		t.Fatal(err)
	}
	before := mine(t, a, cobalt.Key)
	if err := a.StartBackup(false); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); !r.OK {
		t.Fatalf("backup: %+v", r)
	}
	a.Close()

	// Restore by hand: copy the backup's notebooks folder into a new
	// folder, as the restore note says, and open Keepsake on it.
	restored := filepath.Join(dir, "restored")
	src := filepath.Join(dir, "usb", "backup", archive.NotebooksDir)
	filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		b, _ := os.ReadFile(p)
		os.MkdirAll(filepath.Join(restored, archive.NotebooksDir, filepath.Dir(rel)), 0o755)
		return os.WriteFile(filepath.Join(restored, archive.NotebooksDir, rel), b, 0o644)
	})
	b, err := Open(Config{LogRoots: []string{logs}, DataDir: restored, StateDir: filepath.Join(dir, "state")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	b.StartUpdate(true)
	wait(t, b)
	got := mine(t, b, cobalt.Key)
	if got.Notes.Met != "kite festival" || got.Picture != before.Picture {
		t.Errorf("restored: %+v, was %+v", got, before)
	}
	if err := profiles.CheckFile(filepath.Join(b.profilesStore().PicturesDir(), got.Picture)); err != nil {
		t.Errorf("restored picture: %v", err)
	}
}
