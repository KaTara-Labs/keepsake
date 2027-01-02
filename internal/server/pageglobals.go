package server

import (
	"regexp"
	"sort"
	"strings"
)

// A name declared at the top of a page script, at the start of a line:
// function, async function, const, let, var or class.
var topName = regexp.MustCompile(`(?m)^(?:async\s+)?(?:function\*?|const|let|var|class)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)

// PageScripts are the page's own scripts, in the order index.html loads
// them.
var PageScripts = []string{"app.js", "reindex.js", "settings.js", "travel.js", "picker.js", "welcome.js"}

// GlobalClashes says, without running the page, which top-level names are
// declared in more than one of the page's scripts, as "name (a.js,
// b.js)", sorted. The scripts share one global scope, so a later one's
// function silently replaces an earlier one's of the same name: in
// v0.21.1, welcome.js's renderPlaces replaced Settings' own and threw
// before Imported chats was drawn (so it always said "No imports yet"),
// and its checkArchive shared a name with Settings' own.
func GlobalClashes(scripts map[string]string) []string {
	where := map[string][]string{}
	names := make([]string, 0, len(scripts))
	for name := range scripts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, file := range names {
		seen := map[string]bool{}
		for _, m := range topName.FindAllStringSubmatch(scripts[file], -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				where[m[1]] = append(where[m[1]], file)
			}
		}
	}
	var out []string
	for name, files := range where {
		if len(files) > 1 {
			out = append(out, name+" ("+strings.Join(files, ", ")+")")
		}
	}
	sort.Strings(out)
	return out
}
