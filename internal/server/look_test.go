package server

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keepsake/internal/brand"
)

// TestGlassContrast (v0.22.0): every look draws its panels as translucent
// glass on a page with two soft glows, so text is measured where it really
// sits: on the glass laid over the plain page and over the middle of each
// glow (the strongest colour each can put under it), and on a picked row
// (its faint --pick-bg over that glass). Text at least 4.5:1. The
// header and the footer are measured on their bar over the same three.
func TestGlassContrast(t *testing.T) {
	css := page(t, "app.css")
	for _, l := range looks {
		v := lookVars(t, css, l.from)
		for _, k := range []string{"glass", "glow", "glow2", "head-bg", "pick-bg"} {
			if v[k] == "" {
				t.Fatalf("%s does not set --%s", l.name, k)
			}
		}
		bg := rgb(t, v["bg"], [3]float64{})
		unders := map[string][3]float64{"the page": bg, "the top-left glow": rgb(t, v["glow"], bg), "the right glow": rgb(t, v["glow2"], bg)}
		for where, under := range unders {
			glass := rgb(t, v["glass"], under)
			picked := rgb(t, v["pick-bg"], glass)
			bar := rgb(t, v["head-bg"], under)
			for _, c := range []struct {
				what, fg string
				on       [3]float64
			}{
				{"text on glass", "text", glass}, {"headings on glass", "cream", glass}, {"muted text on glass", "muted", glass},
				{"links and labels on glass", "rose", glass}, {"warnings on glass", "attn", glass},
				{"text on a picked row", "text", picked}, {"names on a picked row", "cream", picked}, {"muted text on a picked row", "muted", picked},
				{"links on a picked row", "rose", picked},
				{"header and footer words", "muted", bar}, {"the wordmark's company line", "rose", bar}, {"the footer's name", "cream", bar},
			} {
				r := contrast(rgb(t, v[c.fg], c.on), c.on)
				if r < 4.5 {
					t.Errorf("%s: %s over %s is %.2f:1, want at least 4.5:1", l.name, c.what, where, r)
				}
			}
		}
	}
	// Panels are glass with a hairline edge and no heavy shadow.
	for _, rule := range []string{".card-box {", ".pane {", ".people-box {", ".cal-card {", ".job {"} {
		r := between(t, css, rule, "}")
		if !strings.Contains(r, "var(--glass)") || !strings.Contains(r, "var(--card-line)") || strings.Contains(r, "box-shadow") {
			t.Errorf("%s is not a glass panel on a hairline", rule)
		}
	}
	if strings.Contains(between(t, css, ".welcome-card {", "}"), "box-shadow") {
		t.Error("the Welcome card still floats on a shadow")
	}
}

// TestFlatLists (v0.22.0): result rows, friends, Settings' lists and
// Change History sit flat on their panel with a divider between rows;
// only the picked row has a ring and a glow.
func TestFlatLists(t *testing.T) {
	css := page(t, "app.css")
	card := between(t, css, ".card {", "}")
	if !strings.Contains(card, "border: 0; background: transparent;") {
		t.Error("a result row still has a card round it")
	}
	if !strings.Contains(css, ".card + .card::before, .person-row + .person-row::before {") {
		t.Error("result rows and friends have no divider")
	}
	picked := between(t, css, `.card[aria-current="true"], .person[aria-pressed="true"] {`, "}")
	if !strings.Contains(picked, "background: var(--pick-bg);") || !strings.Contains(picked, "inset 0 0 0 1px") || !strings.Contains(picked, "0 0 24px") {
		t.Error("the picked row does not glow")
	}
	for _, rule := range []string{".place-list li {", ".inbox-entry {", ".person {"} {
		r := between(t, css, rule, "}")
		if strings.Contains(r, "border: 1px solid") || strings.Contains(r, "1px solid transparent") {
			t.Errorf("%s still draws a card round each row", rule)
		}
	}
}

// TestWatermarkContrast (v0.22.0): the empty panels' faint seal sits
// under text, so the words are measured over its lightest and its darkest
// pixel, laid at the watermark's .11 over the glass on the page and on
// each glow, in every look. The brand folder built in (placeholder or
// official) is the one measured.
func TestWatermarkContrast(t *testing.T) {
	css := page(t, "app.css")
	mark := between(t, css, ".pane-mark, .empty-art {", "}")
	// The words over it never use the muted grey.
	for _, rule := range []string{".pane-empty-words .muted {", ".empty .muted {", ".tr-empty {"} {
		if !strings.Contains(between(t, css, rule, "}"), "color: var(--text);") {
			t.Errorf("%s is not drawn in the body text colour", rule)
		}
	}
	if !strings.Contains(css, ".pane-empty-words .eyebrow { color: var(--accent-ink); }") {
		t.Error("the watermark's eyebrow is not in the accent ink")
	}
	for _, want := range []string{"position: absolute; inset: 0; width: 100%; height: 100%;", "padding: 6%; box-sizing: border-box;", "object-fit: contain;", "opacity: .11;", "pointer-events: none;"} {
		if !strings.Contains(mark, want) {
			t.Errorf("the watermark rule lacks %q", want)
		}
	}
	f, err := brand.Files().Open(brand.Art)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	// The lightest and darkest pixel that is mostly solid.
	light, dark := [3]float64{}, [3]float64{1, 1, 1}
	lum := func(c [3]float64) float64 { return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2] }
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := img.At(x, y).RGBA()
			if a < 0xc000 {
				continue
			}
			c := [3]float64{float64(r) / float64(a), float64(g) / float64(a), float64(bl) / float64(a)}
			if lum(c) > lum(light) {
				light = c
			}
			if lum(c) < lum(dark) {
				dark = c
			}
		}
	}
	over := func(c, under [3]float64, a float64) [3]float64 {
		var out [3]float64
		for i := range out {
			out[i] = c[i]*a + under[i]*(1-a)
		}
		return out
	}
	for _, l := range looks {
		v := lookVars(t, css, l.from)
		bg := rgb(t, v["bg"], [3]float64{})
		for _, under := range [][3]float64{bg, rgb(t, v["glow"], bg), rgb(t, v["glow2"], bg)} {
			glass := rgb(t, v["glass"], under)
			for name, px := range map[string][3]float64{"lightest": light, "darkest": dark} {
				on := over(px, glass, .11)
				for _, fg := range []string{"cream", "text", "accent-ink"} {
					if r := contrast(rgb(t, v[fg], on), on); r < 4.5 {
						t.Errorf("%s: --%s over the seal's %s part is %.2f:1, want at least 4.5:1", l.name, fg, name, r)
					}
				}
			}
		}
	}
}

// TestGrimlinSteps (v0.22.0): the grimlins' lines in app.js hang on the
// jobs' step names, labels and counts, so every one they use must still be
// what the job code reports, with the count each line says: files found
// (finding), files of a total (reading, importing, copying, merging) and
// lines filed (indexing, "Building the search index").
func TestGrimlinSteps(t *testing.T) {
	src := func(name string) string {
		b, err := os.ReadFile(filepath.Join("..", "app", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	app, imports, safety, tidy := src("app.go"), src("imports.go"), src("safety.go"), src("tidy.go")
	for _, c := range []struct{ file, src, want string }{
		{"app.go", app, `stepFinding  = "finding"`},
		{"app.go", app, `stepReading  = "reading"`},
		{"app.go", app, `stepIndexing = "indexing"`},
		{"app.go", app, `t.Step(2, stepFinding, "Finding your chat files", "files", 0)`},
		{"app.go", app, `t.Step(3, stepReading, "Reading chats", "files", int64(p.Total))`},
		{"app.go", app, `t.Step(step, stepIndexing, "Building the search index", "lines", 0)`},
		{"app.go", app, `a.job = "rebuild"`},
		{"imports.go", imports, `t.Step(step, "importing", "Reading the chosen folder and adding the new lines", "files", int64(p.FilesTotal))`},
		{"safety.go", safety, `t.Step(2, "copying", "Copying and checking new files", "files", int64(total))`},
		{"tidy.go", tidy, `t.Step(step, "merging", "Merging small archive files", "files", int64(p.FilesTotal))`},
	} {
		if !strings.Contains(c.src, c.want) {
			t.Errorf("%s no longer has %s, which a grimlins line relies on", c.file, c.want)
		}
	}
	// The labels that rename the index step while it saves or counts are
	// not "Building…", so the filing line is quiet then.
	for _, l := range []string{`t.Label("Saving the search index")`, `t.Label("Counting talking days for Show profile")`} {
		if !strings.Contains(app, l) || strings.HasPrefix(strings.Trim(strings.TrimPrefix(l, "t.Label("), `")`), "Building the search index") {
			t.Errorf("app.go's %s changed", l)
		}
	}
	js := page(t, "app.js")
	g := between(t, js, "function grimlinLine(p) {", "\n}\n")
	for _, step := range []string{"finding", "reading", "indexing", "importing", "copying", "merging"} {
		if !strings.Contains(g, `case "`+step+`":`) {
			t.Errorf("grimlinLine has no %s", step)
		}
	}
}

// TestMineContrast (v0.24.1): the accent the user's own names, their bar
// and the Checking for new chats line's first words use, and that line's
// body text, are at least 4.5:1 where they sit in every look: on glass
// over the plain page and each glow, on a picked row, on the match's
// row, on a panel and a raised panel (the nearby chat window). The accent
// is never the look's pink or a yellow.
func TestMineContrast(t *testing.T) {
	css := page(t, "app.css")
	for _, l := range looks {
		v := lookVars(t, css, l.from)
		bg := rgb(t, v["bg"], [3]float64{})
		var unders []struct {
			where string
			c     [3]float64
		}
		for _, u := range []struct{ where, k string }{{"the page", ""}, {"the top-left glow", "glow"}, {"the right glow", "glow2"}} {
			under := bg
			if u.k != "" {
				under = rgb(t, v[u.k], bg)
			}
			glass := rgb(t, v["glass"], under)
			unders = append(unders, struct {
				where string
				c     [3]float64
			}{"glass over " + u.where, glass}, struct {
				where string
				c     [3]float64
			}{"a picked row over " + u.where, rgb(t, v["pick-bg"], glass)})
		}
		for _, k := range []string{"bg2", "panel", "panel-hi", "hit-row"} {
			unders = append(unders, struct {
				where string
				c     [3]float64
			}{"--" + k, rgb(t, v[k], bg)})
		}
		accent := rgb(t, v["accent-ink"], bg)
		for _, u := range unders {
			for _, c := range []struct{ what, fg string }{{"the accent", "accent-ink"}, {"body text", "text"}} {
				if r := contrast(rgb(t, v[c.fg], u.c), u.c); r < 4.5 {
					t.Errorf("%s: %s on %s is %.2f:1", l.name, c.what, u.where, r)
				}
			}
		}
		if strings.EqualFold(v["accent-ink"], v["pink"]) || strings.EqualFold(v["accent-ink"], v["attn"]) || yellowish(accent[0], accent[1], accent[2]) {
			t.Errorf("%s: the accent %s is pink or yellow", l.name, v["accent-ink"])
		}
	}
	for _, rule := range []string{".card-who.mine {", ".row .who.mine {", ".row.mine {", ".msg.mine .msg-main {", ".nc-line.mine {", ".auto-lead {"} {
		if !strings.Contains(between(t, css, rule, "}"), "var(--accent-ink)") {
			t.Errorf("%s does not use the accent", rule)
		}
	}
}
