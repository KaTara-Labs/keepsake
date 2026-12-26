package selftest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// profileSteps checks Show profile (v0.14.0) through the local web
// server, the way the page asks: the numbers for a friend on made-up IMs
// (talking days, a streak across a month end, who speaks first, the rank
// among friends), that groups and nearby chat do not count, that the
// coverage counts add up to every line, the four Ask buttons and a typed
// question, and that opening a profile saves nothing. It uses an archive
// of its own, in a "profile" folder. Only counts and timings are
// reported.
func (r *run) profileSteps() bool {
	root := filepath.Join(r.dir, "profile")
	logs := filepath.Join(root, "logs")
	var cass strings.Builder
	for d := 1; d <= 10; d++ {
		fmt.Fprintf(&cass, "[2026/05/%02d 10:00]  Ivo Lark: day %d\n[2026/05/%02d 10:01]  Cass Wren: yes %d\n", d, d, d, d)
	}
	files := map[string]string{
		"ivo_lark/Tamsin Reed.txt": "" +
			"[2026/01/30 20:00]  Tamsin Reed: hey there\n" +
			"[2026/01/30 20:01]  Ivo Lark: hi Tamsin\n" +
			"[2026/01/31 21:00]  Ivo Lark: back again\n" +
			"[2026/01/31 21:05]  Tamsin Reed: yes\n" +
			"[2026/02/01 09:00]  Tamsin Reed is Online\n" +
			"[2026/02/01 09:10]  Tamsin Reed: morning\n" +
			"[2026/02/01 09:10]  Ivo Lark: morning!\n" +
			"[2026/02/02 10:00]  Tamsin Reed: left you an offline note\n" +
			"[2026/03/20 18:00]  Ivo Lark: long time\n" +
			"[2026/03/20 18:02]  Tamsin Reed waves hello\n" +
			"[2026/03/21 08:00]  Ivo Lark: you there?\n" +
			"[2026/03/21 23:00]  Tamsin Reed is Offline\n",
		"ivo_lark/Tamsin Reed-DESKTOP-7Q2K9LM.txt": "Logging started\n" +
			"[2026/03/22 12:00]  Tamsin Reed: from the other computer\n" +
			"[2026/03/22 12:01]  Ivo Lark: hello from the laptop\n",
		"ivo_lark/Tamsin Reed-2026-03.txt":                                 "[14:00]  Tamsin Reed: month only line\n[14:01]  Ivo Lark: me too\n",
		"ivo_lark/Tamsin Reed.sync-conflict-20260301-101010-ABCDEFG.txt":   "[07:00]  Tamsin Reed: a time and no date\n[07:01]  Ivo Lark: same here\n",
		"ivo_lark/Tamsin Reed (Ivo Lark's conflicted copy 2026-03-01).txt": "Tamsin Reed: no stamps in this file\nIvo Lark: none at all\n",
		"ivo_lark/Harbour Folk (group).txt": "" +
			"[2026/02/10 19:00]  Tamsin Reed: my rezday is March 5th!\n" +
			"[2026/02/10 19:01]  Orrin Vale: happy early rez day Tamsin, 5 Mar 2009 right?\n" +
			"[2026/02/10 19:02]  Ivo Lark: count me in\n",
		"ivo_lark/chat.txt": "" +
			"[2026/02/11 20:00]  Orrin Vale: Tamsin Reed's birthday is 3/5 i think\n" +
			"[2026/02/11 20:01]  Tamsin Reed: hello nearby\n" +
			"[2026/02/11 20:02]  Ivo Lark: hi nearby\n",
		"ivo_lark/Bryn Hale.txt": "[2026/04/01 10:00]  Bryn Hale: one\n[2026/04/01 10:01]  Ivo Lark: two\n" +
			"[2026/04/02 10:00]  Bryn Hale: three\n[2026/04/02 10:01]  Ivo Lark: four\n",
		"ivo_lark/Cass Wren.txt": cass.String(),
	}
	for name, text := range files {
		p := filepath.Join(logs, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return r.check("make the Show profile logs", false, "%v", err)
		}
		r.settle(p)
	}
	a, err := app.Open(app.Config{
		LogRoots: []string{logs}, DataDir: filepath.Join(root, "archive"), StateDir: filepath.Join(root, "state"),
		DefaultDataDir: filepath.Join(root, "archive"), DefaultLogRoots: []string{logs},
		Settings: settings.Settings{AutoUpdate: "off"},
	})
	if err != nil {
		return r.check("open the Show profile archive", false, "%v", err)
	}
	defer a.Close()
	a.StartUpdate(true)
	for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if st, err := a.Status(); err == nil && !st.Running {
			break
		}
	}
	srv, err := server.New(a, 0)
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
	get := func(path string, q url.Values, v any) (int, error) {
		res, err := c.Get(base + path + "?" + q.Encode())
		if err != nil {
			return 0, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return res.StatusCode, nil
		}
		return res.StatusCode, json.NewDecoder(res.Body).Decode(v)
	}
	archiveBefore := tree(filepath.Join(root, "archive"))
	stateBefore := tree(filepath.Join(root, "state"))

	type cover struct {
		Lines, TalkLines, OneSidedLines, System, NoStamp, TimeOnly, MonthOnly, Unreadable, Percent int
		Gaps                                                                                       []struct{ Days int }
	}
	var p struct {
		Profile struct {
			Talk struct {
				TalkingDays  int
				Longest      struct{ Days int }
				FirstSpeaker struct{ You, Them, Same int }
				FirstTalk    string
				LastTalk     string
				// The charts' data (v0.14.1).
				Months []struct {
					Month string
					Days  int
				}
				Weekdays [7]int
				Calendar struct {
					From  string
					Lines []int
				}
			}
			Cover cover
			All   cover
			Rank  *struct{ Others, Fewer, Percent int }
		}
		Ms int64
	}
	start := time.Now()
	code, err := get("/api/profile", url.Values{"key": {"tamsin reed"}}, &p)
	took := time.Since(start)
	t := p.Profile.Talk
	r.check("show profile numbers", err == nil && code == http.StatusOK && t.TalkingDays == 5 && t.Longest.Days == 3 &&
		t.FirstTalk == "2026-01-30" && t.LastTalk == "2026-03-22" &&
		t.FirstSpeaker.You == 2 && t.FirstSpeaker.Them == 2 && t.FirstSpeaker.Same == 1 &&
		p.Profile.Rank != nil && p.Profile.Rank.Percent == 50,
		"%s, longest streak %d across a month end, first speaker %d/%d/%d, more than %d%% of friends; groups and nearby chat not counted",
		plural(t.TalkingDays, "talking day"), t.Longest.Days, t.FirstSpeaker.You, t.FirstSpeaker.Them, t.FirstSpeaker.Same, rankPercent(p.Profile.Rank))
	cv := p.Profile.Cover
	sum := cv.TalkLines + cv.OneSidedLines + cv.System + cv.NoStamp + cv.TimeOnly + cv.MonthOnly + cv.Unreadable
	all := p.Profile.All
	allSum := all.TalkLines + all.OneSidedLines + all.System + all.NoStamp + all.TimeOnly + all.MonthOnly + all.Unreadable
	r.check("profile coverage adds up", cv.Lines == 21 && sum == cv.Lines && cv.NoStamp == 2 && cv.TimeOnly == 2 && cv.MonthOnly == 2 &&
		cv.Unreadable == 1 && cv.System == 2 && len(cv.Gaps) == 1 && cv.Gaps[0].Days == 45 && allSum == all.Lines,
		"%s: %d placed on talking days, %d on one-sided days, %d system, %d/%d/%d/%d not placed (no stamp/time only/month only/unreadable), %d%% placed; one 45-day stretch with no logs; all friends %s add up",
		plural(cv.Lines, "line"), cv.TalkLines, cv.OneSidedLines, cv.System, cv.NoStamp, cv.TimeOnly, cv.MonthOnly, cv.Unreadable, cv.Percent, plural(all.Lines, "line"))

	// The charts (v0.14.1) read the same talking days: 18 months up to
	// March, adding up to the 5 days; the weekdays; and a calendar of 30
	// weeks up to the last talking day with those 5 days lit.
	monthSum, lit := 0, 0
	for _, m := range t.Months {
		monthSum += m.Days
	}
	for _, n := range t.Calendar.Lines {
		if n > 0 {
			lit++
		}
	}
	r.check("show profile charts", len(t.Months) == 18 && t.Months[17].Month == "2026-03" && t.Months[17].Days == 2 && monthSum == t.TalkingDays &&
		t.Weekdays == [7]int{2, 0, 0, 0, 0, 2, 1} && t.Calendar.From == "2025-08-31" && len(t.Calendar.Lines) == 204 && lit == t.TalkingDays,
		"%d months adding up to %s, weekdays %v, a calendar of %s from its first Sunday with %d lit",
		len(t.Months), plural(monthSum, "talking day"), t.Weekdays, plural(len(t.Calendar.Lines), "day"), lit)

	type answer struct {
		Answer struct {
			Button string
			Cards  []struct {
				Day   string
				Sure  bool
				Title string
				Lines []struct{ ID int64 }
			}
			Empty string
		}
	}
	ask := func(button, q string) answer {
		var out answer
		get("/api/profile/ask", url.Values{"key": {"tamsin reed"}, "button": {button}, "q": {q}}, &out)
		return out
	}
	first, last, mention, rez := ask("first", ""), ask("", "when did we last talk"), ask("mention", ""), ask("", "when is her rezday")
	dunno := ask("", "what is her favourite colour")
	rezDates := 0
	for _, c := range rez.Answer.Cards {
		if strings.Contains(c.Title, "Mar 5") && len(c.Lines) == 1 && c.Lines[0].ID > 0 {
			rezDates++
		}
	}
	r.check("show profile ask buttons",
		len(first.Answer.Cards) == 1 && first.Answer.Cards[0].Day == "2026-01-30" && len(first.Answer.Cards[0].Lines) == 2 &&
			last.Answer.Button == "last" && len(last.Answer.Cards) == 1 && last.Answer.Cards[0].Day == "2026-03-22" &&
			len(mention.Answer.Cards) == 2 && mention.Answer.Cards[0].Sure && !mention.Answer.Cards[1].Sure &&
			rez.Answer.Button == "rezday" && len(rez.Answer.Cards) == 3 && rezDates == 3 &&
			dunno.Answer.Button == "" && strings.HasPrefix(dunno.Answer.Empty, "I don't know how to answer that yet."),
		"first and last talking day with their lines, %s for the first mention, %s with a date, an unknown question answered plainly",
		plural(len(mention.Answer.Cards), "card"), plural(rezDates, "rezday or birthday line"))

	archiveSame, stateSame := same(archiveBefore, tree(filepath.Join(root, "archive"))), sameButIndex(stateBefore, tree(filepath.Join(root, "state")))
	r.check("show profile saves nothing", archiveSame && stateSame, "archive (%s) and settings compared byte for byte; no sorting.json written", plural(len(archiveBefore), "file"))
	_ = a.Index().RefreshTalk()
	r.check("show profile timing", true, "working out the numbers for every IM chat took %d ms; opening one profile took %d ms (%d ms in the app)", a.Index().TalkMs(), took.Milliseconds(), p.Ms)
	// The friend's picture and "Your notes" (v0.15.0), on the same
	// archive.
	if !r.notesSteps(a, c, base, root, logs) {
		return false
	}
	// The Calendar and the rezday banner (v0.16.0), on the same archive.
	return r.calendarSteps(a, c, base, root)
}

func rankPercent(r *struct{ Others, Fewer, Percent int }) int {
	if r == nil {
		return -1
	}
	return r.Percent
}

// sameButIndex compares two trees, leaving out the search index, which is
// a cache that may change at any time.
func sameButIndex(a, b map[string]string) bool {
	strip := func(m map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range m {
			if !strings.Contains(filepath.ToSlash(k), "index") {
				out[k] = v
			}
		}
		return out
	}
	return same(strip(a), strip(b))
}
