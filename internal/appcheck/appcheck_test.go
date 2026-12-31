package appcheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"keepsake/internal/version"
)

// fake is a made-up GitHub on this computer.
func fake(t *testing.T, h http.HandlerFunc) *Checker {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := ForTest(srv.URL, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func reply(code int, body string, header ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(code)
		w.Write([]byte(body))
	}
}

func TestAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		h     http.HandlerFunc
		kind  Kind
		words string
	}{
		"same":           {reply(200, `{"tag_name":"v1.2.3","body":"x"}`), UpToDate, "You have the newest version (1.2.3)."},
		"older":          {reply(200, `{"tag_name":"v1.2.2"}`), UpToDate, "You have the newest version (1.2.3)."},
		"newer":          {reply(200, `{"tag_name":"v1.10.0","body":"Hi"}`), Newer, "Version 1.10.0 is out. You have 1.2.3."},
		"none":           {reply(404, `{"message":"Not Found"}`), NoRelease, "No version has been released on GitHub yet, so there is nothing newer to get."},
		"429":            {reply(429, ""), TooMany, "GitHub is getting too many requests from your internet connection right now. Try again in about an hour."},
		"403 limit":      {reply(403, "", "X-RateLimit-Remaining", "0"), TooMany, ""},
		"403 later":      {reply(403, "", "Retry-After", "60"), TooMany, ""},
		"403 other":      {reply(403, ""), BadReply, "GitHub sent an answer Keepsake could not read. Try again later."},
		"500":            {reply(500, ""), BadReply, ""},
		"not json":       {reply(200, "<html>"), BadReply, ""},
		"no tag":         {reply(200, `{}`), BadReply, ""},
		"odd tag":        {reply(200, `{"tag_name":"v9.9.9<script>"}`), BadReply, ""},
		"tag line break": {reply(200, `{"tag_name":"v9.9.9\n"}`), BadReply, ""},
		"beta":           {reply(200, `{"tag_name":"v2.0.0-beta"}`), BadReply, ""},
		"huge":           {reply(200, `{"tag_name":"v2.0.0","body":"`+strings.Repeat("a", replyLimit)+`"}`), BadReply, ""},
		"redirect":       {reply(302, "", "Location", "http://127.0.0.1:1/elsewhere"), BadReply, ""},
	} {
		r := fake(t, c.h).Check(context.Background())
		if r.Kind != c.kind || c.words != "" && r.Words != c.words || r.Words == "" || r.At.IsZero() {
			t.Errorf("%s: got %q %q, want %q %q", name, r.Kind, r.Words, c.kind, c.words)
		}
		if r.Kind != Newer && (r.Version != "" || r.Notes != "") {
			t.Errorf("%s: kept a version or notes", name)
		}
	}
}

// TestTwoDigitVersions: 0.99.10 is newer than 0.99.9, though it sorts
// before it as text.
func TestTwoDigitVersions(t *testing.T) {
	for _, c := range []struct {
		ours, theirs string
		kind         Kind
	}{
		{"0.99.9", "v0.99.10", Newer}, {"0.99.10", "v0.99.9", UpToDate}, {"0.99.10", "v0.99.10", UpToDate},
		{"0.99.10", "v0.99.11", Newer}, {"0.99.10", "v0.100.0", Newer}, {"0.99.10", "v1.0.0", Newer},
		{"0.99.16", "v1.0.0", Newer}, {"1.0.0", "v0.99.16", UpToDate}, {"1.0.0", "v1.0.0", UpToDate}, {"1.0.0", "v1.0.1", Newer},
	} {
		ch := fake(t, reply(200, `{"tag_name":"`+c.theirs+`"}`))
		ch.current = c.ours
		if r := ch.Check(context.Background()); r.Kind != c.kind {
			t.Errorf("%s with %s out: %q, want %q", c.ours, c.theirs, r.Kind, c.kind)
		}
	}
}

// TestRequest: one request, to the one path, saying only the app's name
// and version.
func TestRequest(t *testing.T) {
	n := 0
	r := fake(t, func(w http.ResponseWriter, r *http.Request) {
		n++
		if r.Method != "GET" || r.URL.Path != "/repos/"+Repo()+"/releases/latest" || r.URL.RawQuery != "" || r.ContentLength != 0 {
			t.Errorf("asked %s %s", r.Method, r.URL)
		}
		for k, v := range r.Header {
			if k == "User-Agent" && v[0] == version.Name+"/1.2.3" || k == "Connection" && v[0] == "close" {
				continue
			}
			t.Errorf("sent %s: %s", k, v)
		}
		reply(200, `{"tag_name":"v1.2.4"}`)(w, r)
	}).Check(context.Background())
	if n != 1 || r.Version != "1.2.4" {
		t.Errorf("%d requests, version %q", n, r.Version)
	}
}

func TestOfflineAndSlow(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	c, _ := ForTest(srv.URL, "1.2.3")
	srv.Close()
	if r := c.Check(context.Background()); r.Kind != Offline {
		t.Errorf("no server: %q", r.Kind)
	}
	release := make(chan struct{})
	c = fake(t, func(w http.ResponseWriter, r *http.Request) { <-release })
	c.client.Timeout = 50 * time.Millisecond
	r := c.Check(context.Background())
	close(release)
	if r.Kind != Offline {
		t.Errorf("slow server: %q", r.Kind)
	}
	if New().client.Timeout != timeout || timeout > 15*time.Second {
		t.Error("the real checker has no short timeout")
	}
}

func TestNotesArePlain(t *testing.T) {
	r := fake(t, reply(200, `{"tag_name":"v2.0.0","body":"  One\r\n<b>two</b>\u0000\u202e\u200b\tx\u001b[31m "}`)).Check(context.Background())
	if want := "One\n<b>two</b> x[31m"; r.Notes != want {
		t.Errorf("notes %q, want %q", r.Notes, want)
	}
	if n := plain(strings.Repeat("é", notesLimit+5)); len([]rune(n)) != notesLimit+1 {
		t.Errorf("long notes keep %d characters", len([]rune(n)))
	}
}

func TestAddresses(t *testing.T) {
	c := New()
	if c.address != "https://api.github.com/repos/"+repo+"/releases/latest" || Page() != "https://github.com/"+repo+"/releases/latest" {
		t.Errorf("addresses %s and %s", c.address, Page())
	}
	if c.current != version.Version {
		t.Error("not this version")
	}
	for _, bad := range []string{"https://api.github.com", "http://example.com", "http://127.0.0.1.example.com", "http://localhost:1", "http://127.0.0.1@example.com", ""} {
		if _, err := ForTest(bad, "1.0.0"); err == nil {
			t.Errorf("ForTest took %q", bad)
		}
	}
}

// TestFilePerSystem: a Mac is only told about a release that has the Mac's
// file, and which one it is. Windows' check is as it always was (v1.1.0).
func TestFilePerSystem(t *testing.T) {
	const windowsOnly = `{"tag_name":"v1.3.0","assets":[{"name":"keepsake-1.3.0-windows-amd64.zip"},{"name":"SHA256SUMS.txt"}]}`
	const both = `{"tag_name":"v1.3.0","assets":[{"name":"keepsake-1.3.0-windows-amd64.zip"},{"name":"keepsake-1.3.0-macos-arm64.zip"}]}`
	const older = `{"tag_name":"v1.3.0","assets":[{"name":"keepsake-1.2.9-macos-arm64.zip"}]}`
	const plainNews = "Version 1.3.0 is out. You have 1.2.3."
	const none = "You have the newest version (1.2.3)."
	for _, c := range []struct {
		goos, body string
		kind       Kind
		words      string
	}{
		{"windows", windowsOnly, Newer, plainNews},
		{"windows", both, Newer, plainNews},
		{"windows", `{"tag_name":"v1.3.0"}`, Newer, plainNews},
		{"darwin", both, Newer, plainNews + " The file for this Mac is keepsake-1.3.0-macos-arm64.zip."},
		{"darwin", windowsOnly, UpToDate, none},
		{"darwin", older, UpToDate, none},
		{"darwin", `{"tag_name":"v1.3.0"}`, UpToDate, none},
	} {
		srv := httptest.NewServer(reply(200, c.body))
		ch, err := ForTestOn(c.goos, srv.URL, "1.2.3")
		if err != nil {
			t.Fatal(err)
		}
		if r := ch.Check(context.Background()); r.Kind != c.kind || r.Words != c.words {
			t.Errorf("%s %s: %q %q, want %q %q", c.goos, c.body, r.Kind, r.Words, c.kind, c.words)
		}
		srv.Close()
	}
}
