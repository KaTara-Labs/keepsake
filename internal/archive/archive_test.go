package archive

import (
	"os"
	"path/filepath"
	"testing"

	"keepsake/internal/parser"
)

func TestFingerprintIgnoresCopyDetails(t *testing.T) {
	e := parser.Entry{Line: 4, Stamp: "2026/11/14 20:42", Date: "2026-11-14", Speaker: "Maple Fairweather", Text: "hi"}
	moved := e
	moved.Line, moved.Raw = 9, "different line ending\r\n"
	main := parser.FileInfo{Chat: "Zoë Ashgrove", Type: parser.TypeIM}
	copyInfo := parser.FileInfo{Chat: "Zoe\u0308 Ashgrove", Type: parser.TypeIM, Copy: "-DESKTOP-7Q2K9LM"}

	if Fingerprint("wren_holloway", main, e) != Fingerprint("WREN_HOLLOWAY", copyInfo, moved) {
		t.Error("line number, raw bytes, copy marker, case and accent form must not change the fingerprint")
	}
	again := e
	again.Occurrence = 1
	if Fingerprint("wren_holloway", main, e) == Fingerprint("wren_holloway", main, again) {
		t.Error("a repeated identical line must get its own fingerprint")
	}
	if Fingerprint("wren_holloway", main, e) == Fingerprint("orla_penhallow", main, e) {
		t.Error("different avatars are different conversations")
	}
}

func TestChunksRoundTrip(t *testing.T) {
	data := t.TempDir()
	nb, err := OpenNotebook(data, "studio-0001")
	if err != nil {
		t.Fatal(err)
	}
	w, _ := nb.NewWriter()
	want := MaxChunkRecords + 5 // forces a second chunk
	for i := 0; i < want; i++ {
		w.Add(Record{T: TypeLine, FP: "fp", Raw: "[2026/11/14 20:42]  A B: hi\n", Line: i + 1})
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if len(w.Wrote) != 2 {
		t.Fatalf("want 2 chunks, got %v", w.Wrote)
	}

	chunks, _ := ListChunks(data)
	got := 0
	for _, c := range chunks {
		ReadChunk(data, c, func(r Record) error { got++; return nil })
	}
	if got != want {
		t.Errorf("read %d records, wrote %d", got, want)
	}

	// The next writer continues the numbering instead of overwriting.
	w2, _ := nb.NewWriter()
	w2.Add(Record{T: TypeLine, FP: "x"})
	w2.Close()
	if w2.Wrote[0] != "chunk-000003.jsonl.gz" {
		t.Errorf("want chunk-000003, got %v", w2.Wrote)
	}
}

func TestPartialChunkIsRejected(t *testing.T) {
	data := t.TempDir()
	nb, _ := OpenNotebook(data, "studio-0001")
	w, _ := nb.NewWriter()
	for i := 0; i < 500; i++ {
		w.Add(Record{T: TypeLine, FP: "fp", Text: "some text that compresses"})
	}
	w.Close()
	path := filepath.Join(data, "notebooks", "studio-0001", w.Wrote[0])
	b, _ := os.ReadFile(path)
	os.WriteFile(path, b[:len(b)/2], 0o644) // as if a sync service is still copying it

	chunks, _ := ListChunks(data)
	n := 0
	err := ReadChunk(data, chunks[0], func(Record) error { n++; return nil })
	if err == nil || n != 0 {
		t.Errorf("a half-synced chunk must fail whole, got err=%v after %d records", err, n)
	}
}

func TestManifestsUnion(t *testing.T) {
	data := t.TempDir()
	OpenNotebook(data, "studio-0001")
	OpenNotebook(data, "laptop-0002")
	st := FileState{Size: 10, ModTime: 1700000000}

	a, _ := LoadManifests(data, "studio-0001", "Studio")
	a.Record("wren_holloway/maple fairweather.txt", st)
	if err := a.Save(data); err != nil {
		t.Fatal(err)
	}
	b, _ := LoadManifests(data, "laptop-0002", "Laptop")
	if !b.Seen("wren_holloway/maple fairweather.txt", st) {
		t.Error("another computer's manifest should count")
	}
	if b.Seen("wren_holloway/maple fairweather.txt", FileState{Size: 11, ModTime: st.ModTime}) {
		t.Error("a changed size must not count as seen")
	}
	if len(b.Own.Files) != 0 {
		t.Error("own manifest must hold only this computer's files")
	}
}

func TestLoadComputerIsStable(t *testing.T) {
	dir := t.TempDir()
	a, err := LoadComputer(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := LoadComputer(dir)
	if a != b || a.ID == "" {
		t.Errorf("identity should be created once and kept: %+v %+v", a, b)
	}
}
