package debugreport

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Timing is one thing timed a few times.
type Timing struct {
	Name string
	Runs []time.Duration
	Note string // counts only, such as how many lines were found
	// Failed is why it could not be timed, as a kind of problem.
	Failed string
}

// Slow is when an operation counts as slow.
const Slow = time.Second

// Median is the middle run, and Worst the slowest.
func (t Timing) Median() time.Duration {
	if len(t.Runs) == 0 {
		return 0
	}
	r := slices.Sorted(slices.Values(t.Runs))
	return r[(len(r)-1)/2]
}

func (t Timing) Worst() time.Duration {
	if len(t.Runs) == 0 {
		return 0
	}
	return slices.Max(t.Runs)
}

// String is the timing's line in the report.
func (t Timing) String() string {
	if t.Failed != "" {
		return t.Name + ": could not be timed (" + t.Failed + ")"
	}
	s := fmt.Sprintf("%s: median %s, worst %s, %s", t.Name, Ms(t.Median()), Ms(t.Worst()), Count(len(t.Runs), "run", "runs"))
	if t.Note != "" {
		s += " (" + t.Note + ")"
	}
	if t.Median() >= Slow {
		s += "  ** over 1 second **"
	}
	return s
}

// Slowest are the n slowest timings by their median.
func Slowest(all []Timing, n int) []Timing {
	out := slices.DeleteFunc(slices.Clone(all), func(t Timing) bool { return len(t.Runs) == 0 })
	slices.SortStableFunc(out, func(a, b Timing) int { return int(b.Median() - a.Median()) })
	return out[:min(n, len(out))]
}

// Ms is a time in milliseconds.
func Ms(d time.Duration) string {
	if d < 10*time.Millisecond {
		return strconv.FormatFloat(float64(d.Microseconds())/1000, 'f', 1, 64) + " ms"
	}
	return Num(int(d.Milliseconds())) + " ms"
}

// Num is a number with commas: 2,405,713.
func Num(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

// Count is a number and what is counted: "1 chat", "2,104 chats".
func Count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return Num(n) + " " + many
}

// MB is a size in megabytes.
func MB(bytes int64) string { return Num(int((bytes+1<<19)>>20)) + " MB" }
