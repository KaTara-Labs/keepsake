// Package appcheck asks GitHub whether a newer Keepsake is out (v0.99.9).
//
// It is the only code in Keepsake that goes online, and a test keeps it so
// (TestOnlyAppCheckGoesOnline in internal/server). It runs only when the
// user presses "Check for app update", or once per start after they turned
// "Auto check on app launch" on (internal/app/appcheck.go).
//
// One check is one HTTPS request to one fixed address, for the newest
// release of the public repository. Nothing is sent but the request: the
// only thing it says is the app's name and version (User-Agent). The reply
// is read up to a limit, only its version and its notes are kept, and the
// notes are shown as plain text. No link in the reply is ever used: the
// release page's address is built here. Nothing is downloaded or installed.
package appcheck

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"keepsake/internal/version"
)

const (
	timeout    = 10 * time.Second
	replyLimit = 1 << 20 // bytes of the reply read at most
	notesLimit = 4000    // characters of the release notes kept at most
)

// Kind is how a check ended.
type Kind string

const (
	UpToDate  Kind = "uptodate"  // this is the newest version, or a newer one
	Newer     Kind = "newer"     // a newer version is out
	NoRelease Kind = "norelease" // nothing released yet (a private repository answers the same)
	Offline   Kind = "offline"   // GitHub could not be reached
	TooMany   Kind = "toomany"   // GitHub's limit on requests from one connection
	BadReply  Kind = "badreply"  // an answer that is not one to trust or understand
)

// Failed says whether the check ended without an answer.
func (k Kind) Failed() bool { return k == Offline || k == TooMany || k == BadReply }

// Result is one check's answer.
type Result struct {
	Kind    Kind      `json:"kind"`
	Version string    `json:"version,omitempty"` // the newer version, without the "v"
	Notes   string    `json:"notes,omitempty"`   // what changed in it, plain text
	Words   string    `json:"words"`             // the answer in plain words
	At      time.Time `json:"at"`
}

// Checker makes the check. Its zero value is no use; New makes the real
// one, ForTest one that only ever talks to this computer.
type Checker struct {
	address string
	current string
	client  *http.Client
	// file is the download this system needs from a release, for a
	// version; nil when it is not looked for.
	file func(version string) string
}

// macFile is the Mac download's name in a release (scripts/package-mac.sh
// makes it).
func macFile(version string) string { return "keepsake-" + version + "-macos-arm64.zip" }

// fileFor is Checker.file for a system. A release may be for Windows only,
// so on a Mac one without the Mac's file is not news (v1.1.0). Windows has
// a file in every release, and its check is as it always was.
func fileFor(goos string) func(string) string {
	if goos == "darwin" {
		return macFile
	}
	return nil
}

// Repo is the repository looked at, for the page to name.
func Repo() string { return repo }

// Page is the release page's address, to open in the user's own browser.
// It is built from the fixed repository, never taken from a reply.
func Page() string { return "https://github.com/" + repo + "/releases/latest" }

// New returns the checker for the public repository.
func New() *Checker {
	c := newChecker("https://api.github.com/repos/"+repo+"/releases/latest", version.Version)
	c.file = fileFor(runtime.GOOS)
	return c
}

// ForTest returns a checker that asks a made-up server on this computer
// (http://127.0.0.1:port) instead, as if this were the given version. Any
// other address is refused, so no test can go online.
func ForTest(server, current string) (*Checker, error) {
	u, err := url.Parse(server)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" {
		return nil, errors.New("a test's update server must be on 127.0.0.1")
	}
	return newChecker("http://"+u.Host+"/repos/"+repo+"/releases/latest", current), nil
}

// ForTestOn is ForTest as it is on a system ("darwin", "windows").
func ForTestOn(goos, server, current string) (*Checker, error) {
	c, err := ForTest(server, current)
	if err == nil {
		c.file = fileFor(goos)
	}
	return c, err
}

func newChecker(address, current string) *Checker {
	return &Checker{address: address, current: current, client: &http.Client{
		Timeout: timeout,
		// GitHub answers this address directly. A redirect would lead
		// somewhere this package does not know, so none is followed.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Proxy:              http.ProxyFromEnvironment,
			TLSClientConfig:    &tls.Config{MinVersion: tls.VersionTLS12},
			ForceAttemptHTTP2:  true,
			DisableKeepAlives:  true, // one request, then the connection closes
			DisableCompression: true, // so the limit counts what really arrives
		},
	}}
}

// Check asks once.
func (c *Checker) Check(ctx context.Context) Result {
	r := c.ask(ctx)
	r.At = time.Now()
	r.Words = words(r, c.current)
	if r.Kind == Newer && c.file != nil {
		r.Words += " The file for this Mac is " + c.file(r.Version) + "."
	}
	return r
}

func (c *Checker) ask(ctx context.Context) Result {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.address, nil)
	if err != nil {
		return Result{Kind: BadReply}
	}
	req.Header.Set("User-Agent", version.Name+"/"+c.current)
	resp, err := c.client.Do(req)
	if err != nil {
		return Result{Kind: Offline}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return Result{Kind: NoRelease}
	case resp.StatusCode == http.StatusTooManyRequests,
		resp.StatusCode == http.StatusForbidden && (resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != ""):
		return Result{Kind: TooMany}
	case resp.StatusCode != http.StatusOK:
		return Result{Kind: BadReply}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, replyLimit+1))
	if err != nil {
		return Result{Kind: Offline} // the connection broke or was too slow
	}
	var rel struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Assets []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if len(b) > replyLimit || json.Unmarshal(b, &rel) != nil {
		return Result{Kind: BadReply}
	}
	theirs, ok := parse(rel.Tag)
	ours, ok2 := parse(c.current)
	if !ok || !ok2 {
		return Result{Kind: BadReply}
	}
	if !newer(theirs, ours) {
		return Result{Kind: UpToDate}
	}
	v := strings.TrimPrefix(rel.Tag, "v")
	if c.file != nil {
		there := false
		for _, a := range rel.Assets {
			there = there || a.Name == c.file(v)
		}
		if !there {
			return Result{Kind: UpToDate} // nothing newer for this system
		}
	}
	return Result{Kind: Newer, Version: v, Notes: plain(rel.Body)}
}

// words are the answer as the page shows it.
func words(r Result, current string) string {
	switch r.Kind {
	case UpToDate:
		return "You have the newest version (" + current + ")."
	case Newer:
		return "Version " + r.Version + " is out. You have " + current + "."
	case NoRelease:
		return "No version has been released on GitHub yet, so there is nothing newer to get."
	case Offline:
		return "Keepsake could not reach GitHub. Check your internet connection, then try again."
	case TooMany:
		return "GitHub is getting too many requests from your internet connection right now. Try again in about an hour."
	}
	return "GitHub sent an answer Keepsake could not read. Try again later."
}

var tagRE = regexp.MustCompile(`^v?([0-9]{1,5})\.([0-9]{1,5})\.([0-9]{1,5})$`)

// parse reads a version such as "v1.2.3" or "1.2.3"; anything else is not
// a version Keepsake would release.
func parse(s string) (v [3]int, ok bool) {
	m := tagRE.FindStringSubmatch(s)
	if m == nil {
		return v, false
	}
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

func newer(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// plain makes release notes safe to show as text: line breaks kept, every
// other control character and the invisible ones that can turn text round
// dropped, long notes cut.
func plain(s string) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if rs := []rune(s); len(rs) > notesLimit {
		s = strings.TrimSpace(string(rs[:notesLimit])) + "…"
	}
	return s
}
