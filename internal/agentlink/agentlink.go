// Package agentlink reads the links Second Life writes where the viewer
// showed a person's name: secondlife:///app/agent/<id>/about and the like
// (v0.99.14). Relayed nearby chat and objects' messages hold them, so a log
// names the person only by a number.
//
// Nothing here goes online: a number gets a name only from Second Life's
// own teleport offer lines (see Offer) or from the user.
package agentlink

import (
	"regexp"
	"strings"
)

// Shown for a link whose name is not known: Relayed when the link stands
// where the speaker's name goes, NotSaved anywhere else.
const (
	Relayed  = "Relayed: name not saved"
	NotSaved = "Name not saved"
)

const (
	idPat   = `([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})`
	linkPat = `secondlife://[^/\s]*/app/agent/` + idPat + `/(?:about|inspect|completename|displayname|username)\b`
)

var (
	linkRe = regexp.MustCompile(`(?i)` + linkPat)
	idRe   = regexp.MustCompile(`^` + idPat + `$`)

	// The two lines Second Life writes into a person's IM log about a
	// teleport offer (see travel.ParseOffer). The link has to stand exactly
	// where Second Life puts it, never later in the line, where a typed
	// message or a place's name could hold another.
	sentRe = regexp.MustCompile(`(?i)^(?:a\s+)?teleport\s+offer\s+sent\s+to\s+` + linkPat)
	gotRe  = regexp.MustCompile(`(?i)^` + linkPat + `\s+has\s+offered\s+(?:to\s+teleport\s+you|you\s+a\s+teleport)\b`)
)

// Has reports whether text holds a link that stands for a name.
func Has(text string) bool {
	// Nearly every line has none, so the quick look comes first.
	return strings.Contains(strings.ToLower(text), "/app/agent/") && linkRe.MatchString(text)
}

// ID tidies an agent id: lower case, "" if it is not one.
func ID(s string) string {
	if s = strings.TrimSpace(s); idRe.MatchString(s) {
		return strings.ToLower(s)
	}
	return ""
}

// IDs lists the agents text links to, each once, in the order they appear.
func IDs(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range linkRe.FindAllStringSubmatch(text, -1) {
		if id := strings.ToLower(m[1]); !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// Show is text with each link replaced by the agent's name, and the ids of
// those names has nothing for, each once.
func Show(text string, names map[string]string) (shown string, unknown []string) {
	var b strings.Builder
	at := 0
	seen := map[string]bool{}
	for _, m := range linkRe.FindAllStringSubmatchIndex(text, -1) {
		id := strings.ToLower(text[m[2]:m[3]])
		b.WriteString(text[at:m[0]])
		at = m[1]
		if n := names[id]; n != "" {
			b.WriteString(n)
			continue
		}
		if strings.TrimSpace(text[:m[0]]) == "" && strings.HasPrefix(strings.TrimLeft(text[at:], " \t"), ":") {
			b.WriteString(Relayed)
		} else {
			b.WriteString(NotSaved)
		}
		if !seen[id] {
			seen[id] = true
			unknown = append(unknown, id)
		}
	}
	b.WriteString(text[at:])
	return b.String(), unknown
}

// Offer reads one of Second Life's own teleport offer lines, sent or
// received, and returns the id of the other person: the one whose IM log
// it is. The caller must know the line is Second Life's and in an IM log.
// Only the first line is read, and nothing after the offer's own words.
func Offer(text string) (id string, ok bool) {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	for _, re := range []*regexp.Regexp{sentRe, gotRe} {
		if m := re.FindStringSubmatch(first); m != nil {
			return strings.ToLower(m[1]), true
		}
	}
	return "", false
}
