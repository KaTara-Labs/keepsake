package backup

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/fsretry"
)

const me = "studio-0001"

// addChunk writes one more made-up chunk to a computer's notebook and
// saves its manifest, as an update does.
func addChunk(t *testing.T, data, computer string, lines int) {
	t.Helper()
	nb, err := archive.OpenNotebook(data, computer)
	if err != nil {
		t.Fatal(err)
	}
	w, err := nb.NewWriter()
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < lines; n++ {
		w.Add(archive.Record{T: archive.TypeLine, FP: "0123456789abcdef0123456789abcdef", Avatar: "orla_penhallow",
			File: "Rowan Ellery.txt", Line: n + 1, Text: "see you at the harbour", Raw: "[2026/10/02 09:15]  Rowan Ellery: see you at the harbour\n"})
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	ms, _ := archive.LoadManifests(data, computer, computer)
	ms.Record("orla_penhallow/rowan ellery.txt", archive.FileState{Size: int64(lines), ModTime: int64(lines)})
	if err := ms.Save(data); err != nil {
		t.Fatal(err)
	}
}

func makeArchive(t *testing.T) string {
	data := filepath.Join(t.TempDir(), "archive")
	addChunk(t, data, me, 400)
	addChunk(t, data, me, 300)
	addChunk(t, data, "laptop-0002", 200)
	// The laptop's notebook is from before v0.8.0: no checksum list.
	os.Remove(filepath.Join(data, archive.NotebooksDir, "laptop-0002", archive.ChecksumsName))
	return data
}

// snapshot fingerprints every file under dir (contents and times).
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := os.ReadFile(p)
		info, _ := d.Info()
		sum := sha256.Sum256(b)
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = string(sum[:]) + info.ModTime().String()
		return nil
	})
	return out
}

func contents(t *testing.T, dir string) map[string]string {
	out := map[string]string{}
	for k, v := range snapshot(t, dir) {
		out[k] = v[:32]
	}
	return out
}

func run(t *testing.T, data, dst string) Result {
	t.Helper()
	before := snapshot(t, data)
	r, err := Run(context.Background(), data, dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, data); len(after) != len(before) {
		t.Fatal("the backup changed the archive")
	} else {
		for k, v := range before {
			if after[k] != v {
				t.Fatalf("the backup changed %s in the archive", k)
			}
		}
	}
	return r
}

// sameArchive checks every archive file is in the backup, byte for byte.
func sameArchive(t *testing.T, data, dst string) {
	t.Helper()
	src := contents(t, data)
	got := contents(t, dst)
	for k, v := range src {
		if got[k] != v {
			t.Errorf("%s is missing or different in the backup", k)
		}
	}
}

func TestFirstAndSecondBackup(t *testing.T) {
	data := makeArchive(t)
	dst := filepath.Join(t.TempDir(), "Keepsake backup")
	r := run(t, data, dst)
	// 3 chunks, 2 manifests, 1 checksum list.
	if !r.Complete() || r.Files != 6 || r.Copied != 6 || r.Unchanged != 0 || r.Bytes == 0 {
		t.Fatalf("first backup: %+v", r)
	}
	sameArchive(t, data, dst)
	if !IsBackup(dst) {
		t.Error("the backup folder should be marked")
	}
	if b, _ := os.ReadFile(filepath.Join(dst, RestoreName)); !strings.Contains(string(b), "notebooks") {
		t.Error("the restore note is missing")
	}
	// The backup reads as an archive.
	chunks, _ := archive.ListChunks(dst)
	if len(chunks) != 3 {
		t.Fatalf("the backup should hold 3 chunks, has %d", len(chunks))
	}
	for _, c := range chunks {
		if _, err := archive.ReadRecords(dst, c); err != nil {
			t.Errorf("backup chunk %s does not read: %v", c.Path, err)
		}
	}

	// Nothing new: nothing copied.
	r = run(t, data, dst)
	if !r.Complete() || r.Copied != 0 || r.Unchanged != 6 {
		t.Fatalf("second backup with nothing new: %+v", r)
	}

	// New lines: only the new chunk and the two files that changed.
	addChunk(t, data, me, 50)
	keep := snapshot(t, dst)
	r = run(t, data, dst)
	if !r.Complete() || r.Copied != 3 || r.Unchanged != 4 || r.Files != 7 {
		t.Fatalf("incremental backup: %+v", r)
	}
	sameArchive(t, data, dst)
	after := snapshot(t, dst)
	for k, v := range keep {
		if after[k] == "" {
			t.Errorf("the backup deleted %s", k)
		}
		if strings.Contains(k, "chunk-") && after[k] != v {
			t.Errorf("an existing chunk %s was rewritten", k)
		}
	}
}

func TestNeverDeletesFromBackup(t *testing.T) {
	data := makeArchive(t)
	dst := filepath.Join(t.TempDir(), "b")
	run(t, data, dst)
	os.WriteFile(filepath.Join(dst, "my notes.txt"), []byte("mine"), 0o644)
	// An old chunk only the backup has (say the archive lost it).
	old := filepath.Join(dst, archive.NotebooksDir, me, archive.ChunkFile(90))
	os.WriteFile(old, []byte("older"), 0o644)
	addChunk(t, data, me, 10)
	run(t, data, dst)
	for _, p := range []string{filepath.Join(dst, "my notes.txt"), old} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed from the backup", p)
		}
	}
}

func TestDifferentChunkInBackupIsKept(t *testing.T) {
	data := makeArchive(t)
	dst := filepath.Join(t.TempDir(), "b")
	run(t, data, dst)
	p := filepath.Join(dst, archive.NotebooksDir, me, archive.ChunkFile(1))
	os.WriteFile(p, []byte("not the same"), 0o644)
	r := run(t, data, dst)
	if r.Complete() || len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "kept the backup's copy") {
		t.Fatalf("want one problem about the differing chunk, got %+v", r)
	}
	if b, _ := os.ReadFile(p); string(b) != "not the same" {
		t.Error("the backup's own copy must never be replaced")
	}
}

func TestDamagedChunkIsNotBackedUp(t *testing.T) {
	for _, tc := range []struct{ name, computer string }{
		{"with a recorded checksum", me},
		{"gzip check only", "laptop-0002"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := makeArchive(t)
			p := filepath.Join(data, archive.NotebooksDir, tc.computer, archive.ChunkFile(1))
			b, _ := os.ReadFile(p)
			b[len(b)/2] ^= 0x01
			os.WriteFile(p, b, 0o644)
			dst := filepath.Join(t.TempDir(), "b")
			r := run(t, data, dst)
			if r.Complete() || len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "damaged in your archive") {
				t.Fatalf("want the damaged chunk reported, got %+v", r)
			}
			if _, err := os.Stat(filepath.Join(dst, archive.NotebooksDir, tc.computer, archive.ChunkFile(1))); err == nil {
				t.Error("a damaged chunk must not go into the backup")
			}
			if r.Files != 5 {
				t.Errorf("the other files are backed up: %+v", r)
			}
		})
	}
}

// Stopping part way, or a crash that leaves a half-written copy, is safe:
// nothing half done has a real name, and the next backup finishes the job.
func TestInterruptedBackupResumes(t *testing.T) {
	data := makeArchive(t)
	dst := filepath.Join(t.TempDir(), "b")
	ctx, cancel := context.WithCancel(context.Background())
	r, err := Run(ctx, data, dst, func(p Progress) {
		if p.Phase == "copying" && p.Bytes > 0 {
			cancel()
		}
	})
	if err != nil || !r.Stopped || r.Complete() {
		t.Fatalf("a stopped backup says so: %+v %v", r, err)
	}
	// A crash in the middle of a copy leaves our temporary file.
	dir := filepath.Join(dst, archive.NotebooksDir, me)
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, tmpPrefix+archive.ChunkFile(2)), []byte("half a chunk"), 0o644)
	for _, name := range []string{archive.ChunkFile(1), archive.ChunkFile(2)} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			if _, err := archive.DecodeChunk(b); err != nil {
				t.Errorf("%s has its real name but is not complete", name)
			}
		}
	}
	if m := readMarker(dst); !m.Finished.IsZero() {
		t.Error("an unfinished backup must not be marked finished")
	}
	r = run(t, data, dst)
	if !r.Complete() || r.Files != 6 {
		t.Fatalf("the next backup finishes the job: %+v", r)
	}
	sameArchive(t, data, dst)
	if m := readMarker(dst); m.Finished.IsZero() || m.Files != 6 {
		t.Errorf("a finished backup is marked: %+v", m)
	}
}

// failing pretends the drive fills up after a few bytes.
type failing struct{ f *os.File }

func (w failing) Write(p []byte) (int, error) {
	if len(p) > 10 {
		w.f.Write(p[:10])
		return 10, &fs.PathError{Op: "write", Path: w.f.Name(), Err: diskFull()}
	}
	return w.f.Write(p)
}
func (w failing) Sync() error  { return w.f.Sync() }
func (w failing) Close() error { return w.f.Close() }

// diskFull is the system's "disk full" error (ERROR_DISK_FULL, 112, on
// Windows).
func diskFull() error {
	if runtime.GOOS == "windows" {
		return syscall.Errno(112)
	}
	return syscall.ENOSPC
}

func TestBackupDriveFull(t *testing.T) {
	data := makeArchive(t)
	dst := filepath.Join(t.TempDir(), "b")
	run(t, data, dst)
	addChunk(t, data, me, 20)
	defer func(old func(string) (file, error)) { createFile = old }(createFile)
	createFile = func(p string) (file, error) {
		f, err := os.Create(p)
		if err != nil || !strings.Contains(p, "chunk-") {
			return f, err
		}
		return failing{f}, nil
	}
	before := snapshot(t, dst)
	_, err := Run(context.Background(), data, dst, nil)
	if err == nil || !strings.Contains(err.Error(), "full") {
		t.Fatalf("want a plain 'full' error, got %v", err)
	}
	after := snapshot(t, dst)
	for k := range before {
		if after[k] == "" {
			t.Errorf("a full drive must not cost earlier backups: %s gone", k)
		}
	}
	for k := range after {
		if strings.Contains(k, tmpPrefix) {
			t.Errorf("the unfinished copy %s should be removed", k)
		}
	}
}

func TestReadOnlyBackupFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("folder permissions work differently on Windows")
	}
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	data := makeArchive(t)
	dst := filepath.Join(t.TempDir(), "b")
	os.Mkdir(dst, 0o755)
	os.Chmod(dst, 0o555)
	defer func(old []time.Duration) { fsretry.Waits = old }(fsretry.Waits)
	fsretry.Waits = []time.Duration{time.Millisecond}
	defer os.Chmod(dst, 0o755)
	_, err := Run(context.Background(), data, dst, nil)
	if err == nil || !strings.Contains(err.Error(), "cannot write") || strings.Contains(err.Error(), "read-only") {
		t.Fatalf("want a plain error, got %v", err)
	}
}

// holding stands in for another program that has every new file open for
// its first tries, as a sync service does in its folder (v0.99.14).
func holding(t *testing.T, tries int, err error) {
	waits := fsretry.Waits
	fsretry.Waits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	seen := map[string]int{}
	fsretry.Fault = func(op, path string) error {
		k := op + " " + path
		if seen[k]++; seen[k] <= tries {
			return err
		}
		return nil
	}
	t.Cleanup(func() { fsretry.Waits, fsretry.Fault = waits, nil })
}

// TestBackupIntoBusyFolder: a folder whose files are held a moment, every
// one of them at every step, still gets a complete backup, and the bar ends
// at the real number of bytes.
func TestBackupIntoBusyFolder(t *testing.T) {
	data := makeArchive(t)
	before := snapshot(t, data)
	dst := filepath.Join(t.TempDir(), "Dropbox", "b")
	if err := os.Mkdir(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	holding(t, 2, fs.ErrPermission)
	var last Progress
	r, err := Run(context.Background(), data, dst, func(p Progress) { last = p })
	if err != nil || !r.Complete() || r.Copied == 0 {
		t.Fatalf("%+v, %v", r, err)
	}
	if last.Bytes != last.BytesTotal {
		t.Errorf("the bar counted %d of %d bytes", last.Bytes, last.BytesTotal)
	}
	copied := snapshot(t, dst)
	for k, v := range before {
		if copied[k] != v {
			t.Errorf("%s is not in the backup as it is in the archive", k)
		}
	}
	for k := range copied {
		if strings.Contains(k, tmpPrefix) {
			t.Errorf("%s was left behind", k)
		}
	}
}

// TestBackupRefusedWords: only a drive that is read-only is called that.
func TestBackupRefusedWords(t *testing.T) {
	data := makeArchive(t)
	readOnly := error(syscall.EROFS)
	if runtime.GOOS == "windows" {
		readOnly = syscall.Errno(19)
	}
	for _, c := range []struct {
		err       error
		want, not string
	}{
		{fs.ErrPermission, "such as a sync service", "read-only"},
		{readOnly, "its drive is read-only", "sync service"},
	} {
		holding(t, 1000, c.err)
		dst := filepath.Join(t.TempDir(), "b")
		_, err := Run(context.Background(), data, dst, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), c.not) || !strings.Contains(err.Error(), "Nothing in your archive was changed") {
			t.Errorf("%v: %v", c.err, err)
		}
	}
}

// A chunk that changes while it is copied (which should never happen) is
// not kept, and the rest of the backup goes on.
func TestFileChangedWhileCopying(t *testing.T) {
	data := makeArchive(t)
	dst := filepath.Join(t.TempDir(), "b")
	victim := filepath.Join(data, archive.NotebooksDir, "laptop-0002", archive.ChunkFile(1))
	done := false
	r, err := Run(context.Background(), data, dst, func(p Progress) {
		if p.Phase == "copying" && p.Bytes > 0 && !done {
			done = true
			f, _ := os.OpenFile(victim, os.O_APPEND|os.O_WRONLY, 0)
			f.Write([]byte("more"))
			f.Close()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.Complete() || len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "changed while it was being copied") {
		t.Fatalf("want one 'changed while copying' problem, got %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dst, archive.NotebooksDir, "laptop-0002", archive.ChunkFile(1))); err == nil {
		t.Error("a copy of a file that changed must not be kept")
	}
	if r.Files != 5 {
		t.Errorf("everything else is backed up: %+v", r)
	}
}

func TestTarget(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "archive")
	logs := filepath.Join(base, "Firestorm_x64")
	os.MkdirAll(filepath.Join(data, "notebooks"), 0o755)
	os.MkdirAll(logs, 0o755)
	full := filepath.Join(base, "full")
	os.MkdirAll(full, 0o755)
	os.WriteFile(filepath.Join(full, "photo.jpg"), []byte("x"), 0o644)
	earlier := filepath.Join(base, "earlier")
	os.MkdirAll(earlier, 0o755)
	os.WriteFile(filepath.Join(earlier, MarkerName), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(earlier, "extra.txt"), []byte("x"), 0o644)
	empty := filepath.Join(base, "empty")
	os.MkdirAll(empty, 0o755)
	os.WriteFile(filepath.Join(empty, ".DS_Store"), []byte("x"), 0o644)
	file := filepath.Join(base, "a.txt")
	os.WriteFile(file, []byte("x"), 0o644)

	for _, tc := range []struct {
		dst  string
		want string // part of the refusal; "" means accepted
	}{
		{data, "that is your archive folder"},
		{strings.ToUpper(data[:1]) + data[1:], "that is your archive folder"},
		{filepath.Join(data, "backups"), "inside your archive folder"},
		{base, "your archive folder is inside"},
		{logs, "chat log folders"},
		{filepath.Join(logs, "backup"), "chat log folders"},
		{full, "already has other things"},
		{file, "not a folder"},
		{"relative/path", "whole path"},
		{"", "choose a folder"},
		{filepath.Join(base, "missing", "deeper"), "cannot be found"},
		{earlier, ""},
		{empty, ""},
		{filepath.Join(base, "new one"), ""},
	} {
		_, err := Target(tc.dst, data, []string{logs})
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%q should be accepted: %v", tc.dst, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%q: want refusal %q, got %v", tc.dst, tc.want, err)
		}
	}
}

func TestPlainErrors(t *testing.T) {
	if err := plain(&fs.PathError{Op: "open", Err: fs.ErrNotExist}); !strings.Contains(err.Error(), "plugged in") {
		t.Errorf("missing folder: %v", err)
	}
	if err := plain(errors.New("boom")); !strings.Contains(err.Error(), "Nothing in your archive was changed") {
		t.Errorf("other errors still reassure: %v", err)
	}
}
