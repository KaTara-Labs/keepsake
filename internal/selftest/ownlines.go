package selftest

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/server"
	"keepsake/internal/settings"
	"keepsake/internal/viewers"
)

// ownKey is a made-up account's key.
const ownKey = "7a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

// ownLineSteps checks which lines count as the user's own (v1.2.3), through
// the local web server: "You 0% of lines" must never come back in a two-way
// chat of an account whose folder is named with a key. It is not known how
// Aurora writes the user's own lines, so each way it may is tried, on
// made-up logs: the avatar's name, a display name and "You"; and a
// name_resident folder whose lines say just the name. Last, an avatar that
// was renamed: its older lines count once its old name is under Also known
// as….
func (r *run) ownLineSteps() bool {
	for _, c := range []struct{ what, folder, speaker, name string }{
		{"the avatar's name", ownKey, "Wren Ashdown", "wren.ashdown"},
		{"a display name", ownKey, "Starlight", "Starlight"},
		{"“You”", ownKey, "You", ""},
		{"a name without its Resident", "fennick_resident", "Fennick", ""},
	} {
		if !r.ownLines(c.what, c.folder, c.speaker, c.name) {
			return false
		}
	}
	if !r.renamedAvatar() {
		return false
	}
	ajs, err := server.WebFile("app.js")
	if err != nil {
		return r.check("the profile asks which avatar an account is", false, "%v", err)
	}
	rp, card := body(ajs, "function renderProfile(v) {"), body(ajs, "function whoseCard(v) {")
	asks := strings.Contains(ajs, `title: "Tell Keepsake which avatar this is",`) && strings.Contains(rp, "if (unsure) box.append(whoseCard(v));") &&
		strings.Contains(rp, "unsure ? helloCard(t.firstSpeaker, who) : ") && strings.Contains(card, `renameAvatar(n, { via: "profile", done: recountProfile })`)
	says := strings.Contains(ajs, `el("p", { class: "muted small", id: "profile-whose" }, WHOSE_WORDS.how(v.self))`) &&
		!strings.Contains(body(ajs, "const WHOSE_WORDS"), "avLabel(")
	popup := strings.Contains(body(ajs, "function renameAvatar(name, opts) {"), `account ? NAME_WORDS.yours : NAME_WORDS.onlyShows`) &&
		strings.Contains(ajs, "it also tells Keepsake which lines are yours. Your chats and files are never changed.")
	you := strings.Contains(body(ajs, "function renderConv() {"), `l.kind === "message" && (l.speaker === selfName(l.avatar) || !!l.own)`)
	return r.check("the profile asks which avatar an account is", asks && says && popup && you,
		"the card with its button to Name this account, and no split until then %v; how your lines were found, in counts %v; Name this account says what else the name does %v; Show chat's “You” %v", asks, says, popup, you)
}

func (r *run) ownLines(what, folder, speaker, name string) bool {
	title := "your own lines are found when the log writes them as " + what
	root := filepath.Join(r.dir, "ownlines", strings.ToLower(strings.Fields(speaker)[0]))
	logs, data := filepath.Join(root, "logs"), filepath.Join(root, "archive")
	for file, text := range map[string]string{
		"Tamsin Reed.txt": "[2026/12/03 10:00] Tamsin Reed: is the harbour open tonight\r\n[2026/12/03 10:01] " + speaker + ": yes, from eight\r\n" +
			"[2026/12/04 21:15] " + speaker + ": made it home\r\n[2026/12/04 21:16] Tamsin Reed: same here\r\n",
		"Orrin Vale.txt": "[2026/12/06 12:00] Orrin Vale: are you around?\r\n",
	} {
		p := filepath.Join(logs, folder, file)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return r.check(title, false, "%v", err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return r.check(title, false, "%v", err)
		}
		r.settle(p)
	}
	w, err := serve(app.Config{LogRoots: []string{logs}, DataDir: data, StateDir: filepath.Join(root, "state"), DefaultDataDir: data,
		Settings: settings.Settings{AutoUpdate: "off", LogRootsChosen: true, DeepLogRoots: []string{logs}}})
	if err != nil {
		return r.check(title, false, "%v", err)
	}
	defer w.close()
	w.a.StartUpdate(true)
	w.idle()

	type profile struct {
		Profile struct {
			Talk struct{ TalkingDays, YouLines, ThemLines int }
			Self struct {
				Given, Typed, Folder, Word, Other, Unsure int
				Accounts                                  []string
			}
		}
	}
	open := func(friend string) (p profile) {
		w.get("/api/profile?key="+url.QueryEscape(friend), &p)
		return p
	}
	asked := true
	if name != "" {
		p := open("tamsin reed").Profile
		asked = p.Self.Unsure == 1 && len(p.Self.Accounts) == 1 && p.Talk.TalkingDays == 0
		w.post("/api/avatars/label", map[string]string{"ref": viewers.Ref(folder), "label": name, "via": "profile"}, nil)
	}
	p, alone := open("tamsin reed").Profile, open("orrin vale").Profile
	right := p.Talk.YouLines == 2 && p.Talk.ThemLines == 2 && p.Talk.TalkingDays == 2 && p.Self.Unsure == 0 && p.Self.Given+p.Self.Folder+p.Self.Word == 2
	oneSided := alone.Talk.YouLines == 0 && alone.Talk.ThemLines == 1 && alone.Self.Unsure == 0
	var found struct {
		Lines []struct {
			Speaker   string
			Own, Mine bool
		}
	}
	w.get("/api/search?q="+url.QueryEscape("harbour OR home"), &found)
	marked := len(found.Lines) == 2
	for _, l := range found.Lines {
		mine := l.Speaker == speaker
		marked = marked && l.Own == mine && l.Mine == mine
	}
	before := "found with no name given"
	if name != "" {
		before = "before the account was named the profile said it can't tell"
	}
	return r.check(title, asked && right && oneSided && marked,
		"%s %v; then %s of yours and %s of theirs on %s %v; a friend you never answered is still one-sided %v; marked as yours in lines %v",
		before, asked, plural(p.Talk.YouLines, "line"), plural(p.Talk.ThemLines, "line"), plural(p.Talk.TalkingDays, "talking day"), right, oneSided, marked)
}

// renamedAvatar checks "Also known as…" (v1.2.3): before the old name is
// added, the day before the change is one-sided; after it, both days count.
// Undo and Redo work, the name is a change under Avatars in Change History,
// and the page has its box.
func (r *run) renamedAvatar() bool {
	const title = "lines by a name your avatar had before count as yours"
	const avatar, was = "corin_ashlark", "Corin Vesper"
	root := filepath.Join(r.dir, "ownlines", "renamed")
	logs, data := filepath.Join(root, "logs"), filepath.Join(root, "archive")
	p := filepath.Join(logs, avatar, "Tamsin Reed.txt")
	err := os.MkdirAll(filepath.Dir(p), 0o755)
	if err == nil {
		err = os.WriteFile(p, []byte("[2026/12/03 10:00] Tamsin Reed: is the harbour open tonight\r\n[2026/12/03 10:01] "+was+": yes, from eight\r\n"+
			"[2026/12/04 21:15] Corin Ashlark: made it home\r\n[2026/12/04 21:16] Tamsin Reed: same here\r\n"), 0o644)
	}
	if err != nil {
		return r.check(title, false, "%v", err)
	}
	r.settle(p)
	w, err := serve(app.Config{LogRoots: []string{logs}, DataDir: data, StateDir: filepath.Join(root, "state"), DefaultDataDir: data,
		Settings: settings.Settings{AutoUpdate: "off", LogRootsChosen: true}})
	if err != nil {
		return r.check(title, false, "%v", err)
	}
	defer w.close()
	w.a.StartUpdate(true)
	w.idle()

	days := func() int {
		var v struct {
			Profile struct{ Talk struct{ TalkingDays int } }
		}
		w.get("/api/profile?key="+url.QueryEscape("tamsin reed"), &v)
		return v.Profile.Talk.TalkingDays
	}
	act := func(m map[string]any) int { return w.post("/api/sorting", m, nil) }
	type entry struct {
		ID   int
		Kind string
	}
	last := func() (e entry) {
		var h struct{ Entries []entry }
		w.get("/api/sorting", &h)
		if len(h.Entries) > 0 {
			e = h.Entries[0]
		}
		return e
	}
	before := days()
	short := act(map[string]any{"action": "ownname", "key": avatar, "to": "Co"})
	added := act(map[string]any{"action": "ownname", "key": avatar, "to": was})
	after, e := days(), last()
	act(map[string]any{"action": "undo", "id": e.ID})
	undone := days()
	act(map[string]any{"action": "redo", "id": e.ID})
	redone := days()
	counts := before == 1 && added == http.StatusOK && after == 2 && undone == 1 && redone == 2
	kept := short != http.StatusOK && e.Kind == "ownname"

	ajs, err := server.WebFile("app.js")
	if err != nil {
		return r.check(title, false, "%v", err)
	}
	sjs, err := server.WebFile("settings.js")
	if err != nil {
		return r.check(title, false, "%v", err)
	}
	html, err := server.WebFile("index.html")
	if err != nil {
		return r.check(title, false, "%v", err)
	}
	page := strings.Contains(ajs, `button: "Also known as…",`) && strings.Contains(ajs, `text: "Names you used before. Lines by these names count as yours.",`) &&
		strings.Contains(ajs, `(kind === "avatars" && e.kind === "ownname")`) && strings.Contains(sjs, "onclick: () => openOwnNames(a) }, OWN_NAMES.button)") &&
		strings.Contains(html, `<dialog id="ownaka" aria-labelledby="ownaka-title">`) && strings.Contains(html, `<li id="avatars-help-also">`)
	return r.check(title, counts && kept && page,
		"%s before the old name was added, %s after, %s after Undo and %s after Redo %v; two letters are refused, and the change is in Change History %v; Also known as… is on the avatar's row, with its box, help and filter %v",
		plural(before, "talking day"), plural(after, "talking day"), plural(undone, "talking day"), plural(redone, "talking day"), counts, kept, page)
}
