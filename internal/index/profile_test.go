package index

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/archive"
	"keepsake/internal/sorting"
	"keepsake/internal/update"
)

// profileLogs are made-up logs for Show profile (v0.14.0). All names are
// invented. Ivo Lark (folder ivo_lark) IMs Tamsin Reed:
//
//   - Jan 30, Jan 31, Feb 1: both sides talk, a streak across a month end.
//     Feb 1 also has an "is Online" notice and both first lines in the
//     same minute.
//   - Feb 2: an offline note from Tamsin nobody answered (one-sided).
//   - Feb 3 to Mar 19: no lines at all (45 days: "no logs here").
//   - Mar 20: both (Tamsin's line is an emote). Mar 21: only Ivo, plus an
//     "is Offline" notice; Tamsin wrote to another avatar (zel_moor) that
//     day, which does not make it a talking day.
//   - Mar 22: both, in a copy from another computer that starts with a
//     line Keepsake cannot read.
//   - Mar 23: both, in a log named by Tamsin's user name (tamsin.reed),
//     joined to the row automatically.
//   - Lines that cannot be put on a day: two month-only lines (file name
//     has only a month), two time-only lines, two in a file with no
//     timestamps at all.
//   - A group and nearby chat where both speak (never counted), with
//     rezday and birthday lines in several date shapes.
//
// Other friends: Bryn Hale (2 talking days), Cass Wren (10), Dell Ashby
// (one-sided only).
func profileLogs() map[string]string {
	logs := map[string]string{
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
		"ivo_lark/Tamsin Reed-DESKTOP-7Q2K9LM.txt": "" +
			"Logging started\n" +
			"[2026/03/22 12:00]  Tamsin Reed: from the other computer\n" +
			"[2026/03/22 12:01]  Ivo Lark: hello from the laptop\n",
		"ivo_lark/tamsin.reed.txt": "" +
			"[2026/03/23 10:00]  tamsin.reed: dotted name says hi\n" +
			"[2026/03/23 10:05]  Ivo Lark: hi dotted\n",
		"ivo_lark/Tamsin Reed-2026-03.txt": "" +
			"[14:00]  Tamsin Reed: month only line\n" +
			"[14:01]  Ivo Lark: me too\n",
		"ivo_lark/Tamsin Reed.sync-conflict-20260301-101010-ABCDEFG.txt": "" +
			"[07:00]  Tamsin Reed: a time and no date\n" +
			"[07:01]  Ivo Lark: same here\n",
		"ivo_lark/Tamsin Reed (Ivo Lark's conflicted copy 2026-03-01).txt": "" +
			"Tamsin Reed: no stamps in this file\n" +
			"Ivo Lark: none at all\n",
		"zel_moor/Tamsin Reed.txt": "[2026/03/21 09:00]  Tamsin Reed: hi Zel\n",
		"ivo_lark/Harbour Folk (group).txt": "" +
			"[2026/02/10 19:00]  Tamsin Reed: my rezday is March 5th!\n" +
			"[2026/02/10 19:01]  Orrin Vale: happy early rez day Tamsin, 5 Mar 2009 right?\n" +
			"[2026/02/10 19:02]  Tamsin Reed: I am stubborn about cake\n" +
			"[2026/02/10 19:03]  Tamsin Reed: bday party on the 5th of March\n" +
			"[2026/02/10 19:04]  Ivo Lark: count me in\n",
		"ivo_lark/chat.txt": "" +
			"[2026/02/11 20:00]  Orrin Vale: Tamsin Reed's birthday is 3/5 i think\n" +
			"[2026/02/11 20:01]  Tamsin Reed: hello nearby\n" +
			"[2026/02/11 20:02]  Ivo Lark: hi nearby\n" +
			"[2026/02/11 20:03]  Orrin Vale: Tamsin Reed joined ages ago\n",
		"ivo_lark/Bryn Hale.txt": "" +
			"[2026/04/01 10:00]  Bryn Hale: one\n[2026/04/01 10:01]  Ivo Lark: two\n" +
			"[2026/04/02 10:00]  Bryn Hale: three\n[2026/04/02 10:01]  Ivo Lark: four\n",
		"ivo_lark/Dell Ashby.txt": "[2026/05/03 10:00]  Dell Ashby: anyone home?\n",
	}
	var cass strings.Builder
	for d := 1; d <= 10; d++ {
		fmt.Fprintf(&cass, "[2026/05/%02d 10:00]  Ivo Lark: day %d\n[2026/05/%02d 10:01]  Cass Wren: yes %d\n", d, d, d, d)
	}
	logs["ivo_lark/Cass Wren.txt"] = cass.String()
	return logs
}

// buildLogs archives and indexes only the given logs.
func buildLogs(t *testing.T, set map[string]string) *Index {
	t.Helper()
	ix, _, _ := buildLogsIn(t, set)
	return ix
}

// buildLogsIn is buildLogs that also gives the logs and data folders.
func buildLogsIn(t *testing.T, set map[string]string) (*Index, string, string) {
	t.Helper()
	logs := t.TempDir()
	for name, text := range set {
		p := filepath.Join(logs, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data := t.TempDir()
	ix, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	nb, _ := archive.OpenNotebook(data, "studio-0001")
	ms, _ := archive.LoadManifests(data, "studio-0001", "Studio")
	res, err := update.Run(context.Background(), []string{logs}, nb, ms, ix, nil)
	if err != nil || len(res.Problems) > 0 {
		t.Fatalf("update: %v %v", err, res.Problems)
	}
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	return ix, logs, data
}

func profileOf(t *testing.T, ix *Index, r Rules, rowKey, avatar, today string) Profile {
	t.Helper()
	rows, err := ix.Rows(avatar, r)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ix.Profile(rows, rowKey, avatar, today)
	if err != nil {
		t.Fatalf("profile of %q: %v", rowKey, err)
	}
	return p
}

// checkAddsUp fails unless every line is in exactly one count.
func checkAddsUp(t *testing.T, c Coverage) {
	t.Helper()
	sum := c.TalkLines + c.OneSidedLines + c.System + c.NoStamp + c.TimeOnly + c.MonthOnly + c.Unreadable
	if sum != c.Lines {
		t.Errorf("coverage does not add up: %d counted, %d lines (%+v)", sum, c.Lines, c)
	}
	if c.Placed != c.TalkLines+c.OneSidedLines || c.Usable != c.Lines-c.System {
		t.Errorf("placed/usable wrong: %+v", c)
	}
}

func TestProfileNumbers(t *testing.T) {
	ix := buildLogs(t, profileLogs())
	p := profileOf(t, ix, plainRules, "tamsin reed", "", "2026-03-24")
	ts, c := p.Talk, p.Cover

	if ts.TalkingDays != 6 {
		t.Errorf("talking days = %d, want 6", ts.TalkingDays)
	}
	if ts.FirstMessage != "2026-01-30" || ts.FirstWho != "both" || ts.FirstTalk != "2026-01-30" || ts.LastTalk != "2026-03-23" {
		t.Errorf("first/last = %q %q %q %q", ts.FirstMessage, ts.FirstWho, ts.FirstTalk, ts.LastTalk)
	}
	if ts.Longest != (Streak{3, "2026-01-30", "2026-02-01"}) {
		t.Errorf("longest streak = %+v (it runs across a month end)", ts.Longest)
	}
	if ts.Current != (Streak{2, "2026-03-22", "2026-03-23"}) {
		t.Errorf("current streak = %+v", ts.Current)
	}
	if ts.Quiet == nil || *ts.Quiet != (Quiet{46, "2026-02-01", "2026-03-20"}) {
		t.Errorf("quiet = %+v", ts.Quiet)
	}
	fs := ts.FirstSpeaker
	if fs.You != 2 || fs.Them != 3 || fs.Same != 1 || fs.NoTime != 0 {
		t.Errorf("who speaks first = %+v, want you 2, them 3, same 1", fs)
	}
	if ts.YouLines != 7 || ts.ThemLines != 8 || ts.ThemEmotes != 1 || ts.YouEmotes != 0 {
		t.Errorf("lines you %d them %d, emotes %d/%d", ts.YouLines, ts.ThemLines, ts.YouEmotes, ts.ThemEmotes)
	}
	if ts.TypicalDay != 2 || ts.BusiestDay != "2026-01-30" || ts.BusiestDayN != 2 {
		t.Errorf("per day = %d, busiest %s %d", ts.TypicalDay, ts.BusiestDay, ts.BusiestDayN)
	}
	if ts.Online != 1 || ts.OnlineHours[9] != 1 {
		t.Errorf("online = %d %v", ts.Online, ts.OnlineHours)
	}
	if ts.Hours[10] != 3 || ts.Hours[20] != 2 {
		t.Errorf("hours = %v", ts.Hours)
	}
	if len(ts.ByYear) != 1 || ts.ByYear[0] != (YearCount{"2026", 6}) {
		t.Errorf("by year = %v", ts.ByYear)
	}
	// Mar 21: Ivo wrote to Tamsin and Tamsin wrote to another avatar of
	// the user's. Both sides, but not to each other: not a talking day,
	// and neither "only you" nor "only them".
	if ts.OnlyThemDays != 1 || ts.OnlyYouDays != 0 || c.OneSidedDays != 2 {
		t.Errorf("one-sided days: them %d, you %d, all %d", ts.OnlyThemDays, ts.OnlyYouDays, c.OneSidedDays)
	}

	want := Coverage{Lines: 24, TalkLines: 12, OneSidedLines: 3, System: 2, NoStamp: 2, TimeOnly: 2, MonthOnly: 2, Unreadable: 1}
	if c.Lines != want.Lines || c.TalkLines != want.TalkLines || c.OneSidedLines != want.OneSidedLines || c.System != want.System ||
		c.NoStamp != want.NoStamp || c.TimeOnly != want.TimeOnly || c.MonthOnly != want.MonthOnly || c.Unreadable != want.Unreadable {
		t.Errorf("coverage = %+v\nwant %+v", c, want)
	}
	checkAddsUp(t, c)
	if c.Percent != 68 { // 15 of 22
		t.Errorf("percent = %d, want 68", c.Percent)
	}
	if c.FirstDay != "2026-01-30" || c.LastDay != "2026-03-23" {
		t.Errorf("logs run %s to %s", c.FirstDay, c.LastDay)
	}
	if len(c.Gaps) != 1 || c.Gaps[0] != (Gap{"2026-02-03", "2026-03-19", 45}) {
		t.Errorf("gaps = %+v", c.Gaps)
	}

	// Rank: Bryn (2) and Cass (10) have talking days, Dell has none.
	if p.Rank == nil || *p.Rank != (Rank{Others: 2, Fewer: 1, Percent: 50}) {
		t.Errorf("rank = %+v", p.Rank)
	}
	if p.Friends != 4 || p.Talked != 3 {
		t.Errorf("friends %d, talked %d", p.Friends, p.Talked)
	}
	checkAddsUp(t, p.All)
	if p.All.Lines != 24+4+20+1 {
		t.Errorf("all friends' lines = %d", p.All.Lines)
	}

	// The friend with the most talking days.
	cass := profileOf(t, ix, plainRules, "cass wren", "", "2026-05-11")
	if cass.Talk.TalkingDays != 10 || cass.Rank.Percent != 100 || cass.Talk.Current.Days != 10 || cass.Talk.Longest.Days != 10 {
		t.Errorf("cass = %+v rank %+v", cass.Talk, cass.Rank)
	}
	if cass.Talk.FirstSpeaker.You != 10 || cass.Cover.Percent != 100 {
		t.Errorf("cass first speaker %+v, cover %d", cass.Talk.FirstSpeaker, cass.Cover.Percent)
	}
	// A friend with no talking day gets no rank and no streak.
	dell := profileOf(t, ix, plainRules, "dell ashby", "", "2026-05-11")
	if dell.Talk.TalkingDays != 0 || dell.Rank != nil || dell.Talk.FirstMessage != "2026-05-03" || dell.Talk.FirstWho != "them" || dell.Talk.OnlyThemDays != 1 {
		t.Errorf("dell = %+v", dell.Talk)
	}
	// Today far from the last talking day: no current streak.
	if late := profileOf(t, ix, plainRules, "tamsin reed", "", "2026-06-01"); late.Talk.Current.Days != 0 {
		t.Errorf("current streak long after = %+v", late.Talk.Current)
	}

	// Rows that are not friends have no profile.
	rows, _ := ix.Rows("", plainRules)
	if _, err := ix.Profile(rows, "harbour folk", "", "2026-03-24"); err != ErrNotFriend {
		t.Errorf("group profile: %v", err)
	}
}

// TestProfileOneAvatar: with one avatar on screen only its IMs count.
func TestProfileOneAvatar(t *testing.T) {
	ix := buildLogs(t, profileLogs())
	p := profileOf(t, ix, plainRules, "tamsin reed", "ivo_lark", "2026-03-24")
	if p.Talk.TalkingDays != 6 || p.Talk.OnlyYouDays != 1 || p.Talk.OnlyThemDays != 1 || p.Cover.Lines != 23 {
		t.Errorf("ivo only: %+v %+v", p.Talk, p.Cover)
	}
	checkAddsUp(t, p.Cover)
	z := profileOf(t, ix, plainRules, "tamsin reed", "zel_moor", "2026-03-24")
	if z.Talk.TalkingDays != 0 || z.Talk.OnlyThemDays != 1 || z.Cover.Lines != 1 {
		t.Errorf("zel only: %+v %+v", z.Talk, z.Cover)
	}
}

// TestProfileFollowsRow: a merged row's lines count for the row it was
// merged into, and a name split off takes its lines with it.
func TestProfileFollowsRow(t *testing.T) {
	logs := profileLogs()
	logs["ivo_lark/Tamsin Alt.txt"] = "[2026/04/20 10:00]  Tamsin Alt: alt here\n[2026/04/20 10:01]  Ivo Lark: hello alt\n"
	ix := buildLogs(t, logs)

	merged := Rules{Engine: sorting.NewEngine(nil, nil), State: sorting.Derive([]sorting.Entry{
		{ID: 1, Kind: sorting.KindMerge, Key: "tamsin alt", To: "tamsin reed", ToName: "Tamsin Reed"},
	})}
	p := profileOf(t, ix, merged, "tamsin reed", "", "2026-04-21")
	if p.Talk.TalkingDays != 7 || p.Talk.LastTalk != "2026-04-20" || p.Talk.Current.Days != 1 {
		t.Errorf("merged: %+v", p.Talk)
	}
	checkAddsUp(t, p.Cover)

	split := Rules{Engine: sorting.NewEngine(nil, nil), State: sorting.Derive([]sorting.Entry{
		{ID: 1, Kind: sorting.KindSplit, Key: "tamsin.reed", Name: "tamsin.reed", From: "tamsin reed", Keys: []string{"tamsin.reed", "tamsin reed"}},
	})}
	p = profileOf(t, ix, split, "tamsin reed", "", "2026-03-24")
	if p.Talk.TalkingDays != 5 || p.Talk.LastTalk != "2026-03-22" || p.Cover.Lines != 22 {
		t.Errorf("after split: %+v lines %d", p.Talk, p.Cover.Lines)
	}
	alone := profileOf(t, ix, split, "tamsin.reed", "", "2026-03-24")
	if alone.Talk.TalkingDays != 1 || alone.Cover.Lines != 2 {
		t.Errorf("split row: %+v", alone.Talk)
	}
}

// TestProfileLines: the lines behind the Ask buttons.
func TestProfileLines(t *testing.T) {
	ix := buildLogs(t, profileLogs())
	rows, _ := ix.Rows("", plainRules)
	row, ok := rowWithKey(rows, "tamsin reed")
	if !ok {
		t.Fatal("no row")
	}
	day, err := ix.DayLines(row.Members, "", "2026-02-01", 6)
	if err != nil {
		t.Fatal(err)
	}
	// The notice is left out; the two messages are in time order.
	if len(day) != 2 || day[0].Text != "morning" || day[1].Text != "morning!" {
		t.Errorf("day lines = %+v", day)
	}
	old, err := ix.Oldest(Filters{With: row.Members, Everywhere: true})
	if err != nil || old == nil || old.Day != "2026-01-30" || old.Where != "chat" {
		t.Fatalf("oldest = %+v %v", old, err)
	}
	// The first-name group: Orrin's line in the group names "Tamsin" only.
	groups := MentionGroups(row, row.Nicknames, row.NoFirst)
	if len(groups) != 1 || groups[0].Fold != "tamsin" {
		t.Fatalf("groups = %+v", groups)
	}
	maybe, err := ix.Oldest(Filters{With: row.Members, Everywhere: true, Mention: &Mention{Fold: groups[0].Fold, Skip: groups[0].Skip}})
	if err != nil || maybe == nil || !strings.HasPrefix(maybe.Text, "happy early rez day Tamsin") {
		t.Fatalf("oldest maybe = %+v %v", maybe, err)
	}
}

// TestTalkRefresh: lines added later are counted after the next update,
// and a refresh from scratch gives the same rows.
func TestTalkRefresh(t *testing.T) {
	ix, logs, data := buildLogsIn(t, profileLogs())
	f, err := os.OpenFile(filepath.Join(logs, "ivo_lark", "Bryn Hale.txt"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("[2026/04/03 10:00]  Bryn Hale: later\n[2026/04/03 10:01]  Ivo Lark: still here\n")
	f.Close()
	nb, _ := archive.OpenNotebook(data, "studio-0001")
	ms, _ := archive.LoadManifests(data, "studio-0001", "Studio")
	if _, err := update.Run(context.Background(), []string{logs}, nb, ms, ix, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ix.Sync(context.Background(), data, nil); err != nil {
		t.Fatal(err)
	}
	if b := profileOf(t, ix, plainRules, "bryn hale", "", "2026-04-04"); b.Talk.TalkingDays != 3 || b.Talk.Current.Days != 3 {
		t.Errorf("after an update Bryn has %+v", b.Talk)
	}
	before := profileOf(t, ix, plainRules, "tamsin reed", "", "2026-03-24")
	if err := ix.RefreshTalk(); err != nil {
		t.Fatal(err)
	}
	after := profileOf(t, ix, plainRules, "tamsin reed", "", "2026-03-24")
	b, _ := json.Marshal(before)
	a, _ := json.Marshal(after)
	if string(a) != string(b) {
		t.Errorf("a fresh count differs:\n%s\n%s", b, a)
	}
	var dirty int
	ix.db.QueryRow(`SELECT COUNT(*) FROM talkdirty`).Scan(&dirty)
	if dirty != 0 {
		t.Errorf("%d chats left to count", dirty)
	}
}

// TestProfileCharts (v0.14.1): the data behind each chart on the profile
// page, pinned on the made-up logs. The charts read the same talking days
// as the numbers, so the numbers do not change.
func TestProfileCharts(t *testing.T) {
	ix := buildLogs(t, profileLogs())
	ts := profileOf(t, ix, plainRules, "tamsin reed", "", "2026-03-24").Talk

	// Month by month: the 18 months up to the last talking day's month,
	// empty months included, adding up to the talking days.
	if len(ts.Months) != ChartMonths || ts.Months[0].Month != "2024-10" || ts.Months[ChartMonths-1].Month != "2026-03" {
		t.Fatalf("months = %+v", ts.Months)
	}
	sum := 0
	for _, m := range ts.Months {
		sum += m.Days
		want := map[string]int{"2026-01": 2, "2026-02": 1, "2026-03": 3}[m.Month]
		if m.Days != want {
			t.Errorf("%s: %d talking days, want %d", m.Month, m.Days, want)
		}
	}
	if sum != ts.TalkingDays {
		t.Errorf("months add up to %d, talking days %d", sum, ts.TalkingDays)
	}

	// By weekday (Sunday first): Jan 30 Fri, Jan 31 Sat, Feb 1 Sun, Mar 20
	// Fri, Mar 22 Sun, Mar 23 Mon.
	if ts.Weekdays != [7]int{2, 1, 0, 0, 0, 2, 1} {
		t.Errorf("weekdays = %v", ts.Weekdays)
	}
	// By hour: every dated line that has a time, one-sided days included.
	wantHours := [24]int{}
	wantHours[8], wantHours[9], wantHours[10], wantHours[12], wantHours[18], wantHours[20], wantHours[21] = 1, 3, 3, 2, 2, 2, 2 // 9 AM: Feb 1 twice, and Mar 21 to the other avatar
	if ts.Hours != wantHours {
		t.Errorf("hours = %v\nwant    %v", ts.Hours, wantHours)
	}

	// The calendar: 30 weeks, Sunday first, up to the last talking day (a
	// Monday), so 29 full weeks and two days.
	c := ts.Calendar
	if c.From != "2025-08-31" || len(c.Lines) != 29*7+2 {
		t.Fatalf("calendar from %s, %d days", c.From, len(c.Lines))
	}
	talked := map[int]int{}
	for i, n := range c.Lines {
		if n > 0 {
			talked[i] = n
		}
	}
	want := map[int]int{152: 2, 153: 2, 154: 2, 201: 2, 203: 2, 204: 2} // Jan 30, 31, Feb 1, Mar 20, 22, 23
	if len(talked) != len(want) {
		t.Errorf("calendar talking days = %v, want %v", talked, want)
	}
	for i, n := range want {
		if talked[i] != n {
			t.Errorf("calendar day %d = %d lines, want %d", i, talked[i], n)
		}
	}
	// Mar 21 had lines from both sides, but not to each other: not a
	// talking day, so not lit.
	if c.Lines[202] != 0 {
		t.Errorf("Mar 21 is lit: %d", c.Lines[202])
	}

	// Who does the talking, and who says hello first.
	if ts.YouLines != 7 || ts.ThemLines != 8 || ts.FirstSpeaker.You != 2 || ts.FirstSpeaker.Them != 3 || ts.FirstSpeaker.Same != 1 {
		t.Errorf("split: lines %d/%d, first %+v", ts.YouLines, ts.ThemLines, ts.FirstSpeaker)
	}

	// A friend with no talking day has empty charts, never missing ones.
	dell := profileOf(t, ix, plainRules, "dell ashby", "", "2026-05-11").Talk
	if dell.Months == nil || len(dell.Months) != 0 || dell.Calendar.Lines == nil || len(dell.Calendar.Lines) != 0 || dell.Calendar.From != "" {
		t.Errorf("dell's charts = %+v %+v", dell.Months, dell.Calendar)
	}

	// The months cross a year end: Cass's ten days in May 2026 end the
	// chart, which starts in December 2024.
	cass := profileOf(t, ix, plainRules, "cass wren", "", "2026-05-11").Talk
	if cass.Months[0].Month != "2024-12" || cass.Months[17] != (MonthCount{"2026-05", 10}) {
		t.Errorf("cass months = %v ... %v", cass.Months[0], cass.Months[17])
	}
}
