package server

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepsake/internal/app"
	"keepsake/internal/index"
	"keepsake/internal/travel"
)

// TestMineLines (v0.24.1: "your own messages should be in a contrasting
// colour"): search results, the reading pane, the conversation view and
// Show nearby chat say which lines are the user's, by either of their two
// avatars (one turned off), and never another person's line in a private
// chat or a system line.
func TestMineLines(t *testing.T) {
	logs := t.TempDir()
	wren, orla := filepath.Join(logs, "wren_holloway"), filepath.Join(logs, "orla_penhallow")
	os.MkdirAll(wren, 0o755)
	os.MkdirAll(orla, 0o755)
	at := time.Date(2026, 6, 1, 18, 0, 0, 0, time.UTC)
	stamp := func(d time.Duration) string { return at.Add(d).Local().Format("[2006/01/02 15:04]") }
	tp := fmt.Sprintf("{'date':d\"%s\",'global_pos':[r%d,r%d,r22],'slurl':'','title':'Mill, Lantern Isle'}\n", at.Format(time.RFC3339), 256*4+120, 256*2+64)
	os.WriteFile(filepath.Join(wren, travel.FileName), []byte(tp), 0o644)
	os.WriteFile(filepath.Join(wren, "chat.txt"), []byte(
		stamp(2*time.Minute)+"  Maple Fairweather: lanterns everywhere\n"+
			stamp(3*time.Minute)+"  Wren Holloway: lanterns are lovely\n"+
			stamp(4*time.Minute)+"  Orla Penhallow: my alt says lanterns too\n"+
			stamp(5*time.Minute)+"  Second Life: Wren Holloway lanterns system line\n"), 0o644)
	os.WriteFile(filepath.Join(wren, "Maple Fairweather.txt"), []byte(
		stamp(6*time.Minute)+"  Maple Fairweather: private lanterns\n"+
			stamp(7*time.Minute)+"  Wren Holloway: private lanterns back\n"), 0o644)
	os.WriteFile(filepath.Join(orla, "chat.txt"), []byte(stamp(8*time.Minute)+"  Orla Penhallow: lanterns from orla\n"), 0o644)
	a, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	wait := func() {
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if st, _ := a.Status(); !st.Running {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("update did not finish")
			}
		}
	}
	a.StartUpdate(true)
	wait()
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	// Orla is turned off: her lines are still the user's.
	if w := s.post("/api/avatars/use", `{"name":"orla_penhallow","on":false}`, "application/json"); w.Code != 200 {
		t.Fatalf("turn off: %d %s", w.Code, w.Body)
	}
	get := func(path string, q url.Values, v any) {
		t.Helper()
		w := s.do("GET", path+"?"+q.Encode(), s.host(), true)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			t.Fatal(err)
		}
	}
	mineOf := func(ls []index.Line) string {
		var out []string
		for _, l := range ls {
			if l.Mine {
				out = append(out, l.Speaker+"/"+l.Chat)
			}
		}
		return strings.Join(out, ", ")
	}
	var res index.Page
	get("/api/search", url.Values{"q": {"lanterns"}, "limit": {"50"}}, &res)
	// Orla's own log is hidden while she is turned off; her line in
	// Wren's nearby chat is still the user's.
	if got := mineOf(res.Lines); len(res.Lines) != 6 || got != "Wren Holloway/Maple Fairweather, Orla Penhallow/Nearby chat, Wren Holloway/Nearby chat" {
		t.Errorf("search mine: %s", got)
	}
	for _, l := range res.Lines {
		if l.Mine && (l.Kind == "system" || l.Speaker == "Maple Fairweather") {
			t.Errorf("not the user's line marked mine: %+v", l)
		}
	}
	// The reading pane: a line that is mine and the match.
	var anchor index.Line
	for _, l := range res.Lines {
		if l.Speaker == "Wren Holloway" && l.Chat == "Maple Fairweather" {
			anchor = l
		}
	}
	var ctx struct {
		Anchor        index.Line
		Before, After []index.Line
	}
	get("/api/context", url.Values{"id": {fmt.Sprint(anchor.ID)}, "q": {"lanterns"}}, &ctx)
	if !ctx.Anchor.Mine || len(ctx.Anchor.Parts) < 2 || len(ctx.Before) != 1 || ctx.Before[0].Mine {
		t.Errorf("context: anchor %+v, before %+v", ctx.Anchor, ctx.Before)
	}
	// The conversation view of the private chat: Maple's lines stay plain.
	var people struct{ People []index.Person }
	get("/api/people", url.Values{"list": {"friends"}}, &people)
	var maple index.Person
	for _, p := range people.People {
		if p.Name == "Maple Fairweather" {
			maple = p
		}
	}
	var page index.ConvPage
	get("/api/conversation", url.Values{"withType": {maple.Type}, "withKey": {maple.Key}}, &page)
	if got := mineOf(page.Lines); len(page.Lines) != 2 || got != "Wren Holloway/Maple Fairweather" {
		t.Errorf("conversation mine: %s of %d", got, len(page.Lines))
	}
	// Show nearby chat: Wren and her alt Orla are "you".
	v := s.travelGet(t, "limit=10")
	if len(v.Trips) == 0 {
		t.Fatal("no trip")
	}
	var nc app.NearbyChat
	get("/api/travel/nearbychat", url.Values{"key": {v.Trips[0].Key}}, &nc)
	var marks []string
	for _, l := range nc.Lines {
		marks = append(marks, fmt.Sprintf("%s=%s/%v", l.Speaker, l.Mark, l.Mine))
	}
	if got := strings.Join(marks, ", "); got != "Maple Fairweather=talked/false, Wren Holloway=you/true, Orla Penhallow=you/true, Second Life=/false" {
		t.Errorf("nearby chat marks: %s", got)
	}
}

// TestNotWithNamedAndUndo (v0.24.1): taking a guessed person out
// of With in the Edit window names her in Change History ("Said … was
// not with you"), and undoing that line brings her back as Maybe with.
func TestNotWithNamedAndUndo(t *testing.T) {
	s, a1, _ := newWithServer(t)
	t1 := tripAt(t, s.travelGet(t, "limit=10"), a1)
	if guessNames(t1.Guess) != "Zoë Ashgrove=high" {
		t.Fatalf("guess: %s", guessNames(t1.Guess))
	}
	act := func(body string) {
		t.Helper()
		if w := s.post("/api/travel/act", body, "application/json"); w.Code != 200 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	act(`{"action":"with","key":"` + t1.Key + `","person":"Zoë Ashgrove"}`)
	if w := s.post("/api/travel/trip", `{"key":"`+t1.Key+`","details":{"with":[]}}`, "application/json"); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	var hist struct {
		Entries []struct {
			ID                     int
			Kind, Key, Store, To   string
			WithAdded, WithRemoved []string
		}
	}
	w := s.do("GET", "/api/sorting", s.host(), true)
	json.Unmarshal(w.Body.Bytes(), &hist)
	id := 0
	for _, e := range hist.Entries {
		if e.Store == "travel" && e.Kind == travel.KindNotWith && e.Key == t1.Key {
			if e.To != "added" || strings.Join(e.WithAdded, ",") != "Zoë Ashgrove" || len(e.WithRemoved) != 0 {
				t.Errorf("not-with entry: %+v", e)
			}
			id = e.ID
		}
	}
	if id == 0 {
		t.Fatal("no not-with change in Change History")
	}
	act(fmt.Sprintf(`{"action":"undo","id":%d}`, id))
	t1 = tripAt(t, s.travelGet(t, "limit=10"), a1)
	if guessNames(t1.Guess) != "Zoë Ashgrove=high" || len(t1.NotWith) != 0 || len(t1.Details.With) != 0 {
		t.Errorf("after undo: guess %s, not with %v, with %v", guessNames(t1.Guess), t1.NotWith, t1.Details.With)
	}
}
