package selftest

import "strings"

// insertTips is what each Insert button's hint says (v0.99.13).
var insertTips = [][2]string{
	{" AND ", "Lines with both words."},
	{" OR ", "Lines with either word."},
	{" NOT ", "Leave out lines with this word."},
	{"( )", "Group words together."},
	{"&quot;&quot;", "These exact words, not parts of longer ones."},
	{" NEAR ", "Two words within 10 words of each other."},
}

// startOverSteps (v0.99.13) reads the page's own code: Everywhere searches
// with nothing typed, a click on a name clears what was left from before,
// Clear all goes back to the start, and the buttons that had no hint have
// one. What Everywhere finds without words is tested in internal/server.
func (r *run) startOverSteps() bool {
	f := lookFiles()

	has, every := body(f.ajs, "function hasSearch() {"), body(f.ajs, "function setEverywhere(on) {")
	alone := strings.Contains(has, "(state.pick && state.everywhere) ||") && strings.Contains(every, "searchOrClear(false);")
	back := strings.Contains(body(f.ajs, "function setPick(p) {"), "if (state.searched && !hasSearch()) { state.conv = null; clearSearch(); return; }")
	r.check("Everywhere searches at once", alone && back,
		"no words or filters needed: %v; letting go of the name never lists every line: %v", alone, back)

	reset := body(f.ajs, "function resetSearch() {")
	all := strings.Contains(reset, `["q", "ftype", "fsince", "funtil", "fperson", "fregex"]`) && strings.Contains(reset, `$("fhide").checked = false;`) &&
		strings.Contains(reset, "state.everywhere = false;") && !strings.Contains(reset, "state.avatar") && !strings.Contains(reset, "state.pick")
	lists := strings.Contains(f.ajs, "if (quick.on) pickFound(p); else pickRow(p);") &&
		strings.Contains(body(f.ajs, "function pickRow(p) {"), "resetSearch();") && strings.Contains(body(f.ajs, "function pickFound(p) {"), "resetSearch();")
	r.check("clicking a name opens its whole chat", all && lists,
		"words, every filter and Everywhere are cleared, the avatar and the name kept: %v; in every list, and for a name found by typing: %v", all, lists)

	clear, can := body(f.ajs, "function clearAll() {"), body(f.ajs, "function canClear() {")
	start := true
	for _, w := range []string{"resetSearch();", "clearNameFind();", `state.panel = state.listTab = state.lastTab = "friends";`, `state.avatar = "";`, "setPick(null);"} {
		start = start && strings.Contains(clear, w)
	}
	kept := !strings.Contains(clear, "api(") && !strings.Contains(clear, "postJSON(")
	i, j, k := strings.Index(f.page, `id="filters-toggle"`), strings.Index(f.page, `<button type="button" id="clear-all" class="ghost pill small-btn"`), strings.Index(f.page, `<div id="filters" hidden>`)
	beside := i > 0 && i < j && j < k && strings.Contains(between(f.page, `id="clear-all"`, "</button>"), " hidden>Clear all") &&
		strings.Contains(can, "activeFilters() > 0") && strings.Contains(can, "state.searched") && strings.Contains(can, "state.avatar")
	r.check("Clear all goes back to the start", start && kept && beside,
		"words, name, results, filters, avatar and tab: %v; nothing saved is changed: %v; beside Filters, outside what folds, only when needed: %v", start, kept, beside)

	tips := 0
	for _, t := range insertTips {
		if strings.Contains(f.page, `data-insert="`+t[0]+`" data-tip="`+t[1]+`">`) {
			tips++
		}
	}
	others, bare := 0, 0
	for _, tag := range tagRe.FindAllString(f.page, -1) {
		if strings.Contains(tag, `class="ptab"`) || strings.Contains(tag, "quick-pill") || strings.Contains(tag, "quick-chats") || strings.Contains(tag, "cal-arrow") {
			others++
			if !strings.Contains(tag, ` data-tip="`) {
				bare++
			}
		}
	}
	return r.check("the Insert buttons, tabs and match buttons have hints", tips == len(insertTips) && others == 14 && bare == 0,
		"%d of %d Insert buttons say what they do; %d tabs, match buttons and arrows, %d without a hint", tips, len(insertTips), others, bare)
}
