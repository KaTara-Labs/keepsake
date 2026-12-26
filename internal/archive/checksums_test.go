package archive

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func writeChunk(t *testing.T, nb *Notebook, records int) string {
	t.Helper()
	w, err := nb.NewWriter()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < records; i++ {
		w.Add(Record{T: TypeLine, FP: "fp", Line: i + 1, Raw: "[2026/11/14 20:42]  A B: hi\n"})
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return w.Wrote[len(w.Wrote)-1]
}

// Every chunk a writer finishes gets its size, SHA-256 and record count in
// checksums.json, and they match the file on disk.
func TestWriterRecordsChecksums(t *testing.T) {
	data := t.TempDir()
	nb, _ := OpenNotebook(data, "studio-0001")
	name := writeChunk(t, nb, 7)
	sums, err := LoadChecksums(data, "studio-0001")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := sums.Chunks[name]
	if !ok {
		t.Fatal("the new chunk has no checksum")
	}
	b, _ := os.ReadFile(filepath.Join(nb.dir(), name))
	if s.Size != int64(len(b)) || s.SHA256 != SumBytes(b) || s.Records != 7 {
		t.Errorf("checksum %+v does not match the file (%d bytes)", s, len(b))
	}
	if left, _ := nb.Unrecorded(); len(left) != 0 {
		t.Errorf("nothing should be left to record: %v", left)
	}
}

// Chunks from before v0.8.0 get their checksums once, only after being
// read back in full; a damaged one is never vouched for. Nothing but
// checksums.json is written.
func TestRecordOld(t *testing.T) {
	data := t.TempDir()
	nb, _ := OpenNotebook(data, "studio-0001")
	a := writeChunk(t, nb, 3)
	b := writeChunk(t, nb, 4)
	os.Remove(filepath.Join(nb.dir(), ChecksumsName)) // as written by v0.7.0
	// Damage the second chunk.
	p := filepath.Join(nb.dir(), b)
	raw, _ := os.ReadFile(p)
	raw[len(raw)/2] ^= 0xff
	os.WriteFile(p, raw, 0o644)
	beforeA, _ := os.ReadFile(filepath.Join(nb.dir(), a))

	left, _ := nb.Unrecorded()
	if len(left) != 2 {
		t.Fatalf("want 2 chunks to record, got %v", left)
	}
	recorded, bad, err := nb.RecordOld(context.Background(), left, nil)
	if err != nil || recorded != 1 || len(bad) != 1 || bad[0] != b {
		t.Fatalf("recorded %d, bad %v, err %v", recorded, bad, err)
	}
	sums, _ := LoadChecksums(data, "studio-0001")
	if _, ok := sums.Chunks[b]; ok {
		t.Error("a damaged chunk must not be given a checksum")
	}
	if s := sums.Chunks[a]; s.Records != 3 || s.SHA256 != SumBytes(beforeA) {
		t.Errorf("old chunk recorded wrongly: %+v", s)
	}
	if after, _ := os.ReadFile(filepath.Join(nb.dir(), a)); string(after) != string(beforeA) {
		t.Error("recording must not change the chunk")
	}
}

// A chunk number the checksum list knows is never used again, even if
// that chunk went missing.
func TestNumbersNeverReused(t *testing.T) {
	data := t.TempDir()
	nb, _ := OpenNotebook(data, "studio-0001")
	writeChunk(t, nb, 1)
	last := writeChunk(t, nb, 1)
	os.Remove(filepath.Join(nb.dir(), last))
	next := writeChunk(t, nb, 1)
	if next == last {
		t.Fatalf("the missing chunk's name %s was used again", last)
	}
	if n, _ := ChunkNumber(next); n != 3 {
		t.Errorf("want chunk 3, got %s", next)
	}
}

// A damaged checksum list is treated as empty and written afresh; it never
// stops chunks being written.
func TestDamagedChecksumList(t *testing.T) {
	data := t.TempDir()
	nb, _ := OpenNotebook(data, "studio-0001")
	writeChunk(t, nb, 1)
	os.WriteFile(filepath.Join(nb.dir(), ChecksumsName), []byte("{broken"), 0o644)
	if _, err := LoadChecksums(data, "studio-0001"); err != ErrChecksumsDamaged {
		t.Errorf("want ErrChecksumsDamaged, got %v", err)
	}
	name := writeChunk(t, nb, 2)
	if n, _ := ChunkNumber(name); n != 2 {
		t.Errorf("want chunk 2, got %s", name)
	}
	left, _ := nb.Unrecorded()
	if _, _, err := nb.RecordOld(context.Background(), left, nil); err != nil {
		t.Fatal(err)
	}
	sums, err := LoadChecksums(data, "studio-0001")
	if err != nil || len(sums.Chunks) != 2 {
		t.Errorf("the list should be whole again: %v %+v", err, sums)
	}
}

// An older version reading a notebook with checksums.json still lists the
// same chunks: the new file is not a chunk.
func TestChecksumsIsNotAChunk(t *testing.T) {
	data := t.TempDir()
	nb, _ := OpenNotebook(data, "studio-0001")
	writeChunk(t, nb, 1)
	chunks, _ := ListChunks(data)
	if len(chunks) != 1 || IsChunk(ChecksumsName) {
		t.Errorf("checksums.json must not count as a chunk: %v", chunks)
	}
}
