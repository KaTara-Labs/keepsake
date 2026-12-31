// Package website holds only this test: it checks the pages of Keepsake's
// website, in the top folder's site, before they are published. It never
// goes online, so links to other sites are not followed.
package website

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"

	"keepsake/internal/version"
)

const siteFolder = "../../site"

var (
	comment = regexp.MustCompile(`(?s)<!--.*?-->`)
	policy  = regexp.MustCompile(`<meta http-equiv="Content-Security-Policy" content="([^"]*)">`)
	hash    = regexp.MustCompile(`'sha256-([^']*)'`)
	script  = regexp.MustCompile(`(?s)<script([^>]*)>(.*?)</script>`)
	link    = regexp.MustCompile(`\s(?:href|src)="([^"]*)"`)
	id      = regexp.MustCompile(`\sid="([^"]*)"`)
)

// pages gives every page of the site by its path in it.
func pages(t *testing.T) map[string][]byte {
	t.Helper()
	found := map[string][]byte{}
	site := os.DirFS(siteFolder)
	err := fs.WalkDir(site, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || path.Ext(name) != ".html" {
			return err
		}
		found[name], err = fs.ReadFile(site, name)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "verify/index.html", "windows-warning/index.html", "mac/index.html"} {
		if found[name] == nil {
			t.Errorf("site/%s is missing", name)
		}
	}
	return found
}

// TestScriptsMatchTheirHash: a browser runs a page's script only if the
// page's policy names its exact hash. One changed letter, or Windows line
// ends, would switch it off without a word.
func TestScriptsMatchTheirHash(t *testing.T) {
	scripts := 0
	for name, page := range pages(t) {
		if bytes.Contains(page, []byte("\r")) {
			t.Errorf("site/%s has Windows line ends (see .gitattributes)", name)
		}
		found := policy.FindAllSubmatch(page, -1)
		if len(found) != 1 {
			t.Errorf("site/%s has %d content security policies, want 1", name, len(found))
			continue
		}
		named := map[string]bool{}
		for _, h := range hash.FindAllSubmatch(found[0][1], -1) {
			named[string(h[1])] = true
		}
		for _, s := range script.FindAllSubmatch(page, -1) {
			scripts++
			if len(s[1]) != 0 {
				t.Errorf("site/%s has a script with attributes: %s", name, s[1])
			}
			sum := sha256.Sum256(s[2])
			got := base64.StdEncoding.EncodeToString(sum[:])
			if !named[got] {
				t.Errorf("site/%s: the policy does not name its script's hash, sha256-%s", name, got)
			}
			delete(named, got)
		}
		for h := range named {
			t.Errorf("site/%s: the policy names sha256-%s, but no script has it", name, h)
		}
	}
	if scripts < 2 {
		t.Errorf("found %d scripts, want the look slider's and the download checker's", scripts)
	}
}

// TestLinksAndPictures checks that every link and picture inside the site
// is there, and the place in the page a link names. "#closed" is meant to
// be nowhere: it closes a big picture.
func TestLinksAndPictures(t *testing.T) {
	all := pages(t)
	site := os.DirFS(siteFolder)
	used := map[string]bool{}
	for name, page := range all {
		for _, m := range link.FindAllSubmatch(comment.ReplaceAll(page, nil), -1) {
			to := string(m[1])
			if strings.HasPrefix(to, "https://") || strings.HasPrefix(to, "data:") || to == "#closed" {
				continue
			}
			if to == "" || strings.HasPrefix(to, "/") || strings.Contains(to, ":") {
				// The site is in a folder of its address, so "/" is not its top.
				t.Errorf("site/%s: %q is not a link within the site or an https one", name, to)
				continue
			}
			file, place, _ := strings.Cut(to, "#")
			target := name
			if file != "" {
				target = path.Join(path.Dir(name), file)
			}
			if info, err := fs.Stat(site, target); err != nil || info.IsDir() {
				t.Errorf("site/%s: %q leads to no file", name, to)
				continue
			}
			used[target] = true
			if place == "" {
				continue
			}
			there := false
			for _, i := range id.FindAllSubmatch(all[target], -1) {
				there = there || string(i[1]) == place
			}
			if !there {
				t.Errorf("site/%s: %q names a place that is not in that page", name, to)
			}
		}
	}
	pictures, err := fs.Glob(site, "img/*.png")
	if err != nil || len(pictures) == 0 {
		t.Fatalf("no pictures: %v", err)
	}
	for _, p := range pictures {
		if !used[p] {
			t.Errorf("site/%s is on no page", p)
		}
	}
}

// TestPictures checks that the pictures come with their notice and carry
// nothing but the picture: no hidden text, names or dates.
func TestPictures(t *testing.T) {
	site := os.DirFS(siteFolder)
	entries, err := fs.ReadDir(site, "img")
	if err != nil {
		t.Fatal(err)
	}
	notice := false
	for _, e := range entries {
		if e.Name() == "NOTICE.md" {
			notice = true
			continue
		}
		if path.Ext(e.Name()) != ".png" {
			t.Errorf("site/img/%s is not a picture this test can check", e.Name())
			continue
		}
		b, err := fs.ReadFile(site, "img/"+e.Name())
		if err != nil {
			t.Fatal(err)
		}
		// A PNG is 8 bytes, then parts: length, kind, contents, check sum.
		for at := 8; at < len(b); {
			if at+12 > len(b) {
				t.Fatalf("site/img/%s has something after the picture", e.Name())
			}
			switch kind := string(b[at+4 : at+8]); kind {
			case "IHDR", "PLTE", "tRNS", "IDAT", "IEND":
			default:
				t.Errorf("site/img/%s has a %q part: take it out", e.Name(), kind)
			}
			at += 12 + int(binary.BigEndian.Uint32(b[at:]))
		}
	}
	if !notice {
		t.Error("site/img/NOTICE.md is missing")
	}
}

// TestNoTestVersions: the pages people read, on the website and in the
// download, name no version from before the first public release, 1.0.0.
// The changelog alone keeps those.
func TestNoTestVersions(t *testing.T) {
	read := pages(t)
	for _, name := range []string{"README.md", "UNSIGNED-APP-HELP.md", "BRANDING.md", "THIRD_PARTY_NOTICES.md", "docs/PRIVACY.md", "internal/server/web/index.html"} {
		b, err := fs.ReadFile(os.DirFS("../.."), name)
		if err != nil {
			t.Fatal(err)
		}
		read[name] = b
	}
	for name, page := range read {
		if bytes.Contains(comment.ReplaceAll(page, nil), []byte("0.99")) {
			t.Errorf("%s names a version from before 1.0.0", name)
		}
	}
}

// TestDownloadButtons: the two download buttons name the files of this
// version, so a new version cannot be published with old links.
func TestDownloadButtons(t *testing.T) {
	page := pages(t)["index.html"]
	v := version.Version
	for _, system := range []string{"windows-amd64", "macos-arm64"} {
		want := "/releases/download/v" + v + "/keepsake-" + v + "-" + system + ".zip\""
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("site/index.html has no download button ending %s", want)
		}
	}
	if !bytes.Contains(page, []byte("Version: "+v)) {
		t.Errorf("site/index.html does not say Version: %s", v)
	}
}
