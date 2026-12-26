package selftest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/profiles"
	"keepsake/internal/settings"
)

// calendarSteps checks the Calendar page and the rezday banner (v0.16.0)
// through the local web server, on the Show profile archive after its
// notes steps (Tamsin Reed's typed rezday is "Mar 5"): every kind of
// entry, a guess from chat once the typed rezday is cleared, a typed
// rezday that cannot be read, the banner's switch and Not today (kept in
// the settings file), and that the Calendar saves nothing. Only counts and
// timings are reported.
func (r *run) calendarSteps(a *app.App, c *http.Client, base, root string) bool {
	type entry struct {
		Kind, Key, Date, ReadAs, Or string
		Years                       int
	}
	type calView struct {
		Calendar struct {
			Friends int
			Entries []entry
			Unread  []struct{ Key, Text string }
		}
		Ms int64
	}
	month := func(y, m int) (calView, time.Duration) {
		var v calView
		start := time.Now()
		res, err := c.Get(base + "/api/calendar?" + url.Values{"year": {strconv.Itoa(y)}, "month": {strconv.Itoa(m)}}.Encode())
		if err == nil {
			json.NewDecoder(res.Body).Decode(&v)
			res.Body.Close()
		}
		return v, time.Since(start)
	}
	post := func(path string, v any) int {
		b, _ := json.Marshal(v)
		res, err := c.Post(base+path, "application/json", bytes.NewReader(b))
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	notes := func(key, rezday string) int {
		return post("/api/profile/notes", map[string]any{"key": key, "notes": profiles.Notes{Rezday: rezday}})
	}
	has := func(v calView, kind, key, date string, years int) bool {
		for _, e := range v.Calendar.Entries {
			if e.Kind == kind && e.Key == key && e.Date == date && e.Years == years {
				return true
			}
		}
		return false
	}
	kinds := func(v calView, kind string) int {
		n := 0
		for _, e := range v.Calendar.Entries {
			if e.Kind == kind {
				n++
			}
		}
		return n
	}

	// 1. Every kind: Tamsin's typed rezday (and no guess beside it), the
	// first anniversaries of the first talking days (never the day
	// itself), and a typed rezday that cannot be read.
	saved := notes("cass wren", "31st of Feb")
	mar, took := month(2027, 3)
	jan, _ := month(2027, 1)
	apr, _ := month(2027, 4)
	jan26, _ := month(2026, 1)
	r.check("calendar shows yours and anniversaries",
		saved == http.StatusOK && has(mar, "yours", "tamsin reed", "2027-03-05", 0) && kinds(mar, "guess") == 0 &&
			has(jan, "anniversary", "tamsin reed", "2027-01-30", 1) && has(apr, "anniversary", "bryn hale", "2027-04-01", 1) &&
			len(jan26.Calendar.Entries) == 0 && len(mar.Calendar.Unread) == 1 && mar.Calendar.Unread[0].Key == "cass wren",
		"%s; a typed rezday, two first anniversaries, none on the first day itself, %s not readable; March opened in %d ms (%d ms in the app)",
		plural(mar.Calendar.Friends, "friend"), plural(len(mar.Calendar.Unread), "rezday"), took.Milliseconds(), mar.Ms)

	// 2. With the typed rezday cleared, the chat's "March 5th" and "5 Mar
	// 2009" make a guess; typed again, the guess goes.
	cleared := notes("tamsin reed", "")
	guess, _ := month(2027, 3)
	back := notes("tamsin reed", "Mar 5")
	again, _ := month(2027, 3)
	r.check("calendar guess from chat", cleared == http.StatusOK && back == http.StatusOK &&
		has(guess, "guess", "tamsin reed", "2027-03-05", 0) && kinds(guess, "yours") == 0 &&
		has(again, "yours", "tamsin reed", "2027-03-05", 0) && kinds(again, "guess") == 0,
		"one guess with no typed rezday, none once it is typed again")

	// 3. The banner: the switch and Not today, kept in the settings file.
	type banner struct{ Show bool }
	getBanner := func() banner {
		var b banner
		if res, err := c.Get(base + "/api/calendar/banner"); err == nil {
			json.NewDecoder(res.Body).Decode(&b)
			res.Body.Close()
		}
		return b
	}
	off := post("/api/calendar/banner", map[string]string{"action": "off"})
	whenOff := getBanner()
	sOff, _ := settings.Load(filepath.Join(root, "state"))
	on := post("/api/calendar/banner", map[string]string{"action": "on"})
	later := post("/api/calendar/banner", map[string]string{"action": "nottoday"})
	whenLater := getBanner()
	sLater, _ := settings.Load(filepath.Join(root, "state"))
	raw, _ := os.ReadFile(filepath.Join(root, "state", settings.FileName))
	r.check("rezday banner switch and Not today", off == http.StatusOK && on == http.StatusOK && later == http.StatusOK &&
		!whenOff.Show && sOff.RezdayBannerOff && !whenLater.Show && !sLater.RezdayBannerOff &&
		sLater.RezdayBannerNotToday == time.Now().Format("2006-01-02") && strings.Contains(string(raw), `"rezdayBannerNotToday"`),
		"off hides it, on brings it back, Not today hides it until tomorrow; both kept in the settings file")

	// 4. The Calendar itself saves nothing.
	archiveBefore := tree(filepath.Join(root, "archive"))
	for _, m := range []int{1, 2, 3, 12} {
		month(2027, m)
	}
	r.check("calendar saves nothing", same(archiveBefore, tree(filepath.Join(root, "archive"))),
		"archive (%s) compared byte for byte after opening four months", plural(len(archiveBefore), "file"))
	return true
}
