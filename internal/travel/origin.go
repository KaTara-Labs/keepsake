package travel

import (
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Nearby chat holds a system line from "Second Life" when a teleport
// ends: "Teleport completed from <link to where the hop started>". It is
// the hop's origin; teleport_history.txt only has where it ended. Both
// are tied together by time, carefully (see MatchOrigins).

// OriginSpeaker is the speaker of the line.
const OriginSpeaker = "Second Life"

// OriginPrefix starts the line's text.
const OriginPrefix = "Teleport completed from "

var originLink = regexp.MustCompile(`^Teleport completed from\s+<?(https?://[^\s<>]+)>?`)

// Origin is where a hop started.
type Origin struct {
	Region string `json:"region"`
	Pos    [3]int `json:"pos,omitempty"`
	HasPos bool   `json:"hasPos,omitempty"`
}

// ParseOrigin reads a "Teleport completed from <link>" line's text. The
// region's name in the link is percent-encoded; it is decoded here.
func ParseOrigin(text string) (Origin, bool) {
	m := originLink.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return Origin{}, false
	}
	u, err := url.Parse(m[1])
	if err != nil {
		return Origin{}, false
	}
	path := u.EscapedPath()
	i := strings.Index(path, "/secondlife/")
	if i < 0 {
		return Origin{}, false
	}
	parts := strings.Split(strings.Trim(path[i+len("/secondlife/"):], "/"), "/")
	region, err := url.PathUnescape(parts[0])
	if err != nil {
		region = parts[0]
	}
	region = cleanTitle(strings.ReplaceAll(region, "+", " "))
	if region == "" {
		return Origin{}, false
	}
	o := Origin{Region: region}
	if len(parts) >= 3 {
		ok := true
		for k := 0; k < 3 && k+1 < len(parts); k++ {
			f, err := strconv.ParseFloat(parts[k+1], 64)
			if err != nil {
				ok = false
				break
			}
			o.Pos[k] = int(f)
		}
		o.HasPos = ok
		if !ok {
			o.Pos = [3]int{}
		}
	}
	return o, true
}

// OriginLine is one "Teleport completed from" line of nearby chat, with
// its time as the log wrote it: the computer's local wall-clock time,
// to the minute or to the second.
type OriginLine struct {
	Day    string // "YYYY-MM-DD"
	Time   string // "HH:MM" or "HH:MM:SS"
	Origin Origin
}

// Slack is how far apart a chat line and an arrival may be and still be
// the same hop. The viewer writes both as the teleport ends; the chat log
// keeps only the minute when seconds are off.
const Slack = 90 * time.Second

// instants are the moments a local wall-clock time can mean: one, or two
// in the hour the clocks go back, or none in the hour they jump forward
// (no such time happened; no match is made for it). minute is true when
// the time has no seconds.
func instants(day, clock string, loc *time.Location) (out []time.Time, minute bool) {
	layout := "2006-01-02 15:04:05"
	if len(clock) == 5 {
		layout, minute = "2006-01-02 15:04", true
	}
	t, err := time.ParseInLocation(layout, day+" "+clock, loc)
	if err != nil {
		return nil, minute
	}
	wall := day + " " + clock
	for _, d := range []time.Duration{-time.Hour, 0, time.Hour} {
		c := t.Add(d)
		if c.In(loc).Format(layout) == wall {
			out = append(out, c)
		}
	}
	return out, minute
}

// MatchOrigins ties chat origin lines to arrivals (one avatar's visits,
// oldest first). A line matches an arrival when the arrival falls inside
// the line's minute (or second), give or take Slack, for some meaning of
// the line's local time (both, in the hour the clocks go back). A line
// that could be more than one arrival, or an arrival two lines could be,
// is left without: nothing is ever guessed. The result maps a visit's
// index to its origin.
func MatchOrigins(visits []Visit, lines []OriginLine, loc *time.Location) map[int]Origin {
	if loc == nil {
		loc = time.Local
	}
	claims := map[int][]int{} // visit index -> line indexes
	for li, l := range lines {
		ts, minute := instants(l.Day, l.Time, loc)
		cands := map[int]bool{}
		for _, t := range ts {
			lo, hi := t.Add(-Slack), t.Add(Slack)
			if minute {
				hi = hi.Add(time.Minute)
			}
			for vi := sort.Search(len(visits), func(i int) bool { return !visits[i].At.Before(lo) }); vi < len(visits) && !visits[vi].At.After(hi); vi++ {
				cands[vi] = true
			}
		}
		if len(cands) != 1 {
			continue
		}
		for vi := range cands {
			claims[vi] = append(claims[vi], li)
		}
	}
	out := map[int]Origin{}
	for vi, ls := range claims {
		if len(ls) == 1 {
			out[vi] = lines[ls[0]].Origin
		}
	}
	return out
}
