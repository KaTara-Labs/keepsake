package health

import (
	"context"
	"crypto/sha256"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/archive"
)

const me = "studio-0001"

// makeArchive builds a made-up archive with three chunks on this computer
// (with checksums) and one chunk from another computer written before
// v0.8.0 (no checksums), plus both manifests.
func makeArchive(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	for _, c := range []string{me, "laptop-0002"} {
		nb, err := archive.OpenNotebook(data, c)
		if err != nil {
			t.Fatal(err)
		}
		chunks := 3
		if c != me {
			chunks = 1
		}
		for i := 0; i < chunks; i++ {
			w, err := nb.NewWriter()
			if err != nil {
				t.Fatal(err)
			}
			for n := 0; n < 50; n++ {
				w.Add(archive.Record{T: archive.TypeLine, FP: "0123456789abcdef0123456789abcdef", Avatar: "wren_holloway",
					File: "Maple Fairweather.txt", Line: n + 1, Text: "the lighthouse at dusk", Raw: "[2026/11/14 20:42]  Maple Fairweather: the lighthouse at dusk\n"})
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
		}
		ms, _ := archive.LoadManifests(data, c, c)
		ms.Record("wren_holloway/maple fairweather.txt", archive.FileState{Size: 100, ModTime: 1})
		if err := ms.Save(data); err != nil {
			t.Fatal(err)
		}
	}
	// The other computer's notebook is from before v0.8.0: no checksums.
	os.Remove(filepath.Join(data, archive.NotebooksDir, "laptop-0002", archive.ChecksumsName))
	return data
}

func chunk(data, computer string, n int) string {
	return filepath.Join(data, archive.NotebooksDir, computer, archive.ChunkFile(n))
}

// snapshot fingerprints every file under dir, to prove the check changed
// nothing.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, _ := d.Info()
		if d.IsDir() {
			out[p] = "dir"
			return nil
		}
		b, _ := os.ReadFile(p)
		sum := sha256.Sum256(b)
		out[p] = string(sum[:]) + info.ModTime().String()
		return nil
	})
	return out
}

func check(t *testing.T, data string, indexed []string) Report {
	t.Helper()
	before := snapshot(t, data)
	r, err := Check(context.Background(), data, me, indexed, nil)
	if err != nil {
		t.Fatal(err)
	}
	after := snapshot(t, data)
	if len(before) != len(after) {
		t.Fatalf("the check changed the archive: %d files before, %d after", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("the check changed %s", k)
		}
	}
	return r
}

func find(r Report, kind, suffix string) *Problem {
	for _, list := range [][]Problem{r.Problems, r.Others} {
		for i := range list {
			if list[i].Kind == kind && strings.HasSuffix(list[i].Path, suffix) {
				return &list[i]
			}
		}
	}
	return nil
}

func TestIntact(t *testing.T) {
	data := makeArchive(t)
	r := check(t, data, nil)
	// 3 + 1 chunks, 2 manifests, 1 checksum list.
	if r.Files != 7 || r.Intact != 7 || len(r.Problems) != 0 || len(r.Others) != 0 {
		t.Fatalf("want 7 intact files and nothing else, got %+v", r)
	}
	if r.Basic != 1 {
		t.Errorf("the other computer's pre-v0.8.0 chunk is checked by gzip only: Basic = %d", r.Basic)
	}
}

func TestEmptyArchive(t *testing.T) {
	r := check(t, t.TempDir(), nil)
	if r.Files != 0 || len(r.Problems) != 0 {
		t.Fatalf("an empty archive has nothing to check: %+v", r)
	}
}

func TestDamage(t *testing.T) {
	tests := []struct {
		name  string
		harm  func(data string)
		kind  string
		path  string
		words string // part of what the report says it means
	}{
		{"one flipped byte, with a checksum", func(data string) { flip(t, chunk(data, me, 2)) },
			Damaged, "studio-0001/chunk-000002.jsonl.gz", "contents differ"},
		{"one flipped byte, gzip check only", func(data string) { flip(t, chunk(data, "laptop-0002", 1)) },
			Damaged, "laptop-0002/chunk-000001.jsonl.gz", "still syncing"},
		{"cut short, with a checksum", func(data string) { truncate(t, chunk(data, me, 1)) },
			Damaged, "studio-0001/chunk-000001.jsonl.gz", "different size"},
		{"cut short, gzip check only", func(data string) { truncate(t, chunk(data, "laptop-0002", 1)) },
			Damaged, "laptop-0002/chunk-000001.jsonl.gz", "cannot be read"},
		{"deleted, last chunk, recorded", func(data string) { os.Remove(chunk(data, me, 3)) },
			Missing, "studio-0001/chunk-000003.jsonl.gz", "recorded it"},
		{"deleted, middle chunk", func(data string) {
			os.Remove(chunk(data, me, 2))
			os.Remove(filepath.Join(data, archive.NotebooksDir, me, archive.ChecksumsName))
		}, Missing, "studio-0001/chunk-000002.jsonl.gz", "either side"},
		{"damaged manifest", func(data string) {
			os.WriteFile(filepath.Join(data, archive.NotebooksDir, me, archive.ManifestName), []byte(`{"files":`), 0o644)
		}, Damaged, "studio-0001/manifest.json", "No chats are lost"},
		{"damaged checksum list", func(data string) {
			os.WriteFile(filepath.Join(data, archive.NotebooksDir, me, archive.ChecksumsName), []byte(`{"chunks":{`), 0o644)
		}, Damaged, "studio-0001/checksums.json", "No chats are lost"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := makeArchive(t)
			tc.harm(data)
			r := check(t, data, nil)
			p := find(r, tc.kind, tc.path)
			if p == nil {
				t.Fatalf("want %s %s, got %+v", tc.kind, tc.path, r.Problems)
			}
			if !strings.Contains(p.What, tc.words) {
				t.Errorf("explanation %q should mention %q", p.What, tc.words)
			}
			if len(r.Problems) != 1 {
				t.Errorf("only that file should be named: %+v", r.Problems)
			}
			if r.Intact != r.Files-1 {
				t.Errorf("every other file is intact: %d of %d", r.Intact, r.Files)
			}
		})
	}
}

// A chunk the search index read, which is gone and known nowhere else
// (the last one, written before v0.8.0), is still found missing.
func TestMissingKnownOnlyToIndex(t *testing.T) {
	data := makeArchive(t)
	os.Remove(chunk(data, "laptop-0002", 1))
	r := check(t, data, []string{"notebooks/laptop-0002/chunk-000001.jsonl.gz", "notebooks/" + me + "/chunk-000001.jsonl.gz"})
	p := find(r, Missing, "laptop-0002/chunk-000001.jsonl.gz")
	if p == nil || !strings.Contains(p.What, "search index") || len(r.Problems) != 1 {
		t.Fatalf("want the indexed chunk named missing, got %+v", r.Problems)
	}
}

func TestStrayAndLeftover(t *testing.T) {
	data := makeArchive(t)
	nb := filepath.Join(data, archive.NotebooksDir, me)
	os.WriteFile(filepath.Join(nb, "notes.txt"), []byte("not ours"), 0o644)
	os.WriteFile(filepath.Join(nb, ".writing-123.tmp"), []byte("half"), 0o644)
	os.WriteFile(filepath.Join(nb, "chunk-000002 (conflicted copy).jsonl.gz"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(nb, ".DS_Store"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(data, "stray.doc"), []byte("x"), 0o644)
	r := check(t, data, nil)
	if len(r.Problems) != 0 || r.Intact != 7 {
		t.Fatalf("stray files are not damage: %+v", r)
	}
	for _, want := range []struct{ kind, path string }{
		{Stray, "notes.txt"}, {Leftover, ".writing-123.tmp"}, {Stray, "(conflicted copy).jsonl.gz"}, {Stray, "stray.doc"},
	} {
		if find(r, want.kind, want.path) == nil {
			t.Errorf("want %s %s named, got %+v", want.kind, want.path, r.Others)
		}
	}
	if find(r, Stray, ".DS_Store") != nil {
		t.Error("system clutter is not worth a mention")
	}
}

func TestStop(t *testing.T) {
	data := makeArchive(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := Check(ctx, data, me, nil, nil)
	if err != nil || !r.Stopped || r.Files != 0 {
		t.Fatalf("a stopped check says so and claims nothing: %+v %v", r, err)
	}
}

func TestProgress(t *testing.T) {
	data := makeArchive(t)
	var last Progress
	Check(context.Background(), data, me, nil, func(p Progress) { last = p })
	if last.Files != last.FilesTotal || last.Files != 7 || last.Bytes != last.BytesTotal || last.Bytes == 0 {
		t.Errorf("progress should end complete: %+v", last)
	}
}

func flip(t *testing.T, path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)/2] ^= 0x01
	os.WriteFile(path, b, 0o644)
}

func truncate(t *testing.T, path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, b[:len(b)-9], 0o644)
}
