package index

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/archive"
	"keepsake/internal/sorting"
	"keepsake/internal/textnorm"
	"keepsake/internal/update"
)

// peopleLogs are made-up logs for the Friends and Groups view: two avatars
// who both IM the same friend, names with accents and fancy letters, a
// group, a conference and nearby chat where the friend speaks and is named.
var peopleLogs = map[string]string{
	"ivy_quillon/Marlow Finch.txt": "" +
		"[2026/09/14 18:40]  Marlow Finch: lighthouse photo contest this weekend\n" +
		"[2026/10/30 22:02]  Ivy Quillon: the old pier is closing\n" +
		"[2026/11/19 19:12]  Marlow Finch: found a lighthouse on the east cliff\n" +
		"[2026/11/26 20:57]  Marlow Finch: bring the camera\n",
	"basil_moorcroft/Marlow Finch.txt": "" +
		"[2026/10/02 09:15]  Marlow Finch: morning from the other side\n" +
		"[2026/11/20 08:00]  Basil Moorcroft: see you at noon\n",
	"ivy_quillon/Élise Thorne.txt":     "[2026/11/01 10:00]  Élise Thorne: bonjour\n",
	"ivy_quillon/𝓐bby Lark.txt":        "[2026/11/02 10:00]  Abby Lark: fancy hello\n",
	"ivy_quillon/Dov Ashcombe.txt":     "[2026/11/03 10:00]  Dov Ashcombe: hi there\n",
	"ivy_quillon/Fern Oakridge.txt":    "[2026/11/04 10:00]  Fern Oakridge: hey hey\n",
	"basil_moorcroft/Quinn Harlow.txt": "[2026/11/05 10:00]  Quinn Harlow: only basil knows me\n",
	"ivy_quillon/Harbour Club (group).txt": "" +
		"[2026/11/10 12:00]  Marlow Finch: who is coming to the harbour\n" +
		"[2026/11/10 12:01]  Juno Brightwell: me!\n",
	"ivy_quillon/Conference 7a2b9c1d.txt": "[2026/11/11 13:00]  Juno Brightwell: quick conference\n",
	"ivy_quillon/chat.txt": "" +
		"[2026/11/12 21:00]  Juno Brightwell: has anyone seen Marlow Finch tonight\n" +
		"[2026/11/12 21:01]  Marlow Finch: right here\n" +
		"[2026/11/12 21:02]  Juno Brightwell: nice night\n",
}

// buildPeople archives and indexes peopleLogs in a fresh folder.
func buildPeople(t *testing.T, extra map[string]string) *Index {
	t.Helper()
	logs := t.TempDir()
	for _, set := range []map[string]string{peopleLogs, extra} {
		for name, text := range set {
			p := filepath.Join(logs, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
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
	return ix
}

// plainRules are the built-in rules with no computer names and no
// decisions.
var plainRules = Rules{Engine: sorting.NewEngine(nil, nil)}

func names(ps []Person) string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return strings.Join(out, ", ")
}

func TestFriendsList(t *testing.T) {
	ix := buildPeople(t, nil)
	all, err := ix.People("friends", "", plainRules)
	if err != nil {
		t.Fatal(err)
	}
	// Accents and fancy letters sort as plain letters; nearby chat, the
	// group and the conference are not friends.
	if got, want := names(all), "𝓐bby Lark, Dov Ashcombe, Élise Thorne, Fern Oakridge, Marlow Finch, Quinn Harlow"; got != want {
		t.Fatalf("friends:\n got %s\nwant %s", got, want)
	}
	var marlow Person
	for _, p := range all {
		if p.Name == "Marlow Finch" {
			marlow = p
		}
	}
	// One row for both avatars, with both avatars' lines.
	if marlow.Lines != 6 || marlow.Last != "2026-11-26" || strings.Join(marlow.Avatars, ",") != "basil_moorcroft,ivy_quillon" {
		t.Errorf("merged row = %+v", marlow)
	}

	// The list follows the Avatar picker.
	ivy, _ := ix.People("friends", "ivy_quillon", plainRules)
	if got, want := names(ivy), "𝓐bby Lark, Dov Ashcombe, Élise Thorne, Fern Oakridge, Marlow Finch"; got != want {
		t.Errorf("ivy's friends: %s", got)
	}
	basil, _ := ix.People("friends", "basil_moorcroft", plainRules)
	if got, want := names(basil), "Marlow Finch, Quinn Harlow"; got != want {
		t.Errorf("basil's friends: %s", got)
	}
	for _, p := range basil {
		if p.Name == "Marlow Finch" && (p.Lines != 2 || p.Last != "2026-11-20") {
			t.Errorf("basil's Marlow = %+v", p)
		}
	}

	// Conferences have their own tab since v0.11.1; nearby chat since
	// v0.99.15.
	groups, _ := ix.People("groups", "", plainRules)
	if got, want := names(groups), "Harbour Club"; got != want {
		t.Errorf("groups: %s", got)
	}
	confs, _ := ix.People("conferences", "", plainRules)
	if got, want := names(confs), "Conference 7a2b9c1d"; got != want {
		t.Errorf("conferences: %s", got)
	}
	system, _ := ix.People("system", "", plainRules)
	if len(system) != 0 {
		t.Errorf("system: %s", names(system))
	}
	nearby, _ := ix.People("nearby", "", plainRules)
	if got, want := names(nearby), "Ivy Quillon's nearby chat"; got != want {
		t.Errorf("nearby: %s", got)
	}
	if hidden, _ := ix.People("hidden", "", plainRules); len(hidden) != 0 {
		t.Errorf("hidden by Keepsake itself: %s", names(hidden))
	}
	if _, err := ix.People("bogus", "", plainRules); err == nil {
		t.Error("an unknown list was accepted")
	}
}

func TestFriendsListRecountsAfterUpdate(t *testing.T) {
	ix := buildPeople(t, nil)
	before, _ := ix.People("friends", "", plainRules)
	ix.settled() // as at the end of every Sync
	after, _ := ix.People("friends", "", plainRules)
	if names(before) != names(after) {
		t.Errorf("recount changed the list: %s / %s", names(before), names(after))
	}
}

func TestConversationMergedAndPaged(t *testing.T) {
	ix := buildPeople(t, nil)
	marlow := Pick{{Type: "im", Key: textnorm.Key("Marlow Finch")}}

	// Newest piece: only November, both avatars woven by time.
	p, err := ix.Conversation(marlow, "", "", 0, false, 300, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := lineSummary(p.Lines); got != "2026-11-19 ivy_quillon, 2026-11-20 basil_moorcroft, 2026-11-26 ivy_quillon" {
		t.Fatalf("newest month: %s", got)
	}
	if !p.Older || p.Newer {
		t.Errorf("older/newer = %v/%v", p.Older, p.Newer)
	}
	// Scrolling up loads October (both avatars), then September.
	p, _ = ix.Conversation(marlow, "", "", p.Lines[0].ID, false, 300, nil)
	if got := lineSummary(p.Lines); got != "2026-10-02 basil_moorcroft, 2026-10-30 ivy_quillon" {
		t.Fatalf("october: %s", got)
	}
	p, _ = ix.Conversation(marlow, "", "", p.Lines[0].ID, false, 300, nil)
	if got := lineSummary(p.Lines); got != "2026-09-14 ivy_quillon" || p.Older || !p.Newer {
		t.Fatalf("september: %s older=%v newer=%v", got, p.Older, p.Newer)
	}
	// A small page stays inside its month and carries on from there.
	p, _ = ix.Conversation(marlow, "", "", 0, false, 2, nil)
	if got := lineSummary(p.Lines); got != "2026-11-20 basil_moorcroft, 2026-11-26 ivy_quillon" || !p.Older {
		t.Fatalf("small page: %s", got)
	}
	// Jump to date, then scroll down.
	p, _ = ix.Conversation(marlow, "", "2026-10", 0, false, 300, nil)
	if got := lineSummary(p.Lines); got != "2026-10-02 basil_moorcroft, 2026-10-30 ivy_quillon" || !p.Older || !p.Newer {
		t.Fatalf("jump: %s", got)
	}
	p, _ = ix.Conversation(marlow, "", "", p.Lines[len(p.Lines)-1].ID, true, 300, nil)
	if got := lineSummary(p.Lines); !strings.HasPrefix(got, "2026-11-19") {
		t.Fatalf("after jump: %s", got)
	}
	// One avatar only.
	p, _ = ix.Conversation(marlow, "basil_moorcroft", "", 0, false, 300, nil)
	if got := lineSummary(p.Lines); got != "2026-11-20 basil_moorcroft" {
		t.Fatalf("basil only: %s", got)
	}

	ms, _ := ix.Months(marlow, "", nil)
	if fmt.Sprint(ms) != "[{2026-09 1} {2026-10 2} {2026-11 3}]" {
		t.Errorf("months = %v", ms)
	}
	// An avatar turned off (v0.21.0) is left out of All avatars.
	p, _ = ix.Conversation(marlow, "", "", 0, false, 300, []string{"Ivy_Quillon"})
	if got := lineSummary(p.Lines); got != "2026-11-20 basil_moorcroft" {
		t.Fatalf("ivy turned off: %s", got)
	}
	ms, _ = ix.Months(marlow, "", []string{"ivy_quillon"})
	if fmt.Sprint(ms) != "[{2026-10 1} {2026-11 1}]" {
		t.Errorf("months with ivy turned off = %v", ms)
	}
	c, err := ix.Count(context.Background(), "", Filters{With: marlow, Hidden: []string{"ivy_quillon"}})
	if err != nil || c.Total != 2 {
		t.Errorf("search with ivy turned off: %d %v", c.Total, err)
	}
	rows, _ := ix.People("friends", "", Rules{Engine: plainRules.Engine, State: plainRules.State, Hidden: []string{"ivy_quillon", "basil_moorcroft"}})
	for _, r := range rows {
		if r.Name == "Marlow Finch" {
			t.Errorf("a friend only the avatars turned off talked to is listed: %+v", r)
		}
	}
	// Every line keeps its link to the original log and line number.
	p, _ = ix.Conversation(marlow, "ivy_quillon", "2026-09", 0, false, 300, nil)
	if l := p.Lines[0]; l.File != "Marlow Finch.txt" || l.Line != 1 || l.Avatar != "ivy_quillon" {
		t.Errorf("source link = %s line %d (%s)", l.File, l.Line, l.Avatar)
	}
	if _, err := ix.Conversation(Pick{{Type: "bogus", Key: "nearby chat"}}, "", "", 0, false, 10, nil); err == nil {
		t.Error("an unknown chat type was accepted")
	}
	if _, err := ix.Conversation(Pick{}, "", "", 0, false, 10, nil); err == nil {
		t.Error("an empty pick was accepted")
	}
	if _, err := ix.Conversation(marlow, "", "2026-1", 0, false, 10, nil); err == nil {
		t.Error("a bad month was accepted")
	}
}

func lineSummary(ls []Line) string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Day+" "+l.Avatar)
	}
	return strings.Join(out, ", ")
}

func TestOurChatAndEverywhere(t *testing.T) {
	ix := buildPeople(t, nil)
	marlow := Pick{{Type: "im", Key: textnorm.Key("Marlow Finch")}}
	search := func(q string, f Filters) []Line {
		t.Helper()
		page, _, err := ix.Search(context.Background(), q, f, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		c, err := ix.Count(context.Background(), q, f)
		if err != nil || c.Total != len(page.Lines) {
			t.Fatalf("count %v %v for %d lines", c, err, len(page.Lines))
		}
		return page.Lines
	}

	// Our chat: only the IM logs with them, for every avatar.
	our := search("", Filters{With: marlow})
	if len(our) != 6 {
		t.Fatalf("our chat: %d lines", len(our))
	}
	for _, l := range our {
		if l.ChatType != "im" || l.Chat != "Marlow Finch" {
			t.Errorf("our chat holds %s/%s", l.ChatType, l.Chat)
		}
	}
	if got := search("lighthouse", Filters{With: marlow}); len(got) != 2 {
		t.Errorf("our chat lighthouse: %d", len(got))
	}

	// Everywhere: their chat, what they said in the group and nearby, and
	// the nearby line that names them. "nice night" is none of those.
	every := search("", Filters{With: marlow, Everywhere: true})
	where := map[string]int{}
	for _, l := range every {
		where[Where(l, marlow)]++
		if strings.Contains(l.Text, "nice night") || strings.Contains(l.Text, "me!") {
			t.Errorf("unrelated line found: %q", l.Text)
		}
	}
	if len(every) != 9 || where["chat"] != 6 || where["said"] != 2 || where["mention"] != 1 {
		t.Errorf("everywhere: %d lines, %v", len(every), where)
	}
	// Everywhere still follows the avatar picker.
	if got := search("", Filters{With: marlow, Everywhere: true, Avatar: "basil_moorcroft"}); len(got) != 2 {
		t.Errorf("everywhere for basil: %d", len(got))
	}

	// A group picked in the Groups list.
	club := Pick{{Type: "group", Key: textnorm.Key("Harbour Club")}}
	if got := search("", Filters{With: club}); len(got) != 2 {
		t.Errorf("group: %d", len(got))
	}
	if _, _, err := ix.Search(context.Background(), "", Filters{With: Pick{{Type: "bogus", Key: "x"}}}, 0, 10); err == nil {
		t.Error("an unknown chat type was accepted as a pick")
	}
}

func TestNameForms(t *testing.T) {
	for in, want := range map[string]string{
		"marlow finch":    "marlow finch|marlow.finch",
		"marlow.finch":    "marlow.finch|marlow finch",
		"élise thorne":    "elise thorne|elise.thorne",
		"quinn resident":  "quinn",
		"𝓐bby lark":       "abby lark|abby.lark",
		"conference 7a2b": "conference 7a2b|conference.7a2b",
	} {
		if got := strings.Join(NameForms(in), "|"); got != want {
			t.Errorf("NameForms(%q) = %s, want %s", in, got, want)
		}
	}
}

// TestFriendsListSpeed times the list on a chat count like the real
// archive's (about 690 chats and 575,000 lines), counted once and then
// served from the cache. It is skipped with -short.
func TestFriendsListSpeed(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	ix := buildPeople(t, nil)
	if err := bulkLines(ix, 690, 575_000); err != nil {
		t.Fatal(err)
	}
	ix.settled()
	first := timeIt(func() { ix.People("friends", "", plainRules) })
	cached := timeIt(func() { ix.People("friends", "", plainRules) })
	marlow := Pick{{Type: "im", Key: textnorm.Key("Chat 0001")}}
	page := timeIt(func() { ix.Conversation(marlow, "", "", 0, false, 300, nil) })
	t.Logf("friends list: first %v, cached %v; newest conversation page %v", first, cached, page)
}

// bulkLines adds made-up IM chats straight into the tables, quicker than
// writing and archiving logs: enough rows to time the list at full size.
func bulkLines(ix *Index, chats, lines int) error {
	tx, err := ix.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var nextChat, nextFile, speaker int64
	tx.QueryRow(`SELECT COALESCE(MAX(id),0)+1 FROM chats`).Scan(&nextChat)
	tx.QueryRow(`SELECT COALESCE(MAX(id),0)+1 FROM files`).Scan(&nextFile)
	tx.QueryRow(`SELECT COALESCE(MAX(id),0) FROM speakers`).Scan(&speaker)
	ins, err := tx.Prepare(`INSERT INTO lines (fp, chat, conv, file, line, nlines, speaker, stamp, day, time, date_source, kind, text, chunk, rec)
		VALUES (?,?,?,?,?,1,?,'',?,?,'stamp','message','made-up text',1,0)`)
	if err != nil {
		return err
	}
	for c := range chats {
		name := fmt.Sprintf("Chat %04d", c+1)
		id, file := nextChat+int64(c), nextFile+int64(c)
		if _, err := tx.Exec(`INSERT INTO chats VALUES (?,?,?,?,?,?,?,?,?)`, id, "ivy_quillon", name, "im", id,
			"ivy_quillon", key(name), "ivy_quillon", textnorm.Fold(name)); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO files VALUES (?,?,?,?,?,?)`, file, "ivy_quillon", name+".txt", file, "ivy_quillon", key(name+".txt")); err != nil {
			return err
		}
		// Uneven chats, as in real life: a few very long ones.
		n := lines / chats
		if c%50 == 0 {
			n *= 10
		}
		for i := range n {
			day := fmt.Sprintf("20%02d-%02d-%02d", 20+i%7, 1+i%12, 1+i%28)
			fp := fmt.Sprintf("%08x%08x", c, i)
			if _, err := ins.Exec([]byte(fp), id, id, file, i+1, speaker, day, "12:00"); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func timeIt(f func()) time.Duration {
	start := time.Now()
	f()
	return time.Since(start)
}
