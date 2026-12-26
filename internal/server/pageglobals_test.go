package server

import (
	"reflect"
	"strings"
	"testing"
)

// No top-level name is declared in two of the page's scripts as they ship
// (v0.21.1: welcome.js's renderPlaces and checkArchive replaced Settings'
// own).
func TestGlobalClashesShipped(t *testing.T) {
	scripts := map[string]string{}
	for _, f := range PageScripts {
		scripts[f] = page(t, f)
	}
	if c := GlobalClashes(scripts); len(c) > 0 {
		t.Fatalf("names declared in more than one page script: %v", c)
	}
	// welcome.js keeps its names to itself: everything is inside one
	// function, and only openWelcome and welcomePicked go out, by window.
	w := scripts["welcome.js"]
	if !strings.Contains(w, "\n(() => {\n  \"use strict\";\n") || !strings.HasSuffix(w, "\n})();\n") ||
		!strings.Contains(w, "window.openWelcome = openWelcome;") || !strings.Contains(w, "window.welcomePicked = welcomePicked;") {
		t.Fatal("welcome.js is not inside one function, or does not share openWelcome and welcomePicked")
	}
	if !strings.Contains(page(t, "index.html"), `<script src="/welcome.js" defer></script>`) {
		t.Fatal("index.html does not load welcome.js")
	}
}

// The check finds v0.21.1's shape (the same function in settings.js and
// welcome.js), counts a name once per file, and ignores names inside a
// function (indented) or in the middle of a line.
func TestGlobalClashes(t *testing.T) {
	scripts := map[string]string{
		"settings.js": "function renderPlaces(v) {\n  const x = 1;\n}\nasync function checkArchive() {}\nconst set = {};\nfunction renderPlaces2() {}\n",
		"welcome.js":  "function renderPlaces() {\n}\nasync function checkArchive(path) {}\nfunction renderPlaces() {}\n  const set = 2;\nfoo(); function inline() {}\n",
		"app.js":      "let inline = 1;\nclass Box {}\n",
		"travel.js":   "var Box = 2;\n",
	}
	want := []string{"Box (app.js, travel.js)", "checkArchive (settings.js, welcome.js)", "renderPlaces (settings.js, welcome.js)"}
	if got := GlobalClashes(scripts); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// Inside one function, as welcome.js is now: no clash.
	scripts["welcome.js"] = "(() => {\n  function renderPlaces() {}\n  async function checkArchive(path) {}\n})();\n"
	if got := GlobalClashes(scripts); !reflect.DeepEqual(got, []string{"Box (app.js, travel.js)"}) {
		t.Fatalf("inside one function: %v", got)
	}
}
