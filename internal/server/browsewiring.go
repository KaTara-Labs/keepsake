package server

import (
	"regexp"
	"sort"
	"strings"
)

// WebFile is one of the page's own files as it ships in the exe, for the
// self-test's static checks.
func WebFile(name string) (string, error) {
	b, err := webFiles.ReadFile("web/" + name)
	return string(b), err
}

var (
	// A Browse… button in the page: the tag that carries data-browse.
	browseTag = regexp.MustCompile(`<[a-zA-Z]+\b[^>]*\bdata-browse="([^"]+)"[^>]*>`)
	idAttr    = regexp.MustCompile(`\bid="([^"]+)"`)
	// A click binding in settings.js that calls browse(): by attribute
	// ([data-browse="X"]) or by a container ("#box [data-browse]"), through
	// querySelectorAll, or by the button's own id through $("id").
	bindSelector = regexp.MustCompile(`querySelectorAll\(\s*(?:'([^']*)'|"([^"]*)")\s*\)`)
	bindID       = regexp.MustCompile(`\$\("([^"]+)"\)\.addEventListener\("click"`)
	selAttr      = regexp.MustCompile(`^\[data-browse="([^"]+)"\]$`)
	selInside    = regexp.MustCompile(`^#([A-Za-z0-9_-]+)\s+\[data-browse\]$`)
)

// BrowseWiring checks, without running the page, that every Browse… button
// in the page (data-browse="X") has a click binding in settings.js that
// opens the folder window: by its X, by its own id, or by a container it
// sits in. It returns how many buttons it found and the X of each that has
// none, sorted. v0.20.0's Import chats dialog had a Browse… button nothing
// bound, so pressing it did nothing (v0.20.1).
func BrowseWiring(page, js string) (buttons int, unwired []string) {
	attrs := map[string]bool{}
	ids := map[string]bool{}
	var boxes []string
	for _, line := range strings.Split(js, "\n") {
		if !strings.Contains(line, "browse(") || !strings.Contains(line, `"click"`) {
			continue
		}
		for _, m := range bindSelector.FindAllStringSubmatch(line, -1) {
			sel := strings.TrimSpace(m[1] + m[2])
			if a := selAttr.FindStringSubmatch(sel); a != nil {
				attrs[a[1]] = true
			} else if c := selInside.FindStringSubmatch(sel); c != nil {
				boxes = append(boxes, c[1])
			}
		}
		for _, m := range bindID.FindAllStringSubmatch(line, -1) {
			ids[m[1]] = true
		}
	}
	for _, loc := range browseTag.FindAllStringSubmatchIndex(page, -1) {
		buttons++
		x := page[loc[2]:loc[3]]
		ok := attrs[x]
		if id := idAttr.FindStringSubmatch(page[loc[0]:loc[1]]); id != nil && ids[id[1]] {
			ok = true
		}
		for _, box := range boxes {
			if !ok && inside(page, box, loc[0]) {
				ok = true
			}
		}
		if !ok {
			unwired = append(unwired, x)
		}
	}
	sort.Strings(unwired)
	return buttons, unwired
}

// inside says whether offset at falls within the element with this id,
// from its opening tag to its matching closing tag (elements of the same
// name nested in it are counted).
func inside(page, id string, at int) bool {
	open := regexp.MustCompile(`<([a-zA-Z]+)\b[^>]*\bid="` + regexp.QuoteMeta(id) + `"[^>]*>`)
	loc := open.FindStringSubmatchIndex(page)
	if loc == nil || at < loc[1] {
		return false
	}
	name := page[loc[2]:loc[3]]
	tags := regexp.MustCompile(`(?i)<(/?)` + name + `\b[^>]*>`)
	depth := 1
	for _, t := range tags.FindAllStringSubmatchIndex(page[loc[1]:], -1) {
		if t[3] > t[2] {
			depth--
		} else {
			depth++
		}
		if depth == 0 {
			return at < loc[1]+t[0]
		}
	}
	return false
}
