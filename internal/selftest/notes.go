package selftest

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/archive"
	"keepsake/internal/profiles"
	"keepsake/internal/sorting"
)

// madePicture is a made-up picture: a PNG, or (gif true) a two-frame
// GIF.
func madePicture(c color.RGBA, isGIF bool) []byte {
	var b bytes.Buffer
	if isGIF {
		frame := image.NewPaletted(image.Rect(0, 0, 60, 60), palette.Plan9)
		for i := range frame.Pix {
			frame.Pix[i] = uint8(color.Palette(palette.Plan9).Index(c))
		}
		gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{5, 5}})
		return b.Bytes()
	}
	img := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for y := 0; y < 240; y++ {
		for x := 0; x < 320; x++ {
			img.SetRGBA(x, y, color.RGBA{R: c.R, G: uint8(x * int(c.G) / 320), B: uint8(y * int(c.B) / 240), A: 255})
		}
	}
	png.Encode(&b, img)
	return b.Bytes()
}

// mineFiles fingerprints a notebook's profiles.json, its copy and its
// pictures.
func mineFiles(notebook string) map[string]string {
	out := map[string]string{}
	for k, v := range tree(notebook) {
		k = filepath.ToSlash(k)
		if archive.IsProfilesFile(filepath.Base(k)) && !strings.Contains(k, "/") || strings.HasPrefix(k, archive.PicturesDir+"/") {
			out[k] = v
		}
	}
	return out
}

// notesSteps checks the friend's picture and "Your notes" (v0.15.0)
// through the local web server, the way the page asks, on the Show
// profile archive: saving, the limits, refused pictures, a GIF, the same
// picture stored once, Undo and Redo, a merge and unmerge, a damaged and a
// newer profiles.json, and that the chat logs, the chunks and the search
// index are left alone. Only counts and timings are reported.
func (r *run) notesSteps(a *app.App, c *http.Client, base, root, logs string) bool {
	notebook := filepath.Join(root, "archive", archive.NotebooksDir, a.Computer.ID)
	logsBefore := tree(logs)
	archiveBefore := tree(filepath.Join(root, "archive"))
	stateBefore := tree(filepath.Join(root, "state"))

	post := func(path string, q url.Values, ct string, body []byte) int {
		target := base + path
		if q != nil {
			target += "?" + q.Encode()
		}
		res, err := c.Post(target, ct, bytes.NewReader(body))
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	key := url.Values{"key": {"tamsin reed"}}
	notes := func(k string, n profiles.Notes) int {
		b, _ := json.Marshal(map[string]any{"key": k, "notes": n})
		return post("/api/profile/notes", nil, "application/json", b)
	}
	act := func(v map[string]any) int {
		b, _ := json.Marshal(v)
		return post("/api/profile/mine", nil, "application/json", b)
	}
	type mineView struct {
		Profile struct{ Mine app.Mine }
		Ms      int64
	}
	view := func(k string) (mineView, time.Duration) {
		var v mineView
		start := time.Now()
		res, err := c.Get(base + "/api/profile?" + url.Values{"key": {k}}.Encode())
		if err == nil {
			json.NewDecoder(res.Body).Decode(&v)
			res.Body.Close()
		}
		return v, time.Since(start)
	}
	type history struct {
		Entries []struct {
			ID                   int
			Kind, Store, To, Key string
			Undone               bool
		}
	}
	inbox := func() history {
		var h history
		if res, err := c.Get(base + "/api/sorting"); err == nil {
			json.NewDecoder(res.Body).Decode(&h)
			res.Body.Close()
		}
		return h
	}
	mineCount := func() int {
		n := 0
		for _, e := range inbox().Entries {
			if e.Store == "profiles" {
				n++
			}
		}
		return n
	}
	octet := "application/octet-stream"

	// 1. A picture and notes, saved; the list row shows the picture.
	pic := madePicture(color.RGBA{R: 200, G: 160, B: 220}, false)
	c1 := post("/api/profile/picture", key, octet, pic)
	c2 := notes("tamsin reed", profiles.Notes{Rezday: "Mar 5", Met: "the lantern talk", Notes: "Loves lighthouses.\nAlways online after dinner.", Tags: []string{"Attic Box crew", "lantern talk"}})
	v, took := view("tamsin reed")
	m := v.Profile.Mine
	var people struct {
		People []struct{ Key, Picture string }
	}
	if res, err := c.Get(base + "/api/people?list=friends"); err == nil {
		json.NewDecoder(res.Body).Decode(&people)
		res.Body.Close()
	}
	rowPic := ""
	for _, p := range people.People {
		if p.Key == "tamsin reed" {
			rowPic = p.Picture
		}
	}
	info, _ := os.Stat(filepath.Join(notebook, archive.PicturesDir, m.Picture))
	size := int64(0)
	if info != nil {
		size = info.Size()
	}
	r.check("picture and notes saved", c1 == http.StatusOK && c2 == http.StatusOK && m.Picture != "" && rowPic == m.Picture &&
		m.Notes.Rezday == "Mar 5" && len(m.Notes.Tags) == 2 && size > 0 && size <= profiles.MaxStored && mineCount() == 2,
		"a %d-byte picture kept as a small copy of %d bytes, notes with %s, the list row shows the picture, 2 entries in Change History; profile opened in %d ms (%d ms in the app)",
		len(pic), size, plural(len(m.Notes.Tags), "tag"), took.Milliseconds(), v.Ms)

	// 2. The limits refuse, never cut, and save nothing.
	tags := make([]string, app.MaxTags+1)
	for i := range tags {
		tags[i] = strings.Repeat("t", i+1)
	}
	refused := 0
	for _, n := range []profiles.Notes{{Rezday: strings.Repeat("r", app.MaxNoteField+1)}, {Met: strings.Repeat("m", app.MaxNoteField+1)},
		{Notes: strings.Repeat("n", app.MaxNotes+1)}, {Tags: []string{strings.Repeat("g", app.MaxNoteField+1)}}, {Tags: tags}} {
		if notes("tamsin reed", n) == http.StatusBadRequest {
			refused++
		}
	}
	v, _ = view("tamsin reed")
	r.check("notes over the limits refused", refused == 5 && mineCount() == 2 && v.Profile.Mine.Notes.Rezday == "Mar 5",
		"%d of 5 refused (rezday, how we met and a tag over 200 characters, notes over 4,000, 13 tags); nothing saved or cut", refused)

	// 3. Pictures Keepsake cannot use are refused; a GIF is accepted.
	webp := append([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), make([]byte, 40)...)
	bad := post("/api/profile/picture", key, octet, []byte("this is not a picture"))
	wp := post("/api/profile/picture", key, octet, webp)
	huge := post("/api/profile/picture", key, octet, make([]byte, profiles.MaxSource+1))
	n := mineCount()
	gifCode := post("/api/profile/picture", key, octet, madePicture(color.RGBA{R: 255, A: 255}, true))
	r.check("bad and huge pictures refused, a GIF accepted", bad == http.StatusBadRequest && wp == http.StatusBadRequest && huge == http.StatusBadRequest &&
		n == 2 && gifCode == http.StatusOK && mineCount() == 3,
		"a text file, a WebP and a file over 15 MB refused with nothing saved; a two-frame GIF kept (its first frame)")

	// 4. The same picture again is stored once and adds no entry when it
	// is already the friend's picture.
	again := post("/api/profile/picture", key, octet, pic)
	againSame := post("/api/profile/picture", key, octet, pic)
	files, _ := os.ReadDir(filepath.Join(notebook, archive.PicturesDir))
	r.check("same picture stored once", again == http.StatusOK && againSame == http.StatusOK && len(files) == 2 && mineCount() == 4,
		"%s in the pictures folder for 3 picture changes", plural(len(files), "file"))

	// 5. Undo and Redo from the Inbox Archive.
	var notesID int
	for _, e := range inbox().Entries {
		if e.Store == "profiles" && e.Kind == "notes" && notesID == 0 {
			notesID = e.ID
		}
	}
	u := act(map[string]any{"action": "undo", "id": notesID})
	v, _ = view("tamsin reed")
	undone := v.Profile.Mine.Notes.Rezday == ""
	rd := act(map[string]any{"action": "redo", "id": notesID})
	v, _ = view("tamsin reed")
	rm := act(map[string]any{"action": "removepicture", "key": "tamsin reed"})
	v2, _ := view("tamsin reed")
	r.check("undo and redo of pictures and notes", u == http.StatusOK && undone && rd == http.StatusOK && v.Profile.Mine.Notes.Rezday == "Mar 5" &&
		rm == http.StatusOK && v2.Profile.Mine.Picture == "" && mineCount() == 5,
		"Undo took the notes away, Redo brought them back; Remove picture is an entry too")
	act(map[string]any{"action": "undo", "id": lastMine(inbox().Entries)})

	// 6. Merging rows keeps both rows' notes; unmerging gives each back.
	notes("bryn hale", profiles.Notes{Notes: "Owes me a boat ride.", Tags: []string{"sailing"}})
	dec := func(d app.Decision) int {
		b, _ := json.Marshal(d)
		return post("/api/sorting", nil, "application/json", b)
	}
	mc := dec(app.Decision{Action: "merge", Key: "bryn hale", To: "tamsin reed", ToName: "Tamsin Reed"})
	v, _ = view("tamsin reed")
	merged := v.Profile.Mine
	uc := dec(app.Decision{Action: "unmerge", Key: "tamsin reed"})
	vb, _ := view("bryn hale")
	vt, _ := view("tamsin reed")
	r.check("merge and unmerge keep notes", mc == http.StatusOK && len(merged.Joined) == 1 && merged.Joined[0].Notes.Notes == "Owes me a boat ride." &&
		merged.Notes.Rezday == "Mar 5" && uc == http.StatusOK && vb.Profile.Mine.Notes.Notes == "Owes me a boat ride." && len(vt.Profile.Mine.Joined) == 0,
		"the merged row shows its own notes and the joined row's under its name; after Unmerge each row has its own")

	// 7. A damaged profiles.json refuses every save and loses nothing.
	path := filepath.Join(notebook, archive.ProfilesName)
	good, _ := os.ReadFile(path)
	junk := []byte(`{"version":1,"entries":[{"id":`)
	os.WriteFile(path, junk, 0o644)
	dc := notes("tamsin reed", profiles.Notes{Notes: "should not save"})
	pc := post("/api/profile/picture", key, octet, pic)
	after, _ := os.ReadFile(path)
	v, _ = view("tamsin reed")
	r.check("a damaged profiles.json refuses saves", dc == http.StatusBadRequest && pc == http.StatusBadRequest && bytes.Equal(after, junk) && v.Profile.Mine.Locked && v.Profile.Mine.Notes.Rezday == "Mar 5",
		"notes and picture refused, the damaged file left byte for byte, the last good copy shown")
	os.WriteFile(path, good, 0o644)

	// 8. A newer Keepsake's file is shown but never rewritten.
	var f map[string]any
	json.Unmarshal(good, &f)
	f["version"] = profiles.Version + 1
	newer, _ := json.Marshal(f)
	os.WriteFile(path, newer, 0o644)
	nc := notes("tamsin reed", profiles.Notes{Notes: "should not save"})
	after, _ = os.ReadFile(path)
	v, _ = view("tamsin reed")
	r.check("a newer profiles.json is never rewritten", nc == http.StatusBadRequest && bytes.Equal(after, newer) && v.Profile.Mine.Notes.Rezday == "Mar 5",
		"shown, a save refused, the file left byte for byte")
	os.WriteFile(path, good, 0o644)

	// 9. Nothing else changed: the chat logs, the archive's chunks and
	// lists, the settings and the search index.
	archiveAfter := tree(filepath.Join(root, "archive"))
	for k := range archiveAfter {
		rel, _ := filepath.Rel(notebook, filepath.Join(root, "archive", k))
		rel = filepath.ToSlash(rel)
		if archive.IsProfilesFile(rel) || archive.IsSortingFile(rel) || strings.HasPrefix(rel, archive.PicturesDir+"/") {
			delete(archiveAfter, k)
		}
	}
	r.check("pictures and notes leave the logs, chunks and index alone", same(logsBefore, tree(logs)) && same(archiveBefore, archiveAfter) &&
		same(noJournal(stateBefore), noJournal(tree(filepath.Join(root, "state")))),
		"%s, %s and the settings and search index compared byte for byte", plural(len(logsBefore), "chat log"), plural(len(archiveBefore), "archive file"))
	return true
}

// lastMine is the newest picture or notes entry's ID.
func lastMine(entries []struct {
	ID                   int
	Kind, Store, To, Key string
	Undone               bool
}) int {
	for _, e := range entries {
		if e.Store == "profiles" {
			return e.ID
		}
	}
	return 0
}

// noJournal leaves out SQLite's own journal files, which reading the
// index may touch.
func noJournal(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if !strings.HasSuffix(k, "-wal") && !strings.HasSuffix(k, "-shm") && !strings.HasSuffix(k, "-journal") {
			out[k] = v
		}
	}
	return out
}

// addMine gives the first friend in the main archive notes and a picture,
// so the backup, health check and resets that follow cover them, and
// returns the fingerprints of the files they made.
func (r *run) addMine() (map[string]string, bool) {
	l, err := r.a.Lists("")
	if err != nil {
		return nil, r.check("pictures and notes in the main archive", false, "%v", err)
	}
	key := ""
	for _, p := range l.Rows {
		if p.Place == sorting.Friends {
			key = p.Key
			break
		}
	}
	_, err1 := r.a.SaveNotes(key, profiles.Notes{Rezday: "Jan 2", Tags: []string{"made up"}}, time.Now())
	_, err2 := r.a.SetPicture(key, madePicture(color.RGBA{R: 90, G: 200, B: 180}, false), time.Now())
	files := mineFiles(filepath.Join(r.dir, "archive", archive.NotebooksDir, r.a.Computer.ID))
	return files, r.check("pictures and notes in the main archive", err1 == nil && err2 == nil && len(files) == 3,
		"a friend given notes and a picture (%s)", plural(len(files), "file"))
}
