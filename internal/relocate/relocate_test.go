package relocate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tree makes a small made-up archive folder.
func tree(t *testing.T) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "src")
	for name, size := range map[string]int{
		"notebooks/pc-1/chunk-000001.jsonl.gz": 70000,
		"notebooks/pc-1/manifest.json":         120,
		"notebooks/pc-2/chunk-000001.jsonl.gz": 300,
		"notebooks/pc-2/.writing-123.tmp":      10, // half-written, never copied
	} {
		p := filepath.Join(src, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		b := make([]byte, size)
		for i := range b {
			b[i] = byte(i * 7)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return src
}

func listAll(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

func TestCopyChecksAndKeepsTheOriginal(t *testing.T) {
	src := tree(t)
	before := listAll(t, src)
	dst := filepath.Join(t.TempDir(), "new place")
	var phases []string
	err := Copy(context.Background(), src, dst, nil, func(p Progress) {
		if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
			phases = append(phases, p.Phase)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(phases, ",") != "copying,checking" {
		t.Errorf("phases = %v", phases)
	}
	got := listAll(t, dst)
	if strings.Join(got, ",") != Marker+",notebooks/pc-1/chunk-000001.jsonl.gz,notebooks/pc-1/manifest.json,notebooks/pc-2/chunk-000001.jsonl.gz" {
		t.Errorf("copied %v", got)
	}
	if err := Finish(dst); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(filepath.Join(src, "notebooks/pc-1/chunk-000001.jsonl.gz"))
	b, _ := os.ReadFile(filepath.Join(dst, "notebooks/pc-1/chunk-000001.jsonl.gz"))
	if string(a) != string(b) {
		t.Error("copy differs")
	}
	if strings.Join(listAll(t, src), ",") != strings.Join(before, ",") {
		t.Error("the original folder must be left exactly as it was")
	}
}

func TestCancelLeavesNothingBehind(t *testing.T) {
	src := tree(t)
	parent := t.TempDir()
	dst := filepath.Join(parent, "new")
	ctx, cancel := context.WithCancel(context.Background())
	err := Copy(ctx, src, dst, nil, func(p Progress) {
		if p.Bytes > 1000 {
			cancel() // part way through the big file
		}
	})
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("err = %v, want ErrCancelled", err)
	}
	if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		t.Error("a folder the copy created should be removed again on cancel")
	}

	// Into an existing empty folder: the folder stays, empty.
	empty := filepath.Join(parent, "empty")
	os.Mkdir(empty, 0o755)
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if err := Copy(ctx, src, empty, nil, nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("err = %v", err)
	}
	if left := listAll(t, empty); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if _, err := os.Stat(empty); err != nil {
		t.Error("a folder the user chose must not be removed")
	}
}

// A copy cut short (say by a crash) leaves the marker; the next try clears
// that unfinished copy and starts again.
func TestUnfinishedCopyIsRetried(t *testing.T) {
	src := tree(t)
	dst := filepath.Join(t.TempDir(), "new")
	os.MkdirAll(filepath.Join(dst, "notebooks"), 0o755)
	os.WriteFile(filepath.Join(dst, Marker), nil, 0o644)
	os.WriteFile(filepath.Join(dst, "notebooks", "partial"), []byte("x"), 0o644)
	if _, err := Target(src, dst, nil); err != nil {
		t.Fatalf("an unfinished copy of ours should be accepted: %v", err)
	}
	if err := Copy(context.Background(), src, dst, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "notebooks", "partial")); err == nil {
		t.Error("the unfinished copy should have been cleared first")
	}
}

func TestTarget(t *testing.T) {
	src := tree(t)
	base := filepath.Dir(src)
	full := filepath.Join(base, "full")
	os.Mkdir(full, 0o755)
	os.WriteFile(filepath.Join(full, "something"), nil, 0o644)
	index := filepath.Join(base, "index")
	for _, c := range []struct{ dst, want string }{
		{"", "choose"},
		{"relative", "whole path"},
		{src, "already in use"},
		{filepath.Join(src, "sub"), "inside the current"},
		{base, "contain the current"},
		{full, "not empty"},
		{filepath.Join(base, "no", "such"), "does not exist"},
		{filepath.Join(index, "x"), "search index"},
	} {
		_, err := Target(src, c.dst, map[string]string{"search index folder": index})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Target(%q) = %v, want %q", c.dst, err, c.want)
		}
	}
	if got, err := Target(src, filepath.Join(base, "fresh")+string(filepath.Separator), nil); err != nil || got != filepath.Join(base, "fresh") {
		t.Errorf("a new folder in an existing one should be fine: %q %v", got, err)
	}
}

func TestTargetFiles(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "state")
	os.Mkdir(src, 0o755)
	busy := filepath.Join(base, "busy")
	os.Mkdir(busy, 0o755)
	os.WriteFile(filepath.Join(busy, "other.txt"), nil, 0o644)
	if _, err := TargetFiles(src, busy, []string{"index.db"}, nil); err != nil {
		t.Errorf("a folder with other things in it is fine for single files: %v", err)
	}
	os.WriteFile(filepath.Join(busy, "index.db"), nil, 0o644)
	if _, err := TargetFiles(src, busy, []string{"index.db"}, nil); err == nil {
		t.Error("an existing index.db must never be overwritten")
	}
	if _, err := TargetFiles(src, src, []string{"index.db"}, nil); err == nil {
		t.Error("the same folder should be refused")
	}
	data := filepath.Join(base, "data")
	if _, err := TargetFiles(src, filepath.Join(data, "idx"), []string{"index.db"}, map[string]string{"archive folder": data}); err == nil {
		t.Error("the index must not go inside the archive")
	}
}
