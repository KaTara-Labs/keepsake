package selftest

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"keepsake/internal/app"
	"keepsake/internal/index"
	"keepsake/internal/server"
	"keepsake/internal/settings"
)

// knownNameSteps checks display names (v1.2.9) through the local web
// server: the list shows the newest one over the account, every one a
// friend had is known with its dates and finds them, a name in small
// capitals is found by typing it plainly, two friends with the same name
// stay two, a friend without a display name shows the account, and a name
// that is clicked is the right friend or nobody. It uses an archive of its
// own, in a "knownnames" folder, and reports only counts.
func (r *run) knownNameSteps() bool {
	root := filepath.Join(r.dir, "knownnames")
	logs, data := filepath.Join(root, "logs"), filepath.Join(root, "archive")
	at := func(day, who, text string) string { return "[2026/" + day + " 10:00]  " + who + ": " + text + "\r\n" }
	files := map[string]string{
		"lara.moon.txt":     at("03/01", "Moonbeam (lara.moon)", "one") + at("05/02", "Lara (lara.moon)", "two") + at("09/03", "ʟᴀʀᴀ (lara.moon)", "three"),
		"lara.vale.txt":     at("04/01", "Lara (lara.vale)", "four"),
		"dov.ashby.txt":     at("04/02", "dov.ashby", "five"),
		"sky7.resident.txt": at("04/03", "ᴄʟᴇᴏ (sky7.resident)", "nine"),
		"lrl.moss.txt":      at("04/04", "L·ΛRΛ (lrl.moss)", "ten"),
		"Kite Makers (group).txt": at("10/01", "ʟᴀʀᴀ (lara.moon)", "six") + at("10/02", "Pia (pia.reed)", "seven") +
			at("10/03", "Lara", "eight"),
	}
	before := map[string]string{}
	for name, text := range files {
		p := filepath.Join(logs, "wren_holloway", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return r.check("display names", false, "%v", err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return r.check("display names", false, "%v", err)
		}
		r.settle(p)
		before[p] = text
	}
	w, err := serve(app.Config{LogRoots: []string{logs}, DataDir: data, StateDir: filepath.Join(root, "state"), DefaultDataDir: data,
		Settings: settings.Settings{AutoUpdate: "off", LogRootsChosen: true, DeepLogRoots: []string{logs}}})
	if err != nil {
		return r.check("display names", false, "%v", err)
	}
	defer w.close()
	w.a.StartUpdate(true)
	w.idle()

	type row struct {
		Key, Name, Display, User, Plain, FoundBy, Matches string
		NoPlain                                           bool
	}
	friends := func(typed string) map[string]row {
		var out struct{ People []row }
		w.get("/api/people?list=friends&find="+url.QueryEscape(typed), &out)
		rows := map[string]row{}
		for _, p := range out.People {
			rows[p.Key] = p
		}
		return rows
	}
	all := friends("")
	moon, vale, dov := all["lara.moon"], all["lara.vale"], all["dov.ashby"]
	newest := moon.Display == "ʟᴀʀᴀ" && moon.User == "lara.moon" && moon.Plain == "lara" && moon.Name == "lara.moon"
	apart := len(all) == 5 && vale.Display == "Lara" && vale.Plain == ""
	r.check("the list shows a friend's newest display name, with the account under it", newest && apart && dov.Display == "" && dov.Name == "dov.ashby",
		"the newest of three names: %v; two friends with the same name stay two rows: %v; no display name shows the account: %v", newest, apart, dov.Display == "")

	plain, old, none, caps := friends("lara"), friends("moonbeam"), friends("lara moonbeam vale"), friends("cleo")
	found := len(plain) == 2 && plain["lara.moon"].Matches == "" && len(old) == 1 && old["lara.moon"].FoundBy == "Moonbeam (lara.moon)" && len(none) == 0 &&
		len(caps) == 1 && caps["sky7.resident"].Matches == "cleo"
	from := func(typed string) int {
		var out struct{ Lines []struct{ ID int } }
		w.get("/api/search?limit=50&q="+url.QueryEscape(`from:"`+typed+`"`), &out)
		return len(out.Lines)
	}
	said, earlier := from("lara.moon"), from("moonbeam")
	r.check("every display name finds the friend, typed in plain letters", found && said == 4 && earlier == 1,
		"finding a name: %v; from: the account finds %s in two chats, an old name %s", found, plural(said, "line"), plural(earlier, "line"))

	var p struct {
		Profile struct {
			Known []index.KnownName
			Plain string
		}
	}
	w.get("/api/profile?key=lara.moon", &p)
	k := p.Profile.Known
	r.check("a profile lists the display names with their dates", p.Profile.Plain == "lara" && len(k) == 3 &&
		k[0].First == "2026-09-03" && k[0].Last == "2026-10-01" && k[1].Name == "Lara" && k[2].Name == "Moonbeam" && k[2].First == "2026-03-01",
		"%s, newest first, the last one seen in a group too", plural(len(k), "name"))

	who := func(name string) string {
		var out struct {
			Row  *row
			From string
		}
		w.get("/api/whois?name="+url.QueryEscape(name), &out)
		if out.Row == nil {
			return "nobody, " + out.From
		}
		return out.Row.Key + ", " + out.From
	}
	right := who("ʟᴀʀᴀ (lara.moon)") == "lara.moon, lara.moon" && who("Moonbeam (lara.moon)") == "lara.moon, lara.moon" && who("dov.ashby") == "dov.ashby, dov.ashby"
	careful := who("Lara") == "nobody, Lara" && who("Pia (pia.reed)") == "nobody, pia.reed"
	ajs, err := server.WebFile("app.js")
	tjs, err2 := server.WebFile("travel.js")
	items := body(ajs, "function nameMenuItems(l, who) {")
	order := err == nil && err2 == nil
	for _, want := range []string{`text: "See profile"`, `text: "Search what they said"`, `text: "Also called…"`, `text: "Copy name"`} {
		i := strings.Index(items, want)
		order = order && i >= 0
		if i >= 0 {
			items = items[i:]
		}
	}
	places := strings.Count(ajs, "nameTag(\"") == 3 && strings.Count(tjs, "nameTag(\"") == 1
	keys := strings.Contains(body(ajs, "function nameTag("), `e.key === "Enter" || e.key === " "`)
	r.check("a click on a name opens a small menu for the right friend", right && careful && order && places && keys,
		"by the account in brackets: %v; a name that could be two people is nobody's: %v; four choices in order: %v; in the results, the reading pane, a chat and nearby chat: %v; with the keyboard too: %v",
		right, careful, order, places, keys)

	// A plain name the user gives (v1.2.10), for letters nobody can guess.
	odd := all["lrl.moss"]
	fragment := odd.Plain == "" && odd.NoPlain
	lara := len(friends("lara"))
	give := func(action string) int {
		return w.post("/api/sorting", map[string]string{"action": action, "key": "lrl.moss", "name": "lrl.moss", "to": "lara"}, nil)
	}
	added := give("nickname")
	named := friends("lara")
	gave := added == 200 && lara == 2 && len(named) == 3 && named["lrl.moss"].Plain == "lara" && !named["lrl.moss"].NoPlain && from("lara") == 7
	removed := give("unnickname")
	gone := removed == 200 && len(friends("lara")) == 2 && from("lara") == 6
	r.check("a plain name given in Also called… finds the friend everywhere", fragment && gave && gone,
		"only a piece of a name is never shown: %v; found in the list and with from:, beside two others: %v; not any more once it is removed: %v", fragment, gave, gone)
	page, err := server.WebFile("index.html")
	box := err == nil && strings.Contains(page, `role="combobox"`) && strings.Contains(page, `Type the name the way you would on a keyboard, for example <b>lara</b>.`) &&
		strings.Contains(ajs, `Add names you call this friend, or a plain spelling of a fancy name (for example lara).`) && strings.Count(page, "Add a plain name…") == 2
	r.check("the Also called… box says what it does", box, "the field with its list and hint, the hint on the menu, and the link where a name has no plain spelling: %v", box)

	same := true
	for p, text := range before {
		b, err := os.ReadFile(p)
		same = same && err == nil && string(b) == text
	}
	return r.check("display names only read the chat logs", same, "%s as they were", plural(len(before), "log"))
}
