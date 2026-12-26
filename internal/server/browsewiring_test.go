package server

import (
	"reflect"
	"testing"
)

// Every Browse… button in the page as it ships has a click binding.
func TestBrowseWiringShipped(t *testing.T) {
	n, unwired := BrowseWiring(page(t, "index.html"), page(t, "settings.js"))
	if n < 4 || len(unwired) > 0 {
		t.Fatalf("%d Browse buttons, not wired: %v", n, unwired)
	}
}

// The check finds bindings by attribute, by container and by id, and
// fails on v0.20.0's shape: the Import chats button with no binding.
func TestBrowseWiring(t *testing.T) {
	page := `<div id="logs-add"><div><button data-browse="log-path">Browse…</button></div></div>
<button data-browse="firestorm-path">Browse…</button>
<div id="other"><button id="b-pick" data-browse="backup-path">Browse…</button></div>
<dialog id="import"><button type="button" data-browse="import-path">Browse…</button></dialog>`
	js := `  for (const b of document.querySelectorAll("#logs-add [data-browse]")) b.addEventListener("click", () => browse(b.dataset.browse));
  for (const b of document.querySelectorAll('[data-browse="firestorm-path"]')) b.addEventListener("click", () => browse("firestorm-path"));
  $("b-pick").addEventListener("click", () => browse("backup-path"));
  for (const b of document.querySelectorAll('[data-browse="import-path"]')) b.addEventListener("focus", () => {});`
	n, unwired := BrowseWiring(page, js)
	if n != 4 || !reflect.DeepEqual(unwired, []string{"import-path"}) {
		t.Fatalf("got %d %v", n, unwired)
	}
	// A button after the container's end is not inside it.
	n, unwired = BrowseWiring(`<div id="logs-add"></div><button data-browse="log-path">`, js)
	if n != 1 || len(unwired) != 1 {
		t.Fatalf("outside the box: %d %v", n, unwired)
	}
	js += "\n  for (const b of document.querySelectorAll('[data-browse=\"import-path\"]')) b.addEventListener(\"click\", () => browse(\"import-path\"));"
	if _, unwired = BrowseWiring(page, js); len(unwired) != 0 {
		t.Fatalf("after the fix: %v", unwired)
	}
}
