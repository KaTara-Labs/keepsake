package selftest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"keepsake/internal/server"
)

// sortingSteps checks the v0.11.1 sorting through the local web server:
// copies of a group are one row, a conference and a system notice land in
// the right place, moving, undoing, merging and naming work, the Inbox
// Archive records each of them, hidden lines stay searchable, conferences
// refuse merging, and the chat logs are byte for byte the same afterwards.
// It leaves some decisions in place, so the later steps can check that the
// resets keep or remove them as they should. Only counts are reported.
func (r *run) sortingSteps() bool {
	logsBefore := tree(r.logs)
	srv, err := server.New(r.a, 0)
	if err != nil {
		return r.check("start the local server", false, "%v", err)
	}
	go srv.Serve()
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: time.Minute}
	if res, err := c.Get(srv.URL()); err != nil || res.StatusCode != http.StatusOK {
		return r.check("open the page", false, "%v", err)
	} else {
		res.Body.Close()
	}
	base := strings.SplitN(srv.URL(), "/?", 2)[0]
	get := func(path string, q url.Values, v any) error {
		res, err := c.Get(base + path + "?" + q.Encode())
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("%s answered %d", path, res.StatusCode)
		}
		return json.NewDecoder(res.Body).Decode(v)
	}
	post := func(body map[string]any) int {
		b, _ := json.Marshal(body)
		res, err := c.Post(base+"/api/sorting", "application/json", bytes.NewReader(b))
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	type row struct {
		Key, Name, Place string
		Raw              []string
		Lines            int
		Chosen, Renamed  bool
		Merged           []struct{ Key string }
		People           []string
	}
	list := func(which string) ([]row, map[string]int) {
		var out struct {
			People []row
			Counts map[string]int
		}
		get("/api/people", url.Values{"list": {which}}, &out)
		return out.People, out.Counts
	}
	byName := func(rows []row, name string) (row, bool) {
		for _, p := range rows {
			if p.Name == name {
				return p, true
			}
		}
		return row{}, false
	}

	// Automatic sorting.
	groups, counts := list("groups")
	tea, _ := byName(groups, "Tea Garden")
	confs, _ := list("conferences")
	system, _ := list("system")
	r.check("automatic sorting into five tabs, nothing hidden", counts["friends"] == 2 && counts["conferences"] == 1 && counts["groups"] == 1 && counts["system"] == 1 && counts["nearby"] == 2 && counts["hidden"] == 0 &&
		len(tea.Raw) == 2 && tea.Lines == 3 && len(confs) == 1 && len(confs[0].People) == 2,
		"friends %d, conferences %d, groups %d, system %d, nearby %d, hidden %d; the copied group joined its group (%d log names, %d lines); the conference shows %d people",
		counts["friends"], counts["conferences"], counts["groups"], counts["system"], counts["nearby"], counts["hidden"], len(tea.Raw), tea.Lines, len(confs[0].People))

	// Lines in System are still found by Search.
	var found struct{ Lines []struct{} }
	get("/api/search", url.Values{"q": {"sorting notice"}}, &found)
	r.check("the System tab's rows stay searchable", len(found.Lines) == 1 && len(system) == 1, "%s found by normal search", plural(len(found.Lines), "line"))

	// Move, then undo, through the Inbox Archive.
	friends, _ := list("friends")
	rowan, _ := byName(friends, "Rowan Ellery")
	cobalt, _ := byName(friends, "Cobalt Quill")
	okMove := post(map[string]any{"action": "move", "key": rowan.Key, "to": "groups"}) == http.StatusOK
	g2, _ := list("groups")
	moved, _ := byName(g2, "Rowan Ellery")
	f2, _ := list("friends")
	r.check("move a row to another tab", okMove && moved.Chosen && len(f2) == 1, "the row moved, shows “you chose”, and is in one tab only")
	var h struct {
		Entries []struct {
			ID      int
			Kind    string
			Current bool
			Undone  bool
		}
	}
	get("/api/sorting", nil, &h)
	okUndo := len(h.Entries) == 1 && post(map[string]any{"action": "undo", "id": h.Entries[0].ID}) == http.StatusOK
	f3, _ := list("friends")
	okRedo := post(map[string]any{"action": "redo", "id": h.Entries[0].ID}) == http.StatusOK
	okBack := post(map[string]any{"action": "move", "key": rowan.Key, "to": "auto"}) == http.StatusOK
	f4, _ := list("friends")
	r.check("undo, redo and back to automatic", okUndo && len(f3) == 2 && okRedo && okBack && len(f4) == 2, "each one recorded in Change History")

	// Merge, conference refusal, conference name.
	okMerge := post(map[string]any{"action": "merge", "key": rowan.Key, "to": cobalt.Key}) == http.StatusOK
	f5, _ := list("friends")
	merged, _ := byName(f5, "Cobalt Quill")
	refused := post(map[string]any{"action": "merge", "key": confs[0].Key, "to": cobalt.Key}) == http.StatusBadRequest
	okName := post(map[string]any{"action": "rename", "key": confs[0].Key, "to": "Market day"}) == http.StatusOK
	c2, _ := list("conferences")
	_, named := byName(c2, "Market day")
	r.check("merge rows and name a conference", okMerge && len(f5) == 1 && len(merged.Merged) == 1 && merged.Lines == cobalt.Lines+rowan.Lines && refused && okName && named,
		"one row with %d lines; merging a conference refused; the conference has its own name", merged.Lines)
	get("/api/sorting", nil, &h)
	r.check("Change History lists every decision", len(h.Entries) == 4, "%s (undo and redo are kept with them), newest first", plural(len(h.Entries), "decision"))

	r.check("chat logs untouched by sorting", same(logsBefore, tree(r.logs)), "%s compared byte for byte", plural(len(logsBefore), "file"))
	return r.passed == r.steps
}
