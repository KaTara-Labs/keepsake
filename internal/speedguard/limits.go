package speedguard

import "time"

// stuck is a limit for the small history that only something badly wrong
// reaches: each takes a fraction of a second, and a busy computer running
// the tests may well need ten times as long.
const stuck = 20 * time.Second

// SmallLimits are the limits for Small, whose index has about 13,200 pages.
//
// Each is about twice what it took when it was set, which is the number
// beside it. That leaves room for a new column or a better list, and none
// for going through the whole index: reading every line once is 13,000
// pages or more. Before raising one, find out what grew; if it is worth it,
// say so where you change it, with the numbers for the large history too
// (see CONTRIBUTING.md, Speed rules).
var SmallLimits = map[string]Limit{
	// Settling the dates like 03/04/2026 is most of it. 25,000 before 1.2.8.
	"Check when Keepsake opens": {Pages: 8_500, Took: stuck}, // 4,215
	"Check, nothing new":        {Pages: 250, Took: stuck},   // 110
	// Looks up each line of both logs, this once (see update's checked.go).
	"Check, two long logs changed for the first time": {Pages: 18_000, Took: stuck}, // 9,193
	"Check, 7 new lines in the two longest logs":      {Pages: 1_200, Took: stuck},  // 562
	"Check, a new line with a link to a person":       {Pages: 1_400, Took: stuck},  // 684
	"Check, a new line dated day first":               {Pages: 9_500, Took: stuck},  // 4,728

	"Status line, first time":      {Pages: 600, Took: stuck},               // 295
	"Status line, after new lines": {Pages: 600, Took: stuck},               // 295
	"Lists, first time":            {Pages: 600, Took: stuck},               // 295
	"Lists, after new lines":       {Pages: 600, Took: stuck},               // 295
	"Lists, again":                 {Pages: 20, Allocs: 2_000, Took: stuck}, // 0, and 78 allocations

	"Profile, first time":             {Pages: 1_300, Took: stuck},              // 632
	"Profile, after new lines":        {Pages: 250, Took: stuck},                // 81
	"Calendar month, first time":      {Pages: 1_900, Took: stuck},              // 944
	"Calendar month, after new lines": {Pages: 2_200, Took: stuck},              // 1,073
	"Calendar month, again":           {Pages: 20, Allocs: 20_000, Took: stuck}, // 0, and 5,000 allocations

	// The names are worked out at the first letter. After that a letter is
	// looked up in memory, where only the allocations show what it costs.
	"Find a name, the first letter": {Pages: 4_800, Allocs: 300_000, Took: stuck}, // 2,380, and 97,000 allocations
	"Find a name, each next letter": {Pages: 20, Allocs: 2_000, Took: stuck},      // 0, and 95 allocations

	// Looked up among the rows the lists have in memory (1.2.9).
	"A name clicked, first time":      {Pages: 20, Allocs: 150_000, Took: stuck}, // 0, and 62,000 allocations
	"A name clicked, after new lines": {Pages: 20, Allocs: 150_000, Took: stuck}, // the same
	"A name clicked, again":           {Pages: 20, Allocs: 2_000, Took: stuck},   // 0, and 115 allocations
	// Goes back from the newest line until it has a page of them.
	"Search for what somebody said": {Pages: 7_500, Took: stuck}, // 3,710
	// The same as from: with the friend's account: one person's lines are
	// further apart than those of everybody with one display name.
	"Search by a name you gave a friend": {Pages: 31_000, Took: stuck}, // 15,173

	// Goes with the lines of that chat, 5,271 here.
	"Open the biggest chat": {Pages: 22_000, Took: stuck}, // 11,026
}

// FullLimits are the limits for madeup.Big: 7.7 million lines, 11,000 chats
// and an index of 1,182,000 pages (4.8 GB). The pages are about twice what
// they were when set, the time five to ten times what a fast Mac took with
// the index not yet in memory: a slow computer may go over the time alone.
var FullLimits = map[string]Limit{
	// Nearly all of it is the dates like 03/04/2026 that no log file and no
	// avatar folder settles: for each avatar it looks for dated lines from
	// the beginning of the index. 31,036,000 pages before 1.2.8.
	"Check when Keepsake opens": {Pages: 800_000, Took: time.Minute},   // 390,600, 10 s
	"Check, nothing new":        {Pages: 6_500, Took: 2 * time.Second}, // 3,100, 80 ms
	// A first look at both logs is 900,000 pages and 2 s.
	"Check, two long logs changed for the first time": {Pages: 1_800_000, Took: 20 * time.Second}, // up to 900,000, 2 s
	"Check, 7 new lines in the two longest logs":      {Pages: 9_000, Took: 4 * time.Second},      // 4,400, 420 ms
	"Check, a new line with a link to a person":       {Pages: 12_000, Took: 3 * time.Second},     // 5,700, 220 ms; 7,778,000 before 1.2.8
	"Check, a new line dated day first":               {Pages: 800_000, Took: 30 * time.Second},   // 389,600, 3 s; 23,645,000 before 1.2.8

	"Status line, first time":      {Pages: 4_200, Took: time.Second},                 // 2,069, 20 ms
	"Status line, after new lines": {Pages: 4_200, Took: time.Second},                 // 2,069, 11 ms
	"Lists, first time":            {Pages: 4_200, Took: 2 * time.Second},             // 2,069, 165 ms
	"Lists, after new lines":       {Pages: 4_200, Took: 2 * time.Second},             // 2,069, 125 ms
	"Lists, again":                 {Pages: 20, Allocs: 2_000, Took: time.Second / 5}, // 0, and 77 allocations

	"Profile, first time":             {Pages: 60_000, Took: 15 * time.Second},         // 30,060, 1.8 s
	"Profile, after new lines":        {Pages: 900, Took: time.Second},                 // 422, 11 ms
	"Calendar month, first time":      {Pages: 210_000, Took: 15 * time.Second},        // 104,700, 1.8 s
	"Calendar month, after new lines": {Pages: 210_000, Took: 3 * time.Second},         // 104,900, 236 ms
	"Calendar month, again":           {Pages: 20, Allocs: 150_000, Took: time.Second}, // 0, and 50,500 allocations

	"Find a name, the first letter": {Pages: 55_000, Allocs: 2_000_000, Took: time.Second}, // 27,200, and 975,000 allocations; 87 ms
	"Find a name, each next letter": {Pages: 20, Allocs: 2_000, Took: time.Second / 5},     // 0, and 106 allocations

	"A name clicked, first time":      {Pages: 20, Allocs: 1_500_000, Took: time.Second}, // 0, and 638,000 allocations; 42 ms
	"A name clicked, after new lines": {Pages: 20, Allocs: 1_500_000, Took: time.Second}, // the same
	"A name clicked, again":           {Pages: 20, Allocs: 2_000, Took: time.Second / 5}, // 0, and 118 allocations
	"Search for what somebody said":   {Pages: 650_000, Took: 2 * time.Second},           // 321,700, 124 ms; 423,100 before 1.2.9
	// As long as from: with that friend's account, before and after 1.2.10:
	// one person's newest lines are far apart. Two ways of looking race each
	// other, and the pages are those of both until one is done.
	"Search by a name you gave a friend": {Pages: 8_000_000, Took: 10 * time.Second}, // 620,000 to 4,069,000, 1.3 s

	// Goes with the lines of that chat, 391,700 here.
	"Open the biggest chat": {Pages: 1_500_000, Took: 10 * time.Second}, // 727,500, 1 s
}
