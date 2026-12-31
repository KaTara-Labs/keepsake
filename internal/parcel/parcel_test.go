package parcel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
)

// comp is one made-up computer: its archive, its settings folder and what
// it knows about parcels.
type comp struct {
	src Source
	rec *Record
}

func newComp(t *testing.T, id string) *comp {
	t.Helper()
	root := t.TempDir()
	return &comp{src: Source{DataDir: filepath.Join(root, "data"), Computer: id, Name: "Made-up " + id, App: "1.2.0"}, rec: OpenRecord(filepath.Join(root, "state"))}
}

func (c *comp) book(rel ...string) string {
	return filepath.Join(append([]string{c.src.DataDir, archive.NotebooksDir}, rel...)...)
}

// chat archives n made-up lines in one new chunk, with the manifest after.
func (c *comp) chat(t *testing.T, who string, n int) {
	t.Helper()
	nb, err := archive.OpenNotebook(c.src.DataDir, c.src.Computer)
	if err != nil {
		t.Fatal(err)
	}
	w, err := nb.NewWriter()
	if err != nil {
		t.Fatal(err)
	}
	for i := range n {
		text := fmt.Sprintf("made-up line %d from %s", i, c.src.Computer)
		if err := w.Add(archive.Record{T: archive.TypeLine, FP: archive.SumBytes([]byte(who + text))[:32], Avatar: "ivo_lark", File: who + ".txt", Line: i + 1, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	ms, err := archive.LoadManifests(c.src.DataDir, c.src.Computer, c.src.Name)
	if err != nil {
		t.Fatal(err)
	}
	ms.Record("ivo_lark/"+who+".txt", archive.FileState{Size: int64(n), ModTime: 1})
	ms.SetRead("/somewhere/private/"+who+".txt", archive.ReadMark{Bytes: int64(n)})
	if err := ms.Save(c.src.DataDir); err != nil {
		t.Fatal(err)
	}
}

func (c *comp) sorting(t *testing.T, ids ...int) {
	t.Helper()
	var e []string
	for _, id := range ids {
		e = append(e, fmt.Sprintf(`{"id":%d,"kind":"hide","key":"bryn hale","to":"hidden","by":"you"}`, id))
	}
	if err := os.WriteFile(c.book(c.src.Computer, archive.SortingName), []byte(`{"version":2,"entries":[`+strings.Join(e, ",")+`]}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (c *comp) drop(t *testing.T, box string) DropResult {
	t.Helper()
	res, err := Drop(context.Background(), box, c.src, c.rec, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (c *comp) look(t *testing.T, box string) []Found {
	t.Helper()
	f, err := Look(box, c.src.Computer, c.rec.Get())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (c *comp) pick(t *testing.T, box string, l List) PickResult {
	t.Helper()
	res, err := PickUp(context.Background(), box, c.src.DataDir, c.src.Computer, l, c.rec, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Finish(c.rec, l, res.Waiting+res.Differs == 0); err != nil {
		t.Fatal(err)
	}
	return res
}

func files(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(root, p)
			out[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	return out
}

// pair is computer A with a parcel in a box, and B that said yes to it.
func pair(t *testing.T) (a, b *comp, box string) {
	t.Helper()
	fsretry.Waits = nil
	a, b, box = newComp(t, "willow-0000000a"), newComp(t, "harbor-0000000b"), t.TempDir()
	a.chat(t, "tamsin reed", 3)
	a.sorting(t, 1)
	a.drop(t, box)
	f := b.look(t, box)
	if len(f) != 1 || f[0].Status != Ask || f[0].List.Name != a.src.Name {
		t.Fatalf("a computer not seen before: %+v", f)
	}
	if err := Answer(b.rec, f[0].List, true); err != nil {
		t.Fatal(err)
	}
	return a, b, box
}

func (c *comp) ready(t *testing.T, box string) List {
	t.Helper()
	f := c.look(t, box)
	if len(f) != 1 || f[0].Status != Ready {
		t.Fatalf("not ready: %+v", f)
	}
	return f[0].List
}

func TestDropAndPickUp(t *testing.T) {
	a, b, box := pair(t)
	res := b.pick(t, box, b.ready(t, box))
	if res.Waiting != 0 || res.Chunks != 1 {
		t.Fatalf("pick-up: %+v", res)
	}
	src, got := files(t, a.book(a.src.Computer)), files(t, b.book(a.src.Computer))
	for name, want := range src {
		if name == archive.ManifestName {
			if strings.Contains(got[name], "private") || strings.Contains(got[name], "reads") {
				t.Error("the manifest tells where the logs are")
			}
			continue
		}
		if got[name] != want {
			t.Errorf("%s is not the same", name)
		}
	}
	for name := range files(t, box) {
		if strings.HasSuffix(name, ".tmp") {
			t.Errorf("left behind: %s", name)
		}
	}
	if f := b.look(t, box); !f[0].Done {
		t.Error("the parcel is picked up again")
	}
	if News(box, a.src, a.rec.Get()) {
		t.Error("something new right after a drop")
	}
	// Nothing new: nothing written, and the same drop stays, however often.
	before := files(t, box)
	for range 3 {
		if r := a.drop(t, box); r.Files != 0 {
			t.Errorf("a second drop copied %d files", r.Files)
		}
	}
	for name, was := range before {
		if files(t, box)[name] != was {
			t.Errorf("%s changed with nothing new", name)
		}
	}
	// More chat and a new choice: only those go.
	a.chat(t, "bryn hale", 2)
	a.sorting(t, 1, 2)
	if !News(box, a.src, a.rec.Get()) {
		t.Error("new chat is not news")
	}
	if r := a.drop(t, box); r.Files != 4 { // chunk, sorting, checksums, manifest
		t.Errorf("copied %d files, want 4", r.Files)
	}
	if r := b.pick(t, box, b.ready(t, box)); r.Files != 4 || r.Chunks != 1 {
		t.Errorf("picked up %+v", r)
	}
	if k := b.rec.Get().Known[a.src.Computer]; len(k.Placed) != 1 || k.Placed[0] != a.src.Computer {
		t.Errorf("placed: %+v", k)
	}
}

// TestHalfArrived: files still syncing, damaged or changed since the list
// was written wait, the lists that describe the chunks wait with them, and
// the next look finishes the job.
func TestHalfArrived(t *testing.T) {
	a, b, box := pair(t)
	l := b.ready(t, box)
	base := filepath.Join(box, FolderName, a.src.Computer, archive.NotebooksDir, a.src.Computer)
	chunk := filepath.Join(base, archive.ChunkFile(1))
	whole, err := os.ReadFile(chunk)
	if err != nil {
		t.Fatal(err)
	}
	damaged := bytes.Clone(whole)
	damaged[len(damaged)/2] ^= 0xff
	for what, body := range map[string][]byte{"missing": nil, "cut short": whole[:len(whole)/2], "damaged": damaged} {
		os.Remove(chunk)
		if body != nil {
			os.WriteFile(chunk, body, 0o644)
		}
		res := b.pick(t, box, l)
		if res.Waiting == 0 || res.Chunks != 0 {
			t.Errorf("%s: %+v", what, res)
		}
		if _, err := os.Stat(b.book(a.src.Computer, archive.ManifestName)); err == nil {
			t.Fatalf("%s: the manifest is in before its chunk", what)
		}
		if b.look(t, box)[0].Done {
			t.Errorf("%s: counts as picked up", what)
		}
	}
	os.WriteFile(chunk, whole, 0o644)
	if res := b.pick(t, box, l); res.Waiting != 0 || res.Chunks != 1 {
		t.Errorf("once it is whole: %+v", res)
	}
	// No list yet, half a list, a copy a sync service made: nothing to use.
	list := filepath.Join(box, FolderName, a.src.Computer, ListName)
	body, _ := os.ReadFile(list)
	os.WriteFile(list, body[:len(body)/2], 0o644)
	if f := b.look(t, box); f[0].Status != Waiting || f[0].List.Name != a.src.Name {
		t.Errorf("half a list: %+v", f)
	}
	os.Remove(list)
	os.WriteFile(filepath.Join(filepath.Dir(list), "parcel (Made-up's conflicted copy 2026-12-28).json"), body, 0o644)
	if f := b.look(t, box); f[0].Status != Waiting {
		t.Errorf("a conflicted copy was read: %+v", f)
	}
	os.MkdirAll(filepath.Join(box, FolderName, a.src.Computer+" (conflicted copy)"), 0o755)
	if f := b.look(t, box); len(f) != 1 {
		t.Errorf("a conflicted folder counts: %+v", f)
	}
}

// TestOldParcelBack: a sync service brings an older parcel back, or the two
// computers share an archive as well: nothing newer is written over, and
// this computer still knows its own older drop.
func TestOldParcelBack(t *testing.T) {
	a, b, box := pair(t)
	dir := filepath.Join(box, FolderName)
	old := files(t, dir)
	a.chat(t, "bryn hale", 2)
	a.sorting(t, 1, 2, 3)
	a.drop(t, box)
	b.pick(t, box, b.ready(t, box))
	want := files(t, b.book(a.src.Computer))
	for name, body := range old {
		os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(body), 0o644)
	}
	b.pick(t, box, b.ready(t, box))
	for name, was := range files(t, b.book(a.src.Computer)) {
		if want[name] != was {
			t.Errorf("%s went back to an older one", name)
		}
	}
	a.drop(t, box) // its own older parcel is still its own
	if f := b.ready(t, box); len(f.Files) == 0 {
		t.Error("no list after the next drop")
	}
}

func TestSameID(t *testing.T) {
	a, _, box := pair(t)
	twin := newComp(t, a.src.Computer)
	twin.chat(t, "other person", 1)
	before := files(t, box)
	if _, err := Drop(context.Background(), box, twin.src, twin.rec, nil); err != ErrSameID {
		t.Fatalf("a second computer with one ID: %v", err)
	}
	// Even when the whole settings folder was copied over, token and all,
	// before the first one dropped off again.
	st := a.rec.Get()
	twin.rec.Update(func(s *State) { *s = st })
	a.chat(t, "bryn hale", 1)
	a.drop(t, box)
	after := files(t, box)
	if _, err := Drop(context.Background(), box, twin.src, twin.rec, nil); err != ErrSameID {
		t.Fatalf("a copied settings folder: %v", err)
	}
	if len(before) >= len(after) {
		t.Error("the first computer could not drop off")
	}
	for name, was := range files(t, box) {
		if after[name] != was {
			t.Errorf("%s was changed by the second computer", name)
		}
	}
}

func TestAnswers(t *testing.T) {
	a, b, box := pair(t)
	l := b.ready(t, box)
	Answer(b.rec, l, false)
	if f := b.look(t, box); f[0].Status != Refused {
		t.Errorf("after no: %+v", f[0].Status)
	}
	Answer(b.rec, l, true)
	list := filepath.Join(box, FolderName, a.src.Computer, ListName)
	rewrite := func(change func(*List)) {
		n := l
		change(&n)
		body, _ := json.Marshal(n)
		os.WriteFile(list, body, 0o644)
	}
	rewrite(func(l *List) { l.Token = "another" })
	if f := b.look(t, box); f[0].Status != Changed {
		t.Errorf("another computer behind the same ID: %+v", f[0].Status)
	}
	rewrite(func(l *List) { l.Format = Format + 1 })
	if f := b.look(t, box); f[0].Status != Newer {
		t.Errorf("a newer parcel: %+v", f[0].Status)
	}
}

// TestOnlyKeepsakesFiles: a list that names anything else, or another
// computer's folder, or steps out of the archive, puts nothing there.
func TestOnlyKeepsakesFiles(t *testing.T) {
	a, b, box := pair(t)
	l := b.ready(t, box)
	base := filepath.Join(box, FolderName, a.src.Computer)
	body := []byte(`{"version":2,"entries":[{"id":99}]}`)
	f := func(path string) File {
		return File{Path: path, Size: int64(len(body)), SHA256: archive.SumBytes(body)}
	}
	l.Files = nil
	for _, p := range []string{
		"notebooks/" + b.src.Computer + "/sorting.json", "notebooks/harbor-0000000c/sorting.json",
		"notebooks/" + a.src.Computer + "/../../escape.json", "notebooks/../sorting.json", "../sorting.json", "/sorting.json",
		"notebooks/" + a.src.Computer + "/run.exe", "notebooks/" + a.src.Computer + "/sorting.json.bak",
		"notebooks/" + a.src.Computer + "/pictures/x.png", `notebooks\` + a.src.Computer + `\sorting.json`,
	} {
		to := filepath.Join(base, filepath.FromSlash(p))
		if strings.HasPrefix(to, box) {
			os.MkdirAll(filepath.Dir(to), 0o755)
			os.WriteFile(to, body, 0o644)
		}
		l.Files = append(l.Files, f(p))
	}
	if res := b.pick(t, box, l); res.Files != 0 {
		t.Errorf("took %d files", res.Files)
	}
	if got := files(t, b.src.DataDir); len(got) != 0 {
		t.Errorf("in the archive: %d files", len(got))
	}
}

// TestStopAndFull: a stop or a full drive leaves the box's last whole
// parcel in use, and the next drop finishes.
func TestStopAndFull(t *testing.T) {
	a, b, box := pair(t)
	a.chat(t, "bryn hale", 2)
	ctx, stop := context.WithCancel(context.Background())
	res, err := Drop(ctx, box, a.src, a.rec, func(p Progress) {
		if p.Files == 1 {
			stop()
		}
	})
	if err != nil || !res.Stopped {
		t.Fatalf("stopped: %+v %v", res, err)
	}
	if !News(box, a.src, a.rec.Get()) {
		t.Error("a stopped drop counts as done")
	}
	if r := b.pick(t, box, b.ready(t, box)); r.Waiting != 0 || r.Chunks != 1 {
		t.Errorf("the parcel before is not whole: %+v", r)
	}
	fsretry.Fault = func(op, path string) error {
		if strings.HasPrefix(path, box) {
			return os.ErrPermission
		}
		return nil
	}
	_, err = Drop(context.Background(), box, a.src, a.rec, nil)
	fsretry.Fault = nil
	if err == nil || !News(box, a.src, a.rec.Get()) {
		t.Errorf("a box that cannot be written to: %v", err)
	}
	a.drop(t, box)
	if r := b.pick(t, box, b.ready(t, box)); r.Chunks != 1 {
		t.Errorf("after the next drop: %+v", r)
	}
	if _, err := Drop(context.Background(), filepath.Join(box, "gone"), a.src, a.rec, nil); err != ErrNoFolder {
		t.Errorf("no folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(box, "gone")); err == nil {
		t.Error("made the folder the user picked")
	}
}

// TestDamagedAtHome: a damaged chunk is never dropped off, a good copy
// already in the box stays, and one that differs at the other end is not
// written over.
func TestDamagedAtHome(t *testing.T) {
	a, b, box := pair(t)
	a.chat(t, "bryn hale", 2)
	os.WriteFile(a.book(a.src.Computer, archive.ChunkFile(2)), []byte("not a chunk"), 0o644)
	if res := a.drop(t, box); res.Damaged != 1 {
		t.Errorf("damaged: %+v", res)
	}
	l := b.ready(t, box)
	for _, f := range l.Files {
		if strings.HasSuffix(f.Path, archive.ChunkFile(2)) {
			t.Error("the damaged chunk is listed")
		}
	}
	b.pick(t, box, l)
	ms, _ := archive.LoadManifests(b.src.DataDir, b.src.Computer, "")
	if ms.Seen("ivo_lark/bryn hale.txt", archive.FileState{Size: 2, ModTime: 1}) {
		t.Error("the log of the damaged chunk counts as archived")
	}

	c := newComp(t, "meadow-0000000c")
	Answer(c.rec, l, true)
	os.MkdirAll(c.book(a.src.Computer), 0o755)
	other := c.book(a.src.Computer, archive.ChunkFile(1))
	os.WriteFile(other, []byte("something else"), 0o644)
	if res := c.pick(t, box, l); res.Differs != 1 {
		t.Errorf("differs: %+v", res)
	}
	if got, _ := os.ReadFile(other); string(got) != "something else" {
		t.Error("a chunk was written over")
	}
}

func TestTarget(t *testing.T) {
	root := t.TempDir()
	data, box := filepath.Join(root, "archive"), filepath.Join(root, "box")
	for _, d := range []string{data, filepath.Join(box, FolderName), filepath.Join(data, "sub")} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(filepath.Join(root, "file"), nil, 0o644)
	avoid := []Avoid{{data, "your archive folder"}}
	for _, bad := range []string{"", "relative", data, filepath.Join(data, "sub"), filepath.Join(root, "missing"), filepath.Join(root, "file")} {
		if got, err := Target(bad, avoid); err == nil {
			t.Errorf("%q allowed as %q", bad, got)
		}
	}
	if _, err := Target(box, []Avoid{{filepath.Join(box, FolderName, "archive"), "your archive folder"}}); err == nil {
		t.Error("an archive inside the parcels allowed")
	}
	for _, good := range []string{box, filepath.Join(box, FolderName), root} {
		if got, err := Target(good, avoid); err != nil || (got != box && got != root) {
			t.Errorf("%q: %q %v", good, got, err)
		}
	}
}

func TestRecord(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	r := OpenRecord(dir)
	r.Update(func(s *State) { s.Token = "x"; s.LastPick = &time.Time{} })
	if OpenRecord(dir).Get().Token != "x" {
		t.Error("not kept")
	}
	os.WriteFile(filepath.Join(dir, StateName), []byte("{"), 0o644)
	if s := OpenRecord(dir).Get(); s.Token != "" || s.Known == nil {
		t.Errorf("damaged: %+v", s)
	}
}
