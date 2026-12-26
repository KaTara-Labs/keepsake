package archive

import (
	"io/fs"
	"testing"
	"time"

	"keepsake/internal/fsretry"
)

// TestArchiveFileHeld (v0.99.14): another program that holds a new file for
// a moment costs nothing: the chunk, its checksum and the manifest are all
// in place, once.
func TestArchiveFileHeld(t *testing.T) {
	waits := fsretry.Waits
	fsretry.Waits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	held := map[string]int{}
	fsretry.Fault = func(op, path string) error {
		if held[op+path]++; held[op+path]%4 != 0 {
			return fs.ErrPermission
		}
		return nil
	}
	t.Cleanup(func() { fsretry.Waits, fsretry.Fault = waits, nil })

	data := t.TempDir()
	nb, err := OpenNotebook(data, "studio-0001")
	if err != nil {
		t.Fatal(err)
	}
	w, err := nb.NewWriter()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Add(Record{T: TypeLine, FP: "00", Avatar: "wren_holloway", Chat: "Cobalt Quill", File: "Cobalt Quill.txt", Line: 1, Raw: "a kettle\n", Text: "a kettle"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	ms, err := LoadManifests(data, "studio-0001", "Studio")
	if err != nil {
		t.Fatal(err)
	}
	if err := ms.Save(data); err != nil {
		t.Fatal(err)
	}
	chunks, err := ListChunks(data)
	if err != nil || len(chunks) != 1 {
		t.Fatalf("%d chunks, %v", len(chunks), err)
	}
	recs, err := ReadRecords(data, chunks[0])
	if err != nil || len(recs) != 1 || recs[0].Raw != "a kettle\n" {
		t.Errorf("%d records, %v", len(recs), err)
	}
	sums, err := LoadChecksums(data, "studio-0001")
	if err != nil || len(sums.Chunks) != 1 {
		t.Errorf("%d checksums, %v", len(sums.Chunks), err)
	}
}
