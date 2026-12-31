package places

import (
	"path/filepath"
	"runtime"
	"testing"
)

// A Mac's Documents and Desktop can be in iCloud Drive without their path
// saying so (v1.1.0). Nothing real is asked: the answer is made up.
func TestDocumentsInICloud(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	docs := filepath.Join(home, "Documents")
	var asked []string
	defer func(f func(string) bool) { inICloud = f }(inICloud)
	inICloud = func(p string) bool { asked = append(asked, p); return p == docs }

	name, ok := Cloud(filepath.Join(docs, "Keepsake", "not there yet"))
	if want := runtime.GOOS == "darwin"; ok != want || (want && name != "iCloud Drive") {
		t.Errorf("Documents in iCloud: %q %v", name, ok)
	}
	asked = nil
	for _, p := range []string{filepath.Join(home, "Keepsake"), filepath.Join(home, "Documents2", "Keepsake"), home} {
		if name, ok := Cloud(p); ok {
			t.Errorf("%s is not in a cloud folder, got %q", p, name)
		}
	}
	if len(asked) != 0 {
		t.Errorf("macOS was asked about folders outside Documents and Desktop: %v", asked)
	}
}

// The real question, about an ordinary temporary folder.
func TestAskICloud(t *testing.T) {
	if askICloud(t.TempDir()) || askICloud("/not/there") {
		t.Error("a temporary folder is not in iCloud Drive")
	}
}
