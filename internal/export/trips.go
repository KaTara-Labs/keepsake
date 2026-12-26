package export

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Trips (v0.19.0): the Travel tab's list as a file, through the same
// Export window and Save picker as chats. Places are not names, so
// Initials only leaves them as they are; it changes the avatar's name and
// the people a trip was with, and those names inside notes. Everything is
// written as text: escaped for Markdown and HTML, guarded in CSV. A map
// link is written as plain text, never as a link a click would follow.

// Trip is one trip to write.
type Trip struct {
	Day      string // local, "YYYY-MM-DD"
	Time     string // local, "HH:MM"
	Avatar   string
	Name     string // the user's own name for it
	Parcel   string
	Region   string
	Position string // "128, 64, 22"
	From     string // where the hop started, "" if not known
	Stay     string // "about 25 min", "" if not known
	Tags     []string
	With     []string
	Guessed  []string // v0.19.1: people the logs guess were there ("guessing using logs")
	Notes    string
	Pinned   bool
	Pictures int
	Link     string
}

// TripOptions say how to write a trip list.
type TripOptions struct {
	Format  string
	Product string
	Version string
	Title   string
	What    string // which trips, in words
	Today   string
	Look    string
	Names   *Names // Initials only
	Avatars bool   // more than one avatar: say whose each trip is
}

// WriteTrips writes the trips, oldest first as given.
func WriteTrips(w io.Writer, o TripOptions, trips []Trip) error {
	if !Valid(o.Format) {
		return errors.New("unknown export format")
	}
	x := &tripWriter{o: o, w: bufio.NewWriterSize(w, 64<<10)}
	switch o.Format {
	case Markdown:
		x.md(trips)
	case CSV:
		if err := x.csv(trips); err != nil {
			return err
		}
	case HTML:
		x.html(trips)
	}
	return x.w.Flush()
}

type tripWriter struct {
	o TripOptions
	w *bufio.Writer
}

func (x *tripWriter) name(s string) string {
	if x.o.Names != nil {
		return x.o.Names.Name(s)
	}
	return s
}

func (x *tripWriter) text(s string) string {
	if x.o.Names != nil {
		return x.o.Names.Text(s)
	}
	return s
}

func (x *tripWriter) people(t Trip) string { return x.names(t.With) }

func (x *tripWriter) names(list []string) string {
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = x.name(p)
	}
	return strings.Join(out, ", ")
}

// GuessLabel marks people Keepsake guessed, in every export.
const GuessLabel = "guessing using logs"

func place(t Trip) string {
	switch {
	case t.Parcel != "" && t.Region != "":
		return t.Parcel + ", " + t.Region
	case t.Region != "":
		return t.Region
	case t.Parcel != "":
		return t.Parcel
	}
	return "Place unknown"
}

func (o TripOptions) foot() string {
	return "Exported by " + o.Product + " " + o.Version + " on " + o.Today + "."
}

func tripRange(trips []Trip) string {
	if len(trips) == 0 {
		return "No trips"
	}
	first, last := trips[0].Day, trips[len(trips)-1].Day
	if first == last {
		return first
	}
	return first + " to " + last
}

// ---------- Markdown ----------

func (x *tripWriter) md(trips []Trip) {
	o := x.o
	fmt.Fprintf(x.w, "# %s\n\n%s · %s · %s\n\n", mdEscape(o.Title), mdEscape(o.What), mdEscape(tripRange(trips)), mdEscape(plural(len(trips), "trip")))
	x.w.WriteString("Times are this computer's local time. Stays are approximate.\n")
	day := ""
	for _, t := range trips {
		if t.Day != day {
			fmt.Fprintf(x.w, "\n## %s\n\n", mdEscape(dayWords(t.Day)))
			day = t.Day
		}
		x.w.WriteString("- ")
		if t.Pinned {
			x.w.WriteString("★ ")
		}
		fmt.Fprintf(x.w, "**%s** ", mdEscape(timeWords(t.Time)))
		if t.Name != "" {
			fmt.Fprintf(x.w, "%s: ", mdEscape(x.text(t.Name)))
		}
		x.w.WriteString(mdEscape(place(t)))
		var bits []string
		if x.o.Avatars && t.Avatar != "" {
			bits = append(bits, "avatar "+mdEscape(x.name(t.Avatar)))
		}
		if t.Position != "" {
			bits = append(bits, "at "+mdEscape(t.Position))
		}
		if t.From != "" {
			bits = append(bits, "from "+mdEscape(t.From))
		}
		if t.Stay != "" {
			bits = append(bits, mdEscape(t.Stay))
		}
		if len(bits) > 0 {
			x.w.WriteString(" *(" + strings.Join(bits, ", ") + ")*")
		}
		x.w.WriteString("\n")
		if len(t.With) > 0 {
			fmt.Fprintf(x.w, "  - With: %s\n", mdEscape(x.people(t)))
		}
		if len(t.Guessed) > 0 {
			fmt.Fprintf(x.w, "  - Maybe with (%s): %s\n", GuessLabel, mdEscape(x.names(t.Guessed)))
		}
		if len(t.Tags) > 0 {
			fmt.Fprintf(x.w, "  - Tags: %s\n", mdEscape(strings.Join(t.Tags, ", ")))
		}
		if t.Notes != "" {
			fmt.Fprintf(x.w, "  - Notes: %s\n", mdEscape(x.text(t.Notes)))
		}
		if t.Pictures > 0 {
			fmt.Fprintf(x.w, "  - %s in Keepsake\n", mdEscape(plural(t.Pictures, "picture")))
		}
		if t.Link != "" {
			// In a code span, so it is never turned into a link.
			fmt.Fprintf(x.w, "  - Map: `%s`\n", strings.ReplaceAll(t.Link, "`", "%60"))
		}
	}
	fmt.Fprintf(x.w, "\n---\n\n%s\n", mdEscape(o.foot()))
}

// ---------- CSV ----------

func (x *tripWriter) csv(trips []Trip) error {
	x.w.WriteString("\uFEFF")
	c := csv.NewWriter(x.w)
	c.UseCRLF = true
	c.Write([]string{"date", "time", "avatar", "name", "parcel", "region", "position", "from", "stay (approx.)", "with", "maybe with (" + GuessLabel + ")", "tags", "notes", "pinned", "pictures", "map link"})
	for _, t := range trips {
		pinned := ""
		if t.Pinned {
			pinned = "yes"
		}
		rec := []string{t.Day, t.Time, x.name(t.Avatar), x.text(t.Name), t.Parcel, t.Region, t.Position, t.From, t.Stay,
			x.people(t), x.names(t.Guessed), strings.Join(t.Tags, ", "), x.text(t.Notes), pinned, strconv.Itoa(t.Pictures), t.Link}
		for i := range rec {
			rec[i] = CSVCell(rec[i])
		}
		c.Write(rec)
	}
	c.Flush()
	return c.Error()
}

// ---------- printable HTML ----------

const tripStyle = `
.trip { margin: 0 0 10px; padding-left: 4.2em; text-indent: -4.2em; break-inside: avoid; page-break-inside: avoid; }
.trip .detail { display: block; text-indent: 0; margin-top: 2px; }
.trip code { font-family: Consolas, Menlo, monospace; font-size: 12px; word-break: break-all; }
.pin { font-weight: bold; }
`

func (x *tripWriter) html(trips []Trip) {
	o := x.o
	x.w.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	x.w.WriteString("<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; style-src 'unsafe-inline'\">\n")
	x.w.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	fmt.Fprintf(x.w, "<title>%s</title>\n<style>%s%s%s</style>\n</head>\n<body>\n", esc(o.Title), htmlStyle, tripStyle, lookStyle(o.Look))
	fmt.Fprintf(x.w, "<header>\n<h1>%s</h1>\n<p class=\"meta\">%s · %s · %s</p>\n<p class=\"meta\">Times are this computer's local time. Stays are approximate.</p>\n</header>\n<main>\n",
		esc(o.Title), esc(o.What), esc(tripRange(trips)), esc(plural(len(trips), "trip")))
	day := ""
	for _, t := range trips {
		if t.Day != day {
			if day != "" {
				x.w.WriteString("</section>\n")
			}
			fmt.Fprintf(x.w, "<section class=\"day\">\n<h2>%s</h2>\n", esc(dayWords(t.Day)))
			day = t.Day
		}
		x.w.WriteString("<p class=\"trip\">")
		if t.Pinned {
			x.w.WriteString("<span class=\"pin\">★ </span>")
		}
		fmt.Fprintf(x.w, "<span class=\"t\">%s</span> ", esc(timeWords(t.Time)))
		if t.Name != "" {
			fmt.Fprintf(x.w, "<span class=\"who\">%s:</span> ", esc(x.text(t.Name)))
		}
		x.w.WriteString(esc(place(t)))
		var bits []string
		if x.o.Avatars && t.Avatar != "" {
			bits = append(bits, "avatar "+x.name(t.Avatar))
		}
		if t.Position != "" {
			bits = append(bits, "at "+t.Position)
		}
		if t.From != "" {
			bits = append(bits, "from "+t.From)
		}
		if t.Stay != "" {
			bits = append(bits, t.Stay)
		}
		if len(bits) > 0 {
			fmt.Fprintf(x.w, " <span class=\"src\">(%s)</span>", esc(strings.Join(bits, ", ")))
		}
		detail := func(label, v string) {
			if v != "" {
				fmt.Fprintf(x.w, "<span class=\"detail\"><b>%s:</b> %s</span>", esc(label), strings.ReplaceAll(esc(v), "\n", "<br>"))
			}
		}
		detail("With", x.people(t))
		detail("Maybe with ("+GuessLabel+")", x.names(t.Guessed))
		detail("Tags", strings.Join(t.Tags, ", "))
		detail("Notes", x.text(t.Notes))
		if t.Pictures > 0 {
			detail("Pictures", plural(t.Pictures, "picture")+" in Keepsake")
		}
		if t.Link != "" {
			fmt.Fprintf(x.w, "<span class=\"detail\"><b>Map:</b> <code>%s</code></span>", esc(t.Link))
		}
		x.w.WriteString("</p>\n")
	}
	if day != "" {
		x.w.WriteString("</section>\n")
	}
	fmt.Fprintf(x.w, "</main>\n<footer><p>%s</p></footer>\n</body>\n</html>\n", esc(o.foot()))
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}
