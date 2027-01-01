package app

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"keepsake/internal/calendar"
	"keepsake/internal/index"
	"keepsake/internal/profile"
	"keepsake/internal/profiles"
	"keepsake/internal/reset"
	"keepsake/internal/settings"
	"keepsake/internal/sorting"
)

// calendarLogs are made-up logs (invented names) for the Calendar
// (v0.16.0), with two avatars:
//
//   - Tamsin Reed: first talked 2024-12-17 (anniversaries from 2025 on);
//     her rezday lines say "March 5th" twice and "3/5" once.
//   - Cass Wren: first talked 2025-12-28; she will have a typed rezday AND
//     a rezday line in chat, so only Yours shows.
//   - Orrin Vale: only ever wrote "my rezday is 12/7": Dec 7, or Jul 12.
//   - Bryn Hale: two rezday dates once each; the first one said wins.
//   - Dara Moss: only she spoke, so no talking day and no anniversary.
//   - Fern Lowe: first talked 2024-02-29, for the non-leap years; and
//     on the second avatar only.
//   - Lowie Park: a group mention of her first name only ("maybe").
var calendarLogs = map[string]string{
	"ivo_lark/Tamsin Reed.txt": "" +
		"[2024/12/17 20:00]  Tamsin Reed: hey there\n" +
		"[2024/12/17 20:01]  Ivo Lark: hi Tamsin\n" +
		"[2025/01/10 10:00]  Tamsin Reed: my rezday is March 5th\n" +
		"[2025/02/10 10:00]  Tamsin Reed: rezday on the 3/5 remember\n",
	"ivo_lark/Harbour Folk (group).txt": "" +
		"[2025/02/11 19:00]  Tamsin Reed: party for my rezday, March 5th!\n" +
		"[2025/02/11 19:01]  Orrin Vale: happy birthday to me on Dec 1\n" +
		"[2025/02/12 19:00]  Ivo Lark: Lowie's rezday is Aug 9 I think\n",
	"ivo_lark/Cass Wren.txt": "" +
		"[2025/12/28 09:00]  Cass Wren: morning\n" +
		"[2025/12/28 09:01]  Ivo Lark: morning!\n" +
		"[2026/01/02 09:00]  Cass Wren: my rezday is Jan 9\n",
	"ivo_lark/Orrin Vale.txt": "" +
		"[2025/06/01 10:00]  Orrin Vale: hello\n" +
		"[2025/06/01 10:01]  Ivo Lark: hi\n" +
		"[2025/06/02 10:00]  Orrin Vale: my rezday is 12/7\n",
	"ivo_lark/Bryn Hale.txt": "" +
		"[2025/03/01 10:00]  Bryn Hale: my rezday is Oct 2\n" +
		"[2025/03/01 10:01]  Ivo Lark: hi\n" +
		"[2025/04/01 10:00]  Bryn Hale: wait, rezday is Oct 3\n",
	"ivo_lark/Dara Moss.txt": "" +
		"[2025/05/05 10:00]  Dara Moss: anyone there?\n",
	"ivo_lark/Lowie Park.txt": "" +
		"[2025/07/07 10:00]  Lowie Park: hi\n" +
		"[2025/07/07 10:01]  Ivo Lark: hello\n",
	"wren_vale/Fern Lowe.txt": "" +
		"[2024/02/29 10:00]  Fern Lowe: leap day hello\n" +
		"[2024/02/29 10:01]  Wren Vale: hi\n",
}

func openCalendarApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	for name, text := range calendarLogs {
		p := filepath.Join(logs, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := Open(Config{
		LogRoots: []string{logs}, DataDir: filepath.Join(dir, "data"), StateDir: filepath.Join(dir, "state"),
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	return a, dir
}

// calDay is noon on a day, this computer's time.
func calDay(s string) time.Time {
	d, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		panic(err)
	}
	return d.Add(12 * time.Hour)
}

func entryWords(es []calendar.Entry) []string {
	out := []string{}
	for _, e := range es {
		s := e.Date + " " + e.Kind + " " + e.Name
		if e.Years > 0 {
			s += " " + strconv.Itoa(e.Years) + "y"
		}
		if e.ReadAs != "" {
			s += " read as " + e.ReadAs
		}
		if e.Or != "" {
			s += " or " + e.Or
		}
		if e.Feb29 {
			s += " (Feb 29)"
		}
		out = append(out, s)
	}
	return out
}

func calMonth(t *testing.T, a *App, avatar string, y, m int) CalendarView {
	t.Helper()
	v, err := a.Calendar(avatar, y, m, calDay("2026-12-03"))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// TestCalendar pins every kind of entry for made-up friends and notes.
func TestCalendar(t *testing.T) {
	a, dir := openCalendarApp(t)
	mustSave(t, a, "cass wren", profiles.Notes{Rezday: "Dec 5"})       // typed AND a guess in chat
	mustSave(t, a, "dara moss", profiles.Notes{Rezday: "31st of Feb"}) // not readable
	mustSave(t, a, "lowie park", profiles.Notes{Rezday: "5 Dec 2009"}) // a year typed
	before := tree(t, dir)

	dec := calMonth(t, a, "", 2026, 12)
	want := []string{
		"2026-12-05 yours Cass Wren",
		"2026-12-05 yours Lowie Park 17y",
		"2026-12-07 guess Orrin Vale or Jul 12",
		"2026-12-17 anniversary Tamsin Reed 2y",
		"2026-12-28 anniversary Cass Wren 1y",
	}
	if got := entryWords(dec.Entries); !reflect.DeepEqual(got, want) {
		t.Errorf("December 2026:\n got %q\nwant %q", got, want)
	}
	if dec.Year != 2026 || dec.Month != 12 || dec.Today != "2026-12-03" || dec.Friends != 7 {
		t.Errorf("view = %d-%d today %s, %d friends", dec.Year, dec.Month, dec.Today, dec.Friends)
	}
	if len(dec.Unread) != 1 || dec.Unread[0].Name != "Dara Moss" || dec.Unread[0].Text != "31st of Feb" {
		t.Errorf("unread = %+v", dec.Unread)
	}
	// Every name can open a profile: the page gets the row.
	for _, k := range []string{"cass wren", "lowie park", "orrin vale", "tamsin reed", "dara moss"} {
		if p, ok := dec.People[k]; !ok || p.Place != sorting.Friends || len(p.Members) == 0 {
			t.Errorf("no row for %s: %+v", k, p)
		}
	}
	// The guesses: Tamsin's "March 5th" twice beats "3/5" (and reads one
	// way only); Bryn's tie goes to the first said; Cass's chat line is
	// never shown, her typed one wins; Lowie's typed one wins over the
	// group line that names her first name.
	mar := calMonth(t, a, "", 2026, 3)
	if got := entryWords(mar.Entries); !reflect.DeepEqual(got, []string{"2026-03-01 anniversary Bryn Hale 1y", "2026-03-05 guess Tamsin Reed"}) {
		t.Errorf("March 2026: %q", got)
	}
	oct := calMonth(t, a, "", 2026, 10)
	if got := entryWords(oct.Entries); !reflect.DeepEqual(got, []string{"2026-10-02 guess Bryn Hale"}) {
		t.Errorf("October 2026: %q", got)
	}
	for _, m := range []int{1, 8} {
		for _, e := range calMonth(t, a, "", 2026, m).Entries {
			if e.Kind == calendar.Guess {
				t.Errorf("a typed rezday did not stop a guess: %+v", e)
			}
		}
	}
	// Feb 29 in a year without one, and the anniversary on the first day
	// itself (2024) never shows.
	if got := entryWords(calMonth(t, a, "", 2026, 2).Entries); !reflect.DeepEqual(got, []string{"2026-02-28 anniversary Fern Lowe 2y (Feb 29)"}) {
		t.Errorf("February 2026: %q", got)
	}
	if got := entryWords(calMonth(t, a, "", 2028, 2).Entries); !reflect.DeepEqual(got, []string{"2028-02-29 anniversary Fern Lowe 4y"}) {
		t.Errorf("February 2028: %q", got)
	}
	if got := calMonth(t, a, "", 2024, 2).Entries; len(got) != 0 {
		t.Errorf("February 2024 (the first day itself): %+v", got)
	}
	// Dara never had a talking day: no anniversary in May.
	for _, e := range calMonth(t, a, "", 2026, 5).Entries {
		if e.Key == "dara moss" {
			t.Errorf("Dara has an entry: %+v", e)
		}
	}

	// The avatar picker: Fern is only wren_vale's friend.
	if got := entryWords(calMonth(t, a, "wren_vale", 2026, 2).Entries); !reflect.DeepEqual(got, []string{"2026-02-28 anniversary Fern Lowe 2y (Feb 29)"}) {
		t.Errorf("wren_vale February: %q", got)
	}
	if got := calMonth(t, a, "ivo_lark", 2026, 2).Entries; len(got) != 0 {
		t.Errorf("ivo_lark February: %+v", got)
	}
	if v := calMonth(t, a, "wren_vale", 2026, 12); v.Friends != 1 || len(v.Entries) != 0 || len(v.Unread) != 0 {
		t.Errorf("wren_vale December: %+v", v)
	}

	// The guess is what the Rezday button finds, friend by friend.
	lists, _ := a.Lists("")
	said, err := a.Index().Find(profile.Query(), index.Filters{}, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	mem, _, _ := guessAll(said, lists.Rows)
	for _, row := range lists.Rows {
		if row.Place != sorting.Friends {
			continue
		}
		cards, _, err := rezdayAnswer(a.Index(), row, "")
		if err != nil {
			t.Fatal(err)
		}
		if g := guessFrom(cards); !reflect.DeepEqual(g, mem[row.Key]) {
			t.Errorf("%s: button %+v, calendar %+v", row.Name, g, mem[row.Key])
		}
	}

	// Unknown months are refused; month 0 is this month.
	if _, err := a.Calendar("", 2026, 13, calDay("2026-12-03")); err == nil {
		t.Error("month 13 was accepted")
	}
	if v, err := a.Calendar("", 0, 0, calDay("2026-12-03")); err != nil || v.Year != 2026 || v.Month != 12 {
		t.Errorf("this month: %d-%d %v", v.Year, v.Month, err)
	}

	// The Calendar only reads.
	if after := tree(t, dir); !reflect.DeepEqual(before, after) {
		t.Error("opening the Calendar changed a file")
	}
}

// TestRezdayBanner: the window's edges, guesses never in it, Not today
// until tomorrow, the switch, and Reset settings putting both back.
func TestRezdayBanner(t *testing.T) {
	a, dir := openCalendarApp(t)
	mustSave(t, a, "cass wren", profiles.Notes{Rezday: "Dec 3"})   // today
	mustSave(t, a, "lowie park", profiles.Notes{Rezday: "Dec 10"}) // today + 7
	mustSave(t, a, "dara moss", profiles.Notes{Rezday: "Dec 11"})  // today + 8
	today := calDay("2026-12-03")

	b, err := a.RezdayBanner(today)
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []calendar.BannerName{
		{Key: "cass wren", Name: "Cass Wren", When: "today", Date: "2026-12-03"},
		{Key: "lowie park", Name: "Lowie Park", When: "next Thursday", Date: "2026-12-10"},
	}
	// Orrin's guess (Dec 7) is in the window but never in the banner;
	// Tamsin's anniversary (Dec 17) is not in the window.
	if !b.Show || !reflect.DeepEqual(b.Rezdays, wantNames) || b.Anniversaries != 0 {
		t.Errorf("banner = %+v", b)
	}
	if _, ok := b.People["lowie park"]; !ok {
		t.Error("a banner name cannot open the profile")
	}
	// An anniversary counts: Dec 11 shows Tamsin's (Dec 17) in its window.
	if b, _ := a.RezdayBanner(calDay("2026-12-11")); !b.Show || b.Anniversaries != 1 || len(b.Rezdays) != 1 || b.Rezdays[0].When != "today" {
		t.Errorf("Dec 11: %+v", b)
	}
	// Nothing coming up: no banner.
	if b, _ := a.RezdayBanner(calDay("2026-06-15")); b.Show {
		t.Errorf("June: %+v", b)
	}

	// Not today hides it until tomorrow.
	if err := a.RezdayBannerNotToday(today); err != nil {
		t.Fatal(err)
	}
	if b, _ := a.RezdayBanner(today.Add(11 * time.Hour)); b.Show {
		t.Error("the banner showed again the same day")
	}
	if b, _ := a.RezdayBanner(calDay("2026-12-04")); !b.Show {
		t.Error("the banner did not come back the next day")
	}
	// The switch turns it off.
	if err := a.SetRezdayBanner(false); err != nil {
		t.Fatal(err)
	}
	if b, _ := a.RezdayBanner(calDay("2026-12-05")); b.Show {
		t.Error("the banner showed with the switch off")
	}
	if v, _ := a.Settings(); v.RezdayBanner {
		t.Error("Settings says the switch is on")
	}
	// Both are in the settings file, by these names, and nothing else
	// changed in the archive.
	raw, _ := os.ReadFile(filepath.Join(dir, "state", settings.FileName))
	for _, k := range []string{`"rezdayBannerOff": true`, `"rezdayBannerNotToday": "2026-12-03"`} {
		if !strings.Contains(string(raw), k) {
			t.Errorf("settings file lacks %s:\n%s", k, raw)
		}
	}

	// Reset settings: banner on, nothing put off.
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	plan, err := reset.Make(reset.Settings, a.where(cfg, a.Computer.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.resetSettings(t.Context(), cfg, plan); err != nil {
		t.Fatal(err)
	}
	if s := a.Config().Settings; s.RezdayBannerOff || s.RezdayBannerNotToday != "" {
		t.Errorf("after Reset settings: %+v", s)
	}
	if b, _ := a.RezdayBanner(today); !b.Show {
		t.Error("the banner is not back after Reset settings")
	}
}
