package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/health"
	"keepsake/internal/tidy"
)

// liveNotebook writes n tiny made-up chunks, ten days old, as live chat
// leaves them.
func liveNotebook(t *testing.T, data string, n int) *archive.Notebook {
	t.Helper()
	nb, err := archive.OpenNotebook(data, me)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		w, _ := nb.NewWriter()
		text := fmt.Sprintf("made-up line %d", i)
		w.Add(archive.Record{T: archive.TypeLine, FP: fmt.Sprintf("%032d", i), Avatar: "orla_penhallow",
			File: "Rowan Ellery.txt", Line: i + 1, Text: text, Raw: "[2026/10/02 09:15]  Rowan Ellery: " + text + "\n"})
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		mod := time.Now().Add(-10*24*time.Hour + time.Duration(i)*time.Minute)
		os.Chtimes(filepath.Join(nb.Dir(), w.Wrote[0]), mod, mod)
	}
	ms, _ := archive.LoadManifests(data, me, me)
	ms.Record("orla_penhallow/rowan ellery.txt", archive.FileState{Size: int64(n), ModTime: 1})
	if err := ms.Save(data); err != nil {
		t.Fatal(err)
	}
	return nb
}

// lines reads every record the archive holds, once each, as the index
// would.
func lines(t *testing.T, data string) map[string]bool {
	t.Helper()
	chunks, err := archive.ListChunks(data)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, c := range chunks {
		recs, err := archive.ReadRecords(data, c)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			b, _ := json.Marshal(r)
			out[string(b)] = true
		}
	}
	return out
}

// TestBackupAfterTidy: the backup keeps the small chunks it already had
// and gains the merged ones and the tidy record, copying nothing else;
// copied back by hand, it gives the same lines and checks out intact.
func TestBackupAfterTidy(t *testing.T) {
	data := filepath.Join(t.TempDir(), "archive")
	nb := liveNotebook(t, data, 30)
	want := lines(t, data)
	dst := filepath.Join(t.TempDir(), "backup")
	if res, err := Run(context.Background(), data, dst, nil); err != nil || !res.Complete() {
		t.Fatalf("first backup: %+v %v", res, err)
	}
	before := contents(t, dst)

	tres, err := tidy.Run(context.Background(), nb, time.Now(), nil)
	if err != nil || tres.Merged != 30 {
		t.Fatalf("tidy: %+v %v", tres, err)
	}
	res, err := Run(context.Background(), data, dst, nil)
	if err != nil || !res.Complete() {
		t.Fatalf("second backup: %+v %v", res, err)
	}
	// The merged chunks, merged.json and the new checksum list.
	if res.Copied != tres.Into+2 {
		t.Errorf("copied %d files, want %d", res.Copied, tres.Into+2)
	}
	after := contents(t, dst)
	for name, sum := range before {
		if filepath.Base(name) == archive.ChecksumsName || name == MarkerName {
			continue
		}
		if after[name] != sum {
			t.Errorf("%s was changed or removed in the backup", name)
		}
	}
	rel := archive.NotebooksDir + "/" + me + "/"
	if after[rel+archive.MergedName] == "" {
		t.Error("merged.json is not in the backup")
	}
	for name := range after {
		if filepath.Dir(name) == rel+archive.SetAsideDir {
			t.Error("merged-originals should not be backed up")
		}
	}

	// Restore by hand: copy the backup's notebooks folder into a new,
	// empty archive folder.
	restored := filepath.Join(t.TempDir(), "restored")
	copyDir(t, filepath.Join(dst, archive.NotebooksDir), filepath.Join(restored, archive.NotebooksDir))
	if !reflect.DeepEqual(lines(t, restored), want) {
		t.Error("the restored archive does not hold the same lines")
	}
	rep, err := health.Check(context.Background(), restored, me, nil, nil)
	if err != nil || rep.Damaged+rep.Missing > 0 {
		t.Fatalf("restored archive not intact: %+v %v", rep.Problems, err)
	}
	// The next tidy there moves the old small chunks aside again.
	rnb, _ := archive.OpenNotebook(restored, me)
	p, _ := tidy.Make(rnb, time.Now())
	if p.Unfinished != 30 {
		t.Errorf("restored archive: %d steps to finish, want 30", p.Unfinished)
	}
	if r, err := tidy.Run(context.Background(), rnb, time.Now(), nil); err != nil || r.Finished != 30 || r.Merged != 0 {
		t.Errorf("tidy of the restored archive: %+v %v", r, err)
	}
	if !reflect.DeepEqual(lines(t, restored), want) {
		t.Error("lines changed")
	}
}

func copyDir(t *testing.T, from, to string) {
	t.Helper()
	filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		r, _ := filepath.Rel(from, p)
		b, _ := os.ReadFile(p)
		os.MkdirAll(filepath.Dir(filepath.Join(to, r)), 0o755)
		return os.WriteFile(filepath.Join(to, r), b, 0o644)
	})
}
