package travel

import (
	"strings"
	"testing"
	"time"
)

// GapTo: during wins; else the nearer side; the 2-hour edges; nothing
// outside them.
func TestGapTo(t *testing.T) {
	loc := time.UTC
	arrive := time.Date(2026, 6, 10, 18, 0, 0, 0, loc)
	leave := arrive.Add(40 * time.Minute)
	for _, c := range []struct {
		before, during, after string
		gap                   int
		ok                    bool
	}{
		{"", "2026-06-10 18:20", "", 0, true},
		{"2026-06-10 17:20:00", "2026-06-10 18:20", "2026-06-10 18:41", 0, true},
		{"2026-06-10 17:20:00", "", "", -40, true},
		{"", "", "2026-06-10 18:52:00", 12, true},
		{"2026-06-10 17:50:00", "", "2026-06-10 18:45:00", 5, true}, // after is nearer
		{"2026-06-10 17:58:00", "", "2026-06-10 18:45:00", -2, true},
		{"2026-06-10 16:00:00", "", "", -120, true},
		{"2026-06-10 15:59:00", "", "", 0, false},
		{"", "", "2026-06-10 20:40:00", 120, true},
		{"", "", "2026-06-10 20:41:00", 0, false},
		{"2026-06-10 17:59:50", "", "", -1, true}, // at least a minute
		{"", "", "", 0, false},
	} {
		gap, ok := GapTo(c.before, c.during, c.after, arrive, leave, loc)
		if gap != c.gap || ok != c.ok {
			t.Errorf("GapTo(%q, %q, %q) = %d, %v; want %d, %v", c.before, c.during, c.after, gap, ok, c.gap, c.ok)
		}
	}
}

// TierNearby: each in one group, the reasons, and the order.
func TestTierNearby(t *testing.T) {
	g := func(name string, lines int) Guess {
		return Guess{Name: name, Level: Low, Evidence: []Evidence{{Kind: "nearby", Lines: lines}}}
	}
	known := map[string]Contact{
		"Ada": {Near: true, Gap: -40, Last: "2026-06-10"},
		"Bo":  {Near: true, Gap: 0, Last: "2026-06-10"},
		"Cy":  {Last: "2025-03-03"},
		"Di":  {},
	}
	gs := TierNearby([]Guess{g("Zed", 50), g("Cy", 1), g("Bo", 1), g("Ada", 1), g("Di", 9), g("Al", 1)}, func(n string) (Contact, bool) {
		c, ok := known[n]
		return c, ok
	})
	var got []string
	for _, x := range gs {
		got = append(got, x.Tier+":"+x.Name+":"+x.Why)
	}
	want := []string{
		"talked:Ada:private chat with you 40 min before you arrived",
		"talked:Bo:private chat with you during your stay",
		"known:Di:you have private chats with them",
		"known:Cy:you have private chats with them (last: 2025-03-03)",
		"other:Zed:", "other:Al:",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if gs[0].Gap == nil || *gs[0].Gap != -40 || gs[1].Gap == nil || *gs[1].Gap != 0 || gs[2].Gap != nil {
		t.Error("gaps wrong")
	}
	if TalkedWords(12) != "private chat with you 12 min after you left" || OthersWords(1) != "1 other who spoke nearby" || OthersWords(12) != "12 others who spoke nearby" {
		t.Error("words wrong")
	}
}

// Clock: a window's start to the minute, its end to the second.
func TestClock(t *testing.T) {
	at := time.Date(2026, 6, 10, 18, 4, 59, 0, time.UTC)
	if Clock(at, time.UTC, true) != "2026-06-10 18:04" || Clock(at, time.UTC, false) != "2026-06-10 18:04:59" {
		t.Error(Clock(at, time.UTC, true), Clock(at, time.UTC, false))
	}
}
