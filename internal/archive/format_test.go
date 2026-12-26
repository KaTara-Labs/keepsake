package archive

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"keepsake/internal/parser"
)

// The archive format must never change: archives from earlier versions
// have to keep working, and other computers may run an older version. This
// record was produced by v0.5.0 for the same line.
const v050Record = `{"t":"line","fp":"ba10a96096145c724d3fdd0fd76ab0cf","av":"wren_holloway","file":"Maple Fairweather-2026-11.txt","ln":1,"chat":"Maple Fairweather","ct":"im","nl":1,"st":"2026/11/14 20:42","d":"2026-11-14","tm":"20:42","ds":"written","who":"Maple Fairweather","k":"message","x":"hello there","raw":"[2026/11/14 20:42]  Maple Fairweather: hello there\n"}`

func TestRecordFormatUnchanged(t *testing.T) {
	info := parser.FileInfo{Chat: "Maple Fairweather", Type: parser.TypeIM, DateHint: "2026-11"}
	e := parser.Parse([]byte("[2026/11/14 20:42]  Maple Fairweather: hello there\n"), info, nil)[0]
	b, _ := json.Marshal(LineRecord("wren_holloway", "Maple Fairweather-2026-11.txt", info, e))
	if string(b) != v050Record {
		t.Errorf("archive record or fingerprint changed:\n got  %s\n want %s", b, v050Record)
	}
}

// A manifest written by v0.5.0 has no read marks; it loads, and every file
// in it still counts as seen.
func TestOldManifestLoads(t *testing.T) {
	data := t.TempDir()
	dir := filepath.Join(data, notebooksDir, "studio-0001")
	os.MkdirAll(dir, 0o755)
	old := `{"computer":"studio-0001","name":"Studio","updated":"2026-11-21T10:00:00Z","files":{"wren_holloway/chat.txt":{"size":120,"mtime":1763719200}}}`
	os.WriteFile(filepath.Join(dir, manifestName), []byte(old), 0o644)
	ms, err := LoadManifests(data, "studio-0001", "Studio")
	if err != nil {
		t.Fatal(err)
	}
	if !ms.Seen("wren_holloway/chat.txt", FileState{Size: 120, ModTime: 1763719200}) {
		t.Error("files from a v0.5.0 manifest should count as seen")
	}
	if _, ok := ms.Read(ReadKey("/logs/wren_holloway/chat.txt")); ok {
		t.Error("an old manifest has no read marks")
	}

	// Read marks survive a save and load, and an older version reading the
	// new manifest still finds its files (it ignores the extra field).
	ms.SetRead(ReadKey("/logs/wren_holloway/chat.txt"), ReadMark{Bytes: 120, Lines: 2, Hash: "ab"})
	if err := ms.Save(data); err != nil {
		t.Fatal(err)
	}
	again, _ := LoadManifests(data, "studio-0001", "Studio")
	if m, ok := again.Read(ReadKey("/logs/wren_holloway/chat.txt")); !ok || m.Bytes != 120 || m.Lines != 2 {
		t.Errorf("read mark lost: %+v", m)
	}
	b, _ := os.ReadFile(filepath.Join(dir, manifestName))
	var v050 struct {
		Files map[string]FileState `json:"files"`
	}
	if json.Unmarshal(b, &v050) != nil || v050.Files["wren_holloway/chat.txt"].Size != 120 {
		t.Error("the v0.5.0 shape must still read the new manifest")
	}
}
