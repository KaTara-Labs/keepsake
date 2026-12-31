package places

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCloud(t *testing.T) {
	for path, want := range map[string]string{
		"/Users/sam/Dropbox/Keepsake":                               "Dropbox",
		"/Users/sam/Dropbox (Personal)/Keepsake":                    "Dropbox",
		`C:\Users\sam\OneDrive\Documents\Keepsake`:                  "OneDrive",
		`C:\Users\sam\OneDrive - Example Ltd\Keepsake`:              "OneDrive",
		`C:\Users\sam\iCloudDrive\Keepsake`:                         "iCloud Drive",
		"/Users/sam/Library/Mobile Documents/com~apple~CloudDocs/K": "iCloud Drive",
		`G:\My Drive\Keepsake`:                                      "Google Drive",
		"/Users/sam/Library/CloudStorage/GoogleDrive-sam/My Drive":  "Google Drive",
		"/Users/sam/Library/CloudStorage/Box-Box/Keepsake":          "Box",
		`C:\Users\sam\AppData\Local\Keepsake`:                       "",
		`D:\Keepsake index`:                                         "",
		"/Users/sam/Documents/Keepsake":                             "",
		"/Users/sam/Dropboxes/old":                                  "",
	} {
		got, ok := Cloud(path)
		if got != want || ok != (want != "") {
			t.Errorf("Cloud(%q) = %q, %v; want %q", path, got, ok, want)
		}
	}
}

// TestCloudLink: a folder that is a link into a synced one counts as in it,
// for a folder below it that is not made yet too.
func TestCloudLink(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"Dropbox/Documents", "plain"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	docs, other := filepath.Join(dir, "Documents"), filepath.Join(dir, "Other")
	if err := os.Symlink(filepath.Join(dir, "Dropbox", "Documents"), docs); err != nil {
		t.Skip("links cannot be made here")
	}
	os.Symlink(filepath.Join(dir, "plain"), other)
	if got, ok := cloudLink(filepath.Join(docs, "Keepsake")); !ok || got != "Dropbox" {
		t.Errorf("a link into Dropbox: %q, %v", got, ok)
	}
	if got, ok := cloudLink(filepath.Join(other, "Keepsake")); ok {
		t.Errorf("a link to a plain folder: %q", got)
	}
}

func TestInside(t *testing.T) {
	sep := string(filepath.Separator)
	root := filepath.Join(sep+"a", "b")
	cases := []struct {
		path string
		want bool
	}{
		{root, true},
		{filepath.Join(root, "c"), true},
		{filepath.Join(sep+"a", "bc"), false},
		{filepath.Join(sep + "a"), false},
	}
	for _, c := range cases {
		if got := Inside(c.path, root); got != c.want {
			t.Errorf("Inside(%q, %q) = %v", c.path, root, got)
		}
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if !Inside(filepath.Join(sep+"A", "B", "c"), root) {
			t.Error("case should be ignored on this system")
		}
	}
}

func TestSizeAndList(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "one", "deep"), 0o755)
	os.MkdirAll(filepath.Join(dir, "Two"), 0o755)
	os.MkdirAll(filepath.Join(dir, ".hidden"), 0o755)
	os.WriteFile(filepath.Join(dir, "one", "deep", "f"), make([]byte, 300), 0o644)
	os.WriteFile(filepath.Join(dir, "g"), make([]byte, 20), 0o644)
	if n, err := Size(dir); err != nil || n != 320 {
		t.Errorf("Size = %d, %v", n, err)
	}
	if n, err := Size(filepath.Join(dir, "missing")); err != nil || n != 0 {
		t.Errorf("a missing folder has size 0, got %d, %v", n, err)
	}
	l, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Folders) != 2 || l.Folders[0] != "one" || l.Folders[1] != "Two" || l.Parent != filepath.Dir(dir) {
		t.Errorf("List = %+v (files and hidden folders are left out)", l)
	}
	if _, err := List("relative/path"); err == nil {
		t.Error("a relative path should be refused")
	}
}

// A folder in the home folder is shown with ~, as macOS writes it; one that
// only starts with the same letters is not.
func TestUnderHome(t *testing.T) {
	home := filepath.Join(string(filepath.Separator)+"Users", "ivo")
	in := filepath.Join(home, "Library", "Application Support", "Firestorm", "ivo_lark")
	short := filepath.Join("~", "Library", "Application Support", "Firestorm", "ivo_lark")
	for path, want := range map[string]string{
		in: short, strings.ToUpper(home) + in[len(home):]: short, home: "~",
		home + "ry": home + "ry", filepath.Join(home+"ry", "logs"): filepath.Join(home+"ry", "logs"),
		filepath.Join(string(filepath.Separator)+"Volumes", "stick"): filepath.Join(string(filepath.Separator)+"Volumes", "stick"),
	} {
		if got := underHome(path, home); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
	for _, none := range []string{"", string(filepath.Separator)} {
		if got := underHome(in, none); got != in {
			t.Errorf("home %q: %s", none, got)
		}
	}
	if h, err := os.UserHomeDir(); err == nil && (Short(filepath.Join(h, "logs")) != filepath.Join(h, "logs")) != (runtime.GOOS == "darwin") {
		t.Error("only a Mac shortens the home folder")
	}
}
