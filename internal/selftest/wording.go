package selftest

import (
	"regexp"
	"strings"

	"keepsake/internal/server"
)

// wordingSteps checks the "your avatar" wording (v0.21.1): in Second Life
// every friend is an avatar too, so anything about the user's own avatars
// says "your". Every new string is in the one place (YOUR_AVATAR in
// app.js), the page's labels are filled from it, and none of the old
// strings is left in the files the page is served from, except the ones
// kept on purpose ("Use this avatar", "avatar:wren", the Import
// preview's "hidden: you turned this avatar off" and the cannot-be-undone
// box).
func (r *run) wordingSteps() bool {
	page, _ := server.WebFile("index.html")
	ajs, _ := server.WebFile("app.js")
	sjs, _ := server.WebFile("settings.js")
	tjs, _ := server.WebFile("travel.js")
	served := page + ajs + sjs + tjs
	words := body(ajs, "const YOUR_AVATAR = ")
	newWords := []string{
		`row: "Your avatar"`,
		`all: "All my avatars"`,
		`rowNote: "Each of your avatars keeps its own chats. “All my avatars” searches everything."`,
		`section: "Your avatars"`,
		`sectionLine: "The avatars you play as. The people you chat with are listed separately, on the Friends tab."`,
		`filter: "Your avatars"`,
		`"Found chats from another avatar of yours: "`,
		`"Turn off your avatar "`,
		`"Turned on your avatar "`,
		`"Turned off your avatar "`,
		`"Kept the chats of your avatar "`,
	}
	present := 0
	for _, w := range newWords {
		if strings.Count(words, w) == 1 && strings.Count(served, w) == 1 {
			present++
		}
	}
	// The page's labels carry data-words keys that exist in YOUR_AVATAR.
	keys := regexp.MustCompile(`data-words(?:-label)?="([a-zA-Z]+)"`).FindAllStringSubmatch(page, -1)
	labels := 0
	for _, k := range keys {
		if strings.Contains(words, "\n  "+k[1]+": ") {
			labels++
		}
	}
	oldWords := []string{
		"Found a new avatar folder", "Use the avatar ", "Turn off the avatar ", "Turned on the avatar ", "Turned off the avatar ",
		"Kept the new avatar folder", "“All avatars”", `"All avatars"`, "the Avatar row", `<span class="eyebrow">Avatar</span>`,
		`>Avatars</option>`, `aria-label="Choose avatar"`, `<h2 id="h-avatars">Avatars</h2>`,
	}
	left := 0
	for _, w := range oldWords {
		left += strings.Count(served, w)
	}
	kept := strings.Contains(sjs, "Use this avatar") && strings.Contains(page, "<code>avatar:wren</code>") &&
		strings.Contains(sjs, "hidden: you turned this avatar off") && strings.Contains(ajs, `first: "This cannot be undone."`) &&
		strings.Contains(ajs, `title: (name) => "Use your avatar " + name + "?"`)
	return r.check("your avatar wording", present == len(newWords) && labels == len(keys) && labels >= 9 && left == 0 && kept && strings.Contains(ajs, "applyWords();\nwire();"),
		"%d of %d new strings in one place, %d page labels filled from it, %d old strings left, the kept ones kept", present, len(newWords), labels, left)
}

// body is the text of a JavaScript block from its first line to its
// closing line ("}" or "});" at the first line's own indent, as in
// welcome.js, which sits inside one function since the v0.21.1 fix), or ""
// when it is not there.
func body(src, start string) string {
	i := strings.Index(src, start)
	if i < 0 {
		return ""
	}
	indent := src[strings.LastIndex(src[:i], "\n")+1 : i]
	if strings.TrimLeft(indent, " ") != "" {
		indent = ""
	}
	rest := src[i:]
	j := strings.Index(rest, "\n"+indent+"}\n")
	if k := strings.Index(rest, "\n"+indent+"});\n"); k >= 0 && (j < 0 || k < j) {
		j = k
	}
	if j < 0 {
		return ""
	}
	return rest[:j]
}
