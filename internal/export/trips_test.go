package export

import (
	"bytes"
	"strings"
	"testing"
)

// Made-up places and people only.
var someTrips = []Trip{
	{Day: "2026-11-02", Time: "18:41", Avatar: "Ivo Lark", Name: "Harbour night", Parcel: "Moss, Fern & Co", Region: "Brindle Cove",
		Position: "128, 64, 22", From: "Old Town", Stay: "about 25 min", Tags: []string{"date night"}, With: []string{"Maple Fairweather"},
		Notes: "=SUM(A1) and <b>bold</b> with Maple Fairweather", Pinned: true, Pictures: 2, Link: "http://maps.secondlife.com/secondlife/Brindle%20Cove/128/64/22"},
	{Day: "2026-11-03", Time: "08:00", Avatar: "Ivo Lark", Region: "Ölmühle", Position: "1, 2, 3", Notes: "+1 for `ticks`"},
}

func writeTrips(t *testing.T, o TripOptions) string {
	t.Helper()
	o.Product, o.Version, o.Title, o.What, o.Today = "Keepsake", "0.0.0", "Travel", "Every trip", "2026-12-05"
	var b bytes.Buffer
	if err := WriteTrips(&b, o, someTrips); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestTripsCSVGuardsFormulas(t *testing.T) {
	s := writeTrips(t, TripOptions{Format: CSV})
	if !strings.HasPrefix(s, "\uFEFFdate,time,") {
		t.Errorf("no BOM and header: %q", s[:20])
	}
	if !strings.Contains(s, "'=SUM(A1)") || !strings.Contains(s, "'+1 for") || strings.Contains(s, ",=SUM") {
		t.Errorf("formulas not guarded:\n%s", s)
	}
	if strings.Count(s, "\r\n") != 3 {
		t.Errorf("want a header and 2 rows:\n%s", s)
	}
}

func TestTripsInitials(t *testing.T) {
	s := writeTrips(t, TripOptions{Format: Markdown, Avatars: true, Names: NewNames([]string{"Ivo Lark", "Maple Fairweather"})})
	if strings.Contains(s, "Maple Fairweather") || strings.Contains(s, "Ivo Lark") {
		t.Errorf("full names left with Initials:\n%s", s)
	}
	if !strings.Contains(s, "Brindle Cove") {
		t.Error("places must stay as they are")
	}
}

func TestTripsHTMLHasNoLinksOrMarkup(t *testing.T) {
	s := writeTrips(t, TripOptions{Format: HTML, Look: "plum"})
	low := strings.ToLower(s)
	if strings.Contains(low, "<a ") || strings.Contains(low, "<script") || strings.Contains(s, "<b>bold") {
		t.Errorf("unsafe HTML:\n%s", s)
	}
	if !strings.Contains(s, "default-src 'none'") || !strings.Contains(s, "<code>http://maps.secondlife.com/") {
		t.Error("no CSP or no plain-text map link")
	}
}

func TestTripsMarkdownLinkIsPlainText(t *testing.T) {
	s := writeTrips(t, TripOptions{Format: Markdown})
	if !strings.Contains(s, "`http://maps.secondlife.com/secondlife/Brindle%20Cove/128/64/22`") {
		t.Errorf("map link not in a code span:\n%s", s)
	}
	if !strings.Contains(s, "★") || !strings.Contains(s, "Ölmühle") {
		t.Error("pin or accents lost")
	}
}
