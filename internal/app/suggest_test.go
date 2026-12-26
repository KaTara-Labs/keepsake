package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"keepsake/internal/sorting"
)

// suggestLogs are made-up logs in the shapes of the v0.11.2 brief: five
// people with copies from a computer the archive does not know ("-Attic
// Box", dates that interleave), the four-name example, a user name and a
// legacy name of one person, and a "Resident" pair.
func suggestLogs(t *testing.T) string {
	t.Helper()
	logs := t.TempDir()
	files := map[string]string{
		"Alta.txt":                              "[2026/01/10 10:00]  Alta: plain\n[2026/03/10 10:00]  Alta: plain two\n",
		"Alta - Computer1.txt":                  "[2026/02/10 10:00]  Alta: from computer one\n",
		"Alta.resident.txt":                     "[2025/05/10 10:00]  Alta: user name file\n",
		"Alta.resident - computer mac onyx.txt": "[2025/06/10 10:00]  Alta: mac copy\n",
		"marlow.finch.txt":                      "[2026/04/01 10:00]  Marlow Finch: dotted\n",
		"Marlow Finch.txt":                      "[2026/04/02 10:00]  Marlow Finch: spaced\n",
		"Ivo.txt":                               "[2026/05/01 10:00]  Ivo: hi\n",
		"Ivo Resident.txt":                      "[2026/05/02 10:00]  Ivo: hi again\n",
	}
	for _, n := range []string{"Ada Quill", "Bram Oakes", "Cleo Marsh", "Dax Penn", "Eli Fern"} {
		files[n+".txt"] = "[2026/01/01 10:00]  " + n + ": one\n[2026/06/01 10:00]  " + n + ": two\n"
		files[n+"-Attic Box.txt"] = "[2026/03/01 10:00]  " + n + ": copy\n"
	}
	dir := filepath.Join(logs, "wren_tester")
	os.MkdirAll(dir, 0o755)
	for n, text := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return logs
}

func openSuggest(t *testing.T) (*App, string) {
	t.Helper()
	logs := suggestLogs(t)
	a, err := Open(Config{LogRoots: []string{logs}, DataDir: t.TempDir(), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.StartUpdate(true)
	wait(t, a)
	return a, logs
}

func cardIDs(t *testing.T, a *App) map[string]sorting.Suggestion {
	t.Helper()
	s, err := a.Suggestions()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]sorting.Suggestion{}
	for _, c := range s.Cards {
		out[c.ID] = c
	}
	return out
}

const (
	tailCard = "tail:atticbox"
	altaCard = "people:alta|alta - computer1|alta.resident|alta.resident - computer mac onyx"
	ivoCard  = "people:ivo|ivo resident"
)

func mustAnswer(t *testing.T, a *App, ans Answer) {
	t.Helper()
	if _, err := a.Answer(ans, now); err != nil {
		t.Fatalf("%+v: %v", ans, err)
	}
}

func lastEntry(t *testing.T, a *App) HistoryEntry {
	t.Helper()
	h, err := a.SortingHistory()
	if err != nil || len(h.Entries) == 0 {
		t.Fatalf("history: %v %d", err, len(h.Entries))
	}
	return h.Entries[0]
}

func TestSuggestionsYesNoUndo(t *testing.T) {
	a, logs := openSuggest(t)
	before := tree(t, logs)

	cards := cardIDs(t, a)
	if len(cards) != 3 {
		t.Fatalf("cards: %v", keysOf(cards))
	}
	if c := cards[tailCard]; c.Sure != sorting.VeryLikely || c.Chats != 5 || c.Tail != "Attic Box" {
		t.Errorf("tail card: %+v", c)
	}
	if c := cards[altaCard]; c.Sure != sorting.Maybe || c.Into.Name != "Alta" {
		t.Errorf("four-name card: %+v", c)
	}
	if c := cards[ivoCard]; c.Sure != sorting.Maybe {
		t.Errorf("resident card must only be a Maybe: %+v", c)
	}
	// marlow.finch and Marlow Finch are joined without asking.
	if p, ok := rowIn(t, a, sorting.Friends, "Marlow Finch"); !ok || p.Lines != 2 || len(p.Raw) != 2 {
		t.Errorf("user name and legacy name not joined: %+v", p)
	}
	// Nothing is decided until an answer: no sorting.json yet.
	if _, err := os.Stat(sorting.Path(a.Config().DataDir, a.Computer.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("suggestions wrote something: %v", err)
	}

	// No: remembered, in the Inbox Archive, never asked again.
	mustAnswer(t, a, Answer{Action: "no", ID: ivoCard})
	if _, ok := cardIDs(t, a)[ivoCard]; ok {
		t.Error("a No was asked again")
	}
	if e := lastEntry(t, a); e.Kind != sorting.KindNotSame || e.Via != "suggestion" || !e.Current || len(e.Keys) != 2 {
		t.Errorf("No entry: %+v", e)
	}
	if _, err := a.Answer(Answer{Action: "no", ID: ivoCard}, now); err == nil {
		t.Error("answering a card that is gone must refuse")
	}
	// Undo brings the question back.
	mustDecide(t, a, Decision{Action: "undo", ID: lastEntry(t, a).ID})
	if _, ok := cardIDs(t, a)[ivoCard]; !ok {
		t.Error("undoing a No did not ask again")
	}

	// Yes to all "Very likely": only the tail card, never a Maybe.
	ada, _ := rowIn(t, a, sorting.Friends, "Ada Quill")
	mustAnswer(t, a, Answer{Action: "yesall"})
	cards = cardIDs(t, a)
	if _, ok := cards[tailCard]; ok {
		t.Error("the tail card stayed after Yes")
	}
	if _, ok := cards[altaCard]; !ok {
		t.Error("Yes to all covered a Maybe")
	}
	if p, ok := rowIn(t, a, sorting.Friends, "Ada Quill"); !ok || p.Lines != ada.Lines+1 || p.Copies != 1 {
		t.Errorf("copies did not join: %+v", p)
	}
	if _, ok := rowIn(t, a, sorting.Friends, "Ada Quill-Attic Box"); ok {
		t.Error("the copy row is still there")
	}
	e := lastEntry(t, a)
	h, _ := a.SortingHistory()
	if e.Kind != sorting.KindComputer || e.Via != "suggestion" || len(h.Computers) != 1 || h.Computers[0].Name != "Attic Box" {
		t.Errorf("Yes on a tail must add it to My other computers: %+v %+v", e, h.Computers)
	}
	// Undo from the Inbox Archive brings the rows back, and the question.
	mustDecide(t, a, Decision{Action: "undo", ID: e.ID})
	if _, ok := rowIn(t, a, sorting.Friends, "Ada Quill-Attic Box"); !ok {
		t.Error("undo did not bring the copy row back")
	}
	if _, ok := cardIDs(t, a)[tailCard]; !ok {
		t.Error("undo did not bring the tail card back")
	}

	// Yes on people: merged into the shortest name.
	mustAnswer(t, a, Answer{Action: "yes", ID: altaCard})
	if p, ok := rowIn(t, a, sorting.Friends, "Alta"); !ok || len(p.Merged) != 3 || p.Lines != 5 {
		t.Errorf("people Yes: %+v", p)
	}
	if _, ok := cardIDs(t, a)[altaCard]; ok {
		t.Error("the people card stayed after Yes")
	}

	sameTree(t, "chat logs after answering", before, tree(t, logs))
	for _, c := range mustChunks(t, a) {
		if strings.Contains(c, "suggestion") {
			t.Error("an answer reached the archive")
		}
	}
}

// TestManualBeatsLearntTail: a row the user sorted by hand keeps its own
// row and decision when a Yes makes its tail a copy tail.
func TestManualBeatsLearntTail(t *testing.T) {
	a, _ := openSuggest(t)
	copyRow, ok := rowIn(t, a, sorting.Friends, "Dax Penn-Attic Box")
	if !ok {
		t.Fatal("no copy row")
	}
	mustDecide(t, a, Decision{Action: "move", Key: copyRow.Key, To: sorting.Groups})
	// Four plain rows still have the tail, so it is still asked.
	mustAnswer(t, a, Answer{Action: "yes", ID: tailCard})
	if p, ok := rowIn(t, a, sorting.Groups, "Dax Penn-Attic Box"); !ok || !p.Chosen {
		t.Errorf("the hand-made move lost to the learnt tail: %+v", p)
	}
	if p, ok := rowIn(t, a, sorting.Friends, "Ada Quill"); !ok || p.Copies != 1 {
		t.Errorf("the learnt tail did not apply elsewhere: %+v", p)
	}
}

// TestAnswersRefuseOnDamagedOrReadOnly: Yes and No refuse in plain words
// and nothing is lost when sorting.json is damaged (and read from its
// .bak copy) or cannot be written.
func TestAnswersRefuseOnDamagedOrReadOnly(t *testing.T) {
	a, _ := openSuggest(t)
	mustAnswer(t, a, Answer{Action: "no", ID: ivoCard})
	mustAnswer(t, a, Answer{Action: "no", ID: altaCard}) // now there is a .bak
	path := sorting.Path(a.Config().DataDir, a.Computer.ID)
	good, _ := os.ReadFile(path)

	os.WriteFile(path, []byte("{ not json"), 0o644)
	_, err := a.Answer(Answer{Action: "yes", ID: tailCard}, now)
	var locked sorting.ErrLocked
	if !errors.As(err, &locked) || locked.Why != sorting.ErrRecovered {
		t.Errorf("damaged file: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{ not json" {
		t.Error("the damaged file was changed")
	}
	os.WriteFile(path, good, 0o644)

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("read-only folders are tested where permissions are enforced")
	}
	dir := filepath.Dir(path)
	os.Chmod(dir, 0o555)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	_, err = a.Answer(Answer{Action: "yes", ID: tailCard}, now)
	if !errors.As(err, &locked) || locked.Why != sorting.ErrUnwritable {
		t.Errorf("read-only folder: %v", err)
	}
	os.Chmod(dir, 0o755)
	if b, _ := os.ReadFile(path); string(b) != string(good) {
		t.Error("sorting.json changed after a refused answer")
	}
	if _, ok := cardIDs(t, a)[tailCard]; !ok {
		t.Error("the refused card is gone")
	}
	// Both earlier answers are still there.
	if n := sorting.Count(a.Config().DataDir, a.Computer.ID); n != 2 {
		t.Errorf("decisions after the refusals: %d", n)
	}
}

func keysOf(m map[string]sorting.Suggestion) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
