package window

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestIsOwn(t *testing.T) {
	origin := "http://127.0.0.1:52345"
	for _, c := range []struct {
		url  string
		want bool
	}{
		{"http://127.0.0.1:52345/", true},
		{"http://127.0.0.1:52345/?t=abc", true},
		{"http://127.0.0.1:52345/api/raw?id=1", true},
		{"http://127.0.0.1:52345/#settings", true},
		{"about:blank", true},
		{"data:text/plain,hello", false},
		{"blob:http://127.0.0.1:52345/0b1c", true},
		{"blob:http://127.0.0.1:9/0b1c", false},
		{"http://127.0.0.1:52346/", false},      // another port: another program
		{"http://localhost:52345/", false},      // same server, but not the address the window opened
		{"https://127.0.0.1:52345/", false},     // the server speaks plain http only
		{"http://user@127.0.0.1:52345/", false}, // never a login in the address
		{"https://example.com/", false},
		{"file:///C:/Windows/notepad.exe", false},
		{"javascript:alert(1)", false},
		{"", false},
	} {
		if got := IsOwn(c.url, origin); got != c.want {
			t.Errorf("IsOwn(%q) = %v, want %v", c.url, got, c.want)
		}
	}
}

func TestIsWeb(t *testing.T) {
	for _, c := range []struct {
		url  string
		want bool
	}{
		{"https://example.com/help", true},
		{"http://example.com", true},
		{"mailto:someone@example.com", true},
		{"https://", false},
		{"file:///C:/Windows/notepad.exe", false},
		{"ms-settings:privacy", false},
		{"javascript:alert(1)", false},
		{"\\\\server\\share", false},
	} {
		if got := IsWeb(c.url); got != c.want {
			t.Errorf("IsWeb(%q) = %v, want %v", c.url, got, c.want)
		}
	}
}

func TestFit(t *testing.T) {
	screen := []Bounds{{X: 0, Y: 0, W: 1920, H: 1040}}
	two := append(screen, Bounds{X: 1920, Y: 0, W: 2560, H: 1400})
	for _, c := range []struct {
		name    string
		b       *Bounds
		screens []Bounds
		want    *Bounds
	}{
		{"nothing saved", nil, screen, nil},
		{"empty size", &Bounds{X: 10, Y: 10}, screen, nil},
		{"fits", &Bounds{X: 100, Y: 80, W: 1200, H: 800}, screen, &Bounds{X: 100, Y: 80, W: 1200, H: 800}},
		{"kept maximised", &Bounds{X: 100, Y: 80, W: 1200, H: 800, Maximised: true}, screen,
			&Bounds{X: 100, Y: 80, W: 1200, H: 800, Maximised: true}},
		{"grown to the minimum", &Bounds{X: 100, Y: 80, W: 200, H: 100}, screen, &Bounds{X: 100, Y: 80, W: 720, H: 480}},
		{"on the second screen", &Bounds{X: 2400, Y: 200, W: 1200, H: 800}, two, &Bounds{X: 2400, Y: 200, W: 1200, H: 800}},
		{"second screen unplugged", &Bounds{X: 2400, Y: 200, W: 1200, H: 800}, screen, nil},
		{"title bar above the screen", &Bounds{X: 100, Y: -500, W: 1200, H: 800}, screen, nil},
		{"only a sliver showing", &Bounds{X: 1880, Y: 100, W: 1200, H: 800}, screen, nil},
		{"partly off but grabbable", &Bounds{X: 1500, Y: 100, W: 1200, H: 800}, screen, &Bounds{X: 1500, Y: 100, W: 1200, H: 800}},
		{"no screens known", &Bounds{X: 100, Y: 80, W: 1200, H: 800}, nil, nil},
	} {
		got := Fit(c.b, 720, 480, c.screens)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%s: Fit = %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestIsDark(t *testing.T) {
	for _, c := range []struct {
		theme      string
		systemDark bool
		want       bool
	}{
		{"plum", false, true},
		{"", false, true},
		{"light", true, false},
		{"system", true, true},
		{"system", false, false},
		{"katara", false, true}, // KaTara Labs is dark whatever the computer uses
	} {
		if got := IsDark(c.theme, c.systemDark); got != c.want {
			t.Errorf("IsDark(%q, %v) = %v", c.theme, c.systemDark, got)
		}
	}
}

// TestBackground checks the colour shown before the page draws matches the
// page's own --bg, so KaTara Labs (also the look with no theme saved, since
// v0.13.5) never flashes plum, and Match my computer still picks only plum
// or rose.
func TestBackground(t *testing.T) {
	for _, c := range []struct {
		theme      string
		systemDark bool
		want       rgb
	}{
		{"", false, kataraBackground},
		{"katara", false, kataraBackground},
		{"plum", false, darkBackground},
		{"light", true, lightBackground},
		{"system", true, darkBackground},
		{"system", false, lightBackground},
	} {
		if got := background(c.theme, c.systemDark); got != c.want {
			t.Errorf("background(%q, %v) = %v, want %v", c.theme, c.systemDark, got, c.want)
		}
	}
	if kataraBackground != (rgb{0x08, 0x0d, 0x1b}) {
		t.Errorf("KaTara Labs background %v is not the page's #080d1b", kataraBackground)
	}
}

func TestProfileDir(t *testing.T) {
	if _, err := ProfileDir(""); !errors.Is(err, ErrUnavailable) {
		t.Errorf("empty home: got %v, want ErrUnavailable", err)
	}
	got, err := ProfileDir("state")
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(got) || filepath.Base(got) != "WebView2" || filepath.Base(filepath.Dir(got)) != "state" {
		t.Errorf("ProfileDir(%q) = %q, want an absolute path ending in state/WebView2", "state", got)
	}
}

func TestCheckProfile(t *testing.T) {
	dir := t.TempDir()
	if err := CheckProfile(filepath.Join(dir, "missing")); !errors.Is(err, ErrUnavailable) {
		t.Errorf("missing folder: got %v", err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckProfile(file); !errors.Is(err, ErrUnavailable) {
		t.Errorf("a file: got %v", err)
	}
	if err := CheckProfile(dir); err != nil {
		t.Errorf("a folder: got %v", err)
	}
}

func TestStrayProfiles(t *testing.T) {
	exeDir, home := t.TempDir(), t.TempDir()
	own := filepath.Join(home, "WebView2")
	mk := func(p ...string) {
		if err := os.MkdirAll(filepath.Join(p...), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mk(own, "EBWebView")
	mk(exeDir, "Other folder")                         // no profile inside
	if n := StrayProfiles(own, exeDir, home); n != 0 { // Keepsake's own profile is not a stray
		t.Fatalf("clean folders: %d strays, want 0", n)
	}
	mk(exeDir, "\u5a9f\u6dd5\u25a1", "EBWebView") // a garbled name, as v0.6.0 made
	mk(exeDir, "keepsake.exe.WebView2", "EBWebView")
	if n := StrayProfiles(own, exeDir, exeDir, ""); n != 2 { // the same folder twice counts once
		t.Errorf("got %d strays, want 2", n)
	}
}

// TestFirstRun: with nothing saved the window opens at about 1280 x 860,
// centred, never more than 90 percent of the work area, never under the
// minimum, never bigger than the screen (v0.18.1).
func TestFirstRun(t *testing.T) {
	for _, c := range []struct {
		name string
		work Bounds
		want Bounds
	}{
		{"full HD", Bounds{W: 1920, H: 1040}, Bounds{X: 320, Y: 90, W: 1280, H: 860}},
		{"big screen", Bounds{W: 2560, H: 1400}, Bounds{X: 640, Y: 270, W: 1280, H: 860}},
		{"laptop", Bounds{W: 1366, H: 728}, Bounds{X: 68, Y: 36, W: 1229, H: 655}},
		{"tiny screen keeps the minimum", Bounds{W: 760, H: 500}, Bounds{X: 20, Y: 10, W: 720, H: 480}},
		{"smaller than the minimum", Bounds{W: 640, H: 400}, Bounds{W: 640, H: 400}},
		{"main screen not at 0,0", Bounds{X: 100, Y: 50, W: 1920, H: 1040}, Bounds{X: 420, Y: 140, W: 1280, H: 860}},
		{"unknown screen", Bounds{}, Bounds{}},
	} {
		if got := FirstRun(c.work, FirstRunW, FirstRunH, 720, 480); got != c.want {
			t.Errorf("%s: FirstRun = %+v, want %+v", c.name, got, c.want)
		}
	}
}
