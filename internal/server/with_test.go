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
	"keepsake/internal/travel"
)

// "With" suggestions (v0.19.1), end to end on made-up logs: offers in IM
// files become guesses on the right trips, "also nearby" lists who spoke
// in nearby chat, accepting and removing a guess are saved with Undo,
// the user's own entry survives a re-guess, no message text is sent to
// the page, and an export with Initials changes the guessed names too.

func newWithServer(t *testing.T) (*Server, time.Time, time.Time) {
	t.Helper()
	logs := t.TempDir()
	av := filepath.Join(logs, "ivo_lark")
	os.MkdirAll(av, 0o755)
	a1 := time.Date(2026, 6, 1, 18, 0, 0, 0, time.UTC)
	a2 := time.Date(2026, 6, 1, 19, 0, 0, 0, time.UTC)
	tp := fmt.Sprintf("{'date':d\"%s\",'global_pos':[r%d,r%d,r22],'slurl':'','title':'Mill, Ölmühle'}\n", a1.Format(time.RFC3339), 256*4+120, 256*2+64) +
		fmt.Sprintf("{'date':d\"%s\",'global_pos':[r%d,r%d,r10],'slurl':'','title':'Steps, Lantern Isle'}\n", a2.Format(time.RFC3339), 256*9+10, 256*9+10)
	os.WriteFile(filepath.Join(av, travel.FileName), []byte(tp), 0o644)
	stamp := func(t time.Time) string { return t.Local().Format("[2006/01/02 15:04]") }
	agent := "secondlife:///app/agent/0f3c1a2b-0000-4000-8000-00000000abcd/about"
	os.WriteFile(filepath.Join(av, "Zoë Ashgrove.txt"), []byte(
		stamp(a1.Add(-3*time.Minute))+"  Second Life: "+agent+" has offered to teleport you to their location (http://maps.secondlife.com/secondlife/%C3%96lm%C3%BChle/118/60/22): secret party at the mill\n"+
			stamp(a1.Add(-2*time.Minute))+"  Zoë Ashgrove: did you get it?\n"), 0o644)
	os.WriteFile(filepath.Join(av, "Cobalt Quill.txt"), []byte(
		stamp(a2.Add(12*time.Minute))+"  Second Life: Teleport offer sent to "+agent+"\n"), 0o644)
	os.WriteFile(filepath.Join(av, "chat.txt"), []byte(
		stamp(a2.Add(5*time.Minute))+"  Maple Fairweather: lovely steps\n"+
			stamp(a2.Add(6*time.Minute))+"  Ivo Lark: aren't they\n"+
			stamp(a2.Add(7*time.Minute))+"  Second Life: Teleport completed from http://maps.secondlife.com/secondlife/Mill/1/2/3\n"), 0o644)
	a, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if st, _ := a.Status(); !st.Running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("update did not finish")
		}
	}
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, a1, a2
}

func tripAt(t *testing.T, v app.TravelView, at time.Time) travel.Trip {
	t.Helper()
	for _, tr := range v.Trips {
		if tr.At == at.Format(time.RFC3339) {
			return tr
		}
	}
	t.Fatalf("no trip at %s", at)
	return travel.Trip{}
}

func guessNames(gs []travel.Guess) string {
	var out []string
	for _, g := range gs {
		out = append(out, g.Name+"="+g.Level)
	}
	return strings.Join(out, ",")
}

func TestTravelWithGuesses(t *testing.T) {
	s, a1, a2 := newWithServer(t)
	w := s.do("GET", "/api/travel?limit=10", s.host(), true)
	if strings.Contains(w.Body.String(), "secret party") || strings.Contains(w.Body.String(), "0f3c1a2b") {
		t.Error("the page was sent an offer's message or link")
	}
	v := s.travelGet(t, "limit=10")
	t1, t2 := tripAt(t, v, a1), tripAt(t, v, a2)
	if got := guessNames(t1.Guess); got != "Zoë Ashgrove=high" {
		t.Errorf("trip 1 guesses: %s", got)
	}
	if got := guessNames(t2.Guess); got != "Cobalt Quill=medium" {
		t.Errorf("trip 2 guesses: %s", got)
	}

	// Also nearby: Maple spoke; the avatar itself and the viewer do not count.
	var near struct {
		Nearby []travel.Guess
		Chat   bool
	}
	w = s.do("GET", "/api/travel/nearby?key="+url.QueryEscape(t2.Key), s.host(), true)
	json.Unmarshal(w.Body.Bytes(), &near)
	if w.Code != 200 || !near.Chat || guessNames(near.Nearby) != "Maple Fairweather=low" {
		t.Errorf("nearby: %d %s", w.Code, w.Body)
	}

	act := func(body string) {
		t.Helper()
		if w := s.post("/api/travel/act", body, "application/json"); w.Code != 200 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	// Accept Zoë: she is the user's own entry now, and no longer a guess.
	act(`{"action":"with","key":"` + t1.Key + `","person":"Zoë Ashgrove"}`)
	// Remove Cobalt's guess: gone, and it stays gone on a re-guess.
	act(`{"action":"notwith","key":"` + t2.Key + `","person":"Cobalt Quill"}`)
	v = s.travelGet(t, "limit=10")
	t1, t2 = tripAt(t, v, a1), tripAt(t, v, a2)
	if len(t1.Guess) != 0 || strings.Join(t1.Details.With, ",") != "Zoë Ashgrove" || len(t2.Guess) != 0 || strings.Join(t2.NotWith, ",") != "Cobalt Quill" {
		t.Errorf("after accept and remove: %+v %v / %+v %v", t1.Guess, t1.Details.With, t2.Guess, t2.NotWith)
	}

	// Taking a guessed person out of With in the Edit dialog marks them
	// "not with", so the guess does not come straight back.
	w = s.post("/api/travel/trip", `{"key":"`+t1.Key+`","details":{"name":"Mill night","with":[]}}`, "application/json")
	if w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	t1 = tripAt(t, s.travelGet(t, "limit=10"), a1)
	if len(t1.Details.With) != 0 || len(t1.Guess) != 0 || strings.Join(t1.NotWith, ",") != "Zoë Ashgrove" {
		t.Errorf("after the Edit dialog took her out: with %v, guess %+v, not with %v", t1.Details.With, t1.Guess, t1.NotWith)
	}
	// And adding her back in the dialog takes the "not with" back.
	w = s.post("/api/travel/trip", `{"key":"`+t1.Key+`","details":{"name":"Mill night","with":["Zoe Ashgrove"]},"notWith":["Zoë Ashgrove"]}`, "application/json")
	t1 = tripAt(t, s.travelGet(t, "limit=10"), a1)
	if w.Code != 200 || strings.Join(t1.Details.With, ",") != "Zoe Ashgrove" || len(t1.NotWith) != 0 || len(t1.Guess) != 0 {
		t.Errorf("added back: with %v, not with %v, guess %+v", t1.Details.With, t1.NotWith, t1.Guess)
	}

	// Undo the "not with" of Cobalt from Change History: the guess is back.
	var hist struct {
		Entries []struct {
			ID    int
			Kind  string
			Key   string
			Store string
			To    string
		}
	}
	w = s.do("GET", "/api/sorting", s.host(), true)
	json.Unmarshal(w.Body.Bytes(), &hist)
	id := 0
	for _, e := range hist.Entries {
		if e.Store == "travel" && e.Kind == travel.KindNotWith && e.Key == t2.Key {
			id = e.ID
		}
	}
	if id == 0 {
		t.Fatal("no not-with change in Change History")
	}
	act(fmt.Sprintf(`{"action":"undo","id":%d}`, id))
	t2 = tripAt(t, s.travelGet(t, "limit=10"), a2)
	if guessNames(t2.Guess) != "Cobalt Quill=medium" {
		t.Errorf("after undo: %+v", t2.Guess)
	}

	// Stats count the user's entries and the guesses apart.
	var st struct{ Stats travel.Stats }
	w = s.do("GET", "/api/travel/stats", s.host(), true)
	json.Unmarshal(w.Body.Bytes(), &st)
	if len(st.Stats.People) != 2 || st.Stats.WithYours != 1 || st.Stats.WithGuess != 1 {
		t.Errorf("stats people: %+v", st.Stats.People)
	}

	// Export: the guess is marked, and Initials changes it too.
	w = s.do("GET", "/api/travel/export?scope=all&format=csv&names=initials", s.host(), true)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "maybe with (guessing using logs)") || strings.Contains(body, "Cobalt") || !strings.Contains(body, "C.Q.") {
		t.Errorf("export with Initials: %d %s", w.Code, body)
	}
	w = s.do("GET", "/api/travel/export?scope=all&format=md", s.host(), true)
	if !strings.Contains(w.Body.String(), "Maybe with (guessing using logs): Cobalt Quill") {
		t.Errorf("markdown export: %s", w.Body)
	}
}

// TestTravelWithSentOffers is a real case end to end (amendments 2,
// made-up names): an offer sent at the end of a 2-minute stay and again a
// minute after arriving at a shop where the stay lasted 34 minutes; the
// avatar wrote first, then the friend. The link ends in /completename.
func TestTravelWithSentOffers(t *testing.T) {
	logs := t.TempDir()
	av := filepath.Join(logs, "ivo_lark")
	os.MkdirAll(av, 0o755)
	a1 := time.Date(2026, 12, 5, 17, 30, 20, 0, time.UTC)
	a2 := time.Date(2026, 12, 5, 17, 32, 10, 0, time.UTC)
	a3 := a2.Add(34 * time.Minute)
	line := func(at time.Time, title string) string {
		return fmt.Sprintf("{'date':d\"%s\",'global_pos':[r300,r300,r20],'slurl':'','title':'%s'}\n", at.Format(time.RFC3339), title)
	}
	os.WriteFile(filepath.Join(av, travel.FileName), []byte(line(a1, "Corner, Brindle Cove")+line(a2, "Shop, Tidewater Reach")+line(a3, "Quay, Lantern Isle")), 0o644)
	stamp := func(t time.Time) string { return t.Local().Format("[2006/01/02 15:04]") }
	sent := "  Second Life: Teleport offer sent to secondlife:///app/agent/0f3c1a2b-0000-4000-8000-00000000abcd/completename\n"
	os.WriteFile(filepath.Join(av, "Zoë Ashgrove.txt"), []byte(
		stamp(a1)+sent+
			stamp(a2.Add(50*time.Second))+sent+
			stamp(a2.Add(50*time.Second))+"  Ivo Lark: you can go back, I will wait\n"+
			stamp(a2.Add(110*time.Second))+"  Zoë Ashgrove: secret shop gossip\n"), 0o644)
	a, err := app.Open(app.Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if st, _ := a.Status(); !st.Running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("update did not finish")
		}
	}
	s, err := New(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	w := s.do("GET", "/api/travel?limit=10", s.host(), true)
	if strings.Contains(w.Body.String(), "gossip") || strings.Contains(w.Body.String(), "go back") {
		t.Error("the page was sent IM text")
	}
	v := s.travelGet(t, "limit=10")
	t1, t2 := tripAt(t, v, a1), tripAt(t, v, a2)
	if len(t1.Guess) != 0 {
		t.Errorf("the 2-minute stay: %s", guessNames(t1.Guess))
	}
	if got := guessNames(t2.Guess); got != "Zoë Ashgrove=high" {
		t.Fatalf("the shop: %s", got)
	}
	if want := "you sent them a teleport offer 1 min after you arrived (offered twice) and stayed 33 min more; they wrote to you 1 min later"; t2.Guess[0].Why != want {
		t.Errorf("why: %q, want %q", t2.Guess[0].Why, want)
	}
}
