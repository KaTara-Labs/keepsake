// Keepsake: search page.
//
// Plain JavaScript with no libraries, so the page works offline (only the
// app itself ever goes online, for the update check) and there is
// nothing to install or update. Every piece of chat text is put on the page
// with textContent, never as HTML, so a message can never run code.
"use strict";

const PAGE = 50;          // results per "Load more"
const WHOLE = 2000;       // lines each way for "Whole conversation"
const TYPE_NAMES = { im: "IM", group: "Group", conference: "Conference", nearby: "Nearby", conversations: "Log" };

const $ = (id) => document.getElementById(id);
const state = {
  avatar: "",          // "" means all avatars
  akaRow: null,        // the friend the "Also called…" box is open for
  avatars: [],
  query: null,         // parameters of the search on screen
  results: [], more: false,
  total: null, chats: null, // counts arrive after the results; null until then
  sel: -1,             // index of the selected result
  anchor: null,        // the line the reading pane is centred on
  lines: [],           // lines shown in the reading pane, in order
  moreBefore: false, moreAfter: false,
  sources: [],
  polling: false,
  closed: false,        // Quit was pressed: Keepsake is no longer running
  status: null,        // the last status from the app, for the clock to redraw
  indexLines: null,    // lines in the index at the last status, to notice new ones
  newLines: false,     // new lines arrived while a result was being read
  refreshAfter: false, // the user started a job (Check for new chats, a backup, a check...): report it and show new results when it ends
  building: false,     // the index is still being filled
  searchCtl: null,     // AbortControllers of the search and count in flight
  countCtl: null,

  // Friends, Conferences and Groups view
  panel: "friends",    // left panel shown: "friends", "conferences", "groups", "system", "nearby", "hidden" or "results"
  listTab: "friends",  // the list tab to go back to when a search is cleared
  searched: false,     // a search was run and not cleared: the Results tab shows
  people: [],          // rows of the list on screen
  peopleFor: "",       // which list and avatar they are for
  pick: null,          // the friend or group picked on the left, or null
  everywhere: false,   // Everywhere (true) or Our chat (false) for the pick
  conv: null,          // the conversation view: { lines, older, newer, loading, seq }
  months: [],          // months of the picked chat, for Jump to date
  counts: {},          // rows per tab, from the last list

  // Everywhere's "maybe" groups below the sure results (v0.11.4): a
  // friend's nicknames, then their first name. Each is
  // { kind, word, fold, total, open, results, more, error }.
  mentions: [],
  mentionSeq: 0,
  gsel: null,          // id of the line picked in a group, or null

  // Show profile (v0.14.0): the friend it is open for, and a line opened
  // in context from it (the reading pane shows it until something else
  // is picked).
  profileRow: null,
  fromProfile: null,

  // The Calendar (v0.16.0): the month on screen, what the app sent for
  // it (and for which month and avatar), and the opening banner.
  calMonth: null,
  cal: null,
  calFor: "",
  rezBanner: null,
};

const LISTS = ["friends", "conferences", "groups", "system", "nearby", "hidden"];
const PLACE_NAMES = { friends: "Friends", conferences: "Conferences", groups: "Groups", system: "System", nearby: "Nearby", hidden: "Hidden", auto: "automatic sorting" };

// ---------- talking to the app ----------

async function api(path, params, options) {
  // A list value becomes one parameter per item ("with" names each chat of
  // a picked row).
  let url = path;
  if (params) {
    const qs = new URLSearchParams();
    for (const [k, v] of Object.entries(params)) {
      if (Array.isArray(v)) for (const x of v) qs.append(k, x); else qs.append(k, v);
    }
    url += "?" + qs;
  }
  const res = await fetch(url, options);
  const type = res.headers.get("Content-Type") || "";
  const body = type.startsWith("application/json") ? await res.json() : await res.text();
  if (!res.ok) throw new Error((body && body.error) || "Something went wrong (" + res.status + ").");
  return body;
}

// searchParams collects everything that shapes a search.
function searchParams() {
  const p = {
    q: $("q").value.trim(), avatar: state.avatar, type: $("ftype").value,
    person: state.pick ? "" : $("fperson").value.trim(), since: $("fsince").value, until: $("funtil").value,
    regex: $("fregex").value.trim(), hideSystem: $("fhide").checked ? "1" : "",
    ...pickParams(), everywhere: state.pick && state.everywhere ? "1" : "",
  };
  for (const k of Object.keys(p)) if (!p[k]) delete p[k];
  return p;
}

// ---------- formatting ----------

const num = (n) => n.toLocaleString();

// REGION (v0.23.0) is how this computer writes dates and times. The server
// reads the computer's regional format and puts it on the <html> element
// (data-region, data-order, data-hour12); every date and time on the page
// is written with it, so nobody picks a format. Keepsake speaks English,
// so locale is English with the region's ways: the region's own tag when
// it is English ("en-GB"), else English as written in that country
// ("en-DE") when the browser has it, else English with the same date order
// ("en-GB" day first, "en-US" month first, "en-CA" year first). With none
// of them it is undefined: the browser's own, as before. clock holds the
// computer's 12- or 24-hour clock for a time's options.
const REGION = (() => {
  const d = document.documentElement.dataset;
  const tag = d.region || "";
  const parts = tag.split("-");
  const country = parts.slice(1).find((p) => /^([A-Za-z]{2}|\d{3})$/.test(p));
  const has = (l) => { try { return new Intl.DateTimeFormat(l).resolvedOptions().locale === l; } catch { return false; } };
  let locale;
  if (tag && parts[0].toLowerCase() === "en" && has(tag)) locale = tag;
  else if (country && has("en-" + country)) locale = "en-" + country;
  if (!locale) locale = { dmy: "en-GB", mdy: "en-US", ymd: "en-CA" }[d.order];
  const clock = d.hour12 === "1" ? { hour12: true } : d.hour12 === "0" ? { hour12: false } : {};
  return { locale, order: d.order || "", clock };
})();

// fmtStamp is a moment ("2026-12-14T20:42:15Z", or a Date) as this
// computer writes a date and time.
function fmtStamp(t) {
  return new Date(t).toLocaleString(REGION.locale, REGION.clock);
}

function fmtDay(day) {
  let m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day);
  if (m) {
    return new Date(Date.UTC(+m[1], m[2] - 1, +m[3]))
      .toLocaleDateString(REGION.locale, { month: "short", day: "numeric", year: "numeric", timeZone: "UTC" });
  }
  m = /^(\d{4})-(\d{2})$/.exec(day);
  if (m) {
    return new Date(Date.UTC(+m[1], m[2] - 1, 1)).toLocaleDateString(REGION.locale, { month: "short", year: "numeric", timeZone: "UTC" });
  }
  return "";
}

function fmtTime(t) {
  const m = /^(\d{2}):(\d{2})/.exec(t || "");
  if (!m) return "";
  return new Date(Date.UTC(2000, 0, 1, +m[1], +m[2]))
    .toLocaleTimeString(REGION.locale, { ...REGION.clock, hour: "numeric", minute: "2-digit", timeZone: "UTC" });
}

// fmtWhen shows a line's date and time. Dates worked out from the file name
// or earlier lines are marked "about".
function fmtWhen(l) {
  const parts = [fmtDay(l.day), fmtTime(l.time)].filter(Boolean);
  if (!parts.length) return "Date unknown";
  return (l.dateSource === "inferred" ? "about " : "") + parts.join(" · ");
}

// ago says how long ago a time was, in words: "just now", "4 min ago",
// "2 h ago", or the date once it is more than a day.
function ago(iso) {
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 45) return "just now";
  if (s < 90) return "1 min ago";
  if (s < 3600) return Math.round(s / 60) + " min ago";
  if (s < 86400) return Math.floor(s / 3600) + " h ago";
  return "on " + new Date(iso).toLocaleDateString(REGION.locale);
}

// everyWords turns the automatic update interval into words.
function everyWords(sec) {
  return sec < 60 ? "every " + sec + " seconds" : sec === 60 ? "every minute" : "every " + Math.round(sec / 60) + " minutes";
}

// selfName mirrors the app's guess at an avatar's own name from its folder.
function selfName(folder) {
  return folder.split(/[_. ]+/).filter(Boolean).map((w) => w[0].toUpperCase() + w.slice(1)).join(" ");
}

// el builds an element. Text is always set as text, never parsed as HTML.
// A "data-tip" attribute is a hint (see below); it is also given to screen
// readers as the element's description.
function el(tag, attrs, ...children) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v == null) continue;
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else e.setAttribute(k, v);
  }
  if (e.dataset.tip) e.setAttribute("aria-description", e.dataset.tip);
  for (const c of children) if (c != null) e.append(c);
  return e;
}

// ---------- hints (v0.99.7) ----------

// Whatever has a data-tip shows it by itself, after the pointer has rested
// on it for a moment or the keyboard has reached it; pressing it takes the
// hint away. Only the choices of a menu that opens carry a small "i"
// instead, because resting on a choice there is on the way to another one:
// that "i" shows its hint at once, on the pointer, the keyboard or a click.
const TIP_PAUSE = 600; // milliseconds

// infoDot is the "i" of a menu choice: name is what it is about, words its
// hint. A click on it never presses the choice it stands on.
function infoDot(name, words) {
  const i = el("button", { type: "button", class: "info-i", "aria-label": "About " + name, "data-info": words, "aria-description": words,
    onclick: (e) => { e.preventDefault(); e.stopPropagation(); showTip(i); } }, "i");
  return i;
}

const tipWords = (t) => t.dataset.info || t.dataset.tip || "";

// describeTip gives a screen reader the hint with the thing itself (the
// status pill's name already says all of it), and lets the keyboard reach a
// plain label that has one.
const FOCUSABLE = "a[href], button, input, select, textarea, summary, [tabindex]";
function describeTip(t) {
  if (t.id !== "status") t.setAttribute("aria-description", t.dataset.tip || "");
  if (t.dataset.tip && !t.matches(FOCUSABLE) && !t.closest("label, button, a, summary")) t.tabIndex = 0;
}

// One small box for the whole page. It is put inside an open window, so
// it is never behind it, and always stays inside the page.
const tip = el("div", { id: "tip", class: "tip", role: "tooltip", hidden: "" });
let tipFor = null;     // what the box is showing for
let tipNext = null;    // what it will show for, once the pause is over
let tipTimer = 0;
function showTip(t) {
  if (t === tipFor) return;
  hideTip();
  const words = tipWords(t);
  if (!words || !t.isConnected || !t.getClientRects().length) return;
  tipFor = t;
  (t.closest("dialog[open]") || document.body).append(tip);
  tip.textContent = words;
  tip.hidden = false;
  placeTip();
}

// soonTip shows t's hint after the pause, unless something else happens
// first.
function soonTip(t) {
  if (t === tipFor || t === tipNext) return;
  hideTip();
  tipNext = t;
  tipTimer = setTimeout(() => { tipNext = null; showTip(t); }, TIP_PAUSE);
}

// placeTip puts the box below, above or beside what it is about: the first
// place that is inside the page and covers no chat text and no other
// control, or else the one that covers the least.
const TIP_NEIGHBOUR = "button, a, input, select, textarea, label, summary, [role=tab]";
const TIP_CHAT = ".msg, .result, .line, #context";
function placeTip() {
  const r = tipFor.getBoundingClientRect(), w = tip.offsetWidth, h = tip.offsetHeight, gap = 8;
  const W = document.documentElement.clientWidth, H = window.innerHeight;
  const x = Math.max(8, Math.min(W - w - 8, r.left + r.width / 2 - w / 2)), y = Math.max(8, Math.min(H - h - 8, r.top + r.height / 2 - h / 2));
  // Beside a row means beside its whole list: over the empty reading pane.
  const list = tipFor.closest(".people-box"), side = list ? list.getBoundingClientRect() : r;
  const places = [[x, r.bottom + gap], [x, r.top - h - gap], [side.right + gap, y], [side.left - w - gap, y]]
    .filter(([l, t]) => l >= 8 && t >= 8 && l + w <= W - 8 && t + h <= H - 8);
  if (!places.length) places.push([x, r.bottom + gap + h <= H - 8 ? r.bottom + gap : Math.max(8, r.top - h - gap)]);
  const covers = ([l, t]) => {
    let n = 0;
    for (const fx of [0.02, 0.25, 0.5, 0.75, 0.98]) for (const fy of [0.05, 0.5, 0.95]) {
      const at = document.elementFromPoint(l + w * fx, t + h * fy);
      if (!at || tipFor.contains(at) || tip.contains(at)) continue;
      if (at.closest(TIP_CHAT)) n += 2;
      else if (at.closest(TIP_NEIGHBOUR)) n += 1;
    }
    return n;
  };
  let best = places[0], least = Infinity;
  for (const p of places) {
    const n = covers(p);
    if (n < least) { best = p; least = n; }
    if (!n) break;
  }
  tip.style.left = best[0] + "px";
  tip.style.top = best[1] + "px";
}
function hideTip() {
  clearTimeout(tipTimer);
  tip.hidden = true;
  tipFor = tipNext = null;
}

// tipOf is what has the hint for an element: itself or what it is part of
// or, for a box that is ticked, chosen or typed in, its label.
function tipOf(n) {
  if (!n || !n.closest) return null;
  const own = n.closest("[data-info], [data-tip]");
  if (own || !n.matches("input, select, textarea")) return own;
  for (const l of n.labels || []) {
    const t = l.matches("[data-tip]") ? l : l.querySelector("[data-tip]");
    if (t) return t;
  }
  return null;
}

// tipKept says whether the keyboard is on what the box is showing for.
const tipKept = () => { const a = document.activeElement, t = tipFor || tipNext; return !!t && !!a && a.matches(":focus-visible") && tipOf(a) === t; };

function wireTips() {
  document.body.append(tip);
  for (const t of document.querySelectorAll("[data-tip]")) describeTip(t);
  const reach = (t) => { if (!t) { if (!tipKept()) hideTip(); } else if (t.dataset.info) showTip(t); else soonTip(t); };
  // Pointer events also come from a button that cannot be pressed now.
  document.addEventListener("pointerover", (e) => { if (e.pointerType !== "touch") reach(tipOf(e.target)); });
  document.documentElement.addEventListener("pointerleave", () => { if (!tipKept()) hideTip(); });
  document.addEventListener("pointerdown", (e) => { if (!(e.target.closest && e.target.closest(".info-i"))) hideTip(); }, true);
  document.addEventListener("focusin", (e) => { if (e.target.matches(":focus-visible")) reach(tipOf(e.target)); });
  document.addEventListener("focusout", (e) => { const t = tipOf(e.target); if (t && (t === tipFor || t === tipNext)) hideTip(); });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" || e.key === "Enter" || e.key === " ") hideTip(); });
  // The keyboard reaching something may scroll it into view: the box follows.
  document.addEventListener("scroll", () => { if (!tipFor) return; if (tipKept()) placeTip(); else hideTip(); }, { passive: true, capture: true });
  window.addEventListener("resize", hideTip);
  // Whatever is drawn or changed later is described too, and an open box
  // follows its words or goes with what it was about.
  new MutationObserver((list) => {
    for (const m of list) {
      if (m.type === "attributes") {
        describeTip(m.target);
        if (m.target === tipFor) { tip.textContent = tipWords(tipFor); if (tip.textContent) placeTip(); else hideTip(); }
        continue;
      }
      for (const n of m.addedNodes) {
        if (n.nodeType !== 1 || !n.isConnected) continue;
        if (n.dataset && n.dataset.tip) describeTip(n);
        for (const t of n.querySelectorAll("[data-tip]")) describeTip(t);
      }
    }
    if (tipFor && !tipFor.isConnected) hideTip();
  }).observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["data-tip"] });
}

// textWithMarks turns highlighted parts from the server into text and <mark>s.
function textWithMarks(parts, fallback) {
  const frag = document.createDocumentFragment();
  for (const p of parts || [{ t: fallback }]) frag.append(p.h ? el("mark", {}, p.t) : document.createTextNode(p.t));
  return frag;
}

// ---------- "Who is this?" (v0.99.14) ----------

// Second Life sometimes writes a number where it showed a person's name, in
// relayed nearby chat and in what objects say. The app puts the name in
// wherever it knows it; a line it has no name for has the number in noName,
// and a button to say who it is. One answer names every such line, now and
// after a rebuild, and is undone from Change History.

const WHO_WORDS = Object.freeze({
  button: "Who is this?",
  tip: "Second Life saved only a number here, not the name. If you know who it is, type it once: every line of theirs then shows it.",
  text: "Second Life saved only a number for this person, not their name. Type who it is, and every line of theirs shows the name, and searching for the name finds them. Your chat logs are not changed. You can undo it from Change History.",
});

// whoButtons are the line's "Who is this?" buttons: one for each person
// without a name. after runs once the name is saved.
function whoButtons(l, after) {
  const ids = l.noName || [];
  return ids.map((id, i) => el("button", {
    type: "button", class: "link who-is", "data-tip": WHO_WORDS.tip,
    onclick: () => ask(WHO_WORDS.button, WHO_WORDS.text, "", async (v) => {
      if (v && await decide({ action: "agentname", key: id, to: v }) && after) after();
    }),
  }, WHO_WORDS.button + (ids.length > 1 ? " (" + (i + 1) + " of " + ids.length + ")" : "")));
}

// refreshNames writes the names again in every line on the page, after one
// was given or undone. Nothing moves and nothing is searched again.
async function refreshNames() {
  const held = [state.results, state.lines, state.conv ? state.conv.lines : [], ...state.mentions.map((g) => g.results || [])].flatMap((l) => l || []);
  if (!held.length) return;
  let got;
  try {
    got = await api("/api/lines/names", hlParams(), { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify([...new Set(held.map((l) => l.id))]) });
  } catch { return; } // the old words stay until the lines are read again
  const now = new Map(got.lines.map((l) => [l.id, l]));
  for (const l of held) {
    const n = now.get(l.id);
    if (n) { l.text = n.text; l.parts = n.parts; l.noName = n.noName; }
  }
  if (state.searched) { renderResults(); renderMentions(); }
  if (!$("pane").hidden && state.anchor) renderPane("");
  if (!$("conv").hidden && state.conv) {
    const top = $("conv-lines").scrollTop;
    renderConv();
    $("conv-lines").scrollTop = top;
  }
}

// ---------- progress panel ----------

// fmtDuration turns seconds into words: "45 s", "3 min 05 s", "1 h 12 min".
function fmtDuration(sec) {
  sec = Math.max(0, Math.round(sec));
  if (sec < 60) return sec + " s";
  if (sec < 3600) return Math.floor(sec / 60) + " min " + String(sec % 60).padStart(2, "0") + " s";
  return Math.floor(sec / 3600) + " h " + String(Math.floor((sec % 3600) / 60)).padStart(2, "0") + " min";
}

// grimlinLine is the grimlins' line for a job's progress (v0.22.0, the
// eight lines, spelt "grimlins"), or "" when there is none to say. They
// speak only while the app waits on a job, and only where every part of
// the line is true: each line needs the step's real count (a first count
// of files found, a "done of total", lines filed), so before the count is
// known the plain words stand alone. Never while stopping, and never for a
// health check, a delete or reset, a move or a job that ended (errors and
// warnings are not shown here at all). Import's "skipping the ones you
// already have" is said only when the look before it counted lines
// already in the archive.
function grimlinLine(p) {
  if (!p || p.stopping || p.step === "ended") return "";
  const reads = p.job === "update" || p.job === "rebuild";
  switch (p.step) {
    case "finding":
      if (reads && p.done > 0) return "The grimlins have spotted " + num(p.done) + " log " + (p.done === 1 ? "file" : "files") + " and are lining them up.";
      break;
    case "reading":
      if (reads && p.total > 0 && p.done > 0) return "The grimlins are copying note " + num(p.done) + " of " + num(p.total) + " into the archive.";
      break;
    case "indexing":
      // Only while lines are being filed ("Building the search index"),
      // not while saving or counting talking days.
      if (!reads || !(p.done > 0) || !/^Building the search index/.test(p.label || "")) break;
      if (p.job === "rebuild") return "The grimlins are re-filing everything from your archive. Your chats are not touched.";
      return "The grimlins are filing " + num(p.done) + " " + (p.done === 1 ? "line" : "lines") + " so search is instant.";
    case "importing":
      if (p.job === "import" && p.total > 0) return "The grimlins are carrying " + num(p.total) + " " + (p.total === 1 ? "file" : "files") + " in" +
        (state.importHave > 0 ? " and skipping the ones you already have." : ".");
      break;
    case "copying":
      if (p.job === "backup" && p.total > 0) return "The grimlins are packing a second copy, " + num(p.done) + " of " + num(p.total) + " files.";
      break;
    case "merging":
      if (p.job === "tidy" && p.total > 0) return "The grimlins are sweeping small files into neat piles.";
      break;
  }
  return "";
}

// The grimlins' line when a check for new chats has ended well (v0.22.0).
// It stands in for "Checked for new chats just now" for a few seconds
// only, then the usual status line comes back.
const CAUGHT_UP = "All caught up. The grimlins have put down their pencils.";
const CAUGHT_UP_MS = 6000;

// caughtUp says whether a status is a check for new chats that has just
// ended with nothing left to tell: no error, not stopped, nothing that
// could not be read, held back, waiting to be saved or rewritten. Only a
// job "update" counts (v0.22.1): never one that ended while another job
// (a health check, move, backup, tidy, import, rebuild, delete or reset)
// was the last one running.
function caughtUp(st, before) {
  const l = st.last;
  const other = (s) => !!s && !!s.running && !!s.progress && s.progress.job !== "update";
  return !!before && !other(before) && !st.running && !!st.lastAt && st.lastAt !== before.lastAt &&
    st.progress && st.progress.job === "update" && !!(st.logRoots && st.logRoots.length) &&
    !!l && !l.error && !l.stopped && !(l.problems && l.problems.length) && !l.held && !l.pending && !(l.rewritten && l.rewritten.length);
}

// notClean says whether the last check for new chats left anything to
// tell: an error, a stop, something that could not be read, held back,
// waiting to be saved or rewritten. The grimlins' "All caught up" never
// shows then (v0.23.7, from the Windows test: a check that found a
// problem within six seconds of a good one kept their line, before the
// problem).
function notClean(st) {
  const l = st && st.last;
  return !!l && (!!l.error || !!l.stopped || !!(l.problems && l.problems.length) || !!l.held || !!l.pending || !!(l.rewritten && l.rewritten.length));
}

// otherJob says whether a status's latest job is not a check for new
// chats (running, or just ended): the grimlins' "All caught up" stops at
// once then (v0.22.1).
function otherJob(st) {
  return !!st && !!st.progress && !!st.progress.job && st.progress.job !== "update";
}

// STOP_TIPS say what stopping each long job really does (v0.99.6).
const STOP_TIPS = Object.freeze({
  update: "Stop safely. Everything done so far is kept, and the next check for new chats carries on from here.",
  move: "Cancel safely. The unfinished copy is removed, and Keepsake goes on using the old folder.",
  check: "Stop safely. The check only reads your archive, so nothing is changed.",
  backup: "Stop safely. Files already copied and checked are kept, and the next backup carries on from here.",
  tidy: "Stop safely. What is done stays done, and your archive stays complete.",
  import: "Stop safely. Nothing from the folder you chose is added.",
  reindex: "Cancel safely. Your old search index stays as it is.",
  parcel: "Stop safely. What arrived or was dropped off so far is kept, and the next time carries on from here.",
});

// progressView drives one progress panel. Every long job reports the same
// snapshot shape (see internal/progress), so the same view serves updates
// now and backups, export and restore later.
function progressView(root, onStop) {
  const q = (c) => root.querySelector("." + c);
  const bar = q("job-bar"), stop = q("job-stop");
  let lastSaid = "", lastSaidAt = 0;
  stop.addEventListener("click", onStop);
  return {
    // first (v0.99.3): this is the first copy of the user's chats, said in
    // the notice boxes' own style right under the menu.
    show(p, first) {
      root.hidden = false;
      root.classList.toggle("first", !!first);
      if (q("job-first")) q("job-first").hidden = !first;
      if (first && q("job-first") && q("job-first").textContent !== FIRST_COPY.copying) q("job-first").textContent = FIRST_COPY.copying;
      q("job-label").textContent = p.label || "Starting";
      q("job-step").textContent = p.steps > 1 ? "Step " + p.stepNo + " of " + p.steps : "";
      const grim = grimlinLine(p);
      q("job-grim").textContent = grim;
      q("job-grim").hidden = !grim || !!first;
      const known = p.percent >= 0;
      bar.classList.toggle("unknown", !known);
      bar.firstElementChild.style.width = known ? p.percent + "%" : "";
      if (known) bar.setAttribute("aria-valuenow", p.percent); else bar.removeAttribute("aria-valuenow");
      bar.setAttribute("aria-valuetext", known ? p.percent + " percent" : "working");
      const bits = [];
      if (p.total > 0) bits.push(num(p.done) + " of " + num(p.total) + " " + p.unit);
      else if (p.done > 0) bits.push(num(p.done) + " " + p.unit);
      if (known) bits.push(p.percent + "%");
      bits.push(fmtDuration(p.elapsed) + " so far");
      if (p.left >= 0) bits.push("about " + fmtDuration(p.left) + " left");
      q("job-detail").textContent = bits.join(" · ");
      const moving = p.job === "move";
      if (q("job-art")) q("job-art").hidden = p.job !== "rebuild" && p.job !== "reindex";
      if (moving) {
        q("job-note").textContent = p.stopping
          ? "Cancelling. The unfinished copy is being removed; the old folder stays in use."
          : (p.note ? p.note + " " : "") + "You can keep searching while this runs.";
      } else if (p.job === "reindex") {
        q("job-note").textContent = p.stopping ? "Cancelling. Your old search index stays as it is."
          : (p.note ? p.note + " " : "") + "You can use Keepsake while this runs. New chats are picked up when it is done.";
      } else if (p.job === "reset" || p.job === "cleanup") {
        q("job-note").textContent = p.note || "";
      } else if (p.job === "check" || p.job === "backup" || p.job === "tidy" || p.job === "import" || p.job === "parcel") {
        q("job-note").textContent = p.stopping
          ? { check: "Stopping. Nothing was changed.",
            backup: "Stopping once the file in hand is dealt with. Files already copied and checked are kept.",
            tidy: "Stopping once the files in hand are merged and checked. Your archive stays complete.",
            import: "Stopping. Nothing from the folder is added; it was only read.",
            parcel: "Stopping once the file in hand is dealt with. What is done so far is kept." }[p.job]
          : (p.note ? p.note + " " : "") + "You can keep searching while this runs.";
      } else {
        q("job-note").textContent = p.stopping
          ? "Stopping once the piece in hand is saved. Nothing is lost: the next check for new chats carries on from here."
          : (p.note ? p.note + " " : "") + "You can keep searching while this runs. Stop is safe: what is done so far is kept.";
      }
      // A delete is quick and is not stopped halfway (see App.Stop); nor
      // is a clean-up (v0.23.6).
      stop.hidden = p.job === "reset" || p.job === "cleanup";
      stop.disabled = p.stopping;
      stop.textContent = p.stopping ? (moving || p.job === "reindex" ? "Cancelling…" : "Stopping…")
        : ({ move: "Cancel move", reindex: "Cancel", check: "Stop check", backup: "Stop backup", tidy: "Stop tidy", import: "Stop import", parcel: "Stop sync" }[p.job] || "Stop");
      const says = STOP_TIPS[p.job] || STOP_TIPS.update;
      if (stop.dataset.tip !== says) stop.dataset.tip = says;
      // Screen readers get a plain sentence when the step changes and every
      // ten seconds, rather than every tick of the bar.
      const said = q("job-label").textContent + ". " + bits.join(", ") + ".";
      const now = Date.now();
      if (said.split(".")[0] !== lastSaid.split(".")[0] || now - lastSaidAt > 10000) {
        q("job-said").textContent = said;
        lastSaid = said;
        lastSaidAt = now;
      }
    },
    hide() { root.hidden = true; lastSaid = ""; },
  };
}

// FIRST_COPY are the words for the first copy of the user's chats
// (v0.99.3), in one place.
const FIRST_COPY = Object.freeze({
  copying: "Keepsake is copying your chats. You can watch here; it has not frozen.",
  listTitle: "Your chats are still being copied",
  listText: "They show here by themselves as soon as the copy is finished. The bar at the top of this page shows how far it is.",
  listShort: "Your chats are still being copied. They show here when that is finished.",
});

// firstCopying says whether the empty archive is being filled right now.
const firstCopying = (st) => !!st && st.firstCopy === "running";

const updateProgress = progressView($("job"), stopUpdate);

// The status pill's details (v0.99.5): the same progress, floating over
// the page, for an ordinary check that never opens the big panel.
const checkProgress = progressView($("check-job"), stopUpdate);

// ---------- a folder being read while the user waits (v0.99.3) ----------

// LOOK_WORDS: every wait for a folder says the same, in one place.
const LOOK_WORDS = Object.freeze({
  chats: "Reading your chats…",
  calm: "This can take a minute for a big folder. Keepsake has not frozen.",
  viewers: "Looking for your viewers…",
  folder: "Looking in the folder…",
  soon: "This usually takes a few seconds. Keepsake has not frozen.",
  nothing: "Nothing is added yet.",
  count: (files, total) => num(files) + " of " + (total === 1 ? "1 chat file" : num(total) + " chat files") + " read so far",
});

// startLook is one wait: a box with a spinner, plain words and a moving
// bar, for the whole time a folder is read. With o.counts the app is asked
// how many chat files it has read, and only that real count is shown,
// never a guess or a percentage. o: { id, words, calm, counts, cancel }.
// The result has the box, the look's id and signal for the request, end()
// when the answer is there, and abort() to give up (over is then true, so
// a late answer is dropped).
function startLook(o) {
  const ctl = new AbortController();
  const count = el("p", { class: "working-count", id: o.id + "-count", "aria-hidden": "true", hidden: "" });
  const look = { id: "look-" + Date.now().toString(36) + Math.random().toString(36).slice(2, 8), signal: ctl.signal, over: false };
  look.box = el("div", { class: "working", id: o.id },
    el("p", { class: "working-head", role: "status" }, el("span", { class: "spinner", "aria-hidden": "true" }), el("b", {}, o.words)),
    el("p", { class: "working-calm" }, (o.calm || LOOK_WORDS.calm) + " " + LOOK_WORDS.nothing),
    el("div", { class: "job-bar unknown", "aria-hidden": "true" }, el("div")),
    count,
    o.cancel ? el("p", {}, el("button", { type: "button", class: "ghost pill small-btn", id: o.id + "-cancel", onclick: o.cancel }, "Cancel")) : null);
  let asking = false;
  const timer = o.counts ? setInterval(async () => {
    if (asking) return;
    asking = true;
    try {
      const p = await api("/api/looking", { id: look.id });
      if (!look.over && p.total > 0) { count.textContent = LOOK_WORDS.count(p.files, p.total); count.hidden = false; }
    } catch { /* the box says enough without a count */ }
    asking = false;
  }, 400) : 0;
  look.end = () => { clearInterval(timer); };
  look.abort = () => { look.over = true; clearInterval(timer); ctl.abort(); };
  return look;
}

// whereLine is an avatar's folder under its name (v0.99.3), in full: the
// same name can be in two places, and a missing folder shows at once.
function whereLine(path, id) {
  return path ? el("span", { class: "av-where muted small", id: id || null }, path) : null;
}

// ON_MAC says Keepsake runs on a Mac (v1.1.0): the server marks the page.
// MAC_WINDOW says the page is in Keepsake's own window there, whose web view
// carries this word in its name (internal/window, window_darwin.go).
const ON_MAC = document.body.dataset.os === "mac";
const MAC_WINDOW = ON_MAC && / KeepsakeWindow$/.test(navigator.userAgent);

// RUN_WORDS_MAC is RUN_WORDS on a Mac. "temp" is the hidden copy macOS runs
// a downloaded app from until it is moved in Finder.
const RUN_WORDS_MAC = Object.freeze({
  downloads: Object.freeze({
    head: "Keepsake is running from your Downloads folder.",
    why: "That folder is easy to empty by mistake. Quit Keepsake, drag it from Downloads to your Applications folder in Finder, and open it from there. Your chats and settings are not affected.",
  }),
  temp: Object.freeze({
    head: "Keepsake is not in your Applications folder yet.",
    why: "Until you move it, macOS runs it from a hidden temporary copy. Quit Keepsake, drag it to your Applications folder in Finder, and open it from there. Your chats and settings are not affected.",
  }),
});

// RUN_WORDS is the box for a Keepsake that runs from the Downloads folder
// or from inside its zip (v0.99.3).
const RUN_WORDS = Object.freeze({
  downloads: Object.freeze({
    head: "Keepsake is running from your Downloads folder.",
    why: "That folder is easy to empty by mistake. Close Keepsake, move its folder somewhere you will keep, such as C:\\Keepsake, and open it from there. Your chats and settings are not affected.",
  }),
  temp: Object.freeze({
    head: "Keepsake is running from a temporary folder, probably from inside its zip.",
    why: "Windows can empty that folder at any time. Close Keepsake, extract the zip first, to a folder you will keep, such as C:\\Keepsake, and open it from there. Your chats and settings are not affected.",
  }),
});

// renderRunWarn shows or hides that box. It is advice only: nothing is
// moved and nothing stops working.
function renderRunWarn(st) {
  const w = (ON_MAC ? RUN_WORDS_MAC : RUN_WORDS)[st.runFrom];
  if (w) {
    if ($("run-warn-head").textContent !== w.head) $("run-warn-head").textContent = w.head;
    if ($("run-warn-why").textContent !== w.why) $("run-warn-why").textContent = w.why;
  }
  $("run-warn").hidden = !w;
}

// renderCopied says once that the first copy is finished, with what is in
// the archive now. OK puts it away.
function renderCopied(st) {
  const done = st.firstCopy === "done" && !st.running;
  if (done) {
    const avs = (st.stats.avatars || []).length;
    const text = (avs === 1 ? "1 avatar" : num(avs) + " avatars") + ", " + (st.stats.lines === 1 ? "1 line" : num(st.stats.lines) + " lines") + " of chat." + (st.autoEvery ? " New chats are added by themselves while Keepsake is open." : "");
    if ($("copied-counts").textContent !== text) $("copied-counts").textContent = text;
  }
  $("copied").hidden = !done;
}

// hideForNow puts one of the two boxes above away for this run.
async function hideForNow(what, box) {
  $(box).hidden = true;
  try { await api("/api/hide", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ what }) }); }
  catch { /* hidden for now either way */ }
  refreshStatus();
}

// ---------- status and updates ----------

// fmtBytes shows a size in words: "820 KB", "12.4 MB", "1.3 GB".
function fmtBytes(n) {
  if (n < 1024) return n + " bytes";
  const units = ["KB", "MB", "GB", "TB"];
  let v = n / 1024, i = 0;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return (v >= 100 ? Math.round(v) : v.toFixed(1)) + " " + units[i];
}

// showSizeBanner is the bell's notice when the archive in a synced folder
// is getting big.
function showSizeBanner(w) {
  if (!w || !w.level) { setNotice("size", null); return; }
  const where = w.cloud ? "in " + w.cloud : "on this computer";
  const text = {
    notice: "Your Keepsake archive " + where + " is " + fmtBytes(w.bytes) + ". That is fine, but large folders can slow syncing.",
    warning: "Your Keepsake archive " + where + " is " + fmtBytes(w.bytes) + ", which may slow syncing and your computer.",
    disk: "Your Keepsake archive is " + fmtBytes(w.bytes) + ". Make sure the drive has room.",
  }[w.level];
  setNotice("size", { id: "size-" + w.level, text: text + " Settings shows what takes the space and what you can do.",
    actions: [{ label: "See Settings", href: "#settings/storage/size", primary: true }] });
}

const jobDone = []; // callbacks run when a job finishes (Settings refreshes itself)

// refreshStatus asks the app what it is doing and shows it.
async function refreshStatus() {
  let st;
  const saves = window.searchSaves;
  try { st = await api("/api/status"); } catch (e) { pillSay(PILL.noAnswer, e.message); return; }
  // Asked before the switch was pressed: the press counts, not this answer.
  if (saves !== window.searchSaves && state.status) st.search = state.status.search;
  if (window.applySavedLook) applySavedLook(st.theme, st.textSize);
  if (window.renderSearchMode) renderSearchMode(st.search);
  // The labels first (v0.22.0): the bell's notices name accounts with
  // them, so the first one shown already says "Aurora account".
  state.hiddenAvatars = st.hiddenAvatars || [];
  state.avatarLabels = st.avatarLabels || {};
  state.accounts = st.accounts || {};
  renderChanges(st.changes || 0);
  if (window.indexAsked) indexAsked(st.index);
  showSizeBanner(st.watch);
  showNearbyBanner(st.last);
  showBackupBanner(st);
  showTidyBanner(st);
  showAvatarBanner(st);
  showViewerBanner(st);
  showFolderBanner(st);
  showGoneBanner(st);
  showAppUpdate(st);
  showParcels(st);
  showStyleBanner(st.last);
  // The day/month question (v0.23.0) is asked once a check has finished,
  // and again only when the archive's lines change.
  if (!st.running) loadDates(String(st.stats.lines) + "|" + (st.lastAt || ""));
  $("update").disabled = st.running && !st.auto;
  state.building = st.building;
  // Right after Delete everything the index is empty on purpose; the
  // welcome says so, and nothing is unfinished. The first copy has its own
  // words in the box above (v0.99.3).
  $("building").hidden = !st.building || (st.fresh && !st.running) || firstCopying(st);
  $("building").textContent = st.running
    ? "Still building the search index. Results may be incomplete."
    : "The search index is not finished, so results may be incomplete. Press Check for new chats to finish it.";
  // An ordinary check for new chats (st.quiet, v0.99.5) never opens the big
  // panel, so nothing on the page moves: the status pill turns its spinner
  // and has the details. The panel is for the first copy and for jobs the
  // user started.
  if (st.running && !st.quiet && (!st.auto || st.progress.elapsed >= 2)) updateProgress.show(st.progress, firstCopying(st));
  else updateProgress.hide();
  renderRunWarn(st);
  renderCopied(st);
  if (caughtUp(st, state.status)) {
    state.caughtUpUntil = Date.now() + CAUGHT_UP_MS;
    setTimeout(renderStatus, CAUGHT_UP_MS + 50);
  } else if (otherJob(st) || notClean(st)) state.caughtUpUntil = 0; // another job started, or a check with something to tell ended: the moment is over
  state.status = st;
  offerParcels();
  renderStatus();
  // Settings' section headers (v0.23.3) show "New" for what the bell found.
  if (window.renderSectionHeads && !$("view-settings").hidden) renderSectionHeads();
  // The panels too, not only the empty page's words (v0.99.3): the first
  // status used to leave an empty friends list above the welcome.
  renderPanels();
  // The avatar picked was turned off (Settings, Avatars, v0.21.0): go
  // back to All avatars.
  if (state.avatar && state.hiddenAvatars.some((n) => n.toLowerCase() === state.avatar.toLowerCase())) {
    state.avatar = "";
    renderAvatars(st.stats.avatars || []);
    avatarChanged();
  } else renderAvatars(st.stats.avatars || []);
  if (!state.searched) showSummary();
  return st;
}

// renderStatus writes the status pill from the last status. The clock
// calls it again every 15 seconds, so "Checked 4 min ago" stays true without
// asking the app; the exact time is in the hover text. Since v0.23.8
// the pill is always calm: a failed check and read problems go in the box
// under the menu (renderCheckWarn), never in the pill. Since v0.23.9
// (the long line was "extremely distracting" in the header) the pill says
// one short phrase only (PILL), never counts or a sentence; everything
// else (computers, lines, new lines still to come, how the check went, the
// last good check) is in its hover text and its name for screen readers,
// and in full in Settings, Checking for new chats by itself (#auto-last).
function renderStatus() {
  const st = state.status;
  if (!st) return;
  $("status-spin").hidden = !st.running;
  const news = renderNewChats(st);
  if (pillHeld(st)) { renderCheckPanel(); return; }
  const s = $("status");
  const l = st.last;
  const lastGood = st.lastAt ? "Last successful check for new chats " + ago(st.lastAt) + "." : "";
  const again = st.autoEvery ? "Keepsake tries again by itself " + everyWords(st.autoEvery) + "." : "Press Check for new chats to try again.";
  const notes = [];
  if (!st.logRoots || !st.logRoots.length) {
    renderCheckWarn(null);
    const full = "No chat log folder set. Add one in Settings.";
    pillText(PILL.noFolder, false);
    s.dataset.tip = [full, ...news].join("\n");
    pillInfo(s, [full, ...news], full);
    return;
  }
  renderCheckWarn(st, again, lastGood);
  let short, text, extra = "";
  if (st.running) {
    const job = st.progress.job;
    short = PILL.running[job] || PILL.checking;
    text = { move: "Moving…", rebuild: "Rebuilding…", reindex: "Rebuilding…", check: "Checking the archive…", backup: "Backing up…", tidy: "Tidying the archive…", reset: "Deleting…", cleanup: "Cleaning up…" }[job] || "Checking for new chats…";
  } else if (st.last && st.last.stopped) {
    short = PILL.stopped;
    text = "Check for new chats stopped. Nothing is lost: the next check carries on where it stopped." +
      (st.autoPaused && st.autoEvery ? " Checking by itself is paused until you press Check for new chats." : "");
  } else {
    // A check that failed outright says so (the box under the menu says
    // why), and never a count it does not know (v0.23.9): no computers.
    const failed = !!(l && l.error);
    short = failed ? PILL.failed : st.lastAt ? PILL.checked(ago(st.lastAt)) : PILL.never;
    const bits = [failed ? "The last check for new chats failed" : st.lastAt ? "Checked for new chats " + ago(st.lastAt) : "Not checked for new chats yet"];
    // Just after a check ended well, the grimlins say so for a moment.
    if (state.caughtUpUntil > Date.now() && st.lastAt && !notClean(st)) bits[0] = CAUGHT_UP;
    if (bits[0] === CAUGHT_UP) short = PILL.caughtUp;
    if (!failed && st.computers > 0) bits.push(st.computers === 1 ? "1 computer" : num(st.computers) + " computers");
    bits.push(num(st.stats.lines) + " lines");
    text = bits.join(" · ");
    // Read problems (v0.23.6): how many and why, and the system's own
    // words, stay in the hover text; the box under the menu says them.
    if (st.last && st.last.problems && st.last.problems.length) {
      notes.push(problemsSaid(st.last));
      notes.push(...st.last.problems.map(hideKeys));
    }
    // A chat Firestorm was writing to a moment ago keeps its newest message
    // back for a few seconds, so a half-written line is never archived.
    if (st.last && st.last.held) {
      extra += " · The newest message" + (st.last.held === 1 ? " in 1 chat was" : "s in " + num(st.last.held) + " chats were") +
        " still being written and " + (st.autoEvery ? "will show in a few seconds" : "will show after you press Check for new chats");
    }
    // Automatic updates save a few minutes of live chat in one go, so the
    // archive is not filled with tiny files; say so, so it is not a mystery
    // when a search lags (in the hover text and Settings since v0.23.9).
    if (st.last && st.last.pending) {
      const mins = Math.max(1, Math.round((st.last.pendingFor || 300) / 60));
      extra += " · " + (st.last.pending === 1 ? "1 new line" : num(st.last.pending) + " new lines") +
        " will show within " + mins + " min (or press Check for new chats)";
      notes.push("New lines from live chat are saved to your archive in one go every few minutes. Until then they are safe in Firestorm's own chat logs.");
    }
    if (st.last && st.last.rewritten && st.last.rewritten.length) {
      extra += " · " + st.last.rewritten.length + " file(s) keep rewriting their earlier lines, so those changes were not archived";
      notes.push(...st.last.rewritten.map(hideKeys));
    }
  }
  pillText(short, (short === PILL.caughtUp || (!!st.lastAt && short.startsWith(PILL.checked("")))) && !(l && l.problems && l.problems.length));
  const when = st.lastAt ? "Last successful check for new chats: " + fmtStamp(st.lastAt) + "." : "No successful check for new chats yet.";
  const how = st.autoEvery ? "Keepsake looks for new lines by itself " + everyWords(st.autoEvery) + "." : "Checking for new chats by itself is off (see Settings).";
  // The whole line comes first in the hover text: the pill only names it.
  s.dataset.tip = [text + extra, when, how, ...news, ...notes].join("\n");
  // Settings says the same in plain words: the grimlins' moment is the
  // pill's only, and a running check says so before the last one's time.
  const line = st.running ? text + " " + when : endStop((text + extra).replace(CAUGHT_UP, "Checked for new chats " + ago(st.lastAt))) + " " + when;
  pillInfo(s, [text + extra, when, how, ...news, ...notes], [line, !st.running && l && l.problems && l.problems.length ? problemsSaid(l) : ""].filter(Boolean).join(" "));
}

// ---------- new chats found (v0.99.9) ----------

// newChatsWhen is when a check was: the time today, "Yesterday, 2:17 PM",
// or a date when older.
function newChatsWhen(at) {
  const d = new Date(at), now = new Date();
  const time = d.toLocaleTimeString(REGION.locale, { ...REGION.clock, hour: "numeric", minute: "2-digit" });
  const same = (a, b) => a.toDateString() === b.toDateString();
  if (same(d, now)) return time;
  if (same(d, new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1))) return "Yesterday, " + time;
  return d.toLocaleDateString(REGION.locale, { month: "short", day: "numeric", ...(d.getFullYear() === now.getFullYear() ? {} : { year: "numeric" }) }) + ", " + time;
}

function newChatsLine(c) {
  return newChatsWhen(c.at) + " · " + (c.lines === 1 ? "1 line" : num(c.lines) + " lines") + " in " + (c.chats === 1 ? "1 chat" : num(c.chats) + " chats");
}

// renderNewChats lists the last checks that added lines in Settings and
// gives the same lines for the pill's hover text and panel. Counts only.
function renderNewChats(st) {
  const lines = (st.newChats || []).map(newChatsLine);
  const ul = $("new-chats"), sig = lines.join("\n");
  $("new-chats-none").hidden = lines.length > 0;
  ul.hidden = !lines.length;
  if (ul.dataset.sig !== sig) {
    ul.dataset.sig = sig;
    ul.replaceChildren(...lines.map((t) => el("li", {}, t)));
  }
  return lines.length ? ["New chats found:", ...lines] : [];
}

// PILL is every word the status pill says (v0.23.9): one short phrase,
// at most about 24 characters, so it never needs "…".
const PILL = Object.freeze({
  checking: "Checking…",
  running: Object.freeze({ move: "Moving…", rebuild: "Rebuilding…", reindex: "Rebuilding…", check: "Checking archive…", backup: "Backing up…", tidy: "Tidying…", reset: "Deleting…", cleanup: "Cleaning up…" }),
  checked: (when) => "Checked " + when,
  never: "Not checked yet",
  caughtUp: "All caught up",
  stopped: "Check stopped",
  failed: "Last check failed",
  noFolder: "Add a chat log folder",
  noAnswer: "Keepsake not answering",
  notStarted: "Check did not start",
  notStopped: "Could not stop",
});

// pillText writes the pill's phrase, only when it changes, so a screen
// reader says it once and the spinner beside it keeps turning. ok picks
// the mark a narrow header shows in place of the words (v0.99.11): a tick,
// or a "!" when the words are worth a look.
function pillText(short, ok) {
  $("status").dataset.mark = ok ? "ok" : "look";
  if ($("status-text").textContent !== short) $("status-text").textContent = short;
}

// ---------- the pill's details (v0.99.5) ----------

// renderCheckPanel fills the panel the pill opens: the running job's
// step, counts, time left and Stop, or the last check's whole line. It is
// only filled while it is open.
function renderCheckPanel() {
  const st = state.status, p = $("check-panel");
  if (!st || p.hidden) return;
  if (st.running) checkProgress.show(st.progress, false); else checkProgress.hide();
  const idle = $("check-idle");
  idle.hidden = !!st.running;
  const none = !st.logRoots || !st.logRoots.length;
  const lines = st.running ? [] : ($("status").dataset.tip || "").split("\n").filter(Boolean);
  const sig = lines.join("\n") + none;
  if (!st.running && idle.dataset.sig !== sig) {
    idle.dataset.sig = sig;
    idle.replaceChildren(...lines.map((t, i) => el("p", { class: i ? "small muted" : "" }, t)),
      ...(none ? [el("a", { href: "#settings/chats/logs", class: "ghost accent pill small-btn btn-link" }, "Open Settings")] : []));
  }
  // Stop goes away when the check ends: the panel keeps the focus.
  const at = document.activeElement;
  if (!at || at === document.body || at.disabled || (p.contains(at) && at !== p && !at.offsetParent)) p.focus();
}

function openCheckPanel() {
  const p = $("check-panel");
  p.hidden = false;
  renderStatus();
  placeUnder(p, $("status"));
  $("status").setAttribute("aria-expanded", "true");
  p.focus();
}

function closeCheckPanel(focusPill) {
  const p = $("check-panel");
  if (p.hidden) return;
  p.hidden = true;
  $("status").setAttribute("aria-expanded", "false");
  if (focusPill) $("status").focus();
}

// wireCheckPanel closes it as the bell's panel closes: Esc, a click or the
// focus going elsewhere, or another page.
function wireCheckPanel() {
  const p = $("check-panel");
  const place = () => placeUnder(p, $("status"));
  $("status").addEventListener("click", () => { if (p.hidden) openCheckPanel(); else closeCheckPanel(true); });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && !p.hidden) { e.preventDefault(); closeCheckPanel(true); } });
  document.addEventListener("pointerdown", (e) => { if (!e.target.closest(".status-wrap")) closeCheckPanel(false); });
  p.addEventListener("focusout", (e) => { if (e.relatedTarget && !e.relatedTarget.closest(".status-wrap")) closeCheckPanel(false); });
  window.addEventListener("hashchange", () => closeCheckPanel(false));
  window.addEventListener("resize", place);
  window.addEventListener("scroll", place, { passive: true });
}

// pillInfo gives the pill its whole say for screen readers (its name, the
// same as the hover text, one line after another) and writes the same in
// Settings, Checking for new chats by itself (#auto-last), only when it
// changes. Since v0.24.1 (it "disappears") the Settings line's first
// words, the pill's phrase in full ("Checked for new chats just now"),
// are bold in the look's accent (autoLead).
function pillInfo(s, lines, settingsLine) {
  const label = lines.filter(Boolean).map((x) => /[.:)…]$/.test(x) ? x : x + ".").join(" ");
  if (s.getAttribute("aria-label") !== label) s.setAttribute("aria-label", label);
  const at = $("auto-last");
  const said = settingsLine || "";
  if (at && at.textContent !== said) {
    const lead = autoLead(said);
    at.replaceChildren(...(lead ? [el("b", { class: "auto-lead" }, lead)] : []), said.slice(lead.length));
    at.hidden = !said;
  }
  renderCheckPanel(); // the open panel says the same, never the line before
}

// autoLead is the first words of the Settings line: up to the first " · "
// or the end of its first sentence ("Checking for new chats…", "Check
// for new chats stopped.").
function autoLead(said) {
  const m = /^(.+?)(?= · |(?<=[.…:])(?: |$))/.exec(said);
  return m ? m[1] : said;
}

// pillSay puts a short phrase in the pill when the app could not be asked
// (v0.23.9): the app's own words go in its hover text and name. "Check
// did not start" and "Could not stop" (v0.24.1, Windows test: gone after
// about 2 ms, because the page asks for the status again at once) stay
// for PILL_HOLD_MS, or until the state really changes (a check starts or
// ends), then the normal phrase comes back.
function pillSay(short, words) {
  const s = $("status");
  pillText(short, false);
  s.dataset.tip = words || short;
  s.setAttribute("aria-label", short + (words ? ". " + words : ""));
  if (short === PILL.notStarted || short === PILL.notStopped) {
    clearTimeout(state.pillHoldTimer);
    state.pillHold = { until: Date.now() + PILL_HOLD_MS, was: pillState(state.status) };
    state.pillHoldTimer = setTimeout(() => { state.pillHold = null; renderStatus(); }, PILL_HOLD_MS);
  }
}

// PILL_HOLD_MS is how long a rare pill message stays (v0.24.1): long
// enough to read.
const PILL_HOLD_MS = 6000;

// pillState is what a held message waits on: a check starting or ending,
// a job changing, or the log folders going.
function pillState(st) {
  if (!st) return "";
  const l = st.last || {};
  return [!!st.running, st.running && st.progress ? st.progress.job : "", st.lastAt || "", !!l.error, !!l.stopped, (st.logRoots || []).length > 0].join("|");
}

// pillHeld says whether a held message still stands for this status; a
// real change of state ends it at once.
function pillHeld(st) {
  const h = state.pillHold;
  if (!h) return false;
  if (Date.now() < h.until && pillState(st) === h.was) return true;
  state.pillHold = null;
  clearTimeout(state.pillHoldTimer);
  return false;
}

// renderCheckWarn shows or hides the box under the menu (v0.23.8):
// read problems from the last check for new chats ("Last check had
// problems:" and the plain reason, with See why), or a check that failed
// outright (its own words). It stays while a new check runs and goes by
// itself once a check ends without either; a stopped check is not a
// problem. The words are written only when they change, so a screen
// reader hears them once.
function renderCheckWarn(st, again, lastGood) {
  const l = st && st.last;
  let head = "", why = "", unread = null;
  if (l && l.error) {
    // The system's own words often end with a full stop already
    // ("Access is denied."), so it is dropped before ours (v0.23.9). Not
    // being able to save to the archive has its own plain words, which say
    // when Keepsake tries again.
    head = "The last check for new chats failed:";
    why = l.noSave ? l.noSave + "." + (lastGood ? " " + lastGood : "")
      : endStop(l.error) + " " + again + (lastGood ? " " + lastGood : "");
  } else if (l && !l.stopped && l.problems && l.problems.length) {
    const n = l.problems.length;
    head = "Last check had problems:";
    why = endStop(hideKeys(l.unreadLine || (n === 1 ? "1 could not be read" : num(n) + " could not be read")));
    unread = l.unread || [];
  }
  state.warnUnread = unread;
  const box = $("check-warn");
  if (!head) { box.hidden = true; return; }
  if ($("check-warn-head").textContent !== head) $("check-warn-head").textContent = head;
  if ($("check-warn-why").textContent !== why) $("check-warn-why").textContent = why;
  $("check-warn-see").hidden = !unread;
  box.hidden = false;
}

// endStop ends words with one full stop, never two (v0.23.9: "Access is
// denied.." in the box).
function endStop(words) {
  return String(words || "").replace(/[\s.]+$/, "") + ".";
}

// problemsSaid is how many problems the last check had and what they
// were, for the hover text and the window (v0.23.7):
// "Last check had 2 problems: 1 file and 1 folder could not be read, for
// different reasons; Keepsake tries again at each check."
function problemsSaid(last) {
  const n = (last.problems || []).length;
  return "Last check had " + (n === 1 ? "1 problem" : num(n) + " problems") + ": " +
    endStop(last.unreadLine || (n === 1 ? "1 could not be read" : num(n) + " could not be read"));
}

// openUnread is the small window behind See why in the box under the
// menu (v0.23.6; the status line's until v0.23.8): for each, what (file or folder), where and why in plain
// words, with the system's own words under it; Look again is Check for
// new chats. Archive keys are hidden, as everywhere.
function openUnread(list) {
  const items = list.map((p) => el("li", {},
    // A chat log whose new lines could not be saved to the archive
    // (v0.23.9) is named as the chat log, with its own reason.
    el("b", {}, p.what === "folder" ? "Folder" : p.what === "archive" ? "Chat log not saved" : "File"), p.where ? ": " : "",
    p.where ? el("span", { class: "path" }, hideKeys(p.where)) : null,
    // A capital to start the sentence, but never "MacOS".
    el("p", { class: "unread-why" }, p.reason ? (/^macOS\b/.test(p.reason) ? p.reason : p.reason.charAt(0).toUpperCase() + p.reason.slice(1)).replace(/[\s.]+$/, "") + "." : ""),
    p.system && p.kind !== "other" ? el("p", { class: "small muted" }, "The system said: " + hideKeys(p.system)) : null));
  const folders = list.filter((p) => p.what === "folder").length, saves = list.filter((p) => p.what === "archive").length;
  const files = list.length - folders - saves;
  $("unread-title").textContent = saves ? (files || folders ? "Some chats could not be saved or read" : "Keepsake could not save to its archive folder")
    : folders && !files ? (folders === 1 ? "A folder could not be read" : "Some folders could not be read")
    : files && !folders ? (files === 1 ? "A file could not be read" : "Some files could not be read")
    : files === 1 && folders === 1 ? "A file and a folder could not be read" : "Some files and folders could not be read";
  // How many and why, said once at the top (v0.23.7); each one below has
  // its own reason.
  const last = state.status && state.status.last;
  $("unread-sum").textContent = last && last.problems && last.problems.length ? problemsSaid(last) : "";
  $("unread-list").replaceChildren(...items);
  $("unread").showModal();
}

// noticeNewLines refreshes the results when an update added lines, unless
// the user is reading a result: then it offers to, so nothing moves under
// their eyes.
function noticeNewLines(lines) {
  const before = state.indexLines;
  state.indexLines = lines;
  if (before == null || lines === before || $("view-search").hidden) return;
  loadPeople(true);
  if (!state.searched) { convNewLines(); return; }
  if (state.sel < 0 && state.results.length <= PAGE && !state.searchCtl) runSearch();
  else { state.newLines = true; showSummary(); }
}

// showNearbyBanner is the bell's safety notice when a viewer seems not to
// be saving nearby chat for an avatar (it is a separate checkbox in
// Firestorm): one for each avatar (v1.2.1). It keeps the bell's dot warm
// until it is fixed or turned off with Don't show again.
function showNearbyBanner(last) {
  const gaps = (last && last.noNearby) || [];
  setNotice("nearby", gaps.length ? gaps.map((g) => {
    const words = nearbyWords(g);
    return { id: g.id, warm: true, text: words.text,
      actions: [{ label: NEARBY_WARN.show, run: () => showGapFolder(g) },
        // Firestorm's steps are only offered for a Firestorm avatar.
        words.firestorm ? { label: NEARBY_WARN.fix, href: "#firestorm", primary: true } : null,
        { label: NEARBY_WARN.never, run: () => quietNearby(g.avatar) }].filter(Boolean) };
  }) : null);
}

// showBackupBanner is the polite reminder when there has been no backup
// for over 30 days, or none at all. It waits until the archive holds
// chats, stays away while a backup runs, and can be put off for the rest
// of the visit.
function showBackupBanner(st) {
  const bk = st.backup || {};
  let hidden = false;
  try { hidden = sessionStorage.getItem("keepsake-backup-hidden") === "1"; } catch (e) { /* private window */ }
  if (!bk.due || !st.stats.lines || hidden || (st.running && st.progress.job === "backup")) { setNotice("backup", null); return; }
  const text = !bk.folder ? "Your Keepsake archive has not been backed up yet."
    : !bk.last ? "Nothing has been backed up to your backup folder yet."
    : "Your last Keepsake backup was " + Math.floor((Date.now() - new Date(bk.last)) / 86400000) + " days ago.";
  setNotice("backup", { id: !bk.folder ? "backup-none" : !bk.last ? "backup-empty" : "backup-old",
    text: text + " A backup keeps a second copy of your chats.",
    actions: [{ label: bk.folder ? "Back up now" : "Set up a backup", href: "#settings/storage/backup", primary: true },
      { label: "Not now", run: () => {
        try { sessionStorage.setItem("keepsake-backup-hidden", "1"); } catch (e) { /* private window */ }
        setNotice("backup", null);
      } }] });
}

// showTidyBanner is the gentle reminder to tidy: only when there are
// enough small archive files to be worth merging and no tidy for 30 days
// (the app works that out), never while the backup reminder is up or a
// job runs, and it can be put off for the rest of the visit.
function showTidyBanner(st) {
  const td = st.tidy || {};
  let hidden = false;
  try { hidden = sessionStorage.getItem("keepsake-tidy-hidden") === "1"; } catch (e) { /* private window */ }
  if (!td.due || !st.stats.lines || hidden || st.running || notices.has("backup")) { setNotice("tidy", null); return; }
  setNotice("tidy", { id: "tidy",
    text: (td.last
      ? "Your archive was last tidied " + Math.floor((Date.now() - new Date(td.last)) / 86400000) + " days ago and has many small files again."
      : "Your archive has many small files.") + " Tidy archive merges them into a few larger ones; your chats are not changed.",
    actions: [{ label: "Tidy archive", href: "#settings/storage/tidy", primary: true },
      { label: "Not now", run: () => {
        try { sessionStorage.setItem("keepsake-tidy-hidden", "1"); } catch (e) { /* private window */ }
        setNotice("tidy", null);
      } }] });
}

// ---------- turning an avatar on can't be undone (v0.21.0) ----------

// AVATAR_ON holds every word said before an avatar is turned on, in one
// place, so Settings, the bell, Change History, Import chats and the
// first-run setup all say the same thing. Turning an avatar off can be
// undone; turning one on can't, because chats read into the archive can
// never be taken out again.
const AVATAR_ON = Object.freeze({
  title: (name) => "Use your avatar " + name + "?",
  lead: "Keepsake will read its chats and teleports now and from then on.",
  first: "This cannot be undone.",
  rest: "Once chats are read into your archive, there is no way to remove them, not even one avatar's. Turning the avatar off later only stops new lines and hides it.",
  shortFirst: "This cannot be undone:",
  shortRest: "once read in, its chats stay in your archive for good.",
  importRest: "once added, these chats stay in your archive for good.",
  more: "More",
  yes: "Use it",
  no: "Cancel",
});

// YOUR_AVATAR holds every word about the user's own avatars (v0.21.1), in
// one place, so nothing is said two ways. In Second Life every friend is an
// avatar too, so anything about the user's own avatars says "your" ("Your
// avatar", "All my avatars"); friends and people stay "friends". The
// page's own labels carry data-words="<key>" and are filled from here by
// applyWords, so the HTML never holds a second copy.
const YOUR_AVATAR = Object.freeze({
  row: "Your avatar",
  all: "All my avatars",
  allTip: "Show the chats of all your avatars together.",
  pick: "Choose your avatar",
  rowNote: "Each of your avatars keeps its own chats. “All my avatars” searches everything.",
  calNote: "The same choice as on Search. “All my avatars” shows the friends of every one of your avatars.",
  section: "Your avatars",
  sectionLine: "The avatars you play as. The people you chat with are listed separately, on the Friends tab.",
  filter: "Your avatars",
  found: (name) => "Found chats from another avatar of yours: " + name + ". Use it?",
  offTitle: (name) => "Turn off your avatar " + name + "?",
  turnedOn: (name) => "Turned on your avatar " + name,
  turnedOff: (name) => "Turned off your avatar " + name,
  keptOff: (name) => "Kept the chats of your avatar " + name + " off (Not now)",
  newTip: "Chats from another avatar of yours. Keepsake doesn't read them until you turn it on.",
  leftover: "Turning an avatar off hides it in Search, its lists and everywhere you pick an avatar. A few pages that show what Keepsake already saved (the Calendar's anniversaries and guesses, the Travel list and Stats, Show profile) can still include it, because those are made from your whole archive.",
});

// applyWords fills every element marked data-words="<key>" (its text) or
// data-words-label="<key>" (its aria-label) from YOUR_AVATAR.
function applyWords(root) {
  for (const n of (root || document).querySelectorAll("[data-words]")) n.textContent = YOUR_AVATAR[n.dataset.words];
  for (const n of (root || document).querySelectorAll("[data-words-label]")) n.setAttribute("aria-label", YOUR_AVATAR[n.dataset.wordsLabel]);
}

// avatarWarnBox is the warning in its own box: a bold first sentence (so
// it never relies on colour alone) and the rest. kind "short" is the
// bell's one line with a More button that opens the full words; "import"
// is Import chats' own line.
function avatarWarnBox(id, kind) {
  const box = el("p", { class: "keep-warn", id });
  const full = () => box.replaceChildren(el("strong", {}, AVATAR_ON.first), " " + AVATAR_ON.rest);
  if (kind === "import") box.append(el("strong", {}, AVATAR_ON.shortFirst), " " + AVATAR_ON.importRest);
  else if (kind === "short") {
    box.append(el("strong", {}, AVATAR_ON.shortFirst), " " + AVATAR_ON.shortRest, " ",
      el("button", { type: "button", class: "link small", onclick: () => { full(); box.focus(); } }, AVATAR_ON.more));
    box.tabIndex = -1;
  } else full();
  return box;
}

// confirmAvatarOn asks before an avatar is turned on, with the warning.
// Nothing is read unless the answer is Use it.
function confirmAvatarOn(name) {
  return confirmBox(AVATAR_ON.title(name), [AVATAR_ON.lead, avatarWarnBox("avatar-on-warn")], AVATAR_ON.yes, AVATAR_ON.no);
}

// turnsAvatarOn says whether Undo or Redo of a Change History entry would
// turn an avatar on: undoing "Turned off" (but not "Kept … off (Not now)",
// which only asks again) or redoing "Turned on".
function turnsAvatarOn(action, e) {
  return action === "undo" ? e.to === "off" && e.via !== "notnow" : e.to === "on";
}

// showAvatarBanner asks about a new avatar folder (v0.21.0): one found in
// a chat log folder that is not on the list in Settings, Avatars. It is
// never read until the user says Use it; Not now keeps it off and lists
// it in Settings, Avatars. One folder at a time.
function showAvatarBanner(st) {
  const fresh = st.newAvatars || [];
  if (!fresh.length) { setNotice("avatar", null); return; }
  const a = fresh[0];
  const answer = async (body, done) => {
    let r;
    try { r = await api("/api/avatars/use", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }); }
    catch (e) { showNotice("That was not changed", e.message); return; }
    setNotice("avatar", null);
    if (done) done(r);
    avatarsChanged();
  };
  const label = a.label || avLabel(a.name);
  setNotice("avatar", { id: a.id, warn: true, beta: a.beta,
    text: YOUR_AVATAR.found(label) + (fresh.length > 1 ? " (" + num(fresh.length - 1) + " more after this.)" : ""),
    // An Aurora account (v0.21.2): the bell can name it before Use it.
    // Every avatar (v0.23.2; an Aurora account since v0.21.2): the bell
    // can name it before Use it.
    name: { ref: a.name, own: a.own || "", def: a.default || "", account: !!a.account },
    actions: [
      { label: "Use it", primary: true, run: () => answer({ name: a.name, on: true, via: "bell" }) },
      { label: "Not now", run: () => answer({ name: a.name, on: false, via: "notnow" }) }] });
}

// ---------- viewer folders (v0.21.1) ----------

// VIEWER_WORDS are the bell's words about viewer folders, in one place.
// Aurora (v0.21.2) is read like Firestorm, marked Beta (BETA below).
const VIEWER_WORDS = Object.freeze({
  found: (name) => "Found a new viewer folder: " + name + ". Add it?",
  aurora: (n) => "Found a new viewer folder: Aurora (" + (n === 1 ? "1 account" : num(n) + " accounts") + "). Add it?",
  gone: (name) => "The folder " + name + " is not there any more. Your archive is untouched.",
});

// BETA is the Beta tag's words (v0.21.2), wherever Aurora is named: the
// Welcome guide, the bell, Settings, Help. betaPill draws the small tag
// (the look's --attn pink, app.css .beta-pill) with the explanation on
// hover; betaNote is the same explanation as a visible line.
const BETA = Object.freeze({
  tag: "Beta",
  explain: "Beta: as far as we can see, Aurora's chat logs line up with Firestorm's format, so Keepsake should read them just like Firestorm's. We haven't been able to test it on a live Aurora install, so tell us if something looks off.",
});
function betaPill(id) {
  return el("span", { class: "beta-pill", id, "data-tip": BETA.explain }, BETA.tag);
}
function betaNote(id) {
  return el("p", { class: "beta-note small", id }, BETA.explain);
}

// avLabel is how the page names an avatar (v0.21.2). Aurora names each
// account's folder with the avatar's key; the page never shows the key,
// only "Aurora account 2" (v0.23.1: a number Keepsake gives each account
// and keeps) or the name the user gave it (/api/status avatarLabels).
// Every other avatar is its folder name. Before the app has sent a label,
// a key-named folder is taken to be Aurora's, the one viewer known to name
// folders that way (v0.22.0), and shows as "Aurora account" alone.
const ACCOUNT_KEY = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
function avLabel(name) {
  name = name || "";
  const known = knownLabel(name);
  if (known) return known;
  return ACCOUNT_KEY.test(name) ? "Aurora account" : name;
}

// knownLabel is the app's label for an account, whatever case its key is
// written in.
function knownLabel(name) {
  const labels = state.avatarLabels || {};
  if (labels[name]) return labels[name];
  const low = String(name || "").toLowerCase();
  for (const k of Object.keys(labels)) if (k.toLowerCase() === low) return labels[k];
  return "";
}

// ACCOUNT_END_LEN is how many of an account key's last characters the
// page shows (v0.23.2: "the last 5"). The one number is the app's
// viewers.AccountEndLen: the server writes it into index.html's
// account-end-len meta, and it is read here. Anything but 1 to 12 shows
// no ending at all, so a whole key can never come out of it.
const ACCOUNT_END_LEN = (() => {
  const m = document.querySelector('meta[name="account-end-len"]');
  const n = m ? parseInt(m.content, 10) : 0;
  return n >= 1 && n <= 12 ? n : 0;
})();

// keyEnd is an account's ending as the page says it (v0.23.2): "ending in
// 3ff23", from the end the app sent (viewers.KeyEnd). Lower-case, never
// the whole key. It goes beside the account's name where there is room
// (the picker's heading, Settings, the Rename window) and in the hover
// tip where there is not (the Your avatar row and other compact places).
function keyEnd(end) {
  return end ? "ending in " + String(end).toLowerCase() : "";
}

// shownPath is a folder path as the page shows it (v0.21.2): a folder
// named with an Aurora account's key shows as its label and the key's
// ending, "Aurora account 2 ending in 3ff23", so a whole key is never on
// screen, even inside a path. Only the words on screen change; the real
// path is still what is sent back.
function shownPath(p) {
  return String(p || "").split(/([\\/])/).map((part) => {
    if (!ACCOUNT_KEY.test(part)) return part;
    const end = ACCOUNT_END_LEN ? keyEnd(part.slice(-ACCOUNT_END_LEN)) : "";
    return [knownLabel(part) || "Aurora account", end].filter(Boolean).join(" ");
  }).join("");
}

// folderGroups puts a list's folder rows under their avatar (v0.23.2:
// "same account must LOOK like one account with one name"): an Aurora
// account with two grid folders is one heading with both folders under
// it, not two rows that each say "Aurora account 2". rows are the app's
// rows (PickRow); a folder row names its avatar in group. Each group is
// { key, items: [{ r, i }] }, i the row's place in rows; a row that is no
// folder (one avatar's own row) is a group of its own with key null. The
// groups keep the order the app sent.
function folderGroups(rows) {
  const out = [], by = new Map();
  (rows || []).forEach((r, i) => {
    const k = r.kind === "folder" && r.group ? r.group : null;
    if (!k) { out.push({ key: null, items: [{ r, i }] }); return; }
    let g = by.get(k);
    if (!g) { g = { key: k, items: [] }; by.set(k, g); out.push(g); }
    g.items.push({ r, i });
  });
  return out;
}

// groupHead is an avatar's heading line over its folders (v0.23.2): its
// name or label, an account's key ending ("ending in 3ff23", as part of
// the line, not small print), "N folders" when it has more than one, and
// anything more (the picker's one Name this account box).
function groupHead(r, count, id, ...more) {
  return el("div", { class: "vp-head", id },
    el("b", { class: "vp-head-name" }, r.label),
    r.keyEnd ? el("span", { class: "acct-end", id: id + "-end" }, keyEnd(r.keyEnd)) : null,
    count > 1 ? el("span", { class: "muted small vp-head-count" }, num(count) + " folders") : null,
    ...more);
}

// Show me this folder (v0.22.4): a small link next to every
// chat log folder Keepsake lists (the viewer picker, Find my chat logs
// myself, Settings, Chats and the bell), so people can check a folder is
// the right one. The page sends the folder's ref, never a path: the app
// opens only a folder it knows. The words live here, in one place.
const FOLDER_WORDS = {
  show: "Show me this folder",
  gone: "This folder is not there any more. It may have been moved.",
  failed: "That folder could not be opened.",
};

// HELP_WORDS (v0.22.6: "a hand-hold walk-through, do not
// skimp"): every word the viewer picker and Settings, Chats use to walk
// someone through finding their chats folder, in one place, so they can
// be edited. Plain words: "chats folder", never "path" or "directory".
// The viewer menu paths come from public forum posts, so they say
// "usually" until someone checks them by eye in the real viewers.
const HELP_WORDS = {
  firstLine: "Not right, or a viewer says nothing was found? No problem. The next screens let you check the folder and add the right one.",
  foundTitle: "What we found",
  lookedIn: "We looked in this folder:",
  lookedNowhere: (name) => "We looked in the usual places on this computer and did not find a chats folder for " + name + ".",
  // Other (v0.99.4): the one way in for a folder somewhere else.
  otherAbout: "Use this if you have moved where your viewer saves its chat logs.",
  otherStart: "Add the folder that holds your chats. Keepsake looks in the folders inside it too, and shows you what it found before anything is added.",
  otherAdd: "Add a folder",
  otherNone: (go) => "Nothing added here yet. Press Add a folder, or " + go + " to go on without one.",
  rightTitle: "Is this right?",
  // Add the ticked ones is the yes (v0.99.8).
  rightAsk: "If this is the folder where your viewer saves your chats, tick the ones to keep above, then press Add the ticked ones.",
  no: "Wrong folder? Choose another",
  noDone: "Choose the folder below. Browse… lets you click your way to it.",
  folderLabel: "Your chats folder",
  folderBox: "Chats folder",
  forwardTitle: "Where next",
  skip: "Skip this viewer",
  later: "Do this later",
  laterSays: "Keepsake stays empty. Add your chats any time with Settings > Chats or the Add my chats button.",
  // The stuck-proof panel: calm, not an error.
  stuckTitle: (name) => "We found " + name + ", but no chats yet. Here is how to fix that.",
  stuckTitleNotFound: (name) => "We could not find " + name + "'s chats yet. Here is how to fix that.",
  stuckTitleFolder: "There are no chats in this folder yet. Here is how to fix that.",
  computerAsk: "Is this the right computer?",
  computerSays: "Chats are saved on the computer where you use your viewer. If you chat on another computer, its chats are there, not here.",
  computerBtn: "Chats from another computer?",
  computerMore: "Install Keepsake there too and point it at the same archive folder, on a drive both computers can open (not a cloud folder such as Dropbox or OneDrive, which can interrupt Keepsake). Or copy that computer's chats folder over, and add it with Other in the list of viewers.",
  movedAsk: "Did you move your chats folder?",
  movedSays: "Then show Keepsake where it is now. A good chats folder holds files like “Firstname Lastname.txt” and “chat.txt”, usually inside one folder per avatar.",
  movedBtn: "Choose the folder myself",
  savingAsk: "Is your viewer saving chats at all?",
  savingSays: "Your viewer only saves chats when chat saving is turned on.",
  savingBtn: "How to check in your viewer",
  savingHow: {
    firestorm: "Firestorm: usually Preferences > Network & Files > Directories. “Conversation logs and transcripts location” shows (and can change) the chats folder. Chat saving is usually under Preferences > Privacy, Logs & Transcripts (“save chat logs”).",
    secondlife: "Second Life Viewer: usually Me > Preferences (Ctrl-P), then the Privacy tab. It shows where chats are saved and whether they are saved at all.",
    aurora: "Aurora: look in the viewer's Preferences for where it saves chat logs, and that saving is turned on.",
  },
  reinstall: "A clean reinstall of a viewer may have removed old chats, and a reinstall may put a moved chats folder back to the usual place.",
  stillAsk: "Still stuck?",
  stillSays: "Nothing is lost. Settings > Chats and the Add my chats button bring this back any time.",
  stillBtn: "Skip this viewer for now",
  // After Browse: what Keepsake sees in the folder chosen.
  sees: (files) => "Looks like chat logs: " + (files === 1 ? "1 chat file" : num(files) + " chat files") + ".",
  seesNone: "No chat files in this folder.",
  inner: "I found chats in a folder inside this one. Use that folder?",
  innerBtn: "Use that folder",
  // Settings, Chats: a folder Keepsake reads that holds no chats yet.
  settingsStill: "Hide this for now",
  settingsStillSays: "Nothing is lost. The folder stays on your list, and Keepsake checks it again every time.",
  settingsChoose: "Choose the right folder",
};

// countsLine is "1 avatar, 3 chat files" (accounts for Aurora).
function countsLine(viewer, avatars, files) {
  const who = viewer === "aurora" ? (avatars === 1 ? "1 account" : num(avatars) + " accounts") : (avatars === 1 ? "1 avatar" : num(avatars) + " avatars");
  return who + ", " + (files === 1 ? "1 chat file" : num(files) + " chat files");
}

// stuckPanel is the calm panel for a viewer or folder with no chats
// (v0.22.6): four numbered steps, each with its own button, so nobody is
// left at a dead end. o: { id, viewer, name, kind: "found" | "notfound" |
// "folder", onChoose, onStill, stillLabel, stillSays, chooseLabel }.
function stuckPanel(o) {
  const W = HELP_WORDS;
  const id = o.id || "stuck";
  const title = o.kind === "notfound" ? W.stuckTitleNotFound(o.name) : o.kind === "folder" ? W.stuckTitleFolder : W.stuckTitle(o.name);
  // more is a button that shows (and hides) its own few lines.
  const more = (bid, label, lines) => {
    const box = el("div", { class: "stuck-more", id: bid + "-more", hidden: "" }, ...lines.map((t) => el("p", { class: "small" }, t)));
    const b = el("button", { type: "button", class: "ghost pill small-btn", id: bid, "aria-expanded": "false", "aria-controls": bid + "-more" }, label);
    b.addEventListener("click", () => {
      box.hidden = !box.hidden;
      b.setAttribute("aria-expanded", String(!box.hidden));
    });
    return [b, box];
  };
  const act = (bid, label, run) => {
    const b = el("button", { type: "button", class: "ghost pill small-btn", id: bid }, label);
    b.addEventListener("click", run);
    return b;
  };
  const how = (W.savingHow[o.viewer] ? [W.savingHow[o.viewer]] : Object.values(W.savingHow)).map((t) => ON_MAC ? t.replace(" (Ctrl-P)", "") : t);
  const step = (n, ask, says, ...ctl) => el("li", { class: "stuck-step", id: id + "-step-" + n },
    el("b", {}, ask), el("p", { class: "small" }, says), el("div", { class: "stuck-acts" }, ...ctl.flat()));
  return el("section", { class: "stuck", id, role: "region", "aria-labelledby": id + "-title" },
    el("h3", { id: id + "-title", class: "stuck-title" }, title),
    el("ol", { class: "stuck-steps" },
      step(1, W.computerAsk, W.computerSays, more(id + "-computer", W.computerBtn, [W.computerMore])),
      step(2, W.movedAsk, W.movedSays, o.onChoose ? act(id + "-choose", o.chooseLabel || W.movedBtn, o.onChoose) : []),
      step(3, W.savingAsk, W.savingSays, more(id + "-saving", W.savingBtn, how.concat([W.reinstall]))),
      step(4, W.stillAsk, o.stillSays || W.stillSays, o.onStill ? act(id + "-still", o.stillLabel || W.stillBtn, o.onStill) : [])));
}

// folderGoneNote is the kind words for a folder not there now.
function folderGoneNote(id) {
  return el("span", { class: "note small folder-gone", id: id || null, role: "status" }, FOLDER_WORDS.gone);
}

// showFolderLink is the link for one folder, by ref; id names it for the
// self-test. A folder not there any more puts the kind words in its place.
function showFolderLink(ref, id) {
  if (!ref) return null;
  const b = el("button", { type: "button", class: "link small show-folder", id: id || null, "data-folder": ref }, FOLDER_WORDS.show);
  b.addEventListener("click", async (e) => {
    e.preventDefault();
    e.stopPropagation();
    let r;
    try { r = await postJSON("/api/reveal-folder", { key: "chat", ref }); }
    catch (err) { if (window.message) message(FOLDER_WORDS.failed, true); return; }
    if (r && r.gone) b.replaceWith(folderGoneNote(id ? id + "-gone" : null));
  });
  return b;
}

// hideKeys puts an account's label in place of every whole key in a
// message built from folder names (an update's notes, v0.21.2), so a key
// is never on screen.
const ANY_KEY = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/ig;
function hideKeys(text) {
  return String(text || "").replace(ANY_KEY, (k) => avLabel(k));
}

// nearbyWords is the warning that nearby chat may not be saved for one
// avatar (v0.21.2: for the bell and Settings, by label, never a key; v1.2.1:
// one avatar at a time, with the folder that has its newest IMs, a key in
// the path hidden as everywhere). Firestorm gets its own name and its fix
// (Steps 1 to 3 in Settings); an Aurora account, or any avatar named by its
// key, gets the viewer-neutral line, as Keepsake doesn't know Aurora's
// setting.
const NEARBY_WARN = Object.freeze({
  show: "Show folder",
  fix: "How to fix it",
  never: "Don't show again",
  again: "Warn me again",
  off: "Nearby chat warning is off",
  quiet: (label) => "Keepsake won't warn you about nearby chat for " + label + " on this computer again. To turn the warning back on, press Warn me again beside this avatar in Settings › Chats › Your avatars.",
});
function nearbyWords(gap) {
  const firestorm = !ACCOUNT_KEY.test(gap.avatar);
  return { firestorm, text: (firestorm ? "Firestorm" : "Your viewer") + " may not be saving nearby chat for " + avLabel(gap.avatar) +
    ". The folder “" + hideKeys(gap.folder) + "” has recent IMs but no recent nearby chat (chat.txt)." +
    (firestorm ? "" : " Check that saving nearby chat is turned on in your viewer's chat log settings.") };
}

// showGapFolder opens the folder a nearby chat warning is about.
async function showGapFolder(gap) {
  let r;
  try { r = await postJSON("/api/reveal-folder", { key: "chat", ref: gap.ref }); } catch (e) { showNotice(NEARBY_WARN.show, FOLDER_WORDS.failed); return; }
  if (r && r.gone) showNotice(NEARBY_WARN.show, FOLDER_WORDS.gone);
}

// quietNearby is Don't show again: for one avatar, on this computer, until
// Warn me again on its row in Settings.
async function quietNearby(name) {
  try { await postJSON("/api/avatars/nearby", { name, on: false }); } catch (e) { showNotice("That was not changed", e.message); return; }
  await refreshStatus();
  if (window.loadSettings && !$("view-settings").hidden) loadSettings();
  showNotice(NEARBY_WARN.off, NEARBY_WARN.quiet(avLabel(name)));
}

// NAME_WORDS are every word the page says about naming an avatar
// (v0.23.1 for Aurora's accounts, v0.23.2 for every avatar), in one
// place. An account is named with "Name this account"; any other avatar
// with "Show this avatar as". Either way it is a label; an account's also
// says which lines are the user's own (v1.2.3).
const NAME_WORDS = Object.freeze({
  box: "Name this account",
  showAs: "Show this avatar as",
  boxFor: (account) => account ? "Name this account" : "Show this avatar as",
  hint: "Give each account your avatar’s name, the way it shows in front of your own lines in your chats. It also tells Keepsake which lines are yours. You can change it any time in Settings > Chats.",
  onlyShows: "Only changes what Keepsake shows. Your chats and files are never changed.",
  // yours is for an account named with a key (v1.2.3): it is always the
  // user's own, so its name also says which lines are theirs.
  yours: "This is one of your own accounts. Type your avatar’s name the way it shows in front of your own lines in your chats: it also tells Keepsake which lines are yours. Your chats and files are never changed.",
  tip: (def, account) => (account ? "Also tells Keepsake which lines are yours." : "Only changes what Keepsake shows.") + " Your chats and files are never changed. Leave it empty to go back to “" + (def || "Aurora account") + "”.",
  saved: (r) => r.changed ? "Saved. Keepsake now shows “" + r.label + "”. Your chats and files are never changed." : "Nothing to change.",
  // knownAs is the original name, as small print or a hover tip, beside
  // a name the user gave.
  knownAs: (def) => "known as “" + def + "”",
  original: "Back to the original name",
  rename: "Rename",
  renameLabel: (label) => "Rename " + label,
  renameTitle: (account) => account ? "Name this account" : "Show this avatar as",
  rules: (def) => "Up to 60 characters of plain text. A name another avatar shows or is called can't be used. Leave it empty, or press Back to the original name, to show “" + def + "” again.",
  // chipTip is a chip's hover tip: the ending of an account's key, and
  // the original name of an avatar the user named; then, on a line of its
  // own, how to rename it (v0.23.3).
  chipTip: (label, info) => [label, info.own ? NAME_WORDS.knownAs(info.default) : "", keyEnd(info.keyEnd)].filter(Boolean).join(", ") + "\n" + NAME_WORDS.rightClick,
  rightClick: "Right-click to rename",
  // renameTip is the tip of Settings' Rename button (v0.23.3).
  renameTip: (account) => account ? "Name this account: it also tells Keepsake which lines are yours." : "Show this avatar as another name: only changes what Keepsake shows.",
  history: (e) => e.to && e.from ? "Renamed “" + e.name + "” from “" + e.from + "” to “" + e.to + "”"
    : e.to ? "Renamed “" + e.name + "” to “" + e.to + "”" : "Went back to the original name “" + e.name + "” (was “" + (e.from || "") + "”)",
});

// nameAccount is Name this account (v0.21.2), and since v0.23.2 Show this
// avatar as for any avatar: a label only, kept on this computer. It never
// renames or touches a folder or a chat file; an empty name puts the
// original back. ref is the avatar's name or ref; via says where ("bell",
// "chip" or "" for Settings), for Change History.
async function nameAccount(ref, label, via) {
  const r = await postJSON("/api/avatars/label", { ref, label: (label || "").trim(), via: via || "" });
  await refreshStatus();
  if ($("inbox").open) loadInbox();
  if (r.changed) redrawOwn();
  return r;
}

// accountNameField is the small name box with its Save button (Settings,
// the bell): "Name this account" for an Aurora account, "Show this avatar
// as" for any other avatar (v0.23.2, account false). def is what it shows
// with no name of the user's ("Aurora account 2", or its own name), shown
// in the empty box.
function accountNameField(idBase, ref, own, done, def, via, account) {
  account = account !== false;
  const words = NAME_WORDS.boxFor(account);
  const input = el("input", { type: "text", id: idBase, class: "acct-name", spellcheck: "false", maxlength: "60", placeholder: def || words, "aria-label": words + (def ? " (now “" + def + "”)" : "") });
  input.value = own || "";
  const save = async () => {
    let r;
    try { r = await nameAccount(ref, input.value, via); } catch (e) { showNotice("The name was not saved", e.message); return; }
    if (done) done(r);
  };
  input.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); save(); } });
  const btn = el("button", { type: "button", id: idBase + "-save", class: "ghost pill small-btn", "aria-label": account ? "Save this account's name" : "Save the name Keepsake shows for this avatar", "data-tip": NAME_WORDS.tip(def, account) }, "Save");
  btn.addEventListener("click", save);
  return el("span", { class: "acct-name-row" },
    el("label", { for: idBase, class: "small" }, words + " "), input, " ", btn);
}

// renameAvatar opens the Rename window for any avatar where it shows
// (v0.23.1 for accounts, v0.23.2 for every avatar: the chip's right-click
// menu; v0.23.3: also the Rename button on its row in Settings, Chats,
// Your avatars): its original name (and an account's key ending), a box,
// Save, Cancel and Back to the original name. Esc or Cancel closes it with
// nothing changed; focus goes back to the button that opened it. opts:
// via for Change History ("chip", the default, or "" for Settings), info
// when the page's status does not know the avatar yet, and done, called
// with the answer instead of the Saved window.
function renameAvatar(name, opts) {
  opts = opts || {};
  const via = typeof opts.via === "string" ? opts.via : "chip";
  const info = (state.accounts || {})[name] || opts.info || {};
  const account = !!info.account || ACCOUNT_KEY.test(name);
  const def = info.default || avLabel(name);
  const d = $("rename"), input = $("rename-input");
  $("rename-title").textContent = NAME_WORDS.renameTitle(account);
  $("rename-text").textContent = account ? NAME_WORDS.yours : NAME_WORDS.onlyShows;
  $("rename-known").textContent = [NAME_WORDS.knownAs(def), keyEnd(info.keyEnd)].filter(Boolean).join(", ");
  $("rename-label").textContent = NAME_WORDS.boxFor(account);
  $("rename-hint").textContent = NAME_WORDS.rules(def);
  input.value = info.own || "";
  input.placeholder = def;
  $("rename-original").disabled = !info.own;
  const back = document.activeElement;
  d.onclose = async () => {
    const how = d.returnValue;
    if (back && back.focus && document.contains(back)) back.focus();
    if (how !== "ok" && how !== "original") return;
    let r;
    try { r = await nameAccount(name, how === "original" ? "" : input.value, via); } catch (e) { showNotice("The name was not saved", e.message); return; }
    if (opts.done) opts.done(r);
    else showNotice("Saved", NAME_WORDS.saved(r).replace(/^Saved\. /, ""));
  };
  d.returnValue = "";
  d.showModal();
  input.select();
}

// sessionHidden says whether a notice was put away for this visit (Not
// now, Hide): it comes back at the next launch, whose page has its own
// address and so its own session.
function sessionHidden(id) {
  try { return sessionStorage.getItem("keepsake-hidden-" + id) === "1"; } catch (e) { return false; }
}
function hideForVisit(id) {
  try { sessionStorage.setItem("keepsake-hidden-" + id, "1"); } catch (e) { /* private window */ }
}

// showViewerBanner asks about a viewer folder Keepsake found that was
// never answered (v0.21.1). It is never read until Add it; Not now puts
// the question away for the rest of the visit. Aurora's is read like
// Firestorm's since v0.21.2, with the Beta tag.
function showViewerBanner(st) {
  const fresh = (st.newViewers || []).filter((v) => !sessionHidden(v.notice));
  if (!fresh.length) { setNotice("viewer", null); return; }
  const v = fresh[0];
  const more = fresh.length > 1 ? " (" + num(fresh.length - 1) + " more after this.)" : "";
  const answer = async (action) => {
    let r;
    try { r = await postJSON("/api/viewers", { id: v.id, action }); }
    catch (e) { showNotice("That was not changed", e.message); return; }
    setNotice("viewer", null);
    avatarsChanged();
    if (r && r.reading) poll();
  };
  const notNow = { label: "Not now", run: () => { hideForVisit(v.notice); setNotice("viewer", null); refreshStatus(); } };
  setNotice("viewer", v.kind === "aurora"
    ? { id: v.notice, beta: true, text: VIEWER_WORDS.aurora(v.avatars) + more, actions: [{ label: "Add it", primary: true, run: () => answer("add") }, notNow] }
    : { id: v.notice, beta: !!v.beta, text: VIEWER_WORDS.found(v.name) + more, actions: [{ label: "Add it", primary: true, run: () => answer("add") }, notNow] });
}

// showFolderBanner asks about a chat folder that appeared inside a folder
// Keepsake reads with its subfolders, such as a new grid's folder in an
// Aurora account (v0.22.2). It is never read by itself: Show me opens the
// picker's list for that folder, where it can be ticked; Not now keeps it
// unread and stops asking.
function showFolderBanner(st) {
  const fresh = (st.newFolders || []).filter((f) => !sessionHidden(f.notice));
  if (!fresh.length) { setNotice("folder", null); return; }
  const f = fresh[0];
  const more = fresh.length > 1 ? " (" + num(fresh.length - 1) + " more after this.)" : "";
  const aurora = f.viewer === "aurora";
  const show = () => {
    hideForVisit(f.notice);
    setNotice("folder", null);
    if (window.openPicker) openPicker(aurora ? "aurora" : "other", aurora ? "" : (st.logRoots || [])[f.root] || "");
  };
  const notNow = async () => {
    try { await postJSON("/api/picker/notnow", { root: f.root }); }
    catch (e) { showNotice("That was not changed", e.message); return; }
    setNotice("folder", null);
    refreshStatus();
  };
  setNotice("folder", { id: f.notice, beta: aurora, folder: f.folder,
    text: "Found a new chat folder. Want it?" + (f.count > 1 ? " (" + num(f.count) + " new folders.)" : "") + more,
    actions: [{ label: "Show me", primary: true, run: show }, { label: "Not now", run: notNow }] });
}

// showGoneBanner says when a chat log folder is not there any more. The
// archive is never touched. Hide puts it away for the rest of the visit.
function showGoneBanner(st) {
  const gone = (st.goneFolders || []).filter((g) => !sessionHidden(g.id));
  if (!gone.length) { setNotice("gone", null); return; }
  const g = gone[0];
  setNotice("gone", { id: g.id, warm: true,
    text: VIEWER_WORDS.gone(g.name) + (gone.length > 1 ? " (" + num(gone.length - 1) + " more after this.)" : ""),
    actions: [{ label: "Hide", run: () => { hideForVisit(g.id); setNotice("gone", null); } },
      { label: "Choose another", href: "#settings/chats/logs", primary: true }] });
}

// avatarsChanged brings the page up to date after an avatar was turned on
// or off (the bell, Settings, Change History).
async function avatarsChanged() {
  await refreshStatus();
  refreshView();
  if (window.travelChanged) travelChanged();
  if (window.loadSettings && !$("view-settings").hidden) loadSettings();
}

// avatarUndo undoes or redoes an avatar switch from Change History.
// labelUndo undoes or redoes an account's name from Change History
// (v0.23.1).
async function labelUndo(action, e) {
  try { await postJSON("/api/avatars/label/undo", { id: e.id, redo: action === "redo" }); }
  catch (err) { showNotice("That was not changed", err.message); return; }
  await refreshStatus();
  redrawOwn();
  loadInbox();
  if (window.loadSettings && !$("view-settings").hidden) loadSettings();
}

async function avatarUndo(action, e) {
  const id = e.id;
  if (turnsAvatarOn(action, e) && !(await confirmAvatarOn(avLabel(e.name)))) return;
  try {
    await api("/api/avatars/undo", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ id, redo: action === "redo" }) });
  } catch (err) {
    showNotice("That was not changed", err.message);
    return;
  }
  loadInbox();
  avatarsChanged();
}

// ---------- dates and times from anywhere (v0.23.0) ----------

// DATE_WORDS are every word the page says about dates like 03/04/2026 and
// date styles Keepsake does not know, in one place so they can be edited.
// A folder is named by its last part; a date only as its digits and
// separators; never a chat's text or a name.
const DATE_WORDS = {
  bell: (f) => "We found dates like " + f.sample + " in your chats folder “" + f.name + "”. Is that " + f.dayFirst + " or " + f.monthFirst + "?",
  bellAnswer: "Answer",
  title: "Which date is it?",
  lead: (f) => "Your chats in “" + f.name + "” write dates like " + f.sample + ". Keepsake could not tell from them whether the day or the month comes first, so those lines show no date for now. Which is it?",
  note: "Your answer only changes the dates Keepsake shows for these lines. Your chat files and your archive never change. You can change it any time in Settings, Chats, or undo it in Change History.",
  unsure: "I am not sure",
  later: "Not now",
  saved: (f, o) => "Dates like " + f.sample + " now read as " + (o === "dmy" ? f.dayFirst : f.monthFirst) + ".",
  savedUnsure: "Those lines keep no date for now, and Keepsake asks again if more of them turn up.",
  savedAuto: "Keepsake works out the dates in this folder by itself again.",
  // Settings > Chats > Dates in your chats (v0.23.1): every folder,
  // always, with what Keepsake decided, why, and the choice.
  intro: "Some chats write dates like 03/04/2026, where the day or the month could come first. Keepsake works this out by itself. If it got a folder wrong, choose Day first or Month first for it here. Your chat files and your archive never change, and you can undo any choice in Change History.",
  noFolders: "No chats folders yet. Once you add one, it shows here.",
  loading: "Looking at your chats folders…",
  auto: "Automatic",
  dayFirst: "Day first",
  monthFirst: "Month first",
  choiceLabel: (f) => "How dates are read in “" + f.name + "”",
  choiceTip: (f, o) => o === "auto" ? "Keepsake works it out by itself (the usual choice)."
    : "Dates like " + f.sample + " read as " + (o === "dmy" ? f.dayFirst : f.monthFirst) + ", wherever the chats themselves do not show the order.",
  // why is what Keepsake decided, in plain words, and why.
  why: (f) => {
    const read = (o) => o === "dmy" ? "day first" : "month first";
    if (f.why === "answer") return "You chose this: " + read(f.order) + ".";
    if (f.why === "region") return "From your computer's region: " + read(f.order) + ".";
    if (f.why === "open") return f.answer === "unsure" ? "Not decided: you said you were not sure." : "Not decided yet: Keepsake could not tell.";
    if (f.answer === "dmy" || f.answer === "mdy") return "Read from your files. You chose " + read(f.answer) + ", which is used if a date ever needs it.";
    return "Read from your files.";
  },
  // detail says what that means for the lines.
  detail: (f) => {
    if (f.why === "files") return "Every date in these chats shows its own order, so nothing needs a choice now.";
    if (f.why === "open") return plural(f.lines, "line") + " with dates like " + f.sample + (f.lines === 1 ? " shows" : " show") + " no date for now. Choose Day first or Month first to date them.";
    return "Dates like " + f.sample + " read as " + (f.order === "dmy" ? f.dayFirst : f.monthFirst) + " (" + plural(f.lines, "line") + ").";
  },
  history: (e) => e.to === "unsure" ? "Said you are not sure how dates are written in “" + (e.name || "") + "”"
    : e.to === "auto" ? "Let Keepsake work out the dates in “" + (e.name || "") + "” by itself again"
    : "Said dates in “" + (e.name || "") + "” are written " + (e.to === "dmy" ? "day first (like 3 April)" : "month first (like March 4)"),
  unknownStyle: "Some lines use a date or time style Keepsake does not know yet. They are kept just as written, without a date. Please tell us about it, so a later Keepsake can read them.",
  unknownHelp: "What Keepsake reads",
  hide: "Hide",
};

// datesView is the last /api/dates answer, and datesSig the lines count
// it was asked at, so it is asked again only when that changes.
let datesView = null, datesSig = "";

// loadDates asks which chat log folders have dates nothing settles, and
// puts up the bell's question for the first one not answered.
async function loadDates(sig) {
  if (sig != null && sig === datesSig) return;
  try { datesView = await api("/api/dates"); } catch { return; }
  if (sig != null) datesSig = sig;
  showDatesBanner();
  if (window.renderDates) renderDates();
}

// showDatesBanner is the calm bell notice for a folder whose day/month
// order nothing settles; Answer opens the question in a window. Not now
// puts it away for the rest of the visit.
function showDatesBanner() {
  const ask = ((datesView && datesView.folders) || []).filter((f) => f.ask && !sessionHidden(f.noticeId));
  if (!ask.length) { setNotice("dates", null); return; }
  const f = ask[0];
  setNotice("dates", { id: f.noticeId, text: DATE_WORDS.bell(f) + (ask.length > 1 ? " (" + num(ask.length - 1) + " more after this.)" : ""),
    actions: [{ label: DATE_WORDS.bellAnswer, primary: true, run: () => { closeBell(false); askDates(f); } },
      { label: DATE_WORDS.later, run: () => { hideForVisit(f.noticeId); setNotice("dates", null); } }] });
}

// askDates opens "Which date is it?" for one folder.
function askDates(f) {
  const d = $("dates-ask");
  $("dates-ask-title").textContent = DATE_WORDS.title;
  $("dates-ask-lead").textContent = DATE_WORDS.lead(f);
  $("dates-ask-dmy").textContent = f.dayFirst;
  $("dates-ask-mdy").textContent = f.monthFirst;
  $("dates-ask-note").textContent = DATE_WORDS.note;
  $("dates-ask-unsure").textContent = DATE_WORDS.unsure;
  $("dates-ask-later").textContent = DATE_WORDS.later;
  const answer = async (order) => {
    d.close();
    await setDateOrder(f, order, "bell");
  };
  $("dates-ask-dmy").onclick = () => answer("dmy");
  $("dates-ask-mdy").onclick = () => answer("mdy");
  $("dates-ask-unsure").onclick = () => answer("unsure");
  $("dates-ask-later").onclick = () => { hideForVisit(f.noticeId); setNotice("dates", null); d.close(); };
  d.showModal();
  $("dates-ask-dmy").focus();
}

// setDateOrder saves an answer (the bell's or Settings') and shows the
// dates again once the index has them.
async function setDateOrder(f, order, via) {
  let r;
  try { r = await postJSON("/api/dates/order", { folder: f.folder, order, via }); }
  catch (e) { showNotice("That was not changed", e.message); return; }
  const words = order === "unsure" ? DATE_WORDS.savedUnsure : order === "auto" ? DATE_WORDS.savedAuto : DATE_WORDS.saved(f, order);
  if (window.message && !$("view-settings").hidden) message("Saved. " + words); else showNotice("Saved", words);
  datesSig = "";
  if (r && r.redating) poll();
  loadDates();
}

// dateUndo undoes or redoes a day/month answer from Change History.
async function dateUndo(action, e) {
  try { await postJSON("/api/dates/undo", { id: e.id, redo: action === "redo" }); }
  catch (err) { showNotice("That was not changed", err.message); return; }
  loadInbox();
  datesSig = "";
  poll();
  loadDates();
}

// showStyleBanner says, once, when the last check met many lines in a
// date or time style Keepsake does not know. Counts only.
function showStyleBanner(last) {
  if (!last || !last.unknownStyle || sessionHidden("dates-style")) { if (!last || !last.unknownStyle) setNotice("style", null); return; }
  setNotice("style", { id: "dates-style", text: DATE_WORDS.unknownStyle,
    actions: [{ label: DATE_WORDS.unknownHelp, primary: true, run: () => { closeBell(false); if (window.showFormatHelp) showFormatHelp("format-dates"); } },
      { label: DATE_WORDS.hide, run: () => { hideForVisit("dates-style"); setNotice("style", null); } }] });
}

// ---------- the bell (v0.18.0) ----------

// Notices that used to be banners at the top of Search live in the bell's
// panel. Each has an id: a short word Keepsake makes, never a name or path.
// The ids the panel listed when it was last opened are kept in the
// settings file, so on the next run the bell can say which are new and
// pulse for a moment. The Firestorm notice keeps the dot warm until it is
// fixed or hidden, even after the panel was opened.

const NOTICE_ORDER = ["gone", "parcel", "viewer", "folder", "avatar", "import", "nearby", "dates", "style", "size", "backup", "tidy", "same", "travel", "app"];
const notices = new Map(); // group → { id, text, warm, warn, actions }, or a list of them
const bell = { seen: null, sig: "", opened: false, pulsed: false };

// setNotice puts up, changes or takes down one group's notice.
function setNotice(group, n) {
  if (n) notices.set(group, n); else if (!notices.delete(group)) return;
  renderBell();
}

// bellList is the notices in the order the panel shows them.
function bellList() {
  return NOTICE_ORDER.filter((g) => notices.has(g)).flatMap((g) => notices.get(g));
}

// unseenNotices are the notices the panel has not listed before.
function unseenNotices() {
  return bell.seen ? bellList().filter((n) => !bell.seen.includes(n.id)) : [];
}

// bellLabel is the bell button's name for screen readers.
function bellLabel(all, fresh) {
  if (!all) return "Notifications, none";
  return fresh ? "Notifications, " + fresh + " new" : "Notifications, " + all;
}

function renderBell() {
  const list = bellList();
  const fresh = unseenNotices().length;
  const dot = $("bell-dot");
  dot.hidden = !list.length;
  dot.textContent = list.length > 9 ? "9+" : String(list.length);
  dot.classList.toggle("warm", list.some((n) => n.warm));
  $("bell").setAttribute("aria-label", bellLabel(list.length, fresh));
  $("bell-empty").hidden = list.length > 0;
  // The list is only built again when a notice changed, so a button in
  // the open panel keeps its focus while the status refreshes.
  const sig = list.map((n) => n.id + "|" + n.text + (n.warn ? "|warn" : "") + (n.beta ? "|beta" : "") + (n.name ? "|" + n.name.own : "") + (n.folder ? "|" + n.folder : "")).join("\n");
  if (sig === bell.sig) return;
  bell.sig = sig;
  const ul = $("bell-list");
  const had = ul.contains(document.activeElement);
  ul.replaceChildren(...list.map((n) => el("li", { class: "bell-item" + (n.warm ? " warm" : ""), id: "notice-" + n.id },
    el("p", { class: "bell-text" }, ...bellText(n)),
    // Aurora (v0.21.2): the Beta tag's explanation, as a visible line.
    n.beta ? betaNote("notice-beta-" + n.id) : null,
    // An Aurora account: Name this account, before Use it.
    n.name ? el("p", { class: "small" }, accountNameField("bell-name-" + n.id, n.name.ref, n.name.own, () => { bell.sig = ""; }, n.name.def, "bell", n.name.account)) : null,
    n.name && n.name.account ? el("p", { class: "muted small" }, NAME_WORDS.yours) : null,
    // A new avatar folder: the warning shows before Use it.
    n.warn ? avatarWarnBox("avatar-on-warn-bell", "short") : null,
    el("div", { class: "bell-acts" }, ...n.actions.map((a) => a.href
      ? el("a", { href: a.href, class: (a.primary ? "ghost accent" : "ghost") + " pill small-btn btn-link", onclick: () => closeBell(false) }, a.label)
      : el("button", { type: "button", class: (a.primary ? "ghost accent" : "ghost") + " pill small-btn", onclick: () => { a.run(); if (!$("bell-panel").hidden) $("bell-panel").focus(); } }, a.label)),
      // Show me this folder (v0.22.4): next to Show me and Not now.
      n.folder ? showFolderLink(n.folder, "bell-folder-" + n.id) : null))));
  if (had && !$("bell-panel").hidden) $("bell-panel").focus();
}

// bellText is a notice's words, with the Beta tag right after the word
// Aurora (or at the end) when the notice is about Aurora (v0.21.2).
function bellText(n) {
  if (!n.beta) return [n.text];
  const at = n.text.indexOf("Aurora");
  const pill = betaPill("notice-pill-" + n.id);
  if (at < 0) return [n.text, " ", pill];
  const end = at + "Aurora".length;
  return [n.text.slice(0, end), " ", pill, n.text.slice(end)];
}

// placeBell puts the panel under the bell, inside the window at any width
// with 12 px to spare each side. The width is worked out from the window's
// inner width (without its scroll bar), so a 360 px window no longer pushes
// it past the left edge.
// Since v1.2.2 it is wide enough for a notice's three buttons on one row,
// beside its scroll bar.
function placeBell() { placeUnder($("bell-panel"), $("bell"), 480); }

// placeUnder does it for any panel and its button (v0.99.5: the status
// pill's too), at most most px wide. A bigger text size zooms the page, so
// the window and the button are first put in the panel's own pixels
// (v1.2.2: the panel could go past the left edge).
function placeUnder(p, button, most = 380) {
  if (p.hidden) return;
  const zoom = p.getBoundingClientRect().width / p.offsetWidth || 1;
  const r = button.getBoundingClientRect(), vw = document.documentElement.clientWidth / zoom;
  const w = Math.max(0, Math.min(most, vw - 24));
  p.style.width = w + "px";
  p.style.top = Math.round(r.bottom / zoom + 8) + "px";
  p.style.right = Math.round(Math.min(Math.max(12, vw - r.right / zoom), vw - w - 12)) + "px";
}

function openBell() {
  const p = $("bell-panel");
  const fresh = unseenNotices().length;
  const line = $("bell-new");
  line.hidden = !fresh;
  line.textContent = !fresh ? "" : (fresh === 1 ? "1 new notification" : num(fresh) + " new notifications") +
    (bell.opened ? " since you last looked" : " since you last opened Keepsake");
  p.hidden = false;
  placeBell();
  $("bell").setAttribute("aria-expanded", "true");
  $("bell").classList.remove("pulse");
  p.focus();
  bell.opened = true;
  // What the panel listed is now seen, so the next run knows what is new.
  const ids = bellList().map((n) => n.id);
  bell.seen = ids;
  renderBell();
  api("/api/page", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ noticesSeen: ids }) })
    .catch(() => { /* only a convenience */ });
}

function closeBell(focusBell) {
  const p = $("bell-panel");
  if (p.hidden) return;
  p.hidden = true;
  $("bell").setAttribute("aria-expanded", "false");
  if (focusBell) $("bell").focus();
}

// pulseBell draws the eye to the bell once, a few seconds after Keepsake
// opens, if a notice is there that the panel has not listed before. The
// pulse ends by itself (and is never drawn when the computer asks for
// less motion); the dot stays.
function pulseBell() {
  if (bell.pulsed || !unseenNotices().length) return;
  bell.pulsed = true;
  const b = $("bell");
  b.classList.add("pulse");
  setTimeout(() => b.classList.remove("pulse"), 4000);
}

function wireBell() {
  $("bell").addEventListener("click", () => { if ($("bell-panel").hidden) openBell(); else closeBell(true); });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && !$("bell-panel").hidden) { e.preventDefault(); closeBell(true); } });
  document.addEventListener("pointerdown", (e) => { if (!e.target.closest(".bell-wrap")) closeBell(false); });
  // Focus leaving the panel (Tab past its last button) closes it too.
  $("bell-panel").addEventListener("focusout", (e) => {
    if (e.relatedTarget && !e.relatedTarget.closest(".bell-wrap")) closeBell(false);
  });
  window.addEventListener("hashchange", () => closeBell(false));
  window.addEventListener("resize", placeBell);
  window.addEventListener("scroll", placeBell, { passive: true });
  wireCheckPanel();
  renderBell();
}

// ---------- the search tools (v0.18.0) ----------

// The tools under the search box fold away with Filters. They start folded
// (v0.18.1); opening them is kept in the settings file. Folded tools still apply, and
// the button counts the ones in use, so nothing hides silently.

const page = { filtersOpen: false, travelPinnedFolded: false };

// activeFilters counts the search tools set to anything but their default.
function activeFilters() {
  let n = 0;
  if ($("ftype").value) n++;
  if ($("fsince").value) n++;
  if ($("funtil").value) n++;
  if (state.pick) n++; else if ($("fperson").value.trim()) n++;
  if ($("fhide").checked) n++;
  if ($("fregex").value.trim()) n++;
  return n;
}

function renderFilters() {
  const n = activeFilters();
  const b = $("filters-toggle");
  $("filters").hidden = !page.filtersOpen;
  b.setAttribute("aria-expanded", String(page.filtersOpen));
  b.textContent = n ? "Filters (" + n + ")" : "Filters";
  b.classList.toggle("on", n > 0);
  renderClear();
}

function toggleFilters() {
  page.filtersOpen = !page.filtersOpen;
  renderFilters();
  api("/api/page", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ filtersOpen: page.filtersOpen }) })
    .catch(() => { /* only a convenience */ });
}

function wireFilters() {
  $("filters-toggle").addEventListener("click", toggleFilters);
  $("clear-all").addEventListener("click", clearAll);
  for (const id of ["q", "name-find"]) $(id).addEventListener("input", renderClear);
  for (const ev of ["input", "change"]) $("filters").addEventListener(ev, renderFilters);
  renderFilters();
}

// loadPage fetches what the page remembers: the folded filters, the
// notices already seen and the Settings sections left open.
async function loadPage() {
  let p;
  try { p = await api("/api/page"); } catch { p = { filtersOpen: false, noticesSeen: [], settingsOpen: [] }; }
  page.filtersOpen = !!p.filtersOpen;
  page.travelPinnedFolded = !!p.travelPinnedFolded;
  // The Settings sections left open (v0.23.3), opened once settings.js is
  // there (it opens them itself if it loads after this).
  page.settingsOpen = p.settingsOpen || [];
  if (window.applyOpenSections) applyOpenSections(page.settingsOpen);
  bell.seen = p.noticesSeen || [];
  renderFilters();
  renderBell();
}

async function stopUpdate() {
  try { await api("/api/stop", null, { method: "POST" }); } catch (e) { pillSay(PILL.notStopped, e.message); }
  refreshStatus();
}

// poll follows a running job closely. When a job the user started ends,
// the results and Settings are refreshed; an automatic update only
// refreshes the results if it added lines (see noticeNewLines).
async function poll() {
  if (state.polling) return;
  state.polling = true;
  let auto = true, st;
  try {
    for (;;) {
      st = await refreshStatus();
      if (!st || !st.running) break;
      auto = auto && st.auto;
      await new Promise((r) => setTimeout(r, 600));
    }
  } finally {
    state.polling = false;
  }
  if (state.namesLater) { state.namesLater = false; refreshNames(); }
  if (auto && !state.refreshAfter) {
    if (st) noticeNewLines(st.stats.lines);
    return;
  }
  state.refreshAfter = false;
  if (st) state.indexLines = st.stats.lines;
  for (const f of jobDone) f();
  refreshView();
}

// startUpdate is Check for new chats. (A folder just added is read by the
// app itself, with the big panel.)
async function startUpdate() {
  state.refreshAfter = true;
  try { await api("/api/update", null, { method: "POST" }); } catch (e) { pillSay(PILL.notStarted, e.message); }
  poll();
}

// watchStatus keeps the page in step with the app while nothing is
// pressed: it asks for the status every few seconds (a quick local call),
// follows any job closely while one runs, and redraws the "Checked for new chats … ago"
// clock every 15 seconds.
function watchStatus() {
  setInterval(async () => {
    if (state.polling || document.hidden || state.closed) return;
    const st = await refreshStatus();
    if (st && st.running) poll();
    else if (st) noticeNewLines(st.stats.lines);
  }, 5000);
  setInterval(renderStatus, 15000);
  document.addEventListener("visibilitychange", () => { if (!document.hidden && !state.polling && !state.closed) refreshStatus(); });
}

// ---------- quitting ----------

// In Keepsake's own window, closing the window quits. In a browser,
// closing the tab leaves Keepsake running (so it can carry on updating),
// so the page offers Quit. The window's web view is the only one with
// window.chrome.webview, or on a Mac the only one with its name.
const IN_WINDOW = MAC_WINDOW || !!(window.chrome && window.chrome.webview);
$("quit").hidden = IN_WINDOW;

async function quitApp() {
  let r;
  try { r = await postJSON("/api/quit", {}); } catch (e) { message(e.message, true); return; }
  // A parcel is dropped off first (v1.2.0): watchClosing shows it, and
  // says goodbye once Keepsake has gone.
  if (r.parcel) { watchClosing(); return; }
  sayClosed();
}

function sayClosed() {
  state.closed = true;
  document.body.replaceChildren(el("main", { class: "wrap closed-note" },
    el("h1", {}, "Keepsake has closed."),
    el("p", { class: "muted" }, "You can close this tab. Start Keepsake again to search your chats.")));
}

// ---------- the parcel drop (v1.2.0) ----------

// PARCEL_WORDS are the parcel drop's words, in one place.
const PARCEL_WORDS = Object.freeze({
  dropping: "Creating your parcel drop… please wait for it to land",
  small: "It goes to your drop-off folder. If that is in Dropbox, OneDrive or the like, its app may still be uploading after this closes.",
  skip: "Skip for now",
  checking: "Looking for the last new chat before Keepsake closes…",
  checkingSmall: "What is done so far is kept.",
  close: "Close now",
  landed: "Your parcel has landed.",
  landedSmall: "Keepsake is closing. A cloud app may still be uploading, so give it a moment before you turn the computer off.",
  failed: "Your parcel could not be dropped off",
  failedSmall: " Nothing is lost: it is kept, and goes the next time. Keepsake closes by itself in a moment.",
  // arrived says what a pick-up brought: counts only.
  arrived: (a) => {
    const n = (k, one, many) => k === 1 ? "1 " + one : num(k) + " " + many;
    const bits = [];
    if (a.lines) bits.push(n(a.lines, "new line", "new lines") + (a.chats ? " in " + n(a.chats, "chat", "chats") : ""));
    if (a.trips) bits.push(n(a.trips, "trip", "trips"));
    if (a.yours) bits.push("changes to your notes, pictures, trips or lists");
    return !bits.length ? "" : bits.length === 1 ? bits[0] : bits.slice(0, -1).join(", ") + " and " + bits[bits.length - 1];
  },
  askTitle: (name) => "Pick up chats from “" + name + "”?",
  ask: (c) => ["Keepsake found a parcel in your drop-off folder from a computer called “" + c.name + "”" + (c.at ? ", dropped off " + fmtStamp(c.at) : "") + " (" + fmtBytes(c.bytes || 0) + ").",
    "Say yes only if it is your own computer. Its chats, notes and sorting are then added to what you see here, now and each time it drops off something new. Once added they cannot be taken out again one by one."],
  changed: "You said yes to a computer with this ID before, but this parcel comes from another installation of Keepsake. That is fine if you set Keepsake up again there, or put it back from a copy.",
  yes: "Yes, it is mine",
  no: "No, leave it",
});

// showParcels keeps the bell in step with the parcel drop: a computer to
// ask about, what arrived, and a drop-off folder that could not be used.
function showParcels(st) {
  const p = st.parcels;
  if (!p) { setNotice("parcel", null); return; }
  watchClosing();
  let gone = "";
  try { gone = sessionStorage.getItem("keepsake-parcel-hidden") || ""; } catch (e) { /* private window */ }
  const put = (id, n) => {
    if (gone.split(" ").includes(id)) return false;
    const hide = { label: n.hide || "OK", run: () => {
      try { sessionStorage.setItem("keepsake-parcel-hidden", gone + " " + id); } catch (e) { /* private window */ }
      setNotice("parcel", null);
      refreshStatus();
    } };
    setNotice("parcel", { id, text: n.text, warm: n.warm, actions: [...(n.actions || []), hide] });
    return true;
  };
  const see = { label: "See Settings", href: "#settings/storage/parcels", primary: true };
  const ask = p.computers.find((c) => c.status === "ask" || c.status === "changed");
  if (ask && put("parcel-ask-" + ask.id.slice(0, 8), { warm: true, hide: "Not now",
    text: "A parcel from a computer called “" + ask.name + "” is in your drop-off folder. Is it yours?",
    actions: [{ label: "Look at it", primary: true, run: () => askParcel(ask) }] })) return;
  if (p.problem && put("parcel-problem", { warm: true, text: p.problem, actions: [see] })) return;
  const what = p.arrived ? PARCEL_WORDS.arrived(p.arrived) : "";
  if (what && put("parcel-" + Date.parse(p.arrived.at), { text: "Your parcel arrived: " + what + "." })) return;
  setNotice("parcel", null);
}

// askParcel asks about one computer, by name, and tells the app.
async function askParcel(c) {
  const yes = await confirmBox(PARCEL_WORDS.askTitle(c.name), [...PARCEL_WORDS.ask(c), c.status === "changed" ? PARCEL_WORDS.changed : null], PARCEL_WORDS.yes, PARCEL_WORDS.no, true);
  // Escape is no answer: Keepsake asks again next time.
  if (!yes && $("confirm").returnValue !== "no") return;
  await answerParcel(c, yes);
}

async function answerParcel(c, yes) {
  let r;
  try { r = await postJSON("/api/parcels/answer", { id: c.id, yes }); } catch (e) { message(e.message, true); return; }
  if (r.started) followSync();
  else { refreshStatus(); if (!$("view-settings").hidden) loadSettings(); }
}

// watchClosing waits for Keepsake to close and shows the splash then. The
// question stays open until there is something to say, so the splash is
// there at once.
async function watchClosing() {
  if (state.closingWatched) return;
  state.closingWatched = true;
  let n = 0, late = null, misses = 0;
  for (;;) {
    let st;
    try { st = await api("/api/closing", { n }); misses = 0; } catch (e) {
      clearTimeout(late);
      if (n > 0) { if (!IN_WINDOW) sayClosed(); return; } // it has closed
      if (++misses > 3) { state.closingWatched = false; return; } // the next status starts it again
      await new Promise((r) => setTimeout(r, 1000));
      continue;
    }
    if (st.n === n) continue;
    n = st.n;
    clearTimeout(late);
    // Most of the time there is nothing to finish and Keepsake just goes.
    if (st.phase === "checking") late = setTimeout(() => renderClosing(st), 700);
    else renderClosing(st);
  }
}

function renderClosing(st) {
  const W = PARCEL_WORDS, d = $("closing");
  const checking = st.phase === "checking", failed = st.phase === "failed", landed = st.phase === "landed";
  const say = (id, t) => { if ($(id).textContent !== t) $(id).textContent = t; };
  say("closing-title", checking ? W.checking : failed ? W.failed : landed ? W.landed : W.dropping);
  say("closing-small", checking ? W.checkingSmall : failed ? (st.words || "") + W.failedSmall : landed ? W.landedSmall : W.small);
  say("closing-skip", checking || failed ? W.close : W.skip);
  $("closing-skip").hidden = landed;
  const bar = $("closing-bar");
  bar.hidden = failed;
  bar.classList.toggle("unknown", checking);
  bar.firstElementChild.style.width = checking ? "" : st.percent + "%";
  if (checking) bar.removeAttribute("aria-valuenow"); else bar.setAttribute("aria-valuenow", st.percent);
  if (!d.open) { d.showModal(); $("closing-skip").focus(); }
}

async function skipParcel() {
  $("closing-skip").disabled = true;
  try { await postJSON("/api/closing/skip", {}); } catch (e) { /* it has closed already */ }
}

// ---------- avatar picker ----------

// Search and the Calendar show the same picker with ONE choice (v0.16.1):
// a change on either page shows on both.
function renderAvatars(list) {
  state.avatars = list;
  const all = [{ name: "", label: YOUR_AVATAR.all }, ...list.map((a) => ({ name: a.name, label: avLabel(a.name) }))];
  for (const id of ["avatars", "cal-avatars", "travel-avatars"]) {
    const box = $(id);
    box.replaceChildren();
    all.forEach((a, i) => {
      const info = (state.accounts || {})[a.name] || {};
      // A compact place (v0.23.2): the name only; an account's key ending
      // and a named avatar's original name are in the hover tip, and
      // since v0.23.3 "Right-click to rename" on a line of its own.
      const tip = a.name ? NAME_WORDS.chipTip(a.label, info) : YOUR_AVATAR.allTip;
      const chip = el("button", {
        type: "button", class: "seg", "aria-pressed": String(state.avatar === a.name),
        "data-tip": tip,
        onclick: () => { state.avatar = a.name; renderAvatars(state.avatars); avatarChanged(); },
      }, a.label);
      // Every avatar (v0.23.2; Aurora accounts since v0.23.1): Rename on
      // the chip's right-click menu, in every row. The chip row is names
      // only (v0.23.3: the pencil after each chip is gone; Settings, Chats,
      // Your avatars has a Rename button on each avatar's row).
      if (a.name) chip.addEventListener("contextmenu", (e) => { e.preventDefault(); openMenu([{ text: NAME_WORDS.rename + "…", tip: NAME_WORDS.renameTip(!!info.account), run: () => renameAvatar(a.name) }], chip, e); });
      box.append(chip);
    });
  }
  renderClear();
}

// ---------- search ----------

// A search shows its first page as soon as it is found and fills in the
// counts a moment later. Starting a new search cancels the old one and its
// count, so the app never works on searches nobody is waiting for.

const SLOW_SEARCH = 300; // ms before "Searching…" appears

const COUNT_WAIT = 700; // ms a search made while typing waits before the whole count

function cancelSearch() {
  clearTimeout(countTimer);
  for (const k of ["searchCtl", "countCtl"]) if (state[k]) { state[k].abort(); state[k] = null; }
  $("searching").hidden = true;
}

// live is a search made while typing (v1.2.7): words half typed are no
// mistake, so an error is not shown, the whole count waits a little longer,
// and the chat being read stays while the names are on screen.
let countTimer = 0;
async function runSearch(more, live) {
  if (!more) { cancelSearch(); if ($("export-results")) $("export-results").hidden = true; }
  else if (state.searchCtl) state.searchCtl.abort();
  const ctl = new AbortController();
  ctl.live = !!live;
  state.searchCtl = ctl;
  const p = more ? state.query : searchParams();
  const offset = more ? state.results.length : 0;
  const slow = setTimeout(() => { $("searching").hidden = !!live && shownPanel() !== "results"; }, SLOW_SEARCH);
  let res;
  try {
    res = await api("/api/search", { ...p, offset, limit: PAGE }, { signal: ctl.signal });
  } catch (e) {
    if (e.name === "AbortError" || live) return; // replaced by a newer search, cancelled, or words half typed
    $("summary").textContent = e.message;
    $("summary").className = "countline error";
    state.searched = true;
    renderPanels();
    if (!more) { state.results = []; state.more = false; renderResults(); }
    $("more").hidden = true; // never offer more results under an error
    return;
  } finally {
    clearTimeout(slow);
    if (state.searchCtl === ctl) { state.searchCtl = null; $("searching").hidden = !state.countCtl; }
  }
  state.query = p;
  if (!more) {
    $("results-scroll").scrollTop = 0;
    state.newLines = false;
    state.searched = true;
    state.live = !!live;
    // Nothing that can be a name: the results are all there is to show.
    if (live && !quick.on && state.panel !== "results") { state.listTab = state.panel; state.panel = "results"; }
    if (live) state.fromProfile = null;
  }
  state.more = res.more;
  state.results = more ? state.results.concat(res.lines || []) : res.lines || [];
  if (!more) {
    state.sel = -1;
    state.gsel = null;
    state.total = state.chats = null;
    showSummary();
    const rest = () => { countResults(p); loadMentions(p); };
    if (live) countTimer = setTimeout(rest, COUNT_WAIT); else rest();
  }
  renderResults();
  if (!more) renderRight();
}

// ---------- Everywhere: first names and nicknames (v0.11.4) ----------

// mentionLabel names a group the way the page shows it.
function mentionLabel(g) {
  return "Mentions “" + g.word + "”" + (g.kind === "first" ? " (first name only)" : "");
}

// loadMentions fetches the name groups for an Everywhere search for a
// friend, with their counts. The first-name group starts closed, so the
// sure results always come first; a nickname group starts open.
async function loadMentions(p) {
  const seq = ++state.mentionSeq;
  const pk = state.pick;
  if (!pk || pk.place !== "friends" || !p.everywhere) { state.mentions = []; renderMentions(); return; }
  let res;
  try { res = await api("/api/mentions", { ...p, row: pk.key }); } catch (e) {
    if (seq !== state.mentionSeq) return;
    state.mentions = [{ kind: "error", error: e.message }];
    renderMentions();
    return;
  }
  if (seq !== state.mentionSeq) return;
  state.mentions = (res.groups || []).map((g) => ({ ...g, open: g.kind === "nickname" && g.total > 0, results: [], more: false }));
  renderMentions();
  renderPanels();
  for (const g of state.mentions) if (g.open) loadMentionPage(g, false);
}

async function loadMentionPage(g, more) {
  const seq = state.mentionSeq;
  try {
    const res = await api("/api/search", { ...state.query, row: state.pick.key, group: g.fold, offset: more ? g.results.length : 0, limit: PAGE });
    if (seq !== state.mentionSeq) return;
    g.results = more ? g.results.concat(res.lines || []) : res.lines || [];
    g.more = res.more;
    g.error = "";
  } catch (e) {
    if (seq !== state.mentionSeq) return;
    g.error = e.message;
  }
  renderMentions();
}

function toggleMention(g) {
  g.open = !g.open;
  if (g.open && !g.results.length) loadMentionPage(g, false); else renderMentions();
}

function renderMentions() {
  const box = $("mentions"), scroll = $("results-scroll"), top = scroll.scrollTop;
  box.replaceChildren();
  for (const g of state.mentions) {
    if (g.kind === "error") { box.append(el("p", { class: "note small" }, g.error)); continue; }
    const head = el("div", { class: "mention-head" },
      el("span", { class: "grow" }, el("b", {}, mentionLabel(g)), ": " + lineCount(g.total) + "."));
    if (g.total) {
      head.append(el("button", { type: "button", class: "link small", "aria-expanded": String(g.open), onclick: () => toggleMention(g) }, g.open ? "Hide" : "Show"));
    }
    const sec = el("section", { class: "mention-group", "aria-label": mentionLabel(g) }, head);
    if (g.open) {
      const cards = el("div", { class: "cards" }, ...g.results.map((l) => resultCard(l, l.id === state.gsel, mentionLabel(g), () => selectMention(l))));
      sec.append(cards);
      if (g.error) sec.append(el("p", { class: "note small" }, g.error));
      if (g.more) sec.append(el("div", { class: "center" }, el("button", { type: "button", class: "ghost pill", onclick: () => loadMentionPage(g, true) }, "Load more")));
    }
    box.append(sec);
  }
  if (state.mentions.length && state.mentions[0].kind !== "error") {
    box.prepend(el("p", { class: "muted small mention-intro" },
      "Maybe them: lines that use a first name or a name from Also called…. Someone else with the same name can be in here too."));
  }
  showFound();
  scroll.scrollTop = top;
}

// showFound shows the results' box only while there is something in it.
function showFound() { $("results-scroll").hidden = !state.results.length && !state.mentions.length; }

// countResults fetches the totals for the search on screen.
async function countResults(p) {
  const ctl = new AbortController();
  state.countCtl = ctl;
  try {
    const c = await api("/api/count", p, { signal: ctl.signal });
    state.total = c.total;
    state.chats = c.chats;
  } catch (e) {
    if (e.name === "AbortError") return;
    state.total = state.chats = null;
  } finally {
    if (state.countCtl === ctl) { state.countCtl = null; $("searching").hidden = !state.searchCtl; }
  }
  showSummary();
  renderResults();
}

// showSummary writes the small count line above the panels: what the
// archive holds, a picked chat's size, or how many lines a search found.
function showSummary() {
  const count = (n, one, many) => num(n) + " " + (n === 1 ? one : many);
  const pk = state.pick;
  const inPick = pk ? (pk.place === "friends" ? "in your chat with " + rowTitle(pk) : "in " + rowTitle(pk)) : "";
  let text;
  if (!state.searched) {
    const st = state.status;
    if (pk) text = count(pk.lines, "line", "lines") + " " + inPick;
    else if (firstCopying(st)) text = ""; // "0 lines in 0 chats" looks broken (v0.99.3)
    else if (st) text = count(st.stats.lines, "line", "lines") + " in " + count(st.stats.chats, "chat", "chats");
    else text = "";
    if (state.building && text) text += " so far";
  } else if (state.total == null) {
    text = state.results.length ? (state.more ? "Counting matches…" : count(state.results.length, "line", "lines") + (pk ? " match" : "")) : "No matches";
  } else if (pk) {
    text = count(state.total, "line matches", "lines match") + " " +
      (state.everywhere ? "for " + rowTitle(pk) + ", everywhere" : inPick);
  } else {
    text = count(state.total, "match", "matches") + " in " + count(state.chats, "chat", "chats");
  }
  if (state.searched && state.building && state.total != null) text += " so far";
  $("summary").className = "countline";
  $("summary").textContent = text;
  // Export results (v0.18.0 a button): only with results on screen, never
  // before a search, for no matches or while one is loading.
  if (state.searched && state.query && state.results.length && !state.searchCtl) {
    $("summary").append(" ", el("button", { type: "button", class: "ghost accent pill small-btn export-results", id: "export-results", onclick: exportResults,
      "data-tip": "Save every result of this search, with the lines around each, as a Markdown, spreadsheet or printable file." }, "Export results…"));
  }
  if (state.newLines) {
    $("summary").append(" ", el("button", { type: "button", class: "ghost pill small-btn export-results", onclick: () => runSearch(),
      "data-tip": "New chat lines arrived since this search. Search again to include them." }, "New lines arrived: show them"));
  }
}

// youSaid is the words a screen reader hears after the user's own name
// (v0.24.1): the colour is never the only sign.
const YOU_SAID = " (you)";
function youSaid() { return el("span", { class: "visually-hidden" }, YOU_SAID); }

// resultCard is one result in the list. label is the "where" badge. The
// user's own lines have their name in the look's accent (v0.24.1), with
// no bar: a list of results stays quiet.
//
// The card is one big button, and the name on it a small one (v1.2.9): see
// nameTag. Neither is inside the other. The big one is laid under the whole
// card, and a screen reader reads it as the card's words.
//
// A line with a person whose name was not saved has "Who is this?" under
// it (v0.99.14): beside the card's own button, never inside it.
function resultCard(l, current, label, onclick) {
  const card = lineCard(l, current, label, onclick);
  return (l.noName || []).length ? el("div", { class: "card-who-is" }, card, el("div", { class: "card-asks" }, ...whoButtons(l))) : card;
}

let cardSeq = 0;
function lineCard(l, current, label, onclick) {
  const who = l.speaker && l.kind === "message" ? nameTag("span", "card-who" + (l.mine ? " mine" : ""), l, l.speaker) : null;
  const id = "card-" + ++cardSeq;
  const card = el("div", { class: "card", "data-line": l.id },
    el("button", { type: "button", class: "card-open", "aria-labelledby": id, onclick }),
    el("span", { class: "card-words", id },
      el("span", { class: "card-top" },
        el("b", {}, l.chat), el("span", { class: "badge" }, TYPE_NAMES[l.chatType] || l.chatType),
        label ? el("span", { class: "badge where" }, label) : null,
        el("span", { class: "grow" }), el("span", { class: "muted small" }, fmtWhen(l))),
      el("span", { class: "card-text" }, who, who ? ": " : null, textWithMarks(l.parts, l.text)),
      el("span", { class: "card-src" }, avLabel(l.avatar) + " · from " + l.file + " · line " + num(l.line))),
  );
  markCard(card, current);
  return card;
}

// markCard says whether a card is the one being read: on the card, for the
// glow, and on its button, for a screen reader.
function markCard(card, on) {
  for (const e of [card, card.firstElementChild]) e.setAttribute("aria-current", String(on));
}

function renderResults() {
  const box = $("results"), scroll = $("results-scroll"), top = scroll.scrollTop;
  box.replaceChildren();
  state.results.forEach((l, i) => {
    box.append(resultCard(l, i === state.sel, l.where ? whereLabel(l) : "", () => select(i)));
  });
  renderPanels();
  $("more").hidden = !state.more;
  scroll.scrollTop = top; // the list stays where it was
  renderStep();
}

function renderStep() {
  $("prev").disabled = state.sel <= 0;
  $("next").disabled = state.sel < 0 || (state.sel >= state.results.length - 1 && !state.more);
}

// markResult moves the glow to the result being read. The cards are not
// drawn again (v0.99.16), so the list keeps its place and the focus.
function markResult() {
  $("results").querySelectorAll(".card").forEach((c, i) => markCard(c, i === state.sel));
  for (const c of $("mentions").querySelectorAll(".card")) markCard(c, +c.dataset.line === state.gsel);
  renderStep();
}

// nudge scrolls a box only as far as it takes to show one thing in it. Not
// scrollIntoView, which would also scroll the page.
function nudge(box, item) {
  if (!box.clientHeight || !item) return;
  const top = fromTop(box, item), end = top + item.offsetHeight - box.clientHeight, room = 8;
  if (top < room || item.offsetHeight > box.clientHeight) box.scrollTop += top - room;
  else if (end > -room) box.scrollTop += end + room;
}

// fromTop is how far below the top of a scrolling box a thing in it is
// now, in the box's own pixels: a bigger text size zooms the page, and
// what is measured on the screen with it.
function fromTop(box, item) {
  const b = box.getBoundingClientRect(), zoom = b.height / box.offsetHeight || 1;
  return (item.getBoundingClientRect().top - b.top) / zoom;
}

// renderEmpty shows the picture and a few plain words when there are no
// results: a welcome while the archive is still empty (the first run), or
// "no matches" after a search that found nothing.
function renderEmpty() {
  const st = state.status;
  const copying = firstCopying(st) && shownPanel() !== "results";
  const firstRun = !!st && (!st.stats.lines || copying);
  const box = $("empty");
  const noMatches = shownPanel() === "results" && state.searched && !state.results.length && !state.searchCtl &&
    !state.mentions.some((g) => g.total);
  // Add my chats (v0.22.2): the picker, on the empty archive, until the
  // first chats come in. No bell line, no nagging.
  $("empty-add").hidden = !firstRun || !!st.running;
  if (!firstRun && !noMatches) { box.hidden = true; return; }
  const name = document.querySelector(".brand-name").textContent;
  let title, text;
  if (firstRun) {
    title = "Welcome to " + name;
    if (!st.logRoots || !st.logRoots.length) {
      text = [name + " keeps and searches the chat logs your viewer saves on this computer. To start, press Add my chats: you choose your viewers and tick what to read."];
    } else if (st.fresh && !st.running) {
      text = ["Everything " + name + " kept on this computer was deleted, and your original chat logs were not touched. " +
        name + " copies nothing until you ask: press Check for new chats when you want it to copy your chats again."];
    } else if (firstCopying(st)) {
      title = FIRST_COPY.listTitle;
      text = [FIRST_COPY.listText];
    } else if (st.running) {
      text = [name + " is looking for your chats. They show here by themselves once they are copied."];
    } else {
      text = ["No chats found yet. Make sure Firestorm saves your chats (",
        el("a", { href: "#firestorm" }, "how to check"), "), then press Check for new chats."];
    }
  } else {
    title = "Nothing found";
    text = ["Try fewer or shorter words, or clear the filters above."];
  }
  // Every search with no matches on an archive that has chats gets the
  // reminder of where results come from; the first run (no chats at all)
  // never does (v0.21.1). Said by the case itself, not by the title's words.
  $("empty-source").hidden = firstRun;
  $("empty-title").textContent = title;
  $("empty-text").replaceChildren(...text);
  box.hidden = false;
}

// ---------- reading pane ----------

const contextSize = () => +$("ctx").value;
const hlParams = () => ({ q: (state.query || {}).q || "", regex: (state.query || {}).regex || "" });

async function select(i) {
  state.fromProfile = null;
  state.sel = i;
  state.gsel = null;
  markResult();
  await openLine(state.results[i]);
}

// selectMention opens a line from one of Everywhere's name groups.
async function selectMention(l) {
  state.fromProfile = null;
  state.sel = -1;
  state.gsel = l.id;
  markResult();
  await openLine(l);
}

// openLine shows a line in context in the reading pane. The page itself
// never moves (v0.99.16). A tall pane gets more lines than Context says
// when it needs them to scroll both ways.
let openSeq = 0;
async function openLine(line) {
  const seq = ++openSeq;
  const fill = Math.ceil(($("p-scroll").clientHeight || innerHeight / 2) / 34) + 6;
  try {
    const c = await api("/api/context", { id: line.id, n: Math.max(contextSize(), fill), ...hlParams() });
    if (seq !== openSeq) return; // another line was picked meanwhile
    state.anchor = c.anchor;
    state.lines = [...(c.before || []), c.anchor, ...(c.after || [])];
    state.moreBefore = c.moreBefore;
    state.moreAfter = c.moreAfter;
    state.sources = c.sources || [];
  } catch (e) {
    if (seq === openSeq) alert(e.message);
    return;
  }
  renderPane("line");
}

// renderPane draws the line in context. at says where the reader ends up:
// "line" shows the matched line near the top, "above" keeps the place after
// lines were added above, and anything else leaves the scrolling alone.
function renderPane(at) {
  const a = state.anchor;
  const view = $("p-scroll"), top = view.scrollTop, fromEnd = view.scrollHeight - top;
  $("pane-empty").hidden = true;
  $("conv").hidden = true;
  $("pane").hidden = false;
  $("p-chat").textContent = a.chat;
  $("p-type").textContent = TYPE_NAMES[a.chatType] || a.chatType;
  $("p-meta").textContent = avLabel(a.avatar) + " · " + fmtWhen(a) + " · line " + num(a.line) + " of this log";

  const box = $("p-lines");
  box.replaceChildren();
  let lastDay = null;
  for (const l of state.lines) {
    if (l.day !== lastDay && lastDay !== null) box.append(el("div", { class: "row daybreak" }, fmtDay(l.day) || "Date unknown"));
    lastDay = l.day;
    // The user's own lines (v0.24.1): the name in the accent and a thin
    // accent bar at the left; a line that is also the match keeps its
    // pink edge beside the bar.
    const cls = "row" + (l.id === a.id ? " anchor" : "") + (l.kind === "system" ? " system" : "") + (l.mine ? " mine" : "");
    const who = l.kind === "message" && l.speaker
      ? nameTag("span", "who" + (l.mine ? " mine" : ""), l, l.speaker) : null;
    box.append(el("div", { class: cls, id: l.id === a.id ? "anchor-row" : null },
      el("span", { class: "t" }, fmtTime(l.time)),
      el("span", { class: "m" }, who, textWithMarks(l.parts, l.text), ...whoButtons(l).flatMap((b) => [" ", b]))));
  }
  const n = contextSize();
  $("earlier").textContent = "↑ Load " + n + " earlier lines";
  $("later").textContent = "↓ Load " + n + " later lines";
  $("earlier").hidden = !state.moreBefore;
  $("later").hidden = !state.moreAfter;
  // A line opened from Show profile is not a search result: no matches to
  // step through, and a way back to the chat.
  $("prev").hidden = $("next").hidden = !!state.fromProfile;
  $("p-back").hidden = !state.fromProfile;

  // Footer: where this line came from, and every other copy of it.
  const [main, ...copies] = state.sources;
  $("p-src").textContent = avLabel(main.avatar) + " / " + main.file + " · line " + num(main.line);
  const disk = $("p-disk");
  disk.className = "badge " + (main.onDisk ? "ok" : "gone");
  disk.textContent = main.onDisk ? "Original still on disk" : "Original no longer on disk (preserved copy)";
  $("p-copies").textContent = copies.length
    ? "Also in: " + copies.map((s) => s.file + " · line " + num(s.line) + (s.onDisk ? "" : " (no longer on disk)")).join("; ")
    : "";
  $("reveal").hidden = !main.onDisk;
  $("saveraw").href = "/api/raw?" + new URLSearchParams({ avatar: main.avatar, file: main.file, download: "1" });
  $("saveraw-msg").hidden = true;

  if (at === "line") {
    // About five lines from the top; less where the pane is very short.
    const row = $("anchor-row");
    if (row) view.scrollTop += fromTop(view, row) - Math.min(180, view.clientHeight * 0.45);
  } else view.scrollTop = at === "above" ? view.scrollHeight - fromEnd : top;
}

async function loadMore(before) {
  const lines = state.lines;
  const edge = before ? lines[0] : lines[lines.length - 1];
  const r = await api("/api/lines", { id: edge.id, dir: before ? "before" : "after", n: contextSize(), ...hlParams() });
  if (state.lines !== lines) return; // another line was opened, or these are already here
  if (before) { state.lines = [...(r.lines || []), ...state.lines]; state.moreBefore = r.more; }
  else { state.lines = [...state.lines, ...(r.lines || [])]; state.moreAfter = r.more; }
  renderPane(before ? "above" : "");
}

async function wholeDay() {
  const r = await api("/api/day", { id: state.anchor.id, ...hlParams() });
  state.lines = r.lines;
  // Whatever lies beyond the day is still there to load.
  state.moreBefore = state.moreAfter = true;
  renderPane("line");
}

async function wholeConversation() {
  const c = await api("/api/context", { id: state.anchor.id, n: WHOLE, ...hlParams() });
  state.lines = [...(c.before || []), c.anchor, ...(c.after || [])];
  state.moreBefore = c.moreBefore;
  state.moreAfter = c.moreAfter;
  renderPane("line");
}

async function step(delta) {
  const i = state.sel + delta;
  if (i < 0 || (i >= state.results.length && !state.more)) return;
  if (i >= state.results.length) await runSearch(true);
  if (i >= state.results.length) return;
  await select(i);
  nudge($("results-scroll"), $("results").children[i]);
}

// ---------- raw log viewer ----------

async function openRaw(src, at) {
  if (!src || src instanceof Event) { src = state.sources[0]; at = state.anchor; }
  let text;
  try { text = await api("/api/raw", { avatar: src.avatar, file: src.file }); } catch (e) { alert(e.message); return; }
  $("raw-title").textContent = avLabel(src.avatar) + " / " + src.file;
  rawShown = { url: "/api/raw?" + new URLSearchParams({ avatar: src.avatar, file: src.file, download: "1" }), file: src.file };
  $("raw-save-msg").hidden = true;
  const lines = text.split("\n");
  if (lines[lines.length - 1] === "") lines.pop(); // the file's final newline
  const first = at.line, last = first + (at.lines || 1) - 1;
  const body = $("raw-body");
  body.replaceChildren();
  lines.forEach((t, i) => {
    const n = i + 1;
    body.append(el("div", { class: "raw-line" + (n >= first && n <= last ? " target" : ""), id: n === first ? "raw-target" : null },
      el("span", { class: "n" }, String(n)), el("span", { class: "x" }, t.replace(/\r$/, ""))));
  });
  $("raw").showModal();
  // The marked line in the middle of the log's own box. Set directly, not
  // with scrollIntoView, which would also scroll the page behind.
  const target = $("raw-target");
  body.scrollTop = target ? Math.max(0, target.offsetTop - (body.clientHeight - target.offsetHeight) / 2) : 0;
}

// rawShown is the log open in the raw window, for its Save button.
let rawShown = null;

async function reveal() {
  const src = state.sources[0];
  try {
    await api("/api/reveal", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ avatar: src.avatar, file: src.file }) });
  } catch (e) { alert(e.message); }
}

// ---------- search box helpers ----------

// insertAtCursor puts an operator into the search box where the cursor is.
// Brackets and quotes go in as a pair with the cursor between them.
function insertAtCursor(text) {
  const q = $("q");
  const start = q.selectionStart ?? q.value.length, end = q.selectionEnd ?? q.value.length;
  const pair = text === "( )" ? ["(", ")"] : text === '""' ? ['"', '"'] : null;
  const inner = q.value.slice(start, end);
  const piece = pair ? pair[0] + inner + pair[1] : text;
  q.value = q.value.slice(0, start) + piece + q.value.slice(end);
  const pos = pair ? start + 1 + inner.length : start + piece.length;
  q.focus();
  q.setSelectionRange(pos, pos);
  renderClear();
}

// ---------- finding a name (v0.99.9), and searching as you type (v1.2.7) ----------

// The line under the box, and Settings, Searching, has two ways
// (state.status.search.mode):
//
//   type   a moment after the last letter the names are looked through,
//          shown as pills under the box with the list of the one pressed,
//          and the chats' lines behind "Search lines for"; with no name found, the
//          lines show by themselves. Nothing is drawn until an answer is
//          there, and a new letter drops the lookups still on their way.
//   enter  typing does nothing. Enter and Search look for both: the lines
//          show, with the names' pills above them.
//
// The small box under the tabs follows the same choice. It looks in the
// list in view only. The app matches the names (findnames.go).

const TYPE_WAIT = 275; // ms after the last letter
const asYouType = () => !!state.status && !!state.status.search && state.status.search.mode === "type";
const QUICK_PLACES = ["friends", "groups", "conferences", "system", "nearby"];
const Q_PLACEHOLDER = $("q").placeholder;
// place is the pill pressed: a list, or "results" for the lines found in the
// chats. chosen says that the user pressed it, so it is not changed for them.
const quick = { on: false, place: "friends", q: "", found: {}, chosen: false };
let findTimer = 0;
let nameLooked = ""; // what the small box last looked for

const FIND_WORDS = Object.freeze({
  lines: (typed) => "Search lines for '" + ([...typed].length > 20 ? [...typed].slice(0, 20).join("").trimEnd() + "…" : typed) + "'",
  box: (list) => "Find in " + PLACE_NAMES[list] + "…",
  boxLabel: (list) => "Find a name in " + PLACE_NAMES[list],
  none: (list, typed) => "No name in " + PLACE_NAMES[list] + " matches “" + typed + "”.",
  inChats: " Press Enter to look for it in your chats.",
  inThis: " Press Enter to look for it in the chat you picked.",
  showAll: " Press ✕ in the box above to see them all.",
  by: (name) => "Found by “" + name + "”",
  plain: (name) => "matches: " + name,
  said: (list, n) => PLACE_NAMES[list] + ": " + (n === 1 ? "1 name matches" : num(n) + " names match"),
  inTag: "Words to find in this chat",
  clearTag: (name) => "Stop searching only in " + name,
});

// plainWords is what is typed in the search box when it can be a name: two
// letters or more, and nothing that only a search uses.
function plainWords() {
  const v = $("q").value.trim();
  if ((v.match(/[\p{L}\p{N}]/gu) || []).length < 2) return "";
  return /["“”():*?/\\]|(^|\s)(AND|OR|NOT|NEAR)(\s|$)/.test(v) ? "" : v;
}

// linesAsTyped says whether the words typed so far are looked for in the
// chats while typing. Shorter words than three letters are not in the
// search index, so they would read every line: those wait for Enter.
function linesAsTyped() {
  const v = $("q").value.trim();
  if ($("fregex").value.trim() || /^[\s(]*NOT(\s|$)/.test(v)) return false;
  const words = (v.match(/[\p{L}\p{N}]+/gu) || []).filter((w) => !/^(AND|OR|NOT|NEAR)$/.test(w));
  const long = (w) => [...w].length >= 3;
  return /(^|\s)(OR|NOT)(\s|$)/.test(v) ? words.length > 0 && words.every(long) : words.some(long);
}

// quickTyped is every letter typed in the search box. It only starts the
// wait again: nothing is looked up or drawn here.
function quickTyped() {
  clearTimeout(findTimer);
  if (!$("q").value.trim()) { nothingTyped(); return; }
  if (!asYouType()) return;
  dropLookups();
  findTimer = setTimeout(typedNow, TYPE_WAIT);
}

// nothingTyped is the box emptied: what typing brought up goes again, and a
// search made with Enter stays until it is cleared, as always.
function nothingTyped() {
  dropLookups();
  quickEnd(true);
  if (!state.live) return;
  if (hasSearch()) searchOrClear(false); else clearSearch(); // the filters are a search too
}

// searchModeChanged follows the switch: what was typed and not
// yet looked for waits for the next letter, or Enter.
function searchModeChanged() {
  clearTimeout(findTimer);
  dropLookups();
  renderQuick();
}

// dropLookups stops the lookups made while typing that are still on their
// way: what they answer is for words no longer there.
function dropLookups() {
  if (peopleCtl && peopleCtl.typed) peopleCtl.abort();
  if (state.searchCtl ? state.searchCtl.live : state.live) cancelSearch();
}

// typedNow looks for what was typed, once the typing paused.
function typedNow() {
  const v = plainWords(), st = state.status;
  if (!st || !st.stats.lines || firstCopying(st)) { quickEnd(true); return; }
  if (v) quickNames(v, "friends", false); else quickEnd(true);
  if (linesAsTyped()) runSearch(false, true);
  else if (state.live) clearSearch(); // lines found for a longer word
}

// quickNames looks for names and puts the pills up with the answer.
function quickNames(v, place, chosen) {
  if (!quick.on) { quick.on = true; quick.place = place; quick.chosen = chosen; quick.found = {}; }
  quick.q = v;
  return loadPeople(true);
}

// quickFound takes the names' answer. While typing, words that are in no
// name show the lines instead, until a name fits again.
function quickFound(found) {
  quick.found = found;
  if (quick.chosen || !asYouType()) return;
  const any = QUICK_PLACES.some((p) => found[p]);
  quick.place = any || !linesAsTyped() ? (quick.place === "results" ? "friends" : quick.place) : "results";
}

// behind says that lines found while typing wait behind "Search lines for": until
// they are looked at, the chat being read stays.
const behind = () => state.live && quick.on && quick.place !== "results";

// shownPanel is the left panel on screen: while the pills are up, theirs.
const shownPanel = () => quick.on ? quick.place : state.panel;

// quickEnd puts the pills away. reload also brings the whole list back.
function quickEnd(reload) {
  if (!quick.on) return;
  quick.on = false;
  quick.q = "";
  quick.chosen = false;
  clearTimeout(findTimer);
  peopleSeq++; // an answer still on its way is for the pills
  renderPanels();
  if (reload && state.panel !== "results") loadPeople(true);
  else state.peopleFor = null; // the rows loaded are matches: load again when a list shows
}

function quickPlace(place) {
  quick.chosen = true;
  if (quick.place === place) return;
  quick.place = place;
  renderPanels();
  clearTimeout(findTimer);
  loadPeople(true);
}

// nameTyped is every letter typed in the small box, and lookName looks for
// what it holds.
function nameTyped() {
  clearTimeout(findTimer);
  const v = $("name-find").value;
  $("name-find-clear").hidden = !v;
  if (!v.trim()) { if (nameLooked) lookName(); return; }
  if (!asYouType()) return;
  dropLookups();
  findTimer = setTimeout(lookName, TYPE_WAIT);
}

function lookName() {
  clearTimeout(findTimer);
  nameLooked = $("name-find").value.trim();
  loadPeople(true);
}

// findTyped is the name looked for in the list on screen, "" for none.
function findTyped() { return quick.on ? quick.q : nameLooked; }

function clearNameFind() {
  clearTimeout(findTimer);
  nameLooked = "";
  $("name-find").value = "";
  $("name-find-clear").hidden = true;
  renderClear();
}

function renderQuick() {
  $("quick").hidden = !quick.on;
  $("search-hint").hidden = quick.on;
  // The pill for the lines: what was looked for, and how many lines have it
  // once that is known.
  const known = quick.on && state.searched && state.query && state.query.q === quick.q;
  if (quick.on) $("quick-chats").querySelector(".quick-words").textContent = FIND_WORDS.lines(quick.q);
  $("quick-chats").querySelector(".quick-n").textContent = known ? " · " + (state.total != null ? num(state.total) : num(state.results.length) + (state.more ? "+" : "")) : "";
  $("quick-chats").setAttribute("aria-pressed", String(quick.place === "results"));
  for (const b of $("quick").querySelectorAll(".quick-pill[data-place]")) {
    const n = quick.found[b.dataset.place];
    b.setAttribute("aria-pressed", String(b.dataset.place === quick.place));
    b.querySelector(".quick-n").textContent = n == null ? "" : num(n);
  }
}

// pickFound is a click on a name found from the search box: it becomes
// the tag in the box, and the next search looks only in that chat.
function pickFound(p) {
  resetSearch();
  quickEnd(false);
  if (state.searched && !hasSearch()) clearSearch();
  if (state.panel !== p.place) { state.panel = state.listTab = p.place; if (p.place !== "hidden") state.lastTab = p.place; }
  clearNameFind();
  if (!samePick(p) || state.searched) setPick(p);
  renderPanels();
  loadPeople(true).then(() => {
    const row = $("people").querySelector('.person[aria-pressed="true"]');
    if (row) row.scrollIntoView({ block: "nearest" });
  });
  $("q").focus();
}

function wireFind() {
  $("q").addEventListener("input", quickTyped);
  for (const b of $("quick").querySelectorAll(".quick-pill[data-place]")) b.addEventListener("click", () => quickPlace(b.dataset.place));
  $("name-find").addEventListener("input", nameTyped);
  $("name-find-clear").addEventListener("click", () => { clearNameFind(); loadPeople(true); $("name-find").focus(); });
  $("q-tag-clear").addEventListener("click", () => { setPick(null); $("q").focus(); });
  // The arrow keys go from the box into the names found and back.
  const down = (e) => {
    if (e.key === "ArrowDown" && !e.isComposing && !$("people-box").hidden) {
      const row = $("people").querySelector(".person");
      if (row) { e.preventDefault(); focusRow(row); }
    }
  };
  $("q").addEventListener("keydown", (e) => { if (quick.on) down(e); });
  $("name-find").addEventListener("keydown", (e) => {
    if (e.key === "Escape" && $("name-find").value) { e.preventDefault(); clearNameFind(); loadPeople(true); }
    else if (e.key === "Enter" && !e.isComposing) { e.preventDefault(); lookName(); }
    else down(e);
  });
}

// ---------- friends and groups ----------

// The left panel has Friends (people the avatar has IM'd), Conferences,
// Groups, System (chats that hold only notices, v0.99.7), Nearby (each
// avatar's nearby chat, v0.99.15) and, once a search has been run, Results. Clicking a list never loses the search; clearing
// the search box takes Results away.

// pickParams names the picked row's chats for the app: one "with" per
// chat, since a row can hold copies or rows merged into it. Nearby chat
// says whose it is too: its name is the same for every avatar.
function pickParams() {
  return state.pick ? { with: (state.pick.members || []).map((m) => m.type + ":" + (m.avatar ? m.avatar + "/" : "") + m.key) } : {};
}

// listName is the list on screen, or the one to go back to from Results.
function listName() {
  if (quick.on) return quick.place === "results" ? "friends" : quick.place;
  if (LISTS.includes(state.panel)) return state.panel;
  return LISTS.includes(state.listTab) ? state.listTab : "friends";
}

// calendarOn says whether the Calendar page (#calendar) is on screen.
const calendarOn = () => !$("view-calendar").hidden;

// samePick says whether a row is the picked one.
const samePick = (p) => !!state.pick && state.pick.key === p.key;

// rowTitle is how a row is named: a friend by the display name their newest
// message shows (v1.2.9), and a conference by who was in it, unless the user
// named it.
const rowTitle = (p) => p.display || rowName(p);

// rowName is a row's own name, which does not change when a friend picks
// another display name. Every choice of the user's is saved with it.
function rowName(p) {
  if (p.place !== "conferences" || p.renamed) return p.name;
  const who = (p.people || []).join(", ") + (p.more ? " +" + p.more : "");
  return who ? "Conference: " + who : "Conference";
}

// hasSearch says whether anything is typed or chosen that makes a search.
// Everywhere for the friend picked is one by itself (v0.99.13). "Hide
// system lines" only changes a search, so it does not count alone.
function hasSearch() {
  return !!((state.pick && state.everywhere) || $("q").value.trim() || $("fregex").value.trim() || (!state.pick && $("fperson").value.trim()) ||
    $("ftype").value || $("fsince").value || $("funtil").value);
}

// searchOrClear runs the search when there is one. pressed is true for the
// Search button and Enter, false for a filter that changed.
function searchOrClear(pressed) {
  clearTimeout(findTimer);
  // With Enter, the names are looked for together with the lines.
  const names = !asYouType() && (pressed || quick.on) ? plainWords() : "";
  quickEnd(!hasSearch());
  if (hasSearch()) {
    if (state.panel !== "results") state.listTab = state.panel;
    state.panel = "results";
    state.sel = -1;
    state.searched = true;
    state.fromProfile = null;
    // Found while typing already: only shown, and counted now.
    const same = state.live && !state.searchCtl && JSON.stringify(searchParams()) === JSON.stringify(state.query);
    if (!same) runSearch();
    else {
      state.live = false;
      if (state.total == null && !state.countCtl) { clearTimeout(countTimer); countResults(state.query); loadMentions(state.query); }
    }
    if (names) quickNames(names, "results", true);
    renderPanels();
    renderRight();
  } else if (state.searched) {
    clearSearch();
  } else if (pressed) {
    $("q").focus();
  }
}

// resetSearch puts everything that shapes a search back to its start, but
// for the name picked and Your avatar (v0.99.13).
function resetSearch() {
  for (const id of ["q", "ftype", "fsince", "funtil", "fperson", "fregex"]) $(id).value = "";
  $("fhide").checked = false;
  state.everywhere = false;
  renderPick();
}

// canClear says whether Clear all has anything to do. The tab in view is
// not counted: looking through a list changes nothing.
function canClear() {
  return hasSearch() || activeFilters() > 0 || state.searched || !!state.avatar || !!state.fromProfile || !!$("name-find").value;
}

function renderClear() { $("clear-all").hidden = !canClear(); }

// clearAll goes back to the page as it opens (v0.99.13): no words, name,
// results or filters, all avatars, the Friends list from its top. It
// changes nothing that is kept: not the chats, not a setting, and the
// filters stay open or folded.
function clearAll() {
  resetSearch();
  clearNameFind();
  quickEnd(false);
  state.panel = state.listTab = state.lastTab = "friends";
  state.avatar = "";
  renderAvatars(state.avatars || []);
  setPick(null);
  renderPanels();
  loadPeople().then(() => { $("people").scrollTop = 0; });
  $("q").focus(); // the button itself is gone now
}

// clearSearch goes back to the list the user came from.
function clearSearch() {
  cancelSearch();
  state.fromProfile = null;
  state.searched = state.live = false;
  state.query = null;
  state.results = [];
  state.more = false;
  state.sel = -1;
  state.total = state.chats = null;
  state.newLines = false;
  state.mentionSeq++;
  state.mentions = [];
  state.gsel = null;
  renderMentions();
  if (state.panel === "results") state.panel = state.listTab;
  if (!state.peopleFor) loadPeople(true); // a name was looked for meanwhile
  $("results").replaceChildren();
  $("more").hidden = true;
  showSummary();
  renderPanels();
  if (state.pick && !state.conv) openConv(); else renderRight();
}

// showPanel switches the left panel. The search, if any, is kept.
function showPanel(panel) {
  if (panel === "results" && !state.searched) return;
  // While the pills are up a tab is the same choice as its pill.
  if (quick.on && QUICK_PLACES.includes(panel)) { quickPlace(panel); return; }
  quickEnd(false);
  // The name box is for the list it was typed over (v0.99.9).
  const filtered = !!$("name-find").value;
  clearNameFind();
  if (panel !== "results") state.listTab = panel;
  if (panel !== "results" && panel !== "hidden") state.lastTab = panel;
  const listChanged = panel !== "results" && (state.panel !== panel || filtered || !state.peopleFor);
  state.panel = panel;
  renderPanels();
  if (listChanged) loadPeople();
}

// renderPanels shows the left panel picked and keeps the tab strip true.
function renderPanels() {
  const st = state.status;
  const firstRun = !!(st && !st.stats.lines);
  // While the first copy runs the lists wait for it (v0.99.3): half of
  // them, or "No instant messages saved yet", looks broken.
  const waiting = firstRun || firstCopying(st);
  $("tab-results").hidden = !state.searched;
  if (waiting && quick.on) { quick.on = false; quick.q = ""; }
  // While a name is typed in the search box the list shows the matches,
  // over whatever was there.
  const shown = shownPanel();
  for (const t of ["friends", "conferences", "groups", "system", "nearby", "results"]) $("tab-" + t).setAttribute("aria-pressed", String(shown === t));
  $("people-box").hidden = shown === "results" || waiting;
  showSortingWarn();
  $("hidden-head").hidden = shown !== "hidden" || waiting;
  $("results-box").hidden = shown !== "results" || firstRun;
  showFound();
  $("name-find-box").hidden = quick.on || shown === "results" || waiting;
  $("name-find").placeholder = FIND_WORDS.box(listName());
  $("name-find").setAttribute("aria-label", FIND_WORDS.boxLabel(listName()));
  renderQuick();
  $("people").setAttribute("aria-label", PLACE_NAMES[listName()] || "Friends");
  renderEmpty();
}

// loadPeople fetches the list for the tab and avatar on screen. quiet keeps
// the rows in place while it loads (after an update added lines).
let peopleSeq = 0, peopleCtl = null;
async function loadPeople(quiet) {
  const list = listName(), typed = findTyped();
  const forKey = list + "\n" + state.avatar;
  const seq = ++peopleSeq;
  if (peopleCtl) peopleCtl.abort(); // nobody waits for the last one any more
  const ctl = peopleCtl = new AbortController();
  ctl.typed = !!typed;
  if (!quiet && state.peopleFor !== forKey) { state.people = []; renderPeople(true); }
  let res;
  try { res = await api("/api/people", { list, avatar: state.avatar, ...(typed ? { find: typed } : {}) }, { signal: ctl.signal }); } catch (e) {
    if (e.name === "AbortError") return;
    if (seq === peopleSeq) $("people").replaceChildren(el("p", { class: "none" }, e.message));
    return;
  }
  if (seq !== peopleSeq) return; // a newer list was asked for
  peopleCtl = null;
  state.people = res.people || [];
  state.peopleFor = forKey;
  state.found = typed ? { typed, list } : null;
  state.counts = res.counts || {};
  if (quick.on) { const was = shownPanel(); quickFound(res.found || {}); renderPanels(); if (shownPanel() !== was) renderRight(); }
  $("find-said").textContent = !typed ? "" : quick.on ? QUICK_PLACES.map((p) => FIND_WORDS.said(p, (res.found || {})[p] || 0)).join(", ") : FIND_WORDS.said(list, state.people.length);
  renderSortingWarn(res.warn);
  // Keep the pick's numbers current. A pick this avatar never chatted
  // with stays picked: its chat then shows that nothing is saved here.
  if (state.pick) {
    const p = state.people.find((x) => x.key === state.pick.key);
    if (p) { state.pick = p; showSummary(); renderConvHead(); renderPick(); }
  }
  renderPeople(false);
  if (!typed) loadSame();
}

// initial is the letter shown in a row's circle and used by the A to Z
// strip: the first letter of the plain (folded) name, or "#".
function initial(p) {
  const c = (p.fold || p.name || "").normalize("NFD").charAt(0).toUpperCase();
  return /[A-Z]/.test(c) ? c : "#";
}

// circleLetter is what the circle shows: that letter, or the name's first
// sign, whole (an emoji is two of a string's places).
const circleLetter = (p) => initial(p) === "#" ? [...(rowTitle(p) || "?")][0] : initial(p);

// accountOf is the account to show small beside a row's display name: ""
// where the title is the account already.
const accountOf = (p) => p.display && p.user && p.user !== p.display ? p.user : "";

// plainLine is the gray "searchable: lara" under a name that is not in
// plain letters: its whole plain spelling, or the plain name the user added
// in Also called… (v1.2.10), never a piece of it. It is empty, and so not
// there, under any other.
const plainLine = (p) => p.plain ? "searchable: " + p.plain : "";

// circleClass gives each name one of a few circle colours, the same every time.
function circleClass(key) {
  let h = 0;
  for (const ch of key || "") h = (h * 31 + ch.codePointAt(0)) >>> 0;
  return "circle c" + (h % 5);
}

// fmtShortDay shows a list row's last chat date: "Today", "Nov 22", or
// "Nov 22, 2024" for another year.
function fmtShortDay(day) {
  if (!day) return "Date unknown";
  const m = /^(\d{4})-(\d{2})(?:-(\d{2}))?$/.exec(day);
  if (!m) return day;
  const now = new Date();
  const today = now.getFullYear() + "-" + String(now.getMonth() + 1).padStart(2, "0") + "-" + String(now.getDate()).padStart(2, "0");
  if (day === today) return "Today";
  const d = new Date(Date.UTC(+m[1], m[2] - 1, m[3] ? +m[3] : 1));
  const opts = { month: "short", timeZone: "UTC" };
  if (m[3]) opts.day = "numeric";
  if (+m[1] !== now.getFullYear()) opts.year = "numeric";
  return d.toLocaleDateString(REGION.locale, opts);
}

// monthLabel is a Conferences row's month for the month strip: "Nov 26".
function monthLabel(m) {
  const x = /^(\d{4})-(\d{2})$/.exec(m || "");
  if (!x) return "?";
  return new Date(Date.UTC(+x[1], x[2] - 1, 1)).toLocaleDateString(REGION.locale, { month: "short", timeZone: "UTC" }) + " " + x[1].slice(2);
}

function renderPeople(loading) {
  const box = $("people");
  const list = listName();
  const confs = list === "conferences";
  box.replaceChildren();
  const marks = []; // letters, or months on Conferences, in list order
  const seen = new Set();
  let focusable = false;
  for (const p of state.people) {
    const picked = samePick(p);
    const mark = confs ? (p.last || "").slice(0, 7) || "?" : initial(p);
    const first = !seen.has(mark);
    if (first) { seen.add(mark); marks.push(mark); }
    const title = rowTitle(p);
    const sub = fmtShortDay(p.last) + " · " + num(p.lines) + (p.lines === 1 ? " line" : " lines") + (p.tail ? " · " + p.tail : "");
    // Every avatar's nearby chat has the same log name, so it says nothing.
    const raw = p.place === "nearby" ? [] : (p.raw || []).filter((r) => r !== rowName(p));
    const tags = [];
    // The row's hint, only where there is something to say: what its small
    // tags mean, then its log names.
    const about = [];
    if (p.chosen) { tags.push(el("span", { class: "row-tag" }, "you chose")); about.push("You chose this tab. Keepsake would put it in " + PLACE_NAMES[p.auto] + "."); }
    if ((p.merged || []).length) { tags.push(el("span", { class: "row-tag" }, "merged")); about.push("You merged " + p.merged.map((m) => m.name).join(", ") + " into this row."); }
    const nNames = (p.names || []).length;
    if (nNames > 1) { tags.push(el("span", { class: "row-tag" }, nNames + " names")); about.push("This row holds " + nNames + " log names. See them with Names in this row… on the ⋯ menu."); }
    // The original log names: the files themselves are never renamed.
    if (raw.length) about.push("Log names: " + p.raw.join(" · "));
    const btn = el("button", {
      type: "button", class: "person", "aria-pressed": String(picked), "data-tip": about.join("\n") || null,
      // Only one row is in the Tab order; arrow keys move between rows.
      tabindex: picked || (!state.pick && !focusable) ? "0" : "-1",
      onclick: () => { if (quick.on) pickFound(p); else pickRow(p); },
    }, p.picture ? el("img", { class: "circle pic", src: picURL(p.picture), alt: "" })
      : el("span", { class: circleClass(p.key), "aria-hidden": "true" }, circleLetter(p)),
    el("span", { class: "grow" }, el("span", { class: "person-name" }, el("bdi", {}, title), ...tags),
      // The account under a display name (v1.2.9): it never changes, and
      // tells two friends with the same display name apart.
      accountOf(p) ? el("span", { class: "person-sub person-user" }, accountOf(p)) : null,
      el("span", { class: "person-sub" }, sub),
      // Found by a name the row does not show (v0.99.9): say which.
      p.foundBy ? el("span", { class: "person-sub person-by" }, FIND_WORDS.by(p.foundBy)) : null,
      // Found by typing a name in other letters plainly: say how it is read.
      p.matches ? el("span", { class: "plain-name" }, FIND_WORDS.plain(p.matches)) : null));
    const more = el("button", {
      type: "button", class: "row-more", "aria-haspopup": "menu", "aria-label": "Options for " + title, tabindex: "-1",
      onclick: (e) => { e.stopPropagation(); openRowMenu(p, more); },
    }, "⋯");
    const row = el("div", { class: "person-row", "data-mark": first ? mark : null, "data-who": p.key }, btn, more);
    row.addEventListener("contextmenu", (e) => { e.preventDefault(); openRowMenu(p, more, e); });
    if (btn.tabIndex === 0) focusable = true;
    box.append(row);
  }
  if (state.pick && !focusable && box.querySelector(".person")) box.querySelector(".person").tabIndex = 0;
  if (!state.people.length) {
    const av = state.avatar ? " for this avatar of yours" : "";
    const looked = !loading && state.found;
    box.append(el("p", { class: "none" }, loading ? "Loading…" : firstCopying(state.status) ? FIRST_COPY.listShort
      : looked ? FIND_WORDS.none(looked.list, looked.typed) + (!quick.on ? FIND_WORDS.showAll : state.searched && state.query.q === quick.q ? "" : state.pick ? FIND_WORDS.inThis : FIND_WORDS.inChats) : {
      friends: "No instant messages saved" + av + " yet.",
      conferences: "No conferences saved" + av + " yet.",
      groups: "No group chats saved" + av + " yet.",
      system: "No system notices saved" + av + " yet.",
      nearby: "No nearby chat saved" + av + " yet.",
      hidden: "Nothing is hidden" + av + ".",
    }[list]));
  }
  const az = $("az");
  az.replaceChildren();
  az.classList.toggle("months", confs);
  az.setAttribute("aria-label", confs ? "Jump to a month" : "Jump to a letter");
  const keys = confs ? marks : [..."ABCDEFGHIJKLMNOPQRSTUVWXYZ", "#"];
  for (const L of keys) {
    const label = confs ? monthLabel(L) : L;
    az.append(el("button", {
      type: "button", "aria-label": "Jump to " + (confs ? label : L === "#" ? "names that start with another character" : L),
      disabled: seen.has(L) ? null : "", onclick: () => jumpToLetter(L),
    }, label));
  }
}

// renderSortingWarn keeps any warning about the sorting file current, under
// the list.
function renderSortingWarn(warn) {
  $("sorting-warn").textContent = warn || "";
  showSortingWarn();
}

// showSortingWarn shows it only when there is one, and only with the list.
function showSortingWarn() {
  $("sorting-warn").hidden = !$("sorting-warn").textContent || $("people-box").hidden;
}

// jumpToLetter scrolls the list to the first name with that letter.
function jumpToLetter(L) {
  const row = $("people").querySelector('[data-mark="' + CSS.escape(L) + '"]');
  if (!row) return;
  row.scrollIntoView({ block: "start" });
  focusRow(row.querySelector(".person"));
}

function focusRow(row) {
  for (const r of $("people").querySelectorAll(".person")) r.tabIndex = -1;
  row.tabIndex = 0;
  row.focus({ preventScroll: true });
  row.scrollIntoView({ block: "nearest" });
}

// listKeys moves through the list with the arrow keys, Home and End.
function listKeys(e) {
  const rows = [...$("people").querySelectorAll(".person")];
  const i = rows.indexOf(document.activeElement);
  if (i < 0) return;
  const to = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: rows.length - 1, PageDown: i + 10, PageUp: i - 10 }[e.key];
  if (to == null) return;
  e.preventDefault();
  // Up from the first name found goes back to the box it was typed in.
  if (e.key === "ArrowUp" && i === 0 && findTyped()) { $(quick.on ? "q" : "name-find").focus(); return; }
  focusRow(rows[Math.max(0, Math.min(rows.length - 1, to))]);
}

// markPicked updates the rows' pressed state in place, so the list keeps
// its scroll position and focus.
function markPicked() {
  const want = state.pick ? state.pick.key : null;
  for (const r of $("people").querySelectorAll(".person-row")) r.querySelector(".person").setAttribute("aria-pressed", String(r.dataset.who === want));
}

// pickRow is a click on a name in a list (v0.99.13): its whole chat opens,
// so words and filters left from before go first. They can be used again
// for this chat. A second click on a name with nothing else set lets go
// of it.
function pickRow(p) {
  const again = samePick(p) && !hasSearch() && !state.searched && !state.fromProfile && !$("fhide").checked;
  resetSearch();
  setPick(again ? null : p);
}

// setPick picks a friend or group (or clears the pick with null).
function setPick(p) {
  state.fromProfile = null;
  state.pick = p;
  state.everywhere = false;
  state.months = [];
  renderPick();
  markPicked();
  // Nothing left to search for: the chat, or the list, not every line.
  if (state.searched && !hasSearch()) { state.conv = null; clearSearch(); return; }
  if (state.searched) {
    state.panel = "results";
    state.sel = -1;
    runSearch();
    renderPanels();
  }
  showSummary();
  if (p && !state.searched) openConv(); else { state.conv = null; renderRight(); }
}

// setEverywhere is Our chat and Everywhere. Everywhere searches at once,
// words or not (v0.99.13); Our chat with no words goes back to the chat.
function setEverywhere(on) {
  if (state.everywhere === on) return;
  state.everywhere = on;
  renderPick();
  searchOrClear(false);
  showSummary();
}

// renderPick shows the "Searching in" chip, or the Person box when nothing
// is picked. Everywhere is for people only: a group's name is not looked
// for in other chats.
function renderPick() {
  const p = state.pick;
  $("with-field").hidden = !p;
  $("q-tag").hidden = !p;
  $("q-tag-name").textContent = p ? rowTitle(p) : "";
  if (p) $("q-tag-name").dataset.tip = rowTitle(p); // whole, where the tag is too narrow for it
  $("q-tag-clear").setAttribute("aria-label", p ? FIND_WORDS.clearTag(rowTitle(p)) : "Clear");
  $("q-tag-clear").dataset.tip = p ? FIND_WORDS.clearTag(rowTitle(p)) + "." : "";
  $("q").placeholder = p ? FIND_WORDS.inTag : Q_PLACEHOLDER;
  $("person-field").hidden = !!p;
  renderFilters();
  if (!p) return;
  $("with-name").textContent = rowTitle(p);
  $("with-scope").hidden = p.place !== "friends";
  $("with-aka").hidden = p.place !== "friends";
  if (p.place !== "friends" && state.everywhere) state.everywhere = false;
  $("scope-our").setAttribute("aria-pressed", String(!state.everywhere));
  $("scope-every").setAttribute("aria-pressed", String(state.everywhere));
}

// whereLabel says why an Everywhere result was found.
function whereLabel(l) {
  const name = state.pick ? rowTitle(state.pick) : "them";
  if (l.where === "chat") return "Your chat";
  if (l.where === "said") return "Said in " + ({ group: "a group", conference: "a conference", nearby: "nearby chat", im: "another IM" }[l.chatType] || "a chat");
  return "Mentions " + name;
}

// avatarChanged follows the Avatar picker: the list shows that avatar's
// people, a search runs again, and the conversation shows that avatar only.
function avatarChanged() {
  if (calendarOn()) loadCalendar();
  if (!$("view-travel").hidden && window.openTravel) openTravel();
  loadPeople();
  if (state.searched) runSearch();
  if (state.pick && !state.searched) openConv();
}

// refreshView brings everything up to date after a job the user started.
function refreshView() {
  if (calendarOn()) loadCalendar();
  loadPeople(true);
  if (state.searched) runSearch();
  else if (state.pick) openConv();
  else showSummary();
}

// renderRight picks what the right panel shows: a result in context, a
// picked chat's conversation, or a few words saying what to do.
function renderRight() {
  renderClear();
  const reading = (state.searched && state.sel >= 0) || !!state.fromProfile;
  const conv = (!state.searched || behind()) && !!state.pick && !!state.conv;
  $("pane").hidden = !reading;
  $("conv").hidden = !conv;
  $("pane-empty").hidden = reading || conv;
  if (!reading && !conv) {
    const results = state.searched && !behind();
    $("pane-empty-title").textContent = results ? "Pick a result to read it in context." : "Pick a friend, conference or group to read your chat.";
    $("pane-empty-text").textContent = results
      ? "You will see the conversation around it and the original log file and line it came from."
      : "Or type in the search box above to search everything.";
  }
}

// ---------- "Also called…": names to find a friend by (v0.11.4) ----------

// The box lists the names the user gave the picked friend, adds and removes
// them, and holds the "Don't match first name" switch. Each change is a
// decision in Change History, like Move to... or Split off. Since v1.2.10
// the names find the friend in the lists and with from: too, and a list
// under the field offers the friend's own names (never anybody else's);
// what is typed can always be added as it is.

// AKA is the box's list: the names offered, those that match what is typed,
// and the one the arrow keys are on (-1 for none).
const AKA = { all: [], now: [], at: -1 };
const AKA_WORDS = Object.freeze({
  title: (name) => "Other names for " + name,
  none: "No names added yet.",
  short: "too short to look for in what people say",
  removeLabel: (name) => "Remove " + name,
});

// openAka opens the box for row p (from the ⋯ menu), or for the picked
// friend (the two "Also called…" shortcut links).
function openAka(p) {
  const row = p && p.key ? p : state.pick;
  if (!row || row.place !== "friends") return;
  state.akaRow = row;
  $("aka-new").value = "";
  AKA.all = [];
  closeOffer();
  $("aka").showModal();
  loadAka();
  $("aka-new").focus();
}

// akaRow is the friend the box is open for, kept up to date as the lists
// reload.
function akaRow() {
  const r = state.akaRow || state.pick;
  if (!r) return null;
  return state.people.find((x) => x.key === r.key) || (state.pick && state.pick.key === r.key ? state.pick : r);
}

async function loadAka() {
  const pk = akaRow();
  if (!pk) return;
  $("aka-title").textContent = AKA_WORDS.title(rowTitle(pk));
  let res;
  try { res = await api("/api/mentions", { row: pk.key, suggest: "1" }); } catch (e) {
    $("aka-list").replaceChildren(el("li", { class: "note" }, e.message));
    return;
  }
  const list = $("aka-list");
  list.replaceChildren();
  for (const n of res.nicknames) {
    const short = (n.match(/[\p{L}\p{N}]/gu) || []).length < 3;
    list.append(el("li", { class: "inbox-entry" },
      el("span", { class: "grow" }, el("bdi", {}, n), short ? el("span", { class: "muted small" }, " · " + AKA_WORDS.short) : null),
      el("button", { type: "button", class: "ghost pill small-btn", "aria-label": AKA_WORDS.removeLabel(n), onclick: async () => {
        if (await decide({ action: "unnickname", key: pk.key, name: rowName(pk), to: n })) $("aka-new").focus();
      } }, "Remove")));
  }
  if (!res.nicknames.length) list.append(el("li", { class: "muted small" }, AKA_WORDS.none));
  AKA.all = res.suggest || [];
  if (!$("aka-offer").hidden) drawOffer();
  // The gray line in the chat and on the profile, as it is now.
  for (const r of [state.pick, state.profileRow]) {
    if (r && r.key === pk.key) { r.plain = res.plain; r.noPlain = res.noPlain; }
  }
  if (state.pick && state.pick.key === pk.key) showPlain("conv", state.pick);
  if (state.profileRow && state.profileRow.key === pk.key) showPlain("profile", state.profileRow);
  const first = res.firstName;
  $("aka-first").disabled = !first;
  $("aka-first").checked = !!res.noFirst;
  $("aka-first-text").textContent = first
    ? "Don't match first name (“" + first + "”). Use this when their first name is also a common word."
    : "Their first name is shorter than three letters, so Everywhere does not look for it.";
}

// showPlain fills the gray line under a friend's name, or the quiet link in
// its place where the name has no plain spelling yet.
function showPlain(where, p) {
  $(where + "-plain").textContent = plainLine(p);
  $(where + "-add-plain").hidden = !p.noPlain;
}

const offerFold = (x) => (x || "").normalize("NFKD").replace(/[\u0300-\u036f]/g, "").toLowerCase();

// drawOffer shows the friend's names that hold what is typed.
function drawOffer() {
  const typed = offerFold($("aka-new").value.trim());
  AKA.now = AKA.all.filter((n) => offerFold(n).includes(typed));
  AKA.at = Math.min(AKA.at, AKA.now.length - 1);
  const box = $("aka-offer"), field = $("aka-new");
  box.replaceChildren(...AKA.now.map((n, i) => el("li", { id: "aka-offer-" + i, role: "option", "aria-selected": String(i === AKA.at),
    onmousedown: (e) => e.preventDefault(), onclick: () => addName(n) }, el("bdi", {}, n))));
  box.hidden = !AKA.now.length;
  field.setAttribute("aria-expanded", String(!box.hidden));
  if (AKA.at >= 0) {
    field.setAttribute("aria-activedescendant", "aka-offer-" + AKA.at);
    box.children[AKA.at].scrollIntoView({ block: "nearest" });
  } else field.removeAttribute("aria-activedescendant");
}

function closeOffer() {
  AKA.at = -1;
  $("aka-offer").hidden = true;
  $("aka-new").setAttribute("aria-expanded", "false");
  $("aka-new").removeAttribute("aria-activedescendant");
}

// offerKeys: the arrow keys go through the list, Enter adds the one they
// are on (or what is typed), Escape closes the list before the box.
function offerKeys(e) {
  const open = !$("aka-offer").hidden;
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault();
    if (!open) { AKA.at = -1; drawOffer(); }
    const n = AKA.now.length;
    if (!n) return;
    AKA.at = e.key === "ArrowDown" ? (AKA.at + 1) % n : (AKA.at <= 0 ? n : AKA.at) - 1;
    drawOffer();
  } else if (e.key === "Escape" && open) {
    e.preventDefault();
    e.stopPropagation();
    closeOffer();
  } else if (e.key === "Enter" && open && AKA.at >= 0) {
    e.preventDefault();
    addName(AKA.now[AKA.at]);
  }
}

async function addName(name) {
  const pk = akaRow();
  if (!name || !pk) return;
  closeOffer();
  if (await decide({ action: "nickname", key: pk.key, name: rowName(pk), to: name })) $("aka-new").value = "";
  $("aka-new").focus();
}

function addAka(e) {
  e.preventDefault();
  addName($("aka-new").value.trim());
}

function wireAka() {
  $("with-aka").addEventListener("click", () => openAka());
  $("conv-aka").addEventListener("click", () => openAka());
  $("conv-menu").addEventListener("click", () => { if (state.pick) openRowMenu(state.pick, $("conv-menu")); });
  $("aka-close").addEventListener("click", () => $("aka").close());
  $("aka-form").addEventListener("submit", addAka);
  $("aka-new").addEventListener("input", () => { AKA.at = -1; if ($("aka-new").value.trim()) drawOffer(); else closeOffer(); });
  $("aka-new").addEventListener("keydown", offerKeys);
  $("aka-new").addEventListener("blur", closeOffer);
  $("conv-add-plain").addEventListener("click", () => openAka());
  $("profile-add-plain").addEventListener("click", () => openAka(state.profileRow));
  $("aka-first").addEventListener("change", () => {
    const pk = akaRow();
    if (pk) decide({ action: "nofirst", key: pk.key, name: rowName(pk), to: $("aka-first").checked ? "on" : "" });
  });
  $("aka").addEventListener("close", () => { state.akaRow = null; });
}

// ---------- "Also known as…": an avatar's old names (v1.2.3) ----------

// OWN_NAMES are every word the page says about the names one of the
// user's own avatars had before. Lines by them count as the user's. A
// friend's nicknames are "Also called…", above.
const OWN_NAMES = Object.freeze({
  button: "Also known as…",
  buttonLabel: (label) => "Also known as: names " + label + " had before",
  tip: "Names you used before. Lines by these names count as yours.",
  text: "Names you used before. Lines by these names count as yours.",
  who: (label) => "For your avatar “" + label + "”.",
  hint: "Did you change your user name or display name? Add the old one, the way it shows in front of your lines. At least three letters; capitals and accents make no difference. Your chats and files are never changed, and each change is in Change History, where you can undo it.",
  none: "No other names yet.",
  row: (names) => "Also known as " + names.map((n) => "“" + n + "”").join(", "),
  history: (e) => e.to ? "Added “" + e.to + "” to the names “" + e.name + "” is also known as" : "Took “" + e.from + "” off the names “" + e.name + "” is also known as",
});

let ownNamesOf = ""; // the avatar the box is open for, as Settings names it

// openOwnNames opens the box for avatar a (a row of Settings' Your avatars).
function openOwnNames(a) {
  ownNamesOf = a.name;
  $("ownaka-text").textContent = OWN_NAMES.text;
  $("ownaka-hint").textContent = OWN_NAMES.hint;
  $("ownaka-new").value = "";
  drawOwnNames();
  $("ownaka").showModal();
  $("ownaka-new").focus();
}

// drawOwnNames lists the names from Settings' own answer, so the box and
// the row always say the same.
function drawOwnNames() {
  const a = settingsAvatar(ownNamesOf);
  if (!a) { $("ownaka").close(); return; }
  $("ownaka-who").textContent = OWN_NAMES.who(a.label || a.name);
  const names = a.also || [];
  $("ownaka-list").replaceChildren(...names.map((n) => el("li", { class: "inbox-entry" },
    el("span", { class: "grow" }, n),
    el("button", { type: "button", class: "ghost pill small-btn", "aria-label": "Remove " + n, onclick: async () => {
      if (await decide({ action: "unownname", key: a.name, to: n }, true)) $("ownaka-new").focus();
    } }, "Remove"))));
  if (!names.length) $("ownaka-list").append(el("li", { class: "muted small" }, OWN_NAMES.none));
}

function wireOwnNames() {
  $("ownaka-close").addEventListener("click", () => $("ownaka").close());
  $("ownaka").addEventListener("close", () => {
    // The list was drawn again: back to the avatar's own button.
    const b = [...document.querySelectorAll("#avatars-list .av-also")].find((x) => x.dataset.avatar === ownNamesOf);
    if (b) b.focus();
  });
  $("ownaka-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const v = $("ownaka-new").value.trim();
    if (v && await decide({ action: "ownname", key: ownNamesOf, to: v }, true)) $("ownaka-new").value = "";
  });
}

// ---------- sorting: Move to..., Hide, Merge into..., Change History ----------

// Every change goes to the app as one decision and is kept in Change
// History (sorting.json in the archive folder). The rows are then loaded
// again, so they always show what the app worked out.

// own says that it changes which lines are the user's (Also known as…).
async function decide(body, own) {
  let done;
  try {
    done = await api("/api/sorting", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  } catch (e) {
    showNotice("That did not work", e.message);
    return false;
  }
  await afterSorting();
  if (own && window.loadSettings && !$("view-settings").hidden) {
    await loadSettings(); // the avatars' Also known as… names
    if ($("ownaka").open) drawOwnNames();
  }
  if (own) redrawOwn();
  if (["agentname", "undo", "redo"].includes(body.action)) {
    // While new chats are being read, the names follow when that ends.
    if (done.later) state.namesLater = true; else await refreshNames();
  }
  return true;
}

// redrawOwn reads the open chat again after a change to which lines are the
// user's own, so its "You" is right.
function redrawOwn() {
  if (state.pick && !state.searched) openConv();
}

// afterSorting redraws everything a sorting decision or an answer changes.
async function afterSorting() {
  await loadPeople(true);
  loadSame(true);
  if ($("aka").open) loadAka();
  if (state.searched && state.query && state.query.everywhere) loadMentions(state.query);
  if ($("inbox").open) loadInbox();
  if ($("rules").open) loadRules();
  if (!$("view-settings").hidden) loadComputers();
}

// showNotice uses the page's message box.
function showNotice(title, text) {
  $("notice-title").textContent = title;
  $("notice-text").replaceChildren(el("p", {}, text));
  if (!$("notice").open) $("notice").showModal();
}

// A small menu of buttons next to a row (or where the right-click was).
// label names it for a screen reader, where it is not a row's.
let menuFor = null;
function openMenu(items, anchor, at, label) {
  const m = $("rowmenu");
  m.setAttribute("aria-label", label || "Row options");
  // Inside an open window the menu goes into it, or it would be behind it
  // (v0.99.6: Change History's Edit, the profile picture).
  (anchor.closest("dialog[open]") || document.body).append(m);
  m.replaceChildren();
  for (const it of items) {
    if (it.label) { m.append(el("div", { class: "rowmenu-label", role: "presentation" }, it.label)); continue; }
    const opt = el("button", { type: "button", role: "menuitem", class: "rowmenu-opt", tabindex: "-1", onclick: () => { closeMenu(); it.run(); } }, it.text);
    const dot = it.tip ? infoDot(it.text, it.tip) : null;
    if (dot) { dot.tabIndex = -1; dot.setAttribute("role", "menuitem"); opt.setAttribute("aria-description", it.tip); }
    m.append(el("div", { class: "rowmenu-row", role: "none" }, opt, dot));
  }
  m.hidden = false;
  // Measured as on the screen, and set in the page's own pixels: a bigger
  // text size zooms the page.
  const r = anchor.getBoundingClientRect(), box = m.getBoundingClientRect(), zoom = box.width / m.offsetWidth || 1;
  const x = at ? at.clientX : r.right - box.width;
  let y = at ? at.clientY : r.bottom + 4;
  // A name's menu that does not fit under it opens above it, so it never
  // covers the name it is for.
  if (at && at.above && y + box.height + 8 > window.innerHeight && at.above - box.height >= 8) y = at.above - box.height;
  m.style.left = Math.max(8, Math.min(window.innerWidth - box.width - 8, x)) / zoom + "px";
  m.style.top = Math.max(8, Math.min(window.innerHeight - box.height - 8, y)) / zoom + "px";
  menuFor = anchor;
  if (label) anchor.setAttribute("aria-expanded", "true");
  const first = m.querySelector("button");
  if (first) first.focus();
}

function closeMenu() {
  const m = $("rowmenu");
  if (m.hidden) return;
  if (tipFor && m.contains(tipFor)) hideTip();
  m.hidden = true;
  if (menuFor && menuFor.hasAttribute("aria-expanded")) menuFor.setAttribute("aria-expanded", "false");
  if (menuFor && document.contains(menuFor)) menuFor.focus({ preventScroll: true });
  menuFor = null;
}

// The arrow keys move between the options; Right goes to an option's "i"
// and Left back to the option (v0.99.6).
function menuKeys(e) {
  const items = [...$("rowmenu").querySelectorAll(".rowmenu-opt")];
  const row = document.activeElement ? document.activeElement.closest(".rowmenu-row") : null;
  const i = row ? items.indexOf(row.firstElementChild) : -1;
  if (row && (e.key === "ArrowRight" || e.key === "ArrowLeft")) {
    e.preventDefault();
    (e.key === "ArrowRight" ? row.lastElementChild : row.firstElementChild).focus();
    return;
  }
  if (e.key === "Escape" || e.key === "Tab") { e.preventDefault(); closeMenu(); return; }
  const to = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: items.length - 1 }[e.key];
  if (to == null || !items.length) return;
  e.preventDefault();
  items[(to + items.length) % items.length].focus();
}

// MENU_TIPS are the hints behind the menus' small "i"s (v0.99.6), in one
// place. Every option of every menu has one.
const MENU_TIPS = Object.freeze({
  conferences: "Move this chat to your Conferences list.",
  groups: "Move this chat to your Groups list.",
  friends: "Move this chat to your Friends list.",
  system: "Move this chat to your System list, where Keepsake keeps notices that nobody typed.",
  auto: "Let Keepsake decide which list this belongs in.",
  hidden: "Keep a chat you do not want to see out of your lists. Nothing is deleted; find it again under Show hidden rows.",
  profile: "See what your saved chats say about this friend.",
  merge: "Join this chat with another one, when the same friend or group shows up twice. You can unmerge later.",
  mergeGroup: "Join this chat with another one, when the same group shows up twice. You can unmerge later.",
  unmerge: "Split these back into separate chats.",
  names: "See the names joined in this row, or split one off.",
  aka: "Add names you call this friend, or a plain spelling of a fancy name (for example lara). Keepsake finds them by these in your lists and searches, and where a chat mentions them. Short names match more. Your chat logs are never changed, and you can take a name off again any time.",
  name: "Give this conference a name of your own. Only what Keepsake shows changes.",
  unname: "Take your own name off, and show who was there again.",
  why: "Shows why Keepsake put this chat in this list.",
  history: "See and undo the changes you have made to your lists.",
  rules: "The rules that decide which list a chat goes in: your own, and the ones built in.",
  showHidden: "See the chats you hid from your lists. A row's ⋯ menu puts it back.",
  picture: "Choose a picture from this computer. Keepsake keeps a small copy; your own file is not changed.",
  noPicture: "Take the picture off this profile. You can undo it in Change History.",
  said: "Find the lines by this person in any chat.",
  copyName: "Copy the name as it is written here.",
});

// ---------- a name on a chat line (v1.2.9) ----------

// nameTag is the name of who wrote a line, which opens a small menu: with a
// click, or with Enter or Space. It is the same in the results, the reading
// pane, a chat and the nearby chat window. you adds "(you)" for a screen
// reader, where the name does not say so. It is not a <button>, so the name
// can still be marked and copied with the lines around it. A line nobody
// wrote has a name to read only.
function nameTag(tag, cls, l, text, you = !!l.mine) {
  const words = [text, you ? youSaid() : null];
  if (!l.speaker || l.kind === "system") return el(tag, { class: cls }, ...words);
  const open = (e) => openNameMenu(l, e.currentTarget);
  return el(tag, {
    class: cls + " name-tag", role: "button", tabindex: "0", "aria-haspopup": "menu", "aria-expanded": "false",
    onclick: (e) => { if (!String(getSelection())) open(e); }, // not at the end of marking text
    onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && !e.repeat) { e.preventDefault(); open(e); } },
  }, ...words);
}

let nameSeq = 0;
async function openNameMenu(l, tag) {
  const seq = ++nameSeq;
  let who = { row: null, from: l.speaker };
  try { who = await api("/api/whois", { name: l.speaker, avatar: state.avatar }); } catch { /* the menu without what needs the friend */ }
  if (seq !== nameSeq || !tag.isConnected) return; // another name, or the lines were drawn again
  const r = tag.getBoundingClientRect();
  openMenu(nameMenuItems(l, who), tag, { clientX: r.left, clientY: r.bottom + 4, above: r.top - 4 }, "Options for " + l.speaker);
}

// nameMenuItems are the menu's entries, from the top. who.row is the one
// friend the name is for certain, or null: a group member without a private
// chat, or the user, has no page to see.
function nameMenuItems(l, who) {
  const items = [], friend = who.row, from = fromWords(who.from);
  if (friend) items.push({ text: "See profile", tip: MENU_TIPS.profile, run: () => leaveProfile(() => openProfile(friend)) });
  if (from) items.push({ text: "Search what they said", tip: MENU_TIPS.said, run: () => leaveProfile(() => searchSaid(from)) });
  if (friend) items.push({ text: "Also called…", tip: MENU_TIPS.aka, run: () => openAka(friend) });
  items.push({ text: "Copy name", tip: MENU_TIPS.copyName, run: () => copyText(l.speaker) });
  return items;
}

// fromWords is from: with a name, as it is typed in the search box. Quotes
// can't be searched for, so of a name with some in it the longest part is.
function fromWords(name) {
  const part = (name || "").split(/["“”]/).map((x) => x.trim()).reduce((a, b) => b.length > a.length ? b : a, "");
  return !part ? "" : "from:" + (/[\s()]/.test(part) ? '"' + part + '"' : part);
}

// searchSaid looks for everything a person said, in every chat: words,
// filters and a chat picked before go first, and the avatar chosen stays.
function searchSaid(from) {
  for (const d of document.querySelectorAll("dialog[open]")) d.close();
  if ($("view-search").hidden) { location.hash = "#search"; showView(); }
  resetSearch();
  if (state.pick) setPick(null);
  $("q").value = from;
  searchOrClear(true);
  $("q").focus();
}

// copyText puts text on the clipboard, the older way where the new one is
// not allowed. It says whether it did.
async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const from = document.activeElement, box = el("textarea", { class: "visually-hidden", readonly: "" });
    box.value = text;
    (from && from.closest("dialog[open]") || document.body).append(box);
    box.select();
    let ok = false;
    try { ok = document.execCommand("copy"); } catch { /* not copied */ }
    box.remove();
    if (from) from.focus({ preventScroll: true }); // the hidden box took it
    return ok;
  }
}

// openRowMenu shows a row's choices: every per-row action lives here
// (v0.12.0), in one order, for the list's ⋯ button, a right-click and the
// chat view's ⋯ Menu button alike. The tab the row is in is not offered,
// nor is Nearby, which holds nothing but nearby chat: "Back to automatic"
// brings that back to it.
function openRowMenu(p, anchor, at) {
  openMenu(rowMenuItems(p), anchor, at);
}

// rowMenuItems lists a row's choices in the order the menu shows them:
// Move to…, Hide from lists, Show profile (friends only, v0.14.0), Merge
// into…, Unmerge, Names in this row…, Also called… (friends only), then
// Change History….
function rowMenuItems(p) {
  const items = [{ label: "Move to…" }];
  for (const place of ["friends", "conferences", "groups", "system"]) {
    if (p.place !== place) items.push({ text: PLACE_NAMES[place], tip: MENU_TIPS[place], run: () => decide({ action: "move", key: p.key, name: rowName(p), to: place }) });
  }
  if (p.chosen) items.push({ text: "Back to automatic (" + PLACE_NAMES[p.auto] + ")", tip: MENU_TIPS.auto, run: () => decide({ action: "move", key: p.key, name: rowName(p), to: "auto" }) });
  if (p.place !== "hidden") items.push({ text: "Hide from lists", tip: MENU_TIPS.hidden, run: () => decide({ action: "move", key: p.key, name: rowName(p), to: "hidden" }) });
  if (p.place === "friends") items.push({ text: "Show profile", tip: MENU_TIPS.profile, run: () => openProfile(p) });
  items.push({ label: "More" });
  if (p.place !== "conferences") items.push({ text: "Merge into…", tip: p.place === "groups" ? MENU_TIPS.mergeGroup : MENU_TIPS.merge, run: () => openMerge(p, (into) => decide({ action: "merge", key: p.key, name: rowName(p), to: into.key, toName: rowName(into) })) });
  if ((p.merged || []).length) items.push({ text: "Unmerge (" + p.merged.map((m) => m.name).join(", ") + ")", tip: MENU_TIPS.unmerge, run: () => decide({ action: "unmerge", key: p.key, name: rowName(p) }) });
  if ((p.names || []).length > 1 && p.place !== "conferences") items.push({ text: "Names in this row…", tip: MENU_TIPS.names, run: () => openNames(p) });
  if (p.place === "friends") items.push({ text: "Also called…", tip: MENU_TIPS.aka, run: () => openAka(p) });
  if (p.place === "conferences") {
    items.push({ text: p.renamed ? "Rename…" : "Give it a name…", tip: MENU_TIPS.name, run: () => askName(p) });
    if (p.renamed) items.push({ text: "Use who was there as its name", tip: MENU_TIPS.unname, run: () => decide({ action: "rename", key: p.key, name: rowName(p), to: "" }) });
  }
  items.push({ text: "Why is this here?", tip: MENU_TIPS.why, run: () => openWhy(p) });
  items.push({ text: "Change History…", tip: MENU_TIPS.history, run: openInbox });
  return items;
}

function openTabsMenu(anchor) {
  openMenu([
    { text: "Change History…", tip: MENU_TIPS.history, run: openInbox },
    { text: "Rules…", tip: MENU_TIPS.rules, run: openRules },
    { text: "Show hidden rows (" + num(state.counts.hidden || 0) + ")", tip: MENU_TIPS.showHidden, run: () => showPanel("hidden") },
  ], anchor);
}

// ask shows one text box and calls done with what was typed.
function ask(title, text, value, done, maxLength) {
  $("ask-title").textContent = title;
  $("ask-text").textContent = text;
  $("ask-label").textContent = title;
  $("ask-input").maxLength = maxLength || 100;
  $("ask-input").value = value || "";
  $("ask").onclose = () => { if ($("ask").returnValue === "ok") done($("ask-input").value.trim()); };
  $("ask").returnValue = "";
  $("ask").showModal();
  $("ask-input").select();
}

function askName(p) {
  ask("Name this conference", "A name of your own, such as what the chat was about. It is kept in Change History; leave it empty to show who was there again.",
    p.renamed ? p.name : "", (v) => decide({ action: "rename", key: p.key, name: rowName(p), to: v }));
}

// openMerge lets the user pick the row p joins: any person, group,
// System, Nearby or hidden row, never a conference.
async function openMerge(p, done, text) {
  const lists = await Promise.all(["friends", "groups", "system", "nearby", "hidden"].map((l) => api("/api/people", { list: l, avatar: "" }).then((r) => r.people || []).catch(() => [])));
  const rows = lists.flat().filter((r) => r.key !== p.key).sort((a, b) => (a.fold < b.fold ? -1 : a.fold > b.fold ? 1 : 0));
  $("merge-text").textContent = text || "“" + rowTitle(p) + "” joins the row you pick: one row, with both chats' lines by date. You can unmerge it from the row's ⋯ menu or Change History.";
  const fold = (x) => (x || "").normalize("NFKD").replace(/[̀-ͯ]/g, "").toLowerCase();
  const draw = () => {
    const f = fold($("merge-filter").value.trim());
    const list = $("merge-list");
    list.replaceChildren();
    for (const r of rows.filter((r) => !f || [rowTitle(r), rowName(r), r.fold, r.plain, ...(r.nicknames || [])].some((n) => fold(n).includes(f))).slice(0, 200)) {
      list.append(el("li", {}, el("button", {
        type: "button", onclick: () => { $("merge").close(); done(r); },
      }, el("span", {}, el("bdi", {}, rowTitle(r))), el("span", { class: "muted small" }, (accountOf(r) ? accountOf(r) + " · " : "") + PLACE_NAMES[r.place] + " · " + num(r.lines) + (r.lines === 1 ? " line" : " lines")))));
    }
    if (!list.firstChild) list.append(el("li", { class: "muted small" }, "No row matches."));
  };
  $("merge-filter").value = "";
  $("merge-filter").oninput = draw;
  draw();
  $("merge").showModal();
  $("merge-filter").focus();
}

// ---------- Names in this row... and Split off (v0.11.3) ----------

// Why a log name is in its row, in plain words.
function reasonText(n) {
  switch (n.reason) {
    case "main": return "this row's own name";
    case "names": return "the same friend, written two ways";
    case "copy": return n.learnt ? "copy from another computer (you said yes)" : "copy from another computer";
    case "same": return "same name written another way";
    case "merged": return "you merged this";
    case "answered": return "you answered yes to a Same chat? question";
    case "rule": return n.ruleN ? "your rule " + n.ruleN + " joined it" : "one of your rules joined it";
  }
  return "";
}

// openNames lists every log name of a row. The row is looked up in every
// avatar's view, so the list is the whole row, not just one avatar's part.
let namesRow = null;
async function openNames(p) {
  namesRow = p;
  await renderNames();
  if (!$("names").open) $("names").showModal();
}

async function renderNames() {
  const p = namesRow;
  let row = p;
  try {
    const res = await api("/api/people", { list: p.place, avatar: "" });
    row = (res.people || []).find((r) => r.key === p.key) || p;
  } catch { /* keep the row as the list gave it */ }
  const list = $("names-list");
  list.replaceChildren();
  $("names-text").textContent = "“" + rowTitle(row) + "” is made of these log names (as they are written on disk; the files are never renamed). " +
    "Split off makes a name a row of its own again. You can undo it from Change History.";
  for (const n of row.names || []) {
    list.append(el("li", { class: "same-card names-card" },
      el("div", { class: "grow" },
        el("div", { class: "names-name" }, n.name),
        el("div", { class: "muted small" }, lineCount(n.lines) + " · " + dateRange(n) + " · " + reasonText(n))),
      n.split ? el("button", {
        type: "button", class: "ghost pill small-btn", "aria-label": "Split off " + n.name,
        onclick: () => splitOff(row, n),
      }, "Split off") : ""));
  }
  if (!list.firstChild) list.append(el("li", { class: "muted" }, "This row holds one name only."));
}

async function splitOff(row, n) {
  if (await decide({ action: "split", key: row.key, name: rowName(row), to: n.key })) {
    // The box stays open on the row it came from, with one name fewer.
    if ((row.names || []).length <= 2) $("names").close();
    else await renderNames();
  }
}

// ---------- Change History ----------

// openInbox opens Change History; kind (Travel's button: "travel")
// chooses what it shows first. It is one window, whichever button opens
// it (Search, Travel, Settings, and since v0.23.2 the button beside the
// bell); Close or Esc puts focus back on that button, and the page stays
// where it was.
function openInbox(kind) {
  if (typeof kind === "string") $("inbox-kind").value = kind;
  const back = document.activeElement;
  $("inbox").onclose = () => { if (back && back.focus && document.contains(back)) back.focus(); };
  $("inbox").showModal();
  if (CHANGES_CLEAR_ON_OPEN) { state.changesSeen = state.changes || 0; renderChanges(state.changes || 0); }
  loadInbox();
}

// CHANGES_WORDS are the Change History button's words (v0.23.2): its
// tooltip and its name for screen readers, with the tally.
const CHANGES_WORDS = Object.freeze({
  label: (n) => n > 0 ? "Change History, " + (n === 1 ? "1 change" : num(n) + " changes") + " this session" : "Change History, no changes this session",
});

// CHANGES_CLEAR_ON_OPEN is the one decision about the button's number:
// false (v0.23.2) makes it a tally of the changes made since Keepsake
// was started this time, which opening Change History does not clear;
// true would clear it when the window opens, like the bell.
const CHANGES_CLEAR_ON_OPEN = false;

// renderChanges shows the tally n (/api/status and /api/sorting changes)
// on the Change History button: the number while it is above 0, in a
// quiet colour (never the bell's), and the same words in its tooltip and
// aria-label.
function renderChanges(n) {
  state.changes = n;
  const shown = Math.max(0, CHANGES_CLEAR_ON_OPEN ? n - (state.changesSeen || 0) : n);
  const b = $("history-btn"), c = $("history-count");
  if (!b || !c) return;
  const words = CHANGES_WORDS.label(shown);
  b.setAttribute("aria-label", words);
  b.setAttribute("data-tip", words);
  c.textContent = shown > 99 ? "99+" : String(shown);
  c.hidden = shown <= 0;
}

// describe says what a decision did, in words.
function describe(e) {
  const n = "“" + (e.name || e.key) + "”";
  switch (e.kind) {
    case "move": return e.to === "auto" ? "Put " + n + " back to automatic sorting" : "Moved " + n + " to " + PLACE_NAMES[e.to];
    case "hide": return "Hid " + n + " from the lists";
    case "merge": return e.to ? "Merged " + n + " into “" + (e.toName || e.to) + "”" : "Unmerged " + n + (e.toName ? " from “" + e.toName + "”" : "");
    case "rename": return e.to ? "Named the conference “" + e.to + "”" : "Gave " + n + " back its own name";
    case "computer": return e.via === "suggestion"
      ? "Said yes: chats ending in “-" + e.to + "” are copies from another computer"
      : "Added “" + e.to + "” to copies from another computer";
    case "split": return "Split “" + (e.name || e.key) + "” off from “" + (e.toName || e.from) + "”: a row of its own";
    case "nickname": return e.to && e.from ? "Now shows the name “" + e.from + "” as “" + e.to + "” for " + n : e.to ? "Added the name “" + e.to + "” (Also called…) for " + n : "Removed the name “" + e.from + "” (Also called…) for " + n;
    case "nofirst": return e.to ? "Everywhere stopped looking for " + n + "'s first name" : "Everywhere looks for " + n + "'s first name again";
    case "agentname": return "Said who someone is whose name was not saved: “" + e.to + "”";
    case "ownname": return OWN_NAMES.history(e);
    case "rule": return e.rule
      ? (e.ref ? "Changed a rule: " : "Added a rule: ") + ruleWords(e)
      : "Deleted the rule “" + (e.name || e.key) + "”";
    case "ruleoff": return (e.to === "off" ? "Turned off " : "Turned on again ") + ((e.key || "").startsWith("builtin:") ? "the built-in rule " : "the rule ") + "“" + (e.name || e.key) + "”";
    case "ruleorder": return "Changed the order of your rules";
    // Pictures and notes (v0.15.0). The notes themselves are never listed.
    case "picture": return { added: "Added a picture for ", removed: "Removed the picture for ", changed: "Changed the picture for " }[e.to] + (e.name || e.key);
    case "notes": return { added: "Added notes for ", cleared: "Cleared the notes for ", changed: "Changed notes for " }[e.to] + (e.name || e.key);
    // Trips (v0.19.0). The notes themselves are never listed.
    case "trip": return tripWords(e);
    case "trippictures": return { added: "Added a picture for the trip ", removed: "Removed a picture for the trip ", changed: "Changed the pictures for the trip " }[e.to] + (e.name || "");
    case "trippin": return (e.to === "on" ? "Pinned the trip " : "Unpinned the trip ") + (e.name || "");
    case "triphide": return (e.to === "on" ? "Hid the trip " : "Showed again the trip ") + (e.name || "");
    case "tripnotwith": return notWithWords(e);
    // Avatars turned on and off (v0.21.0).
    // The words come from the entry's fields, never from stored text, so
    // entries saved before v0.21.1 show the new words too.
    case "avatar": return e.via === "notnow" ? YOUR_AVATAR.keptOff(avLabel(e.name || ""))
      : (e.to === "on" ? YOUR_AVATAR.turnedOn : YOUR_AVATAR.turnedOff)(avLabel(e.name || ""));
    // Day/month answers (v0.23.0).
    case "dateorder": return DATE_WORDS.history(e);
    // Avatar names (v0.23.1 accounts, v0.23.2 every avatar): e.name is an
    // account's default label, never its key, or the avatar's own name.
    case "label": return NAME_WORDS.history(e);
    case "notsame": return (e.key || "").startsWith("tail:")
      ? "Said no: chats ending in “-" + e.name + "” are not copies from another computer"
      : "Said no: " + (e.files || []).map((f) => "“" + f + "”").join(", ") + " are not the same chat";
  }
  return e.kind;
}

// notWithWords names who a trip's "not with" change was about (v0.24.1):
// "Said Juniper Vale was not with you on the trip …", and "Let Keepsake
// guess about Juniper Vale again on the trip …" for its undo side. An
// entry whose people cannot be told keeps the general words.
function notWithWords(e) {
  const trip = "the trip " + (e.name || "");
  const not = e.withAdded || [], back = e.withRemoved || [];
  if (!not.length && !back.length) {
    return { added: "Said someone was not with you on ", removed: "Let Keepsake guess again who was with you on ", changed: "Changed who was not with you on " }[e.to] + trip;
  }
  const said = not.length ? "Said " + peopleNames(not) + (not.length === 1 ? " was" : " were") + " not with you on " + trip : "";
  const again = back.length ? "guess about " + peopleNames(back) + " again" : "";
  if (said && again) return said + ", and let Keepsake " + again;
  return said || "Let Keepsake " + again + " on " + trip;
}

// peopleNames is "A", "A and B" or "A, B and C".
function peopleNames(l) {
  return l.length <= 1 ? (l[0] || "") : l.slice(0, -1).join(", ") + " and " + l[l.length - 1];
}

// tripWords names a trip's details change (v0.21.0): who was added to or
// taken off who was with you, by name, and the notes in general words
// only. The notes themselves are never listed.
function tripWords(e) {
  const trip = " the trip " + (e.name || "");
  const names = (l) => l.length <= 1 ? (l[0] || "") : l.slice(0, -1).join(", ") + " and " + l[l.length - 1];
  const add = e.withAdded || [], off = e.withRemoved || [];
  const notes = { added: "Added notes for", cleared: "Cleared the notes for", changed: "Changed notes for" }[e.to] || "Changed notes for";
  if (!add.length && !off.length) return notes + trip;
  let line = add.length ? "Added " + names(add) + " to who was with you on" + trip : "Took " + names(off) + " off who was with you on" + trip;
  if (add.length && off.length) line += ", and took " + names(off) + " off";
  return e.otherToo ? line + ", and changed its notes" : line;
}

async function loadInbox() {
  let h;
  try { h = await api("/api/sorting"); } catch (e) {
    $("inbox-list").replaceChildren(el("li", { class: "note" }, e.message));
    return;
  }
  $("inbox-warn").hidden = !h.warn;
  $("inbox-warn").textContent = h.warn || "";
  if (typeof h.changes === "number") renderChanges(h.changes);
  const kind = $("inbox-kind").value;
  const fits = (e) => !kind || e.kind === kind || (kind === "avatars" && e.kind === "ownname") || (kind === "rules" && ["rule", "ruleoff", "ruleorder"].includes(e.kind)) || e.store === kind;
  const groups = new Map(HISTORY_WHEN.map((w) => [w.id, []]));
  for (const e of h.entries.filter(fits)) groups.get(historyWhen(e.at)).push(e);
  const shown = HISTORY_WHEN.filter((w) => groups.get(w.id).length);
  // Older groups are folded until they are opened, unless there is nothing
  // newer; what was opened or folded stays so while the box is open.
  $("inbox-list").replaceChildren(...shown.map((w, i) => {
    const l = groups.get(w.id);
    const d = el("details", { class: "inbox-when", open: (historyOpen.has(w.id) ? historyOpen.get(w.id) : w.open || i === 0) ? "" : null },
      el("summary", {}, w.name, el("span", { class: "muted small" }, l.length === 1 ? "1 change" : num(l.length) + " changes")),
      el("ul", {}, ...l.map(historyRow)));
    d.addEventListener("toggle", () => historyOpen.set(w.id, d.open));
    return el("li", {}, d);
  }));
  if (!shown.length) $("inbox-list").append(el("li", { class: "muted" }, kind ? "Nothing of this kind yet." : "No changes yet. Use a row's ⋯ menu in any of the tabs on the Search page."));
}

// HISTORY_WHEN are Change History's groups, by how many days ago a change
// was made (v0.99.7). Nothing is ever deleted from it.
const HISTORY_WHEN = Object.freeze([
  { id: "today", name: "Today", days: 0, open: true },
  { id: "yesterday", name: "Yesterday", days: 1, open: true },
  { id: "two", name: "2 days ago", days: 2, open: true },
  { id: "week", name: "A week ago", days: 7 },
  { id: "month", name: "Last month", days: 31 },
  { id: "older", name: "Older", days: Infinity },
]);
const historyOpen = new Map();

// historyWhen is the group a time belongs in, by this computer's days.
function historyWhen(at) {
  const day = (d) => Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) / 864e5;
  const days = day(new Date()) - day(new Date(at));
  return (HISTORY_WHEN.find((w) => days <= w.days) || HISTORY_WHEN[HISTORY_WHEN.length - 1]).id;
}

// historyAct undoes or redoes an entry. Pictures, notes, trips, avatars and
// dates are kept in files and with IDs of their own, so theirs go there.
function historyAct(action, e) {
  return e.store === "profiles" ? mineAct({ action, id: e.id }) : e.store === "travel" ? travelUndo(action, e.id)
    : e.store === "avatars" ? avatarUndo(action, e) : e.store === "dates" ? dateUndo(action, e) : e.store === "names" ? labelUndo(action, e) : decide({ action, id: e.id }, e.kind === "ownname");
}

const HISTORY_STORES = { profiles: "pictures and notes ", travel: "trips ", avatars: "avatars ", dates: "dates ", names: "avatar names " };

// OWN_IDS: an entry made on another computer (v1.2.0) has a long number of
// the app's own from here up, which would tell nobody anything.
const OWN_IDS = 2 ** 20;

function historyRow(e) {
  const status = e.undone ? "Undone" : e.current ? "In effect" : "Replaced by a later choice";
  const acts = [];
  if (e.undone) acts.push(el("button", { type: "button", class: "ghost pill small-btn", onclick: () => historyAct("redo", e) }, "Redo"));
  else acts.push(el("button", { type: "button", class: "ghost pill small-btn", onclick: () => askUndo(e) }, e.kind === "computer" && e.via !== "suggestion" ? "Remove" : "Undo"));
  if (!e.undone && !e.store && !["computer", "notsame", "split", "nickname", "nofirst", "agentname", "ownname", "rule", "ruleoff", "ruleorder"].includes(e.kind) && !(e.kind === "merge" && !e.to)) {
    acts.push(el("button", { type: "button", class: "ghost pill small-btn", onclick: (ev) => editEntry(e, ev.currentTarget) }, "Edit"));
  }
  return el("li", { class: "inbox-entry" + (e.undone ? " undone" : "") },
    el("div", { class: "grow" },
      el("div", {}, describe(e)),
      el("div", { class: "muted small" }, fmtStamp(e.at) + " · by you" + (e.where ? " on “" + e.where + "”" : "") + (e.via === "suggestion" ? " (Same chat? answer)" : "") + " · " + status +
        (e.ref && e.ref < OWN_IDS ? " · changes #" + e.ref : "") + (e.id < OWN_IDS ? " · " + (HISTORY_STORES[e.store] || "") + "#" + e.id : ""))),
    el("div", { class: "inbox-acts" }, ...acts));
}

// askUndo says in plain words what an Undo will do, and does it only on
// Undo (v0.99.7). A sorting decision is worked out by the app from the real
// lists; the others only go back to the save before.
let undoFor = null;
async function askUndo(e) {
  if (e.store === "avatars" && turnsAvatarOn("undo", e)) { avatarUndo("undo", e); return; } // it asks and says so itself
  let pv;
  if (e.store) pv = storeUndo(e);
  else {
    try { pv = await api("/api/sorting/undo", { id: e.id }); } catch (err) { showNotice("That did not work", err.message); return; }
  }
  undoFor = e;
  $("undo-what").textContent = describe(e);
  const fill = (id, lines) => { $(id).replaceChildren(...lines.map((t) => el("li", {}, t))); $(id + "-box").hidden = !lines.length; };
  fill("undo-changes", pv.changes || []);
  fill("undo-stays", pv.stays || []);
  if (!$("undo-box").open) $("undo-box").showModal();
}

// storeUndo is that box's words for what is not a sorting decision. Every
// save of these is a whole one, so an Undo goes back to the save before it.
function storeUndo(e) {
  const who = e.name || e.key || "";
  if (!e.current) return { changes: ["Nothing you see changes now, because a later change of yours counts instead. That later change stays."] };
  const back = (made, gone, other) => [{ added: made, removed: gone, cleared: gone, changed: other }[e.to] || other];
  switch (e.kind) {
    case "picture": return { changes: back("The picture for " + who + " is taken off again.", "The picture for " + who + " comes back.", "The picture for " + who + " goes back to the one before it."),
      stays: ["Your notes for " + who + " stay as they are."] };
    case "notes": return { changes: back("The notes you saved for " + who + " are taken off again.", "Your notes for " + who + " come back.", "Your notes for " + who + " go back to what they said before this save."),
      stays: ["The picture for " + who + " stays as it is."] };
    case "trip": return { changes: back("What you wrote for the trip " + who + " is taken off again.", "What you wrote for the trip " + who + " comes back.", "Your notes, and who was with you, on the trip " + who + " go back to what they were before this save."),
      stays: ["The trip stays in your list, with its pictures."] };
    case "trippictures": return { changes: ["The pictures for the trip " + who + " go back to what they were before this change."], stays: ["The trip stays in your list, with its notes."] };
    case "trippin": return { changes: ["The trip " + who + (e.to === "on" ? " is no longer pinned." : " is pinned again.")], stays: ["Its notes and pictures stay as they are."] };
    case "triphide": return { changes: ["The trip " + who + (e.to === "on" ? " shows in your list again." : " is hidden again.")], stays: ["Its notes and pictures stay as they are."] };
    case "tripnotwith": return { changes: ["Who was not with you on the trip " + who + " goes back to what it was before this change."], stays: ["Its notes and pictures stay as they are."] };
    case "avatar": return { changes: [e.to === "on" ? "Your avatar " + avLabel(who) + " is turned off again: Keepsake stops reading its chats, and search leaves them out."
      : "Keepsake may ask about your avatar " + avLabel(who) + " again."], stays: ["Chats already in your archive stay there."] };
    case "dateorder": return { changes: ["Dates in “" + who + "” are read the way they were before this answer."], stays: ["The lines themselves stay as they are; only the dates shown change."] };
    case "label": return { changes: ["Keepsake shows " + (e.from ? "“" + e.from + "”" : "the original name “" + who + "”") + " again."], stays: ["No folder or chat file is renamed."] };
  }
  return { changes: ["This goes back to how it was before."] };
}

function wireUndo() {
  $("undo-no").addEventListener("click", () => $("undo-box").close());
  $("undo-yes").addEventListener("click", () => { $("undo-box").close(); historyAct("undo", undoFor); });
}

// travelUndo undoes or redoes a trip change (kept in travel.json, with IDs
// of its own) and shows the Travel page again if it is open.
async function travelUndo(action, id) {
  try {
    await api("/api/travel/act", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action, id }) });
  } catch (e) {
    showNotice("That was not changed", e.message);
    return;
  }
  loadInbox();
  if (window.travelChanged) travelChanged();
}

// editEntry changes where a decision points. The old entry stays in the
// history; the edit is a new entry that says which one it changes.
function editEntry(e, anchor) {
  if (e.kind === "move" || e.kind === "hide") {
    const items = [{ label: "Move “" + (e.name || e.key) + "” to…" }];
    for (const place of ["friends", "conferences", "groups", "system", "hidden", "auto"]) {
      if (place !== e.to) items.push({ text: place === "auto" ? "Back to automatic" : PLACE_NAMES[place], tip: MENU_TIPS[place], run: () => decide({ action: "edit", id: e.id, to: place }) });
    }
    openMenu(items, anchor);
  } else if (e.kind === "merge") {
    openMerge({ key: e.key, name: e.name, place: "friends" }, (into) => decide({ action: "edit", id: e.id, to: into.key, toName: rowName(into) }));
  } else if (e.kind === "rename") {
    ask("Change the conference's name", "Leave it empty to show who was there again.", e.to, (v) => decide({ action: "edit", id: e.id, to: v }));
  }
}

// ---------- Rules (v0.13.0) ----------

// The Rules page lists the user's own rules (each with its switch, Edit,
// Delete and a handle to drag it into order), then Keepsake's built-in
// rules, locked. Every change is a decision like any other, so it is kept
// in Change History and can be undone there.

let rulesData = null;

function openRules() {
  if (!$("rules").open) $("rules").showModal();
  loadRules();
}

// ruleWords is a rule in words for Change History: its own name, if
// it has one, then what it says.
function ruleWords(e) {
  return e.rule && e.rule.name ? "“" + e.rule.name + "” (" + (e.name || "") + ")" : (e.name || e.key);
}

function caughtWords(r) {
  if (!r.chats) return "";
  return "Catches " + (r.chats === 1 ? "1 chat" : num(r.chats) + " chats") + " · " + lineCount(r.lines);
}

async function loadRules() {
  let page;
  try { page = await api("/api/rules"); } catch (e) {
    $("rules-user").replaceChildren(el("li", { class: "note" }, e.message));
    return;
  }
  rulesData = page;
  $("rules-warn").hidden = !page.warn;
  $("rules-warn").textContent = page.warn || "";
  const user = $("rules-user");
  user.replaceChildren(...page.user.map(ruleRow));
  if (!page.user.length) {
    user.append(el("li", { class: "muted small rules-empty" }, "No rules of your own yet. Press Add a rule, copy a built-in rule below, or tick the copies from another computer in the “Same chat?” box."));
  }
  $("rules-builtin").replaceChildren(...page.builtin.map(builtinRow));
}

function ruleRow(r) {
  const handle = el("button", {
    type: "button", class: "rule-handle", "aria-label": "Move rule " + r.n + ": drag it, or use the up and down arrow keys",
    "data-tip": "Drag to change the order. Rules run from the top down.",
  }, "⋮⋮");
  const li = el("li", { class: "inbox-entry rule-row" + (r.on ? "" : " off"), "data-id": r.id }, handle,
    el("span", { class: "rule-n", "aria-hidden": "true" }, r.n + "."),
    el("div", { class: "grow" },
      r.name ? el("div", { class: "rule-name" }, r.name) : "",
      el("div", {}, r.sentence),
      el("div", { class: "muted small" }, [r.copy ? (r.via === "suggestion" ? "From your “Same chat?” answer" : "From My other computers") : "", r.on ? caughtWords(r) : "", r.note || ""].filter(Boolean).join(" · "))),
    el("label", { class: "check rule-switch" }, el("input", {
      type: "checkbox", role: "switch", checked: r.on ? "" : null, "aria-label": (r.on ? "Switch off" : "Switch on") + " rule " + r.n,
      onchange: (ev) => decide({ action: "ruleoff", key: r.id, to: ev.currentTarget.checked ? "" : "off" }),
    }), "On"),
    el("div", { class: "inbox-acts" },
      el("button", { type: "button", class: "ghost pill small-btn", onclick: () => openRuleEditor(r) }, "Edit"),
      el("button", { type: "button", class: "ghost pill small-btn", onclick: () => decide({ action: "ruledelete", key: r.id }) }, "Delete")));
  handle.addEventListener("pointerdown", (e) => dragRule(e, li, handle));
  handle.addEventListener("keydown", (e) => {
    const sib = e.key === "ArrowUp" ? li.previousElementSibling : e.key === "ArrowDown" ? li.nextElementSibling : null;
    if (!sib) return;
    e.preventDefault();
    if (e.key === "ArrowUp") sib.before(li); else sib.after(li);
    handle.focus();
    saveRuleOrder();
  });
  return li;
}

// dragRule moves a rule up or down the list with the pointer and saves
// the new order when it is let go.
function dragRule(e, li, handle) {
  if (e.button !== 0) return;
  e.preventDefault();
  const list = $("rules-user");
  li.classList.add("dragging");
  try { handle.setPointerCapture(e.pointerId); } catch { /* the window listeners still see it */ }
  const move = (ev) => {
    let before = null;
    for (const it of list.children) {
      if (it === li) continue;
      const r = it.getBoundingClientRect();
      if (ev.clientY < r.top + r.height / 2) { before = it; break; }
    }
    if (before !== li.nextElementSibling) list.insertBefore(li, before);
  };
  let ended = false;
  const done = () => {
    if (ended) return;
    ended = true;
    for (const [t, ev, f] of wires) t.removeEventListener(ev, f);
    li.classList.remove("dragging");
    saveRuleOrder();
  };
  const wires = [[window, "pointermove", move], [window, "pointerup", done], [window, "pointercancel", done],
    [window, "mouseup", done], [handle, "lostpointercapture", done]];
  for (const [t, ev, f] of wires) t.addEventListener(ev, f);
}

async function saveRuleOrder() {
  const keys = [...$("rules-user").children].map((li) => li.dataset.id).filter(Boolean);
  const was = (rulesData ? rulesData.user : []).map((r) => r.id);
  if (keys.join("\n") === was.join("\n")) return;
  if (!await decide({ action: "ruleorder", keys })) loadRules();
}

// builtinCanCopy is the one check for whether a built-in rule has an exact
// copy of the user's own (the server's copySpec). The row's tag and the
// popup's Copy button both ask it, so they can never disagree (v0.13.3).
function builtinCanCopy(b) { return !!b.copySpec; }

// builtinTags are the small tags at the right end of a built-in rule's
// row: Copy available or On/off only, and Turned off when it is off.
function builtinTags(b) {
  const tags = [builtinCanCopy(b)
    ? el("span", { class: "rule-tag copy" }, "Copy available")
    : el("span", { class: "rule-tag fixed" }, "On/off only")];
  if (!b.on) tags.push(el("span", { class: "rule-tag off" }, "Turned off"));
  return tags;
}

function builtinRow(b) {
  const tags = builtinTags(b);
  return el("li", {}, el("button", {
    type: "button", class: "inbox-entry rule-row builtin-rule" + (b.on ? "" : " off"), onclick: () => openBuiltin(b),
    "aria-label": (b.on ? "" : "Turned off: ") + b.sentence + ". " + tags.map((t) => t.textContent).join(", "),
  },
  el("span", { class: "grow" },
    el("span", { class: "rule-text" }, b.sentence),
    el("span", { class: "muted small rule-text" }, b.on ? caughtWords(b) : "Turned off. Undo it in Change History, or click to turn it back on.")),
  el("span", { class: "rule-tags", "aria-hidden": "true" }, ...tags),
  el("span", { class: "rule-lock", "aria-hidden": "true" }, "🔒")));
}

let builtinFor = null;
function openBuiltin(b) {
  builtinFor = b;
  // v0.13.2: "Copy it as my own rule" only where a rule of the user's
  // does exactly the same (b.copySpec); otherwise one plain line says so.
  const canCopy = builtinCanCopy(b);
  $("rule-builtin-text").textContent = b.sentence;
  $("rule-builtin-help").textContent = b.on
    ? "Keepsake's own rules cannot be changed. Turning one off is kept in Change History, where Undo turns it on again." + (canCopy ? " A copy is a rule of your own: you can change it, and it runs before Keepsake's." : "")
    : "This rule is turned off. Turn it back on here, or with Undo in Change History.";
  $("rule-builtin-nocopy").hidden = canCopy;
  $("rule-builtin-copy").hidden = !canCopy;
  $("rule-builtin-off").textContent = b.on ? "Turn this rule off" : "Turn this rule back on";
  $("rule-builtin-off").dataset.tip = b.on ? "Keepsake stops sorting by this rule. You can turn it back on here." : "Keepsake sorts by this rule again.";
  $("rule-builtin").showModal();
}

// ---------- adding and editing a rule, with its preview ----------

let ruleEditing = null; // the rule being edited, null for a new one
let ruleInto = null;    // the person a "merge into" rule joins
let ruleSeq = 0;
let ruleTimer = 0;

// openRuleEditor opens the box for a rule of the user's (r), or a new one
// (r null), perhaps starting from a built-in rule's copy.
function openRuleEditor(r, copy) {
  ruleEditing = r || null;
  const s = (r && r.spec) || (copy && copy.copySpec) || { match: "contains", do: "move", place: "groups" };
  $("rule-edit-title").textContent = r ? "Edit rule " + r.n : copy ? "Copy a built-in rule" : "Add a rule";
  // A copy is exact (v0.13.2), so while Keepsake's rule is on it changes nothing.
  $("rule-copy-note").textContent = copy ? "This copy does exactly what Keepsake's rule does, so it changes nothing while Keepsake's rule is on. Change it to make it your own." : "";
  $("rule-error").textContent = "";
  $("rule-result").scrollTop = 0;
  $("rule-match").value = s.match || "";
  $("rule-text").value = s.text || "";
  $("rule-type").value = s.type || "";
  $("rule-do").value = s.do === "move" ? "move:" + s.place : s.do === "hide" ? "hide" : s.into ? "merge:pick" : "merge:same";
  ruleInto = s.into ? { key: s.into, name: s.intoName || s.into } : null;
  // A new rule starts with a plain name ("Rule 1", the next number not
  // used among the user's rules); an edited rule keeps its own.
  $("rule-title").value = r ? (s.name || "") : ((rulesData && rulesData.nextName) || "");
  ruleFormChanged();
  $("rule-edit").showModal();
  (s.match && !s.text ? $("rule-text") : $("rule-match")).focus();
}

// ruleSpec is the rule as the box says it, or a reason it cannot be one yet.
function ruleSpec() {
  const [what, arg] = $("rule-do").value.split(":");
  const s = { name: $("rule-title").value.trim(), match: $("rule-match").value, text: $("rule-text").value, type: $("rule-type").value, do: what };
  if (!s.match) s.text = "";
  if (what === "move") s.place = arg;
  if (what === "merge" && arg === "pick") {
    if (!ruleInto) return { why: "Pick the person or group the chats go into." };
    s.into = ruleInto.key;
    s.intoName = ruleInto.name;
  }
  return { spec: s };
}

// ruleFormChanged follows a change in the box. It only enables, disables
// or fills fields that are always there, so the window keeps its size,
// nothing in it moves and the focus stays where it is (v0.13.1).
function ruleFormChanged() {
  $("rule-text").disabled = !$("rule-match").value;
  const pick = $("rule-do").value === "merge:pick";
  $("rule-pick").disabled = !pick;
  $("rule-pick").textContent = pick && ruleInto ? "Change…" : "Pick…";
  $("rule-into").textContent = !pick ? "" : ruleInto ? "“" + ruleInto.name + "”" : "nobody yet";
  $("rule-into").classList.toggle("muted", !(pick && ruleInto));
  $("rule-error").textContent = "";
  $("rule-save").disabled = true;
  clearTimeout(ruleTimer);
  ruleTimer = setTimeout(previewRule, 250);
}

function ruleBody(spec) {
  return { action: "rule", key: ruleEditing ? ruleEditing.id : "", rule: spec };
}

// previewRule asks the app what saving would do: the whole list of rules
// runs, top to bottom, with this one in its place.
async function previewRule() {
  const seq = ++ruleSeq;
  const box = $("rule-preview");
  const { spec, why } = ruleSpec();
  if (!spec) {
    $("rule-sentence").textContent = "";
    box.replaceChildren(el("p", { class: "muted small" }, why));
    return;
  }
  box.replaceChildren(el("p", { class: "muted small" }, "Working out what this rule would do…"));
  let pv;
  try {
    pv = await api("/api/rules/preview", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(ruleBody(spec)) });
  } catch (e) {
    if (seq !== ruleSeq) return;
    $("rule-sentence").textContent = "";
    box.replaceChildren(el("p", { class: "muted small" }, e.message));
    return;
  }
  if (seq !== ruleSeq) return;
  $("rule-sentence").textContent = pv.sentence;
  const verb = { move: "move", hide: "hide", merge: "merge" }[pv.verb] || "change";
  const chats = (n) => (n === 1 ? "1 chat" : num(n) + " chats");
  const out = [el("p", {}, el("b", {}, pv.chats ? "This rule would " + verb + " " + chats(pv.chats) + "." : "This rule would change nothing now."), pv.note ? " " + pv.note : "")];
  if (pv.chats) {
    out.push(el("ul", { class: "same-rows" }, ...pv.items.map((it) => {
      const tabs = it.from !== it.to ? PLACE_NAMES[it.from] + " → " + PLACE_NAMES[it.to] : "stays in " + PLACE_NAMES[it.to];
      const what = it.into ? ["“" + it.name + "” goes into “" + it.into + "”"] : it.own ? ["“" + it.name + "” becomes a row of its own"] : ["“" + it.name + "”"];
      return el("li", {}, ...what, el("span", { class: "muted small" }, " · " + lineCount(it.lines) + " · " + tabs));
    })));
    if (pv.more) out.push(el("p", { class: "muted small" }, "… and " + chats(pv.more) + " more."));
  }
  out.push(el("p", { class: "muted small" }, "This counts every rule, top to bottom, with this one " + (ruleEditing ? "where it is" : "at the bottom of your rules") + ". Anything you chose from a row's ⋯ menu stays as you chose it."));
  box.replaceChildren(...out);
  $("rule-save").disabled = false;
}

async function saveRuleEdit() {
  const { spec } = ruleSpec();
  if (!spec) return;
  $("rule-save").disabled = true;
  try {
    await api("/api/sorting", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(ruleBody(spec)) });
  } catch (e) {
    $("rule-error").textContent = e.message;
    $("rule-save").disabled = false;
    return;
  }
  $("rule-edit").close();
  await afterSorting();
}

// ---------- Why is this here? ----------

async function openWhy(p) {
  let w;
  try { w = await api("/api/why", { key: p.key, avatar: state.avatar }); } catch (e) {
    showNotice("Why is this here?", e.message);
    return;
  }
  $("notice-title").textContent = "Why is “" + rowTitle(p) + "” here?";
  $("notice-text").replaceChildren(el("p", {}, w.tab), ...(w.joined || []).map((j) => el("p", { class: "small" }, j)));
  if (!$("notice").open) $("notice").showModal();
}

function wireRules() {
  $("rules-close").addEventListener("click", () => $("rules").close());
  $("rules-add").addEventListener("click", () => openRuleEditor(null));
  for (const id of ["rule-match", "rule-type", "rule-do"]) $(id).addEventListener("change", ruleFormChanged);
  for (const id of ["rule-text", "rule-title"]) $(id).addEventListener("input", ruleFormChanged);
  $("rule-pick").addEventListener("click", () => openMerge({ key: "", name: "" }, (into) => {
    ruleInto = { key: into.key, name: rowName(into) };
    ruleFormChanged();
  }, "Pick the person or group the chats this rule finds go into."));
  $("rule-form").addEventListener("submit", (e) => { e.preventDefault(); if (!$("rule-save").disabled) saveRuleEdit(); });
  $("rule-save").addEventListener("click", saveRuleEdit);
  $("rule-cancel").addEventListener("click", () => $("rule-edit").close());
  $("rule-builtin-cancel").addEventListener("click", () => $("rule-builtin").close());
  $("rule-builtin-off").addEventListener("click", () => {
    $("rule-builtin").close();
    decide({ action: "ruleoff", key: builtinFor.id, to: builtinFor.on ? "off" : "" });
  });
  $("rule-builtin-copy").addEventListener("click", () => {
    $("rule-builtin").close();
    if (!builtinCanCopy(builtinFor)) return;
    openRuleEditor(null, builtinFor);
  });
}

// ---------- My other computers (Settings, Chats) ----------

async function loadComputers() {
  const box = $("computers-box");
  if (!box) return;
  let h;
  try { h = await api("/api/sorting"); } catch (e) { box.replaceChildren(el("p", { class: "note small" }, e.message)); return; }
  const known = (h.notebooks || []).length ? "Known from this archive: " + h.notebooks.join(", ") + "." : "";
  box.replaceChildren(
    known ? el("p", { class: "small" }, known) : "",
    h.computers.length
      ? el("ul", { class: "computer-list" }, ...h.computers.map((c) => el("li", {}, el("span", {}, c.name),
        c.via === "suggestion" ? el("span", { class: "muted small" }, " (from your answer)") : "", " ",
        el("button", { type: "button", class: "link", "aria-label": "Remove " + c.name, onclick: () => askUndo({ id: c.id, kind: "computer", to: c.name, name: c.name, via: c.via, current: true }) }, "Remove"))))
      : el("p", { class: "muted small" }, "None yet."));
}

// ---------- Same chat? ----------

// Keepsake looks for names that might be one friend or group and asks, by name
// (v0.99.7): a main name, and each possible match with a tick box of its
// own, ticked at first for a clear computer copy only. The box opens by
// itself for matches it never asked about, and stays in the bell while
// there are any. Nothing is joined until the user presses Group.

let same = { groups: [], fresh: 0 };
let sameAt = 0;
let sameLines = null; // the archive's line count at the last fetch
const sameTicks = new Map(); // match id -> ticked, while the box is open

// loadSame fetches the matches; force skips the wait between fetches.
// It is called whenever the list loads: it only asks again when the
// archive changed or a while has passed.
async function loadSame(force) {
  if (!force && sameLines === state.indexLines && Date.now() - sameAt < 15000) return;
  sameAt = Date.now();
  sameLines = state.indexLines;
  let res;
  try { res = await api("/api/suggestions"); } catch { return; }
  same = { groups: res.groups || [], fresh: res.fresh || 0 };
  $("same-warn").hidden = !res.warn;
  $("same-warn").textContent = res.warn || "";
  renderSameNotice();
  if ($("same").open) renderSame();
  offerSame();
}

const sameMatches = () => same.groups.flatMap((g) => g.rows);

// renderSameNotice is the bell's "Same chat?" notice, there as long as a
// match has no answer.
function renderSameNotice() {
  const n = sameMatches().length;
  if (!n) { setNotice("same", null); return; }
  setNotice("same", { id: "same-" + Math.min(n, 999),
    text: (n === 1 ? "1 name might be" : num(n) + " names might be") + " a friend or group you already have in your lists.",
    actions: [{ label: "Have a look", primary: true, run: () => { closeBell(false); openSame(); } }] });
}

// The box opens by itself only for a match it never asked about, and never
// over another box, during a check or while the user types: it then waits
// for a quiet moment.
let sameTimer = 0;
let lastTyped = 0;
const SAME_QUIET = 10000, SAME_RETRY = 3000; // milliseconds
function sameMayOpen() { return quietNow() && state.status.stats.lines > 0; }

// quietNow says whether a box may open by itself.
function quietNow() {
  const st = state.status, a = document.activeElement;
  if (!st || st.running || firstCopying(st) || document.hidden) return false;
  if (document.querySelector("dialog[open]") || document.body.classList.contains("welcome-on")) return false;
  if (["rowmenu", "bell-panel", "check-panel"].some((id) => !$(id).hidden)) return false;
  if (Date.now() - lastTyped < SAME_QUIET) return false;
  const typing = a && (a.isContentEditable || a.matches("textarea, select, input:not([type=checkbox], [type=radio], [type=button])"));
  return !(typing && (a.isContentEditable || a.value));
}
function offerSame() {
  clearTimeout(sameTimer);
  if (!same.fresh || $("same").open) return;
  if (sameMayOpen()) openSame();
  else sameTimer = setTimeout(offerSame, SAME_RETRY);
}

// ---------- the parcel drop, asked once (v1.2.1) ----------

// Someone who had Keepsake before is asked once whether to set the parcel
// drop up, at a quiet moment as Same chat? is; a new user is asked in the
// setup guide, which has the folder setup in it. Either button (or Esc, as
// Not now) is the answer for good.
const PARCEL_ASK = Object.freeze({
  place: "#settings/storage/parcels",
  laterTitle: "Maybe later",
  later: "You can set up the parcel drop any time in Settings › Storage and backup › Parcel drop between your computers. Keepsake won't ask again.",
});
let parcelAskTimer = 0;
let parcelAskShown = false; // never twice in a visit: a status asked for before the answer may still say to ask
function offerParcels() {
  clearTimeout(parcelAskTimer);
  if (parcelAskShown || !state.status || !state.status.askParcels || $("parcel-ask").open) return;
  if (quietNow()) openParcelAsk();
  else parcelAskTimer = setTimeout(offerParcels, SAME_RETRY);
}

function openParcelAsk() {
  const d = $("parcel-ask");
  parcelAskShown = true;
  d.returnValue = "";
  d.onclose = async () => {
    const yes = d.returnValue === "yes";
    try { await postJSON("/api/parcels/asked", {}); } catch (e) { showNotice("That was not saved", e.message); return; }
    if (yes) location.hash = PARCEL_ASK.place;
    else showNotice(PARCEL_ASK.laterTitle, PARCEL_ASK.later);
  };
  d.showModal();
}

function openSame() {
  if ($("same").open) return;
  sameTicks.clear();
  sameSaid("");
  renderSame();
  $("same").showModal();
  $("same-list").scrollTop = 0;
}

function lineCount(n) { return num(n) + (n === 1 ? " line" : " lines"); }

function dateRange(r) {
  if (!r.first && !r.last) return "dates unknown";
  if (r.first === r.last) return fmtShortDay(r.first);
  return fmtShortDay(r.first) + " to " + fmtShortDay(r.last);
}

const sameTicked = (m) => sameTicks.has(m.id) ? sameTicks.get(m.id) : m.clear;

function sameSaid(text) {
  $("same-error").textContent = text;
  $("same-error").hidden = !text;
}

// renderSame draws the box, keeping what was ticked and scrolled to.
function renderSame() {
  const list = $("same-list"), top = list.scrollTop;
  const on = document.activeElement && list.contains(document.activeElement) ? document.activeElement.id : "";
  list.replaceChildren(...same.groups.map((g) => el("li", { class: "same-card" },
    el("h3", { class: "same-main" }, g.main.name),
    el("p", { class: "muted small" }, "The main name · " + PLACE_NAMES[g.main.place] + " · " + lineCount(g.main.lines) + " · " + dateRange(g.main)),
    el("ul", { class: "same-rows", role: "group", "aria-label": "Might be " + g.main.name }, ...g.rows.map((m) => {
      const id = "same-" + m.id;
      return el("li", {}, el("label", { class: "same-pick", for: id },
        el("input", { type: "checkbox", id, checked: sameTicked(m) ? "" : null, onchange: (e) => { sameTicks.set(m.id, e.currentTarget.checked); countSame(); } }),
        el("span", { class: "grow" },
          el("span", { class: "same-name" }, m.name),
          el("span", { class: "row-tag" }, m.clear ? "copy from another computer" : m.tail ? "maybe a copy" : "maybe the same"),
          el("span", { class: "muted small same-sub" }, lineCount(m.lines) + " · " + dateRange(m)))));
    })))));
  if (!list.firstChild) list.append(el("li", { class: "muted" }, "Nothing to look at right now."));
  list.scrollTop = top;
  if (on && $(on)) $(on).focus({ preventScroll: true });
  countSame();
}

// countSame says what Group would do with the ticks as they are.
let sameBusy = false;
function countSame() {
  const all = sameMatches(), yes = all.filter(sameTicked).length, no = all.length - yes;
  const names = (n) => n === 1 ? "1 name" : num(n) + " names";
  $("same-count").textContent = !all.length ? "" :
    (yes ? names(yes) + " will be grouped. " : "Nothing is ticked, so nothing will be grouped. ") +
    (no ? names(no) + (no === 1 ? " stays separate, and Keepsake does not ask about it again." : " stay separate, and Keepsake does not ask about them again.") : "");
  $("same-group").disabled = sameBusy || !all.length;
  $("same-later").disabled = sameBusy;
}

async function answerSame(body) {
  if (sameBusy) return;
  sameBusy = true;
  sameSaid("");
  countSame();
  let failed = "";
  try { await postJSON("/api/suggestions", body); } catch (e) { failed = e.message; }
  if (!failed) { same.fresh = 0; $("same").close(); }
  await afterSorting();
  sameBusy = false;
  countSame();
  if (failed) sameSaid(failed); // the box stays, with the ticks as they were
}

function groupSame() {
  const all = sameMatches();
  return answerSame({ action: "group", yes: all.filter(sameTicked).map((m) => m.id), no: all.filter((m) => !sameTicked(m)).map((m) => m.id) });
}

// laterSame is "Ask me later": nothing is decided. The names wait in the
// bell, and the box does not open by itself for them again.
async function laterSame() {
  if (sameBusy) return;
  $("same").close();
  if (!same.fresh) return;
  same.fresh = 0;
  try { await postJSON("/api/suggestions", { action: "later" }); } catch { /* it then asks once more, next time */ }
}

function wireSame() {
  $("same-group").addEventListener("click", groupSame);
  $("same-later").addEventListener("click", laterSame);
  $("same").addEventListener("cancel", (e) => { e.preventDefault(); laterSame(); }); // Esc
  document.addEventListener("input", () => { lastTyped = Date.now(); }, true);
}

// fitHeader keeps the header on one row (v0.99.11): it adds the steps in
// app.css to data-fit until the row fits, and rows ("stack") are the last
// resort, on a phone's width. It measures, so it holds with any system
// font, text size and Windows scaling. It looks again when the header's
// size changes, and when the guide hides or shows the menu; never when the
// status's words change, which take the same room.
const FIT_STEPS = Object.freeze(["tight", "no-by", "no-name", "mark", "short", "check", "quit", "tighter", "least"]);
function fitHeader() {
  const top = document.querySelector(".top"), was = top.dataset.fit;
  // The row fits while the room after the last button is at least the
  // room before the seal: the header's own padding, the same both sides.
  const fits = () => {
    const t = top.getBoundingClientRect(), first = top.firstElementChild.getBoundingClientRect(), last = top.lastElementChild.getBoundingClientRect();
    return t.right - last.right >= first.left - t.left - 0.5;
  };
  let n = 0;
  for (; n <= FIT_STEPS.length; n++) {
    top.dataset.fit = FIT_STEPS.slice(0, n).join(" ");
    if (fits()) break;
  }
  if (n > FIT_STEPS.length) top.dataset.fit = "stack";
  if (top.dataset.fit !== was) { hideTip(); placeBell(); placeUnder($("check-panel"), $("status")); }
}

function wireSorting() {
  wireSame();
  wireAka();
  wireOwnNames();
  wireProfile();
  // The chat view's head sticks just below the page header (v0.12.0).
  const topH = () => { fitHeader(); document.documentElement.style.setProperty("--top-h", document.querySelector(".top").offsetHeight + "px"); };
  topH();
  new ResizeObserver(topH).observe(document.querySelector(".top"));
  $("rowmenu").addEventListener("keydown", menuKeys);
  document.addEventListener("pointerdown", (e) => { if (!$("rowmenu").hidden && !$("rowmenu").contains(e.target)) closeMenu(); });
  window.addEventListener("resize", closeMenu);
  $("people").addEventListener("scroll", closeMenu, { passive: true });
  $("merge-close").addEventListener("click", () => $("merge").close());
  $("names-close").addEventListener("click", () => $("names").close());
  $("ask-no").addEventListener("click", () => $("ask").close());
  // The Rename window (v0.23.2): Cancel and Back to the original name.
  $("rename-no").addEventListener("click", () => $("rename").close(""));
  $("rename-original").addEventListener("click", () => $("rename").close("original"));
  $("inbox-close").addEventListener("click", () => $("inbox").close());
  $("inbox").addEventListener("close", () => historyOpen.clear());
  wireUndo();
  // The Change History button beside the bell (v0.23.2), on every tab.
  $("history-btn").addEventListener("click", openInbox);
  $("inbox-kind").addEventListener("change", loadInbox);
  wireRules();
  $("settings-inbox").addEventListener("click", openInbox);
  $("computer-add").addEventListener("submit", async (e) => {
    e.preventDefault();
    const v = $("computer-name").value.trim();
    if (v && await decide({ action: "computer", to: v })) $("computer-name").value = "";
  });
}

// ---------- Show profile (v0.14.0) ----------

// One friend's numbers, worked out from the index, and the Ask line. The
// page is a template filled each time it opens: nothing is saved. Every
// number is only what the log lines show, and is worded that way.

// PROFILE_LOW is the share of lines Keepsake could put on a day below
// which the numbers get a notice that they are low.
const PROFILE_LOW = 80;
const WEEKDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
let profileSeq = 0;

// openProfile opens the profile of friend row p (from the ⋯ menu), or of
// the picked friend (the chat view's Show profile button).
function openProfile(p) {
  const row = p && p.key ? p : state.pick;
  if (!row || row.place !== "friends") return;
  state.profileRow = row;
  const name = rowTitle(row);
  $("profile-title").replaceChildren(el("bdi", {}, name));
  $("profile-user").textContent = accountOf(row);
  showPlain("profile", row);
  // The picture slot: the friend's picture, or the first letter in a ring.
  $("profile-initial").textContent = circleLetter(row).toUpperCase();
  showProfilePic(row.picture || "");
  resetMine(row);
  state.profileAnswer = null;
  $("profile-since").textContent = "";
  $("profile-q").value = "";
  $("profile-q").placeholder = "Ask about " + rowTitle(row) + "... try “when did we first meet”";
  $("profile-answer").replaceChildren();
  for (const b of document.querySelectorAll("#profile [data-ask]")) b.setAttribute("aria-pressed", "false");
  $("profile-stats").replaceChildren(pfCard(null, null, el("p", { class: "pf-none" }, "Counting…")));
  $("profile-ring").replaceChildren();
  $("profile-cover-line").replaceChildren();
  $("profile-left").replaceChildren();
  foldProfile($("profile-left-btn"), false);
  foldProfile($("profile-why-btn"), false);
  if (!$("profile").open) $("profile").showModal();
  $("profile").scrollTop = 0;
  loadProfile();
}

async function loadProfile() {
  const row = state.profileRow;
  if (!row) return;
  const seq = ++profileSeq;
  let res;
  try { res = await api("/api/profile", { key: row.key, avatar: state.avatar }); } catch (e) {
    if (seq === profileSeq) $("profile-stats").replaceChildren(pfCard(null, null, el("p", { class: "note" }, e.message)));
    return;
  }
  if (seq !== profileSeq) return;
  renderProfile(res.profile);
  renderMine(res.profile);
}

const plural = (n, one, many) => num(n) + " " + (n === 1 ? one : many || one + "s");

// pct is a share in whole per cent, rounded down so 99.6% never shows as
// 100%.
const pct = (part, whole) => whole > 0 ? Math.floor((part * 100) / whole) : 0;

function fmtHour(h) {
  return new Date(Date.UTC(2000, 0, 1, h)).toLocaleTimeString(REGION.locale, { ...REGION.clock, hour: "numeric", timeZone: "UTC" });
}

// busiest is the index of the largest count (the first on a tie), or -1
// when every count is 0.
function busiest(counts) {
  let at = -1;
  counts.forEach((n, i) => { if (n > 0 && (at < 0 || n > counts[at])) at = i; });
  return at;
}

// sized is an element with one size set through the DOM: the page's
// security policy refuses style attributes, not styles set by the script.
function sized(tag, cls, prop, value) {
  const e = el(tag, { class: cls });
  e.style[prop] = value;
  return e;
}

// coverReasons are the lines that could not be used, in words, biggest
// first. The words say what happened to the log, never what the people
// did.
function coverReasons(c) {
  return [
    { n: c.timeOnly, text: "with a time but no date (the viewer's date option was off)" },
    { n: c.monthOnly, text: "with only a month, from the log file's name" },
    { n: c.noStamp, text: "in a log file with no timestamps at all" },
    { n: c.unreadable, text: "that Keepsake could not read as a message (text at the top of a file, or a damaged line)" },
  ].filter((r) => r.n > 0).sort((a, b) => b.n - a.n);
}

// coverSentence is the one-line summary of how much could be used.
function coverSentence(c, whose) {
  if (c.percent < 0) return "Keepsake has no IM lines " + whose + " it could use.";
  return c.percent + "% of your lines " + whose + " could be placed on a day (" + num(c.placed) + " of " + num(c.usable) + ").";
}

// ---------- the profile page (v0.14.1) ----------

// The page follows the agreed design: a header card, Ask the logs, four
// big numbers, five charts and how much of the logs counted. Every chart
// is plain SVG drawn here (no chart library), coloured by the look's
// --chart and --chart-hi through classes, with a caption in words and a
// text version for screen readers (role "img" and an aria-label), so no
// colour carries meaning on its own.

const SVG_NS = "http://www.w3.org/2000/svg";

// svg builds an SVG element. Attributes are set one by one (no style
// attribute: the page's security policy refuses it); text is text.
function svg(tag, attrs, ...children) {
  const e = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) if (v != null) e.setAttribute(k, String(v));
  for (const c of children) if (c != null) e.append(c);
  return e;
}

// chartSvg is a chart's frame: it scales to its card and says what it
// shows in words.
const chartSvg = (w, h, label, ...children) =>
  svg("svg", { viewBox: "0 0 " + w + " " + h, class: "pf-chart", role: "img", "aria-label": label }, ...children);

// dayPlus is the day n days after "YYYY-MM-DD".
function dayPlus(day, n) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day);
  return new Date(Date.UTC(+m[1], m[2] - 1, +m[3] + n)).toISOString().slice(0, 10);
}

// chartMonth is "Jan 2026"; short leaves the year out ("Jan"), unless it is
// January or asked for.
function chartMonth(month, short, year) {
  const m = /^(\d{4})-(\d{2})$/.exec(month);
  const d = new Date(Date.UTC(+m[1], m[2] - 1, 1));
  if (!short) return d.toLocaleDateString(REGION.locale, { month: "long", year: "numeric", timeZone: "UTC" });
  const opts = { month: "short", timeZone: "UTC" };
  if (year || m[2] === "01") opts.year = "2-digit";
  return d.toLocaleDateString(REGION.locale, opts);
}

// fmtRange is "Jan 30 to Feb 1, 2026" (one day: just that day).
function fmtRange(from, to) {
  if (!to || from === to) return fmtDay(from);
  const sameYear = from.slice(0, 4) === to.slice(0, 4);
  const a = new Date(from + "T00:00:00Z").toLocaleDateString(REGION.locale, { month: "short", day: "numeric", year: sameYear ? undefined : "numeric", timeZone: "UTC" });
  return a + " to " + fmtDay(to);
}

// card is one of the page's cards: small spaced capitals, a serif title,
// then its parts.
const pfCard = (eyebrow, title, ...parts) =>
  el("section", { class: "pf-card" }, eyebrow ? el("div", { class: "pf-eyebrow" }, eyebrow) : null, title ? el("h3", { class: "pf-h" }, title) : null, ...parts);

const pfCaption = (text) => el("div", { class: "pf-caption" }, text);

// legend is the key under a chart: [swatch class, words] pairs.
const pfLegend = (...keys) => el("div", { class: "pf-legend" },
  ...keys.map(([cls, text]) => el("span", {}, el("span", { class: "pf-key " + cls, "aria-hidden": "true" }), text)));

// tile is one big number.
function pfTile(big, cls, label, sub, tip) {
  return el("div", { class: "pf-card pf-tile" },
    el("div", { class: "pf-big " + cls }, big), el("div", { class: "pf-label" }, el("span", { "data-tip": tip || null }, label)), el("div", { class: "pf-sub" }, sub));
}

// firstOf is the first name a profile is worded with.
const firstOf = (v) => v.firstName || v.name;

function renderProfile(v) {
  const t = v.talk, c = v.cover;
  const who = firstOf(v);
  const since = $("profile-since");
  const unsure = v.self.unsure > 0; // some chats' own lines can't be told (v1.2.3)
  since.replaceChildren(...(t.talkingDays > 0
    ? ["Talking since ", el("b", {}, fmtDay(t.firstTalk)), " · last chat ", el("b", {}, fmtDay(t.lastTalk))]
    : [unsure ? "Keepsake can’t tell yet which lines are yours." : "No day yet on which you both said something in your IMs."]));

  const box = $("profile-stats");
  box.replaceChildren();
  if (unsure) box.append(whoseCard(v));
  if (t.talkingDays > 0) {
    box.append(profileTiles(v));
    box.append(monthCard(t.months));
    box.append(el("div", { class: "pf-pair" }, hourCard(t.hours), weekCard(t.weekdays)));
    box.append(calendarCard(t.calendar, t.longest));
    box.append(unsure ? helloCard(t.firstSpeaker, who) : el("div", { class: "pf-pair" }, linesCard(t, who, v.self), helloCard(t.firstSpeaker, who)));
  } else if (unsure) {
    if (t.youLines + t.themLines > 0) box.append(hourCard(t.hours));
  } else {
    box.append(pfCard(null, null, el("p", { class: "pf-none" }, "Keepsake found no day on which you both said something in your IMs. " +
      "The numbers below count every line the logs have.")));
    if (t.youLines + t.themLines > 0) box.append(el("div", { class: "pf-pair" }, hourCard(t.hours), linesCard(t, who, v.self)));
  }
  const facts = moreFacts(t, who, unsure);
  if (facts.children.length) box.append(pfCard("More numbers", "The small print", facts));
  if (v.known.length) box.prepend(knownCard(v.known));
  renderCoverage(v);
}

const KNOWN_FIRST = 5; // names shown before "Show all"

// knownCard lists the display names the logs show for the friend (v1.2.9),
// newest first, each with the first and last day it was seen. The account
// is beside a name only where the row holds more than one.
function knownCard(known) {
  const several = new Set(known.map((n) => n.user.toLowerCase())).size > 1;
  const when = (n) => !n.first ? "no date in your logs" : n.first === n.last ? "seen " + fmtDay(n.first) : "first seen " + fmtDay(n.first) + " · last seen " + fmtDay(n.last);
  const list = el("ul", { class: "known-names" }, ...known.map((n, i) => {
    const li = el("li", {}, el("bdi", { class: "known-name" }, n.name),
      several ? el("span", { class: "known-user" }, n.user) : null, el("span", { class: "known-when" }, when(n)));
    li.hidden = i >= KNOWN_FIRST;
    return li;
  }));
  const more = known.length <= KNOWN_FIRST ? null : el("button", {
    type: "button", class: "link", "aria-expanded": "false",
    onclick: () => {
      const open = more.getAttribute("aria-expanded") !== "true";
      more.setAttribute("aria-expanded", String(open));
      more.textContent = open ? "Show the latest " + KNOWN_FIRST : "Show all " + num(known.length);
      [...list.children].forEach((li, i) => { li.hidden = !open && i >= KNOWN_FIRST; });
    },
  }, "Show all " + num(known.length));
  return pfCard("Names", "Known display names", list, more);
}

// profileTiles are the four big numbers. A tile with nothing true to say
// (no other friend to compare with, no pause yet) is left out.
function profileTiles(v) {
  const t = v.talk, who = firstOf(v);
  const tiles = [
    pfTile(num(t.talkingDays), "c-main", t.talkingDays === 1 ? "day talked" : "days talked", "every day you both spoke",
      "Calendar days, as the logs write them, on which you both said something in your IMs."),
    pfTile(num(t.longest.days), "c-hi", "day streak", fmtRange(t.longest.from, t.longest.to),
      "Your longest run of talking days in a row."),
  ];
  if (v.rank) {
    tiles.push(pfTile(v.rank.percent + "%", "c-lav", "of your friends",
      v.rank.percent > 0 ? "you talk with " + who + " more than this many" : "most of your friends have as many talking days or more",
      "Counting talking days, not lines, among the " + plural(v.rank.others, "other friend") + " with at least one."));
  }
  if (t.quiet) {
    tiles.push(pfTile(num(t.quiet.days), "", t.quiet.days === 1 ? "quiet day, then back" : "quiet days, then back", "the longest pause ended " + fmtDay(t.quiet.to),
      "Days with no talking day between " + fmtDay(t.quiet.from) + " and " + fmtDay(t.quiet.to) + ". A log may be missing, so it may not have been quiet."));
  }
  return el("div", { class: "pf-tiles" }, ...tiles);
}

// monthCard: a line and a soft area, talking days per month for the 18
// months up to the last chat, the best month marked.
function monthCard(months) {
  const W = 880, H = 176, top = 26, base = 150;
  const n = months.length;
  const most = Math.max(1, ...months.map((m) => m.days));
  const best = busiest(months.map((m) => m.days));
  const x = (i) => +(n > 1 ? (i * W) / (n - 1) : W / 2).toFixed(1);
  const y = (d) => +(base - (d * (base - top)) / most).toFixed(1);
  const pts = months.map((m, i) => x(i) + "," + y(m.days));
  const parts = [];
  for (const gy of [top, (top + base) / 2, base]) parts.push(svg("line", { x1: 0, y1: gy, x2: W, y2: gy, class: "pc-grid" }));
  parts.push(svg("path", { d: "M" + x(0) + "," + base + " L" + pts.join(" L") + " L" + x(n - 1) + "," + base + " Z", class: "pc-area" }));
  parts.push(svg("polyline", { points: pts.join(" "), class: "pc-line" }));
  const last = n - 1;
  if (best !== last) parts.push(svg("circle", { cx: x(last), cy: y(months[last].days), r: 5, class: "pc-dot" }, svg("title", {}, chartMonth(months[last].month) + ": " + plural(months[last].days, "talking day"))));
  if (best >= 0) {
    const bx = x(best), by = y(months[best].days);
    const end = bx > W - 200;
    parts.push(svg("circle", { cx: bx, cy: by, r: 6, class: "pc-best" }, svg("title", {}, "Best month, " + chartMonth(months[best].month) + ": " + plural(months[best].days, "talking day"))));
    parts.push(svg("text", { x: end ? bx - 10 : bx + 10, y: by - 10, "text-anchor": end ? "end" : "start", "font-size": 12, class: "pc-best-label" },
      "best month: " + plural(months[best].days, "day")));
  }
  // Every third month is named, ending with the last; the first named
  // and the last carry their year.
  const firstLabel = last % 3;
  months.forEach((m, i) => {
    if ((last - i) % 3 !== 0) return;
    parts.push(svg("text", { x: x(i), y: 170, "font-size": 11, class: "pc-axis", "text-anchor": i === 0 ? "start" : i === last ? "end" : "middle" },
      chartMonth(m.month, true, i === firstLabel || i === last)));
  });
  const words = "Line chart of the days you both talked, month by month, " + chartMonth(months[0].month) + " to " + chartMonth(months[last].month) +
    (best >= 0 ? ". Best month: " + chartMonth(months[best].month) + ", " + plural(months[best].days, "day") : "") + ". " +
    months.map((m) => chartMonth(m.month) + ": " + m.days).join(", ") + ".";
  return pfCard("Over time", "Days you talked, month by month", chartSvg(W, H, words, ...parts),
    pfLegend(["", "days you both talked"], ["k-hi k-round", "your best month"]),
    pfCaption("The " + plural(n, "month") + " up to your last chat" +
      (best >= 0 ? ". Your best was " + chartMonth(months[best].month) + ", with " + plural(months[best].days, "talking day") + "." : ".")));
}

// bars draws a bar chart: counts, a label under some bars, the busiest
// bars in --chart-hi with their count above the first of them.
function bars(counts, { barW, step, labelAt, label, title, fade }) {
  const base = 100, room = 84;
  const most = Math.max(...counts);
  const parts = [];
  counts.forEach((n, i) => {
    const h = most > 0 ? Math.max(2, (n * room) / most) : 2;
    const peak = most > 0 && n === most;
    const cls = peak ? "pc-peak" : "pc-bar";
    const op = peak ? 1 : fade ? +(0.35 + (0.55 * n) / Math.max(1, most)).toFixed(2) : 0.6;
    parts.push(svg("rect", { x: i * step, y: +(base - h).toFixed(1), width: barW, height: +h.toFixed(1), rx: Math.min(5, barW / 3), class: cls, "fill-opacity": op },
      svg("title", {}, title(i, n))));
  });
  const top = counts.indexOf(most);
  if (most > 0) {
    parts.push(svg("text", { x: top * step + barW / 2, y: base - (most * room) / most - 5, "text-anchor": "middle", "font-size": 11, class: "pc-best-label" }, num(most)));
  }
  counts.forEach((_, i) => {
    const at = labelAt(i);
    if (at) parts.push(svg("text", { x: i * step + (at === "middle" ? barW / 2 : at === "end" ? barW : 0), y: base + 16, "text-anchor": at, "font-size": 11, class: "pc-axis" }, label(i)));
  });
  return parts;
}

// hourCard: when you talk, by hour of the day.
function hourCard(hours) {
  const at = busiest(hours);
  if (at < 0) return pfCard("Rhythm", "When you talk", el("p", { class: "pf-none" }, "Not known: the lines have no times."));
  const range = (h) => fmtHour(h) + " to " + fmtHour((h + 1) % 24);
  const parts = bars(hours, {
    barW: 15, step: 21, fade: true,
    labelAt: (i) => i === 23 ? "end" : i % 6 === 0 ? (i === 0 ? "start" : "middle") : "",
    label: (i) => fmtHour(i),
    title: (i, n) => range(i) + ": " + plural(n, "line"),
  });
  const words = "Bar chart of your lines by hour of the day, busiest " + range(at) + " with " + plural(hours[at], "line") + ". " +
    hours.map((n, i) => fmtHour(i) + ": " + n).join(", ") + ".";
  // On a tie every busiest hour is pink, and named when there are a few.
  const top = hours.map((n, i) => n === hours[at] ? i : -1).filter((i) => i >= 0);
  const said = top.length === 1 ? "Busiest around " + range(at) + "."
    : top.length <= 4 ? "Busiest hours, " + plural(hours[at], "line") + " each: " + top.slice(0, -1).map(fmtHour).join(", ") + " and " + fmtHour(top[top.length - 1]) + "."
      : plural(top.length, "hour") + " share the most lines, " + num(hours[at]) + " each.";
  return pfCard("Rhythm", "When you talk", chartSvg(504, 122, words, ...parts),
    pfCaption(said + " Only lines that have a time."));
}

// weekCard: talking days by weekday, Sunday first.
function weekCard(weekdays) {
  const at = busiest(weekdays);
  const letter = (i) => new Date(Date.UTC(2023, 0, 1 + i)).toLocaleDateString(REGION.locale, { weekday: "narrow", timeZone: "UTC" });
  const parts = bars(weekdays, {
    barW: 30, step: 44,
    labelAt: () => "middle",
    label: letter,
    title: (i, n) => WEEKDAYS[i] + ": " + plural(n, "talking day"),
  });
  const top = WEEKDAYS.filter((_, i) => weekdays[i] === weekdays[at]);
  const said = top.length > 1
    ? top.slice(0, -1).join(", ") + " and " + top[top.length - 1] + " share the most talking days, " + num(weekdays[at]) + " each."
    : "Most of your talking days fall on a " + top[0] + " (" + num(weekdays[at]) + ").";
  const words = "Bar chart of your talking days by weekday. " + WEEKDAYS.map((d, i) => d + ": " + weekdays[i]).join(", ") + ".";
  return pfCard("Rhythm", "Your week", chartSvg(308, 124, words, ...parts), pfCaption(said));
}

// calendarCard: one square per day for the 30 weeks up to the last chat,
// a week per column. Talking days are lit (brighter on busier days); the
// days of the longest streak are round and pink.
function calendarCard(cal, longest) {
  const days = cal.lines;
  const most = Math.max(1, ...days);
  const inStreak = (d) => longest.days > 0 && d >= longest.from && d <= longest.to;
  const parts = [];
  let talked = 0, streakShown = 0;
  days.forEach((n, i) => {
    const day = dayPlus(cal.from, i);
    const x = Math.floor(i / 7) * 16, y = (i % 7) * 16;
    if (n === 0) {
      parts.push(svg("rect", { x, y, width: 12, height: 12, rx: 3, class: "pc-off" }, svg("title", {}, fmtDay(day) + ": no talking day")));
      return;
    }
    talked++;
    if (inStreak(day)) {
      streakShown++;
      parts.push(svg("circle", { cx: x + 6, cy: y + 6, r: 6, class: "pc-streak" }, svg("title", {}, fmtDay(day) + ": talked, " + plural(n, "line") + ", in your longest streak")));
      return;
    }
    const r = n / most;
    parts.push(svg("rect", { x, y, width: 12, height: 12, rx: 3, class: "pc-on", "fill-opacity": r > 2 / 3 ? 1 : r > 1 / 3 ? 0.7 : 0.45 },
      svg("title", {}, fmtDay(day) + ": talked, " + plural(n, "line"))));
  });
  const weeks = Math.ceil(days.length / 7);
  const last = dayPlus(cal.from, days.length - 1);
  const words = "Calendar of the " + plural(weeks, "week") + " up to " + fmtDay(last) + ", one square per day: " +
    plural(talked, "talking day") + " in these weeks" +
    (streakShown ? "; your longest streak, " + plural(longest.days, "day") + " from " + fmtRange(longest.from, longest.to) + ", is drawn round" : "") + ".";
  return pfCard("Year at a glance", "Every day you talked, last " + weeks + " weeks", chartSvg(weeks * 16 - 4, 108, words, ...parts),
    pfLegend(["", "talked"], ["k-hi k-round", "your longest streak"], ["k-off", "no talking day"]),
    pfCaption("A week per column, Sunday at the top, up to your last chat on " + fmtDay(last) + ". Brighter squares are busier days." +
      (longest.days > 0 && !streakShown ? " Your longest streak was before these weeks." : "")));
}

// split is a plain split bar: parts of a whole, in words beside it. The
// shares are whole per cent and add up to 100.
function pfSplit(parts, unit) {
  const total = parts.reduce((s, p) => s + p.n, 0);
  let left = 100;
  const shares = parts.map((p, i) => {
    const s = i === parts.length - 1 ? left : pct(p.n, total);
    left -= s;
    return s;
  });
  const words = parts.map((p, i) => p.who + " " + shares[i] + "%").join(", ");
  const bar = el("div", { class: "pf-split", role: "img", "aria-label": words + " " + unit });
  parts.forEach((p) => { if (p.n > 0) { const s = el("span", { class: p.cls }); s.style.flex = String(p.n); bar.append(s); } });
  return [bar, el("div", { class: "pf-split-words" }, ...parts.map((p, i) => el("span", {}, p.who + " · " + shares[i] + "%" + (i === 0 ? " " + unit : ""))))];
}

// WHOSE_WORDS are the profile's words about which lines are the user's own
// (v1.2.3): the card when Keepsake can't tell, and the line under How much
// of the logs counted. That line holds counts only, never a name or a key,
// so it can go in a screenshot.
const WHOSE_WORDS = Object.freeze({
  title: "Tell Keepsake which avatar this is",
  text: (who) => "Your viewer names this account’s folder with a code, not with your name, so Keepsake can’t tell which lines are yours and which are from " + who + ". It leaves out who said what until you name the account.",
  noMatch: "You named the account, but no line of yours here is under that name. Look at how your own lines start in Show chat, and type the name the same way.",
  some: "The numbers below leave out the talking days of those chats.",
  button: (label) => "Name “" + label + "”",
  other: (n, who) => " " + plural(n, "line is", "lines are") + " under a name Keepsake can’t place, and counted as from " + who + ", so the split may be off.",
  how: (s) => {
    const parts = [[s.given - s.typed, "the name you gave the account"], [s.typed, "the name you typed when adding the account"], [s.folder, "the log folder’s name"], [s.also, "a name you used before"], [s.word, "the word “You” in the log"]]
      .filter(([n]) => n > 0).map(([n, by]) => by + " (" + plural(n, "line") + ")");
    if (s.unsure) parts.push("not known in " + plural(s.unsure, "chat"));
    return "How Keepsake knew which lines are yours: " + (parts.length ? parts.join(", ") : "no lines of yours here") + "." + (s.other ? " Under a name it can’t place: " + plural(s.other, "line") + "." : "");
  },
});

// whoseCard asks for the account's name, with a button that opens Name this
// account; the numbers are counted again when it closes with a name.
function whoseCard(v) {
  const names = v.self.accounts || [];
  const named = names.some((n) => ((state.accounts || {})[n] || {}).own);
  return pfCard(null, WHOSE_WORDS.title,
    el("p", {}, WHOSE_WORDS.text(firstOf(v))),
    named ? el("p", {}, WHOSE_WORDS.noMatch) : null,
    v.talk.talkingDays > 0 ? el("p", { class: "muted" }, WHOSE_WORDS.some) : null,
    el("div", { class: "pick-row" }, ...names.map((n) => el("button", { type: "button", class: "primary pill small-btn",
      onclick: () => renameAvatar(n, { via: "profile", done: recountProfile }) }, WHOSE_WORDS.button(avLabel(n))))));
}

// recountProfile draws the numbers again and leaves the notes as they are,
// as some may not be saved yet.
async function recountProfile() {
  const row = state.profileRow;
  if (!row) return;
  const seq = ++profileSeq;
  let res;
  try { res = await api("/api/profile", { key: row.key, avatar: state.avatar }); } catch (e) { showNotice("The numbers were not counted again", e.message); return; }
  if (seq !== profileSeq) return;
  renderProfile(res.profile);
}

// linesCard: who does the talking, share of lines.
function linesCard(t, who, self) {
  return pfCard("Balance", "Who does the talking",
    ...pfSplit([{ who: "You", n: t.youLines, cls: "s-you" }, { who, n: t.themLines, cls: "s-them" }], "of lines"),
    pfCaption("A plain split of " + plural(t.youLines + t.themLines, "dated line") + ": you " + num(t.youLines) + ", " + who + " " + num(t.themLines) + ". One-sided days count too." + (self.other ? WHOSE_WORDS.other(self.other, who) : "")));
}

// helloCard: who says something first on a talking day.
function helloCard(fs, who) {
  const known = fs.you + fs.them + fs.same;
  if (known === 0) return pfCard("Balance", "Who says hello first", el("p", { class: "pf-none" }, "Not known: the lines have no times."));
  const parts = [{ who: "You", n: fs.you, cls: "s-you" }];
  if (fs.same) parts.push({ who: "Same minute", n: fs.same, cls: "s-same" });
  parts.push({ who, n: fs.them, cls: "s-them" });
  return pfCard("Balance", "Who says hello first", ...pfSplit(parts, "of days"),
    pfCaption("Based on the first line of each talking day: you on " + plural(fs.you, "day") + ", " + who + " on " + plural(fs.them, "day") +
      (fs.same ? ", the same minute on " + plural(fs.same, "day") : "") + "." + (fs.noTime ? " " + plural(fs.noTime, "day") + " had no times to tell." : "")));
}

// moreFacts are the v0.14.0 numbers that have no chart of their own.
function moreFacts(t, who, unsure) {
  const dl = el("dl", { class: "pf-facts" });
  const fact = (label, text) => dl.append(el("div", { class: "pf-fact" }, el("dt", {}, label), el("dd", {}, text)));
  if (t.firstMessage && t.firstMessage !== t.firstTalk) {
    const whose = unsure ? "" : { you: "from you", them: "from " + who, both: "from both of you" }[t.firstWho] || "";
    fact("First message", fmtDay(t.firstMessage) + (whose ? ", " + whose : "") + (t.talkingDays > 0 ? "; the first talking day was " + fmtDay(t.firstTalk) + "." : "."));
  }
  if (t.talkingDays > 0) {
    fact("Current streak", t.current.days > 0 ? plural(t.current.days, "day") + ", since " + fmtDay(t.current.from) + "." : "None right now (it counts when you talked today or yesterday).");
    fact("Lines per talking day", "Typically " + num(t.typicalDay) + "; the busiest was " + fmtDay(t.busiestDay) + " with " + plural(t.busiestDayLines, "line") + ".");
    if (t.byYear.length > 1) fact("Talking days by year", t.byYear.map((y) => y.year + ": " + num(y.days)).join(" · "));
  }
  const lines = t.youLines + t.themLines;
  if (lines > 0) {
    fact("Emotes", pct(t.youEmotes + t.themEmotes, lines) + "% of the lines were emotes (/me)" + (unsure ? "." : ": " + num(t.youEmotes) + " from you, " + num(t.themEmotes) + " from " + who + "."));
  }
  if (t.online > 0) {
    const oh = busiest(t.onlineHours);
    fact("Seen coming online", plural(t.online, "“is Online” notice") + (oh >= 0 ? ", most often between " + fmtHour(oh) + " and " + fmtHour((oh + 1) % 24) : "") + ". Only what the logs saw.");
  }
  if (!unsure && t.onlyThemDays + t.onlyYouDays > 0) {
    fact("One-sided days", plural(t.onlyThemDays, "day") + " with lines from " + who + " and none from you; " + plural(t.onlyYouDays, "day") +
      " with lines from you and none from " + who + ". They count in the lines, not as talking days.");
  }
  return dl;
}

// renderCoverage fills "How much of the logs counted": a ring, the one
// sentence, and (behind "See what was left out") every reason counted, so
// a missing log is not mistaken for silence. The parts add up to every
// line.
function renderCoverage(v) {
  const c = v.cover, a = v.all, who = firstOf(v);
  const ring = $("profile-ring");
  ring.replaceChildren();
  if (c.percent >= 0) {
    const len = 2 * Math.PI * 34;
    ring.append(svg("svg", { viewBox: "0 0 90 90", width: 96, height: 96, role: "img", "aria-label": c.percent + " percent of lines placed on a day" },
      svg("circle", { cx: 45, cy: 45, r: 34, class: "pc-ring-track" }),
      c.percent > 0 ? svg("circle", { cx: 45, cy: 45, r: 34, class: "pc-ring", "stroke-dasharray": ((len * c.percent) / 100).toFixed(1) + " " + len.toFixed(1), transform: "rotate(-90 45 45)" }) : null,
      svg("text", { x: 45, y: 51, "text-anchor": "middle", "font-size": 20, class: "pc-ring-n" }, c.percent + "%")));
  }
  const line = $("profile-cover-line");
  line.replaceChildren(el("p", {}, coverSentence(c, "with " + who)));
  if (c.lines > 0) line.append(el("p", { class: "muted small", id: "profile-whose" }, WHOSE_WORDS.how(v.self)));
  const reasons = coverReasons(c);
  if (c.percent >= 0 && c.percent < PROFILE_LOW) {
    line.append(el("p", { class: "pf-low" }, "The numbers above may be lower than the truth: Keepsake could not place many of the lines on a day" +
      (reasons.length ? ". The biggest reason: " + plural(reasons[0].n, "line") + " " + reasons[0].text + "." : ".")));
  }

  const box = $("profile-left");
  box.replaceChildren();
  if (c.lines === 0) {
    box.append(el("p", { class: "muted" }, "No IM lines with " + who + " yet."));
  } else {
    const parts = [
      { n: c.talkLines, cls: "talk", text: "placed on a talking day and used" },
      { n: c.oneSidedLines, cls: "one", text: "placed on a one-sided day (counted in the lines, not as talking days)" },
      ...reasons.map((r) => ({ n: r.n, cls: "none", text: r.text })),
      { n: c.system, cls: "sys", text: "system", sys: true },
    ].filter((p) => p.n > 0);
    box.append(el("div", { class: "profile-cover", role: "img", "aria-label": "How the " + num(c.lines) + " lines were used" },
      ...parts.map((p) => sized("span", "cover-" + p.cls, "width", (p.n * 100) / c.lines + "%"))));
    box.append(el("ul", { class: "profile-cover-list" },
      ...parts.map((p) => el("li", {}, el("span", { class: "cover-key cover-" + p.cls, "aria-hidden": "true" }),
        p.sys ? plural(p.n, "system line") + " such as “is Online”, left out on purpose" : plural(p.n, "line") + " " + p.text)),
      el("li", { class: "muted" }, "All together: " + plural(c.lines, "line") + "." + (c.untimed ? " " + plural(c.untimed, "placed line") + " had a day but no time: they count for the day, not for the time of day." : ""))));
    if (c.firstDay) box.append(el("p", {}, "The logs with " + who + " run from " + fmtDay(c.firstDay) + " to " + fmtDay(c.lastDay) + "."));
    if (c.gaps.length) {
      const shown = c.gaps.slice(0, 8);
      box.append(el("p", {}, "No logs here (" + plural(c.gaps.length, "stretch", "stretches") + " of 30 days or more with no line at all; a log may be missing, so this is not the same as not talking):"),
        el("ul", { class: "profile-gaps" }, ...shown.map((g) => el("li", {}, fmtRange(g.from, g.to) + " (" + plural(g.days, "day") + ")")),
          c.gaps.length > shown.length ? el("li", { class: "muted" }, "and " + plural(c.gaps.length - shown.length, "more stretch", "more stretches")) : null));
    }
  }
  box.append(el("p", { class: "muted" }, "All your friends together: " + (a.percent < 0 ? "no IM lines yet." :
    a.percent + "% of " + plural(a.usable, "line") + " could be placed on a day, across " + plural(v.friends, "friend") +
    " (" + num(v.talked) + " with at least one talking day).")));
}

// foldProfile opens or closes one of the coverage card's folds.
function foldProfile(btn, open) {
  const box = $(btn.getAttribute("aria-controls"));
  if (open == null) open = btn.getAttribute("aria-expanded") !== "true";
  btn.setAttribute("aria-expanded", String(open));
  box.hidden = !open;
}

// askProfile answers a quick button, or (button "") the question typed in
// the Ask line.
async function askProfile(button) {
  const row = state.profileRow;
  if (!row) return;
  const q = button ? "" : $("profile-q").value.trim();
  if (!button && !q) { $("profile-q").focus(); return; }
  const out = $("profile-answer");
  out.replaceChildren(el("p", { class: "muted" }, "Looking…"));
  const seq = ++profileSeq;
  let res;
  try { res = await api("/api/profile/ask", { key: row.key, avatar: state.avatar, button, q }); } catch (e) {
    if (seq === profileSeq) out.replaceChildren(el("p", { class: "note" }, e.message));
    return;
  }
  if (seq !== profileSeq) return;
  renderAnswer(res.answer);
}

const ASK_TITLES = { first: "First time we talked", mention: "First time anyone mentioned them", last: "Last time we talked", rezday: "Rezday / birthday mentions" };

function renderAnswer(a) {
  const out = $("profile-answer");
  out.replaceChildren();
  for (const b of document.querySelectorAll("#profile [data-ask]")) b.setAttribute("aria-pressed", String(b.dataset.ask === a.button));
  if (a.button) out.append(el("h4", { class: "pf-h" }, ASK_TITLES[a.button] || ""));
  state.profileAnswer = a;
  if (!a.cards.length) { out.append(el("p", { class: a.button ? "muted" : "note" }, a.empty || "Nothing found.")); return; }
  out.append(el("p", { class: "muted small" }, "Possible: check the line. Logs can be missing, so this is a guide, not the whole truth."));
  for (const c of a.cards) {
    const first = c.lines[0];
    // A guess (a possible rezday or birthday) is marked with the ✦ and a
    // dashed edge, as on the KaTara Labs site.
    const guess = c.title.startsWith("Possible");
    out.append(el("div", { class: "profile-card" + (guess ? " pf-possible" : "") },
      el("div", { class: "profile-card-head" },
        guess ? el("span", { class: "pf-star", "aria-hidden": "true" }, "✦") : null,
        el("b", {}, c.title), el("span", { class: "row-tag" + (c.sure ? "" : " sure-maybe") }, c.sure ? "sure" : "maybe"),
        ...useRezday(c),
        el("span", { class: "grow" }),
        first ? el("button", { type: "button", class: "link", onclick: () => showFromProfile(first) }, "Show in context") : null),
      c.note ? el("div", { class: "muted small" }, c.note) : null,
      ...c.lines.map((l) => el("div", { class: "profile-line" },
        el("span", { class: "t" }, fmtWhen(l)),
        // An emote's text starts with the speaker's name already.
        el("span", { class: "m" }, l.speaker && l.kind !== "emote" ? el("span", { class: "who" }, l.speaker + ": ") : null, l.text)))));
  }
  if (a.more) out.append(el("p", { class: "muted small" }, "There are more lines than are shown here. Search with Everywhere for the rest."));
}

// showProfileChat closes the profile and shows the friend's chat: picks
// the row when another is picked, or goes back from a line opened from
// the profile.
function showProfileChat() {
  const row = state.profileRow;
  $("profile").close();
  if (!row) return;
  // From the Calendar, Search opens with the chat beside the Friends list.
  if (calendarOn()) leaveCalendar();
  if (!samePick(row) || state.everywhere) { setPick(row); return; }
  state.fromProfile = null;
  if (!state.searched) openConv(); else renderRight();
}

// showFromProfile closes the profile and shows a line in the reading pane
// (asking first while notes are not saved).
function showFromProfile(line) {
  leaveProfile(() => showLineFromProfile(line));
}

async function showLineFromProfile(line) {
  $("profile").close();
  if (calendarOn()) leaveCalendar();
  state.fromProfile = line;
  state.sel = -1;
  if (state.searched) renderResults();
  await openLine(line);
  // In a narrow window the pane is under the list, out of sight: this is
  // not a click on a result, so the page goes to it.
  if ($("pane").getBoundingClientRect().top > innerHeight * 0.6) $("pane").scrollIntoView({ block: "start" });
}

function wireProfile() {
  $("conv-profile").addEventListener("click", () => openProfile());
  $("profile-close").addEventListener("click", () => leaveProfile(() => $("profile").close()));
  $("profile-chat").addEventListener("click", () => leaveProfile(showProfileChat));
  // Esc closes the page too, but asks first while notes are not saved.
  $("profile").addEventListener("cancel", (e) => {
    if (!mineDirty()) return;
    e.preventDefault();
    leaveProfile(() => $("profile").close());
  });
  wireMine();
  for (const id of ["profile-left-btn", "profile-why-btn"]) $(id).addEventListener("click", () => foldProfile($(id)));
  $("profile-ask").addEventListener("submit", (e) => { e.preventDefault(); askProfile(""); });
  for (const b of document.querySelectorAll("#profile [data-ask]")) b.addEventListener("click", () => askProfile(b.dataset.ask));
  $("profile").addEventListener("close", () => {
    state.profileRow = null; state.mine = null; state.profileAnswer = null; profileSeq++;
    // A rezday typed or changed on the profile shows on the Calendar and
    // the banner straight away.
    if (calendarOn()) loadCalendar();
    if (!$("rezbanner").hidden) loadRezBanner();
  });
  $("p-back").addEventListener("click", () => {
    state.fromProfile = null;
    if (state.pick && !state.searched) openConv(); else renderRight();
  });
}

// ---------- the friend's picture and "Your notes" (v0.15.0) ----------

// The picture (the camera button) and the dashed "Your notes" card are the
// user's own. A picture is saved as soon as it is chosen or removed; the
// notes only when Save is pressed (never by themselves), and leaving the
// page with changes not saved asks first. Each save is an entry in the
// Change History, with Undo, kept in the archive (profiles.json and the
// pictures folder) and so in backups. What the user typed always wins over
// what Keepsake found in the logs. The limits match the app's: more is
// refused with a plain message, never cut.

const NOTE_FIELD = 200, NOTES_MAX = 4000, TAGS_MAX = 12;
let mineSeq = 0;
const chars = (s) => Array.from(s || "").length;

// picURL is where the page gets a kept picture.
const picURL = (name) => "/api/profile/picture/" + encodeURIComponent(name);

// showProfilePic shows a picture in the header's round slot, or the first
// letter when there is none.
function showProfilePic(name) {
  const img = $("profile-pic");
  img.hidden = !name;
  if (name) img.src = picURL(name); else img.removeAttribute("src");
  $("profile-initial").hidden = !!name;
}

// resetMine empties the card while a profile loads.
function resetMine(row) {
  state.mine = null;
  $("profile-mine-h").textContent = "Your notes about " + (row.firstName || rowTitle(row));
  for (const id of ["pm-rezday", "pm-met", "pm-notes", "pm-tag"]) $(id).value = "";
  $("pm-tags").replaceChildren();
  $("profile-joined").replaceChildren();
  $("profile-chips").replaceChildren();
  for (const id of ["profile-mine-msg", "profile-mine-warn"]) $(id).hidden = true;
  $("pm-state").textContent = "";
  $("pm-rezday-hint").textContent = "";
  $("pm-notes-count").textContent = "";
  mineEnabled(false);
}

function mineEnabled(on) {
  for (const id of ["pm-rezday", "pm-met", "pm-notes", "pm-tag", "pm-tag-add", "pm-save", "pm-cancel"]) $(id).disabled = !on;
  $("profile-cam").disabled = !on;
}

// renderMine fills the card, the header's chips and the picture from a
// profile.
function renderMine(v) {
  const m = v.mine;
  // Empty fields are left out of what the app sends.
  for (const n of [m.notes, ...m.joined.map((j) => j.notes)]) n.tags = n.tags || [];
  state.mine = { key: v.key, who: firstOf(v), data: m, tags: [...m.notes.tags] };
  $("profile-mine-h").textContent = "Your notes about " + firstOf(v);
  $("pm-rezday").value = m.notes.rezday || "";
  $("pm-met").value = m.notes.met || "";
  $("pm-notes").value = m.notes.notes || "";
  $("pm-tag").value = "";
  renderTags();
  noteHints();
  $("profile-mine-warn").hidden = !m.warn;
  $("profile-mine-warn").textContent = m.warn || "";
  mineEnabled(!m.locked);
  showProfilePic(m.shown || "");
  $("profile-cam").setAttribute("aria-label", m.picture ? "Profile picture: change or remove" : "Profile picture: choose one");
  $("profile-pic").alt = m.shown ? (m.shownFrom ? "Picture saved for " + m.shownFrom : "Picture of " + v.name) : "";
  renderChips();
  renderJoined(m.joined);
  if (state.profileAnswer) renderAnswer(state.profileAnswer);
}

// renderChips shows the saved rezday and tags under the name, the row's
// own first, then those of rows joined into it.
function renderChips() {
  const m = state.mine.data;
  const rez = m.notes.rezday || (m.joined.find((j) => j.notes.rezday) || { notes: {} }).notes.rezday;
  const tags = [];
  for (const t of [...m.notes.tags, ...m.joined.flatMap((j) => j.notes.tags || [])]) {
    if (!tags.some((x) => x.toLowerCase() === t.toLowerCase())) tags.push(t);
  }
  const chips = [];
  if (rez) chips.push(el("span", { class: "pf-tag" }, "rezday: " + rez));
  for (const t of tags) chips.push(el("span", { class: "pf-tag" }, t));
  if (!m.locked) chips.push(el("button", { type: "button", class: "ghost pf-chip pf-chip-add", onclick: () => { $("pm-tag").scrollIntoView({ block: "center" }); $("pm-tag").focus(); } }, "+ Add tag"));
  $("profile-chips").replaceChildren(...chips);
}

// renderTags draws the card's tags, each with a button to take it off.
function renderTags() {
  const list = $("pm-tags");
  const locked = state.mine && state.mine.data.locked;
  list.replaceChildren(...state.mine.tags.map((t, i) => el("li", { class: "pf-tag" }, t,
    locked ? null : el("button", { type: "button", class: "pf-tag-x", "aria-label": "Remove the tag " + t, onclick: () => { state.mine.tags.splice(i, 1); renderTags(); mineChanged(); $("pm-tag").focus(); } }, "×"))));
  list.hidden = !state.mine.tags.length;
}

const JOIN_WORDS = {
  merged: "you merged it into this row",
  answered: "you said Yes on a “Same chat?” card",
  rule: "one of your rules joined it",
  copy: "Keepsake joined it as a copy from another computer",
  names: "Keepsake joined it as the same friend's other name",
  same: "Keepsake joined it as the same name written another way",
};

// renderJoined shows the pictures and notes saved for rows that are now
// part of this one. They are never mixed into this row's own: each shows
// under its own name, and goes back with it if the rows are parted.
function renderJoined(joined) {
  const box = $("profile-joined");
  box.replaceChildren(...joined.map((j) => {
    const n = j.notes || {};
    const facts = [["Rezday", n.rezday], ["How we met", n.met], ["Notes", n.notes]].filter(([, x]) => x);
    return el("div", { class: "pf-joined" },
      j.picture ? el("img", { class: "pf-joined-pic", src: picURL(j.picture), alt: "Picture saved for " + j.name }) : null,
      el("div", { class: "grow" },
        el("div", { class: "pf-flabel" }, j.how === "computer" ? "Your notes from “" + j.where + "”" : "Also saved for “" + j.name + "”" + (j.where ? " on “" + j.where + "”" : "")),
        el("p", { class: "pf-hint" }, j.how === "computer" ? "You wrote these on your other computer. Both notes are kept: to change these, open Keepsake there." : "It is in this row because " + (JOIN_WORDS[j.how] || "it is one of this row's names") +
          ". These are kept as they were saved for “" + j.name + "”: they show here while the two are one row, and stay with it if you unmerge it or split it off."),
        facts.length ? el("dl", { class: "pf-joined-facts" }, ...facts.map(([k, x]) => el("div", {}, el("dt", {}, k), el("dd", {}, x)))) : null,
        (n.tags || []).length ? el("div", { class: "pf-chips" }, ...n.tags.map((t) => el("span", { class: "pf-tag" }, t))) : null));
  }));
}

// formNotes is what the card holds now.
function formNotes() {
  return { rezday: $("pm-rezday").value.trim(), met: $("pm-met").value.trim(), notes: $("pm-notes").value.replace(/\r\n/g, "\n").trim(), tags: [...state.mine.tags] };
}

// mineDirty reports changes not saved yet, a tag typed but not added
// included.
function mineDirty() {
  if (!state.mine || !$("profile").open || state.mine.data.locked) return false;
  const a = formNotes(), b = state.mine.data.notes;
  return a.rezday !== (b.rezday || "") || a.met !== (b.met || "") || a.notes !== (b.notes || "") ||
    a.tags.join("\n") !== b.tags.join("\n") || $("pm-tag").value.trim() !== "";
}

function mineChanged() {
  $("pm-state").textContent = mineDirty() ? "Not saved yet" : "";
  $("profile-mine-msg").hidden = true;
  noteHints();
}

// noteHints says under a field what it is: a rezday typed by the user, or
// filled from the logs; and how long the notes are near the limit.
function noteHints() {
  const saved = state.mine ? state.mine.data.notes.rezday || "" : "";
  const now = $("pm-rezday").value.trim();
  $("pm-rezday-hint").textContent = !now ? "" : state.mine && state.mine.filled === now && now !== saved ? "Filled in from the logs. Press Save to keep it." : "Typed by you, so it wins over the logs.";
  const n = chars($("pm-notes").value.trim());
  const c = $("pm-notes-count");
  c.textContent = n > NOTES_MAX * 0.85 ? num(n) + " of " + num(NOTES_MAX) + " characters" + (n > NOTES_MAX ? ": too long to save. Take some out; nothing is cut by itself." : "") : "";
  c.classList.toggle("over", n > NOTES_MAX);
}

// mineMessage shows why something was not saved, next to the buttons.
function mineMessage(text) {
  const m = $("profile-mine-msg");
  m.textContent = text;
  m.hidden = !text;
}

// addTag adds the tag typed in the box.
function addTag() {
  const box = $("pm-tag");
  const t = box.value.trim().split(/\s+/).join(" ");
  if (!t) { box.focus(); return; }
  if (chars(t) > NOTE_FIELD) { mineMessage("That tag is " + num(chars(t)) + " characters, and at most " + num(NOTE_FIELD) + " fit. It is still in the box."); return; }
  if (state.mine.tags.some((x) => x.toLowerCase() === t.toLowerCase())) { mineMessage("That tag is already there."); return; }
  if (state.mine.tags.length >= TAGS_MAX) { mineMessage("A friend can have at most " + TAGS_MAX + " tags. Remove one first."); return; }
  state.mine.tags.push(t);
  box.value = "";
  renderTags();
  mineChanged();
  box.focus();
}

// checkNotes refuses, in plain words, what the app would refuse.
function checkNotes(n) {
  const long = (what, len, max) => what + " is too long: " + num(len) + " characters, and at most " + num(max) + " fit. Nothing was saved, and your text is still in the box.";
  if (chars(n.rezday) > NOTE_FIELD) return long("The rezday", chars(n.rezday), NOTE_FIELD);
  if (chars(n.met) > NOTE_FIELD) return long("“How we met”", chars(n.met), NOTE_FIELD);
  if (chars(n.notes) > NOTES_MAX) return long("The notes", chars(n.notes), NOTES_MAX);
  if ($("pm-tag").value.trim()) return "A tag is typed but not added yet. Press + Add tag, or empty the tag box, then Save.";
  return "";
}

async function saveMine(e) {
  e.preventDefault();
  if (!state.mine) return;
  const n = formNotes();
  const why = checkNotes(n);
  if (why) { mineMessage(why); return; }
  $("pm-save").disabled = true;
  try {
    await api("/api/profile/notes", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ key: state.mine.key, notes: n }) });
  } catch (err) {
    $("pm-save").disabled = false;
    mineMessage(err.message);
    return;
  }
  state.mine.filled = "";
  await afterMine();
  $("pm-state").textContent = "Saved. Undo is in Change History.";
}

// cancelMine puts the card back as it was saved.
function cancelMine() {
  if (!state.mine) return;
  const n = state.mine.data.notes;
  $("pm-rezday").value = n.rezday || "";
  $("pm-met").value = n.met || "";
  $("pm-notes").value = n.notes || "";
  $("pm-tag").value = "";
  state.mine.tags = [...n.tags];
  state.mine.filled = "";
  renderTags();
  mineChanged();
}

// leaveProfile runs go, asking first while the notes have changes not
// saved; leaving without saving puts the card back as it was saved.
function leaveProfile(go) {
  if (!mineDirty()) { go(); return; }
  const d = $("leave");
  d.returnValue = "";
  d.onclose = () => { if (d.returnValue === "go") { cancelMine(); go(); } else $("pm-save").focus(); };
  d.showModal();
}

// afterMine redraws everything a picture or notes change shows in: the
// card, the header, the list row, the chat header and Change History.
async function afterMine() {
  const row = state.profileRow;
  if (row && $("profile").open) {
    const seq = ++mineSeq;
    try {
      const res = await api("/api/profile", { key: row.key, avatar: state.avatar });
      if (seq === mineSeq && state.profileRow === row) renderMine(res.profile);
    } catch (e) { mineMessage(e.message); }
  }
  await loadPeople(true);
  if ($("inbox").open) loadInbox();
}

// mineAct is Remove picture, or Undo or Redo from Change History.
async function mineAct(body) {
  try {
    await api("/api/profile/mine", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  } catch (e) {
    showNotice("That did not work", e.message);
    return false;
  }
  await afterMine();
  return true;
}

// pickPicture sends the chosen file to Keepsake, which keeps a small
// copy; the file itself is not changed.
async function pickPicture() {
  const input = $("profile-file");
  const f = input.files && input.files[0];
  input.value = "";
  if (!f || !state.mine) return;
  if (f.size > 15 * 1024 * 1024) { showNotice("That picture was not saved", "That picture is too big (more than 15 MB). Choose a smaller one: Keepsake only keeps a small copy anyway."); return; }
  $("pm-state").textContent = "Saving the picture…";
  try {
    await api("/api/profile/picture", { key: state.mine.key }, { method: "POST", headers: { "Content-Type": "application/octet-stream" }, body: f });
  } catch (e) {
    $("pm-state").textContent = "";
    showNotice("That picture was not saved", e.message);
    return;
  }
  await afterMine();
  $("pm-state").textContent = mineDirty() ? "Picture saved. Your notes are not saved yet." : "Picture saved. Undo is in Change History.";
}

// camMenu offers Choose and Remove when the friend has a picture of
// their own; otherwise the camera opens the file picker straight away.
function camMenu() {
  if (!state.mine || state.mine.data.locked) return;
  if (!state.mine.data.picture) { $("profile-file").click(); return; }
  openMenu([{ label: "Profile picture" },
    { text: "Choose another picture…", tip: MENU_TIPS.picture, run: () => $("profile-file").click() },
    { text: "Remove picture", tip: MENU_TIPS.noPicture, run: () => mineAct({ action: "removepicture", key: state.mine.key }) }], $("profile-cam"));
}

// useRezday is what a possible rezday card offers: "Use this", which
// fills the Rezday box (saved only by Save), or, once the user has a
// rezday of their own, that rezday, which wins.
function useRezday(c) {
  if (!(c.rezdays || []).length || !state.mine) return [];
  const own = state.mine.data.notes.rezday;
  if (own) return [el("span", { class: "pf-yours-line" }, "Yours: " + own)];
  if (state.mine.data.locked) return [];
  return c.rezdays.map((d) => el("button", { type: "button", class: "link", onclick: () => {
    $("pm-rezday").value = d;
    state.mine.filled = d;
    mineChanged();
    $("pm-rezday").scrollIntoView({ block: "center" });
    $("pm-rezday").focus();
  } }, c.rezdays.length > 1 ? "Use " + d : "Use this"));
}

function wireMine() {
  $("profile-cam").addEventListener("click", camMenu);
  $("profile-file").addEventListener("change", pickPicture);
  $("profile-mine").addEventListener("submit", saveMine);
  $("pm-cancel").addEventListener("click", cancelMine);
  $("pm-tag-add").addEventListener("click", addTag);
  $("pm-tag").addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); addTag(); } });
  for (const id of ["pm-rezday", "pm-met", "pm-notes", "pm-tag"]) $(id).addEventListener("input", mineChanged);
  $("leave-go").addEventListener("click", () => $("leave").close("go"));
  $("leave-stay").addEventListener("click", () => $("leave").close("stay"));
  window.addEventListener("beforeunload", (e) => { if (mineDirty()) { e.preventDefault(); e.returnValue = ""; } });
}

// ---------- conversation view ----------

// The picked chat is shown chat style, newest at the bottom. It is loaded
// a month at a time (at most a few hundred lines per request): scrolling
// to the top loads older lines, and after Jump to date, scrolling to the
// bottom loads newer ones.

const CONV_PAGE = 300;
let convSeq = 0;

async function openConv() {
  const seq = ++convSeq;
  state.conv = { lines: [], older: false, newer: false, loading: true, seq };
  renderRight();
  renderConvHead();
  $("conv-body").replaceChildren();
  $("conv-top").textContent = "Loading…";
  $("conv-bottom").textContent = "";
  loadMonths(seq);
  await convFetch({}, "replace", seq);
}

// convParams are the parameters of every conversation request.
const convParams = (extra) => ({ ...pickParams(), avatar: state.avatar, n: CONV_PAGE, ...extra });

// convFetch loads one piece and puts it in place: "replace" (newest, or a
// jumped-to month), "older" above, or "newer" below.
async function convFetch(params, how, seq) {
  const c = state.conv;
  if (!c || c.seq !== seq) return;
  c.loading = true;
  let page;
  try { page = await api("/api/conversation", convParams(params)); } catch (e) {
    if (state.conv === c) { c.loading = false; $("conv-top").textContent = e.message; }
    return;
  }
  if (state.conv !== c || c.seq !== seq) return; // another chat was picked meanwhile
  c.loading = false;
  const box = $("conv-lines");
  const lines = page.lines || [];
  if (how === "replace") {
    c.lines = lines; c.older = page.older; c.newer = page.newer;
  } else if (how === "older") {
    c.lines = lines.concat(c.lines); c.older = page.older;
  } else {
    c.lines = c.lines.concat(lines); c.newer = page.newer;
    if (lines.length && !page.newer) loadMonths(seq); // the newest message may bring a new name
  }
  const keepFromBottom = box.scrollHeight - box.scrollTop;
  renderConv();
  if (how === "replace") box.scrollTop = params.month ? 0 : box.scrollHeight;
  else if (how === "older") box.scrollTop = box.scrollHeight - keepFromBottom; // nothing jumps under the reader
  // A short month may not fill the panel: keep loading until it scrolls.
  if (how !== "newer" && c.older && box.scrollHeight <= box.clientHeight + 40) convLoad("older");
}

function convLoad(dir) {
  const c = state.conv;
  if (!c || c.loading || !c.lines.length) return;
  if (dir === "older" && !c.older) return;
  if (dir === "newer" && !c.newer) return;
  const edge = dir === "older" ? c.lines[0] : c.lines[c.lines.length - 1];
  convFetch({ from: edge.id, dir }, dir, c.seq);
}

function convScrolled() {
  const box = $("conv-lines");
  if (box.scrollTop < 200) convLoad("older");
  if (box.scrollHeight - box.scrollTop - box.clientHeight < 200) convLoad("newer");
}

// convNewLines shows new lines in an open conversation when the reader is
// at the bottom; otherwise they appear on the next visit to the bottom.
function convNewLines() {
  const c = state.conv;
  if (!c || !state.pick || c.loading) return;
  const box = $("conv-lines");
  if (box.scrollHeight - box.scrollTop - box.clientHeight < 40 && !c.newer) {
    c.newer = true;
    convLoad("newer");
  } else {
    c.newer = true;
  }
}

async function loadMonths(seq) {
  try {
    const r = await api("/api/conversation/months", { ...pickParams(), avatar: state.avatar });
    if (state.conv && state.conv.seq === seq) { state.months = r.months || []; renderConvHead(); }
  } catch (e) { /* the head just leaves out the date range */ }
}

function fmtMonth(m) {
  if (m === "0000-00") return "Date unknown";
  return fmtDay(m);
}

// friendTitle writes a friend's chat title as the names on the messages
// (v0.99.8): the display name of their newest message, as in the list, then
// the account smaller in brackets, on one line whatever is in it. Under it,
// for a name in other letters, is how to type it (v1.2.9). A row with no
// display name has its title alone.
function friendTitle(p) {
  const h = $("conv-name"), on = !!p.display;
  showPlain("conv", p);
  h.classList.toggle("conv-friend", on);
  if (!on) { h.textContent = rowTitle(p); return; }
  h.replaceChildren(el("bdi", { class: "conv-display" }, p.display), " ", accountOf(p) ? el("span", { class: "conv-user" }, "(" + p.user + ")") : "");
}

// renderConvHead writes the conversation's title and where it is from.
function renderConvHead() {
  const p = state.pick;
  if (!p) return;
  friendTitle(p);
  $("conv-circle").replaceChildren(p.picture ? el("img", { src: picURL(p.picture), alt: "" }) : circleLetter(p));
  $("conv-circle").className = "circle big them" + (p.picture ? " pic" : "");
  const avs = state.avatar ? [state.avatar] : p.avatars || [];
  const kind = { friends: "Your chat", conferences: "Conference", groups: "Group chat", nearby: "Nearby chat", hidden: "Hidden chat" }[p.place] || "Your chat";
  const on = state.avatar ? "on " + avLabel(state.avatar) : avs.length > 1 ? (avs.length === 2 ? "both of your avatars" : avs.length + " of your avatars") : "on " + avLabel(avs[0] || "");
  const bits = [kind + ", " + on];
  const dated = state.months.filter((m) => m.month !== "0000-00");
  if (dated.length) {
    const last = fmtShortDay(p.last);
    bits.push(fmtMonth(dated[0].month) + " to " + (last === "Today" ? "today" : last));
  }
  if ((p.raw || []).length > 1 || p.place !== "nearby" && (p.raw || [p.name])[0] !== rowName(p)) bits.push("log names: " + p.raw.join(", "));
  $("conv-meta").textContent = bits.join(" · ");
  $("conv-jump").disabled = state.months.length < 2;
  $("conv-aka").hidden = p.place !== "friends";
  $("conv-profile").hidden = p.place !== "friends";
}

// dividerText names a day for the date dividers.
function dividerText(day) {
  if (!day) return "Date unknown";
  const now = new Date();
  const iso = (d) => d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0") + "-" + String(d.getDate()).padStart(2, "0");
  if (day === iso(now)) return "Today";
  if (day === iso(new Date(now.getTime() - 86400000))) return "Yesterday";
  return fmtDay(day) || day;
}

// renderConv draws the loaded lines: a date divider for each day, and one
// heading for a run of lines by the same person close together.
function renderConv() {
  const c = state.conv;
  const p = state.pick;
  const body = $("conv-body");
  const tags = !state.avatar && p && (p.avatars || []).length > 1; // avatar tags only for All avatars
  const sources = p && (p.raw || []).length > 1; // a row of several logs: each line says which
  const frag = document.createDocumentFragment();
  let lastDay = null, group = null, prev = null;
  c.lines.forEach((l, i) => {
    if (l.day !== lastDay) {
      frag.append(el("div", { class: "divider" }, el("span", {}, dividerText(l.day))));
      lastDay = l.day;
      group = null;
    }
    // "You" for the avatar's own name, as before, and (own, v1.2.3) for a
    // name its folder does not show, such as an Aurora account's; mine
    // (v0.24.1) is any of the user's avatars. Both are from the server.
    const me = l.kind === "message" && (l.speaker === selfName(l.avatar) || !!l.own);
    const mine = l.kind !== "system" && (me || !!l.mine);
    const sameRun = group && prev && prev.speaker === l.speaker && prev.avatar === l.avatar && prev.chat === l.chat && l.kind !== "system" &&
      prev.kind !== "system" && minutesApart(prev, l) <= 5;
    if (!sameRun) {
      const who = l.kind === "system" ? "" : me ? "You" : l.speaker || "";
      group = el("div", { class: "msg-main" },
        el("div", { class: "msg-head" },
          who ? nameTag("b", "msg-who" + (me ? " self" : "") + (mine ? " mine" : ""), l, who, mine && !me) : null,
          el("span", { class: "msg-time" }, fmtTime(l.time) || (l.dateSource === "inferred" ? "time unknown" : "")),
          tags ? el("span", { class: "av-tag" }, avLabel(l.avatar)) : null,
          sources ? el("span", { class: "av-tag" }, l.chat) : null));
      const letter = [...(who || "·").normalize("NFKD")][0].toUpperCase();
      frag.append(el("div", { class: "msg" + (me ? " self" : "") + (mine ? " mine" : "") },
        el("span", { class: "circle " + (me ? "self" : "them"), "aria-hidden": "true" }, letter), group));
    }
    const last = i === c.lines.length - 1 && !c.newer;
    group.append(el("div", { class: "msg-line" + (l.kind === "system" ? " system" : "") + (last ? " last" : "") },
      el("span", { class: "msg-text" }, l.text),
      ...whoButtons(l),
      el("button", {
        type: "button", class: "link open-log",
        onclick: () => openRaw({ avatar: l.avatar, file: l.file }, l),
      }, "Open original log · " + l.file + " · line " + num(l.line))));
    prev = l;
  });
  body.replaceChildren(frag);
  $("conv-top").textContent = c.older ? "Scroll up for older lines" : c.lines.length ? "Start of your saved chat" : "No lines saved for this chat yet.";
  $("conv-bottom").textContent = c.newer ? "Scroll down for newer lines" : "";
}

function minutesApart(a, b) {
  if (a.day !== b.day) return Infinity;
  const m = (t) => { const x = /^(\d{2}):(\d{2})/.exec(t || ""); return x ? +x[1] * 60 + +x[2] : NaN; };
  const d = Math.abs(m(b.time) - m(a.time));
  return isNaN(d) ? Infinity : d;
}

// openMonths lists the chat's months, newest first, for Jump to date.
function openMonths() {
  const list = $("months-list");
  list.replaceChildren();
  for (const m of [...state.months].reverse()) {
    list.append(el("li", {}, el("button", {
      type: "button", onclick: () => { $("months").close(); jumpTo(m.month); },
    }, el("span", {}, fmtMonth(m.month)), el("span", { class: "muted small" }, num(m.lines) + (m.lines === 1 ? " line" : " lines")))));
  }
  $("months").showModal();
}

function jumpTo(month) {
  const c = state.conv;
  if (!c) return;
  const seq = ++convSeq;
  c.seq = seq;
  convFetch({ month }, "replace", seq);
}

// ---------- views ----------

// ---------- Export (v0.17.0) ----------

// One window for three ways in. Each way in gives the choices of what to
// save it offers; the window asks the app how many lines that is, then
// Save… asks where to put the file (v0.18.0, see saveAs) and the file
// comes from /api/export straight into it. Nothing is written anywhere
// else.

const EXPORT_LIMIT_WORDS = "100,000";

// ----- Save where (v0.18.0) -----

// The browser's Save picker (showSaveFilePicker) asks for a place and a
// name, starting in the folder used last (the "id" makes the browser
// remember it; the first time it starts in Documents), and the reply is
// streamed into the chosen file. Where the picker is missing or refused,
// the old download is used instead. Keepsake never learns the folder; the
// page only sees the file's name, and nothing about it is logged.
const SAVE_TYPES = {
  md: { description: "Markdown", accept: { "text/markdown": [".md"] } },
  csv: { description: "Spreadsheet (CSV)", accept: { "text/csv": [".csv"] } },
  html: { description: "Web page", accept: { "text/html": [".html"] } },
  txt: { description: "Text", accept: { "text/plain": [".txt"] } },
};

// saveAs saves url's reply as name. It answers { saved: name },
// { cancelled: true } (nothing written), or { fallback: true } when there
// is no picker to ask with, and throws if the file could not be written.
// It must be called straight from a click: the picker needs one.
async function saveAs(url, name, kind) {
  if (MAC_WINDOW) return saveInWindow(url);
  if (typeof window.showSaveFilePicker !== "function") return { fallback: true };
  let handle;
  try {
    handle = await window.showSaveFilePicker({ id: "keepsake-save", startIn: "documents", suggestedName: name, types: [SAVE_TYPES[kind] || SAVE_TYPES.txt] });
  } catch (e) {
    if (e.name === "AbortError") return { cancelled: true };
    return { fallback: true }; // for example not allowed in this window
  }
  let out;
  try {
    out = await handle.createWritable();
    const res = await fetch(url);
    if (!res.ok) {
      let msg = "";
      try { msg = (await res.json()).error; } catch { /* not JSON */ }
      throw new Error(msg || "Something went wrong (" + res.status + ").");
    }
    await res.body.pipeTo(out); // closes the file when the last line is in
  } catch (e) {
    // Nothing half-written is kept: the unfinished copy is thrown away.
    if (out) { try { await out.abort(); } catch { /* already closed */ } }
    if (handle.remove) { try { await handle.remove(); } catch { /* not there */ } }
    throw e;
  }
  return { saved: handle.name };
}

// saveInWindow saves from Keepsake's own window on a Mac (v1.1.0), whose web
// view has no Save picker of its own: the window shows the Mac's, writes the
// file and calls keepsakeSaved with the same answers saveAs gives, or
// { error: words }. The name comes with the file (the server's suggestion).
let saveWaiting = null;
window.keepsakeSaved = (r) => {
  const w = saveWaiting;
  saveWaiting = null;
  if (!w) return;
  if (r.error) w.reject(new Error(r.error)); else w.resolve(r);
};
function saveInWindow(url) {
  if (saveWaiting) saveWaiting.resolve({ cancelled: true });
  return new Promise((resolve, reject) => {
    saveWaiting = { resolve, reject };
    download(url);
  });
}

// download is the old way, for when there is no Save picker: the browser
// or Keepsake's window decides where the file goes.
function download(url) {
  const a = el("a", { href: url, download: "" });
  document.body.append(a);
  a.click();
  a.remove();
}

// rawSaveName mirrors the app's name for "Save a copy as .txt": the log
// file's own name, made safe, ending in .txt.
function rawSaveName(file) {
  let n = String(file).split(/[\\/]/).pop().replace(/[\u0000-\u001f/\\:*?"<>|]/g, "_");
  if (!/\.txt$/i.test(n)) n += ".txt";
  return n;
}

// saveRaw is "Save a copy as .txt" with the Save picker.
async function saveRaw(e) {
  if (!MAC_WINDOW && typeof window.showSaveFilePicker !== "function") return; // the link downloads as before
  e.preventDefault();
  const main = state.sources[0];
  if (!main) return;
  saveRawCopy($("saveraw").getAttribute("href"), main.file, $("saveraw-msg"));
}

// saveRawWindow is the raw window's "Save a copy as .txt" button (v0.18.1,
// was a link): the same Save picker, or the old download without one.
function saveRawWindow() {
  if (!rawShown) return;
  saveRawCopy(rawShown.url, rawShown.file, $("raw-save-msg"));
}

async function saveRawCopy(url, file, msg) {
  msg.hidden = true;
  try {
    const r = await saveAs(url, rawSaveName(file), "txt");
    if (r.fallback) { download(url); return; }
    if (r.saved) { msg.textContent = "Saved as " + r.saved + "."; msg.hidden = false; }
  } catch (err) {
    msg.textContent = "Couldn't save the copy: " + err.message;
    msg.hidden = false;
  }
}

let exportDoor = null;
let exportFile = ""; // the name the app gives the file, from the count
let exportSeq = 0;
let exportTimer = 0;

// openExport opens the window for one way in: { title, what, scopes },
// each scope { id, label, params(), context, range, narrow }. Travel's
// door (v0.19.0) also gives endpoint (its own address), unit ("trip") and
// noSource (no log file to name).
function openExport(door) {
  exportDoor = door;
  $("export-title").textContent = door.title;
  $("export-what").textContent = door.what || "";
  $("export-what").hidden = !door.what;
  const box = $("export-scopes");
  box.replaceChildren();
  door.scopes.forEach((sc, i) => {
    const input = el("input", { type: "radio", name: "export-scope", value: sc.id, onchange: exportChanged });
    input.checked = i === 0;
    box.append(el("label", { class: "check" }, input, " " + sc.label));
  });
  $("export-from").value = $("export-to").value = "";
  $("export-source").closest("label").hidden = !!door.noSource;
  exportChanged();
  $("export").showModal();
}

function exportScope() {
  const on = $("export-scopes").querySelector("input:checked");
  return exportDoor.scopes.find((sc) => on && sc.id === on.value) || exportDoor.scopes[0];
}

const exportRadio = (name) => (document.querySelector('input[name="' + name + '"]:checked') || {}).value;

// exportParams is the address's query for the choices in the window.
function exportParams(extra) {
  const sc = exportScope();
  const p = { ...sc.params(), format: exportRadio("export-format") || "md", names: exportRadio("export-names") || "full",
    source: $("export-source").checked ? "1" : "0", ...extra };
  // A printable page in the look on screen now, or plain (v0.18.0).
  if (p.format === "html") p.look = exportRadio("export-look") === "plain" ? "plain" : document.documentElement.dataset.look || "plum";
  if (sc.context) p.context = $("export-context").value;
  if (sc.range) {
    if ($("export-from").value) p.since = $("export-from").value;
    if ($("export-to").value) p.until = $("export-to").value;
  }
  return p;
}

// exportChanged shows the choices that apply and asks again for the size.
function exportChanged() {
  const sc = exportScope();
  $("export-scope-box").hidden = exportDoor.scopes.length < 2;
  $("export-context-row").hidden = !sc.context;
  $("export-range").hidden = !sc.range;
  const format = exportRadio("export-format");
  $("export-look-box").hidden = format !== "html";
  $("export-csv-hint").hidden = format !== "csv";
  $("export-initials-hint").hidden = exportRadio("export-names") !== "initials";
  $("export-saved").hidden = true;
  $("export-cancel").textContent = "Cancel";
  exportFile = "";
  $("export-over").hidden = true;
  $("export-save").disabled = true;
  $("export-size").textContent = "Counting " + exportUnit() + "s…";
  clearTimeout(exportTimer);
  exportTimer = setTimeout(exportCount, 150);
}

const exportUnit = () => (exportDoor && exportDoor.unit) || "line";
const exportURL = () => (exportDoor && exportDoor.endpoint) || "/api/export";

async function exportCount() {
  const seq = ++exportSeq;
  let c;
  try { c = await api(exportURL(), { ...exportParams(), count: "1" }); } catch (e) {
    if (seq !== exportSeq) return;
    $("export-size").textContent = "Can't export this: " + e.message;
    return;
  }
  if (seq !== exportSeq) return;
  exportFile = c.file || "";
  if (c.over) {
    $("export-size").textContent = "More than " + EXPORT_LIMIT_WORDS + " lines";
    $("export-over-text").textContent = "That is more than " + EXPORT_LIMIT_WORDS + " lines, too many for one file. Export the newest " +
      EXPORT_LIMIT_WORDS + " lines, or " + (exportScope().narrow || "narrow it down") + ".";
    $("export-newest").textContent = "Export the newest " + EXPORT_LIMIT_WORDS;
    $("export-over").hidden = false;
    return;
  }
  if (!c.lines) {
    $("export-size").textContent = "Nothing to export: no " + exportUnit() + "s.";
    return;
  }
  $("export-size").textContent = (exportUnit() === "line" ? "About " : "") + plural(c.lines, exportUnit()) + (c.matches > 1 ? ", " + num(c.matches) + " matches" : "");
  $("export-save").disabled = false;
}

// exportSave asks where to save the file and saves it there. The window
// stays open to say it is saved; Cancel in the picker saves nothing and
// says nothing.
async function exportSave(newest) {
  const params = exportParams(newest ? { newest: "1" } : {});
  const url = exportURL() + "?" + new URLSearchParams(params);
  const done = $("export-saved");
  const btns = [$("export-save"), $("export-newest")];
  const was = btns.map((b) => b.disabled);
  btns.forEach((b) => { b.disabled = true; });
  done.hidden = true;
  done.classList.remove("note");
  let r;
  try {
    r = await saveAs(url, exportFile || "Keepsake export." + params.format, params.format);
  } catch (e) {
    done.textContent = "Couldn't save the file: " + e.message;
    done.classList.add("note");
    done.hidden = false;
    btns.forEach((b, i) => { b.disabled = was[i]; });
    return;
  }
  btns.forEach((b, i) => { b.disabled = was[i]; });
  if (r.fallback) { download(url); $("export").close(); return; }
  if (r.cancelled) return;
  done.textContent = "Saved as " + r.saved + ".";
  done.hidden = false;
  $("export-cancel").textContent = "Close";
  $("export-cancel").focus();
}

// The three ways in.

function exportFromLine() {
  const a = state.anchor;
  if (!a) return;
  openExport({
    title: "Export part of this chat",
    what: a.chat + " · " + fmtWhen(a),
    scopes: [
      { id: "around", label: "Around this line", context: true, params: () => ({ scope: "around", id: a.id }), narrow: "choose fewer lines around it" },
      { id: "day", label: "This whole day", params: () => ({ scope: "day", id: a.id }), narrow: "export around this line instead" },
      { id: "conversation", label: "This whole conversation", range: true, params: () => ({ scope: "conversation", id: a.id }), narrow: "pick From and To dates" },
    ],
  });
}

function exportResults() {
  if (!state.query) return;
  const q = state.query;
  openExport({
    title: "Export results",
    what: (q.q ? "Search: " + q.q : "Every line the filters pick") + (state.total != null ? " · " + plural(state.total, "match", "matches") : ""),
    scopes: [{ id: "results", label: "All results of this search", context: true, params: () => ({ ...q, scope: "results" }), narrow: "narrow the search" }],
  });
}

function exportChat() {
  const pk = state.pick;
  if (!pk) return;
  openExport({
    title: "Export this chat",
    what: rowTitle(pk) + (state.avatar ? "" : " · all my avatars"),
    scopes: [{ id: "conversation", label: "The whole chat", range: true, narrow: "pick From and To dates",
      params: () => ({ scope: "conversation", ...pickParams(), avatar: state.avatar, name: rowName(pk) }) }],
  });
}

function wireExport() {
  $("export-line").addEventListener("click", exportFromLine);
  $("conv-export").addEventListener("click", exportChat);
  $("export-cancel").addEventListener("click", () => $("export").close());
  $("export-save").addEventListener("click", () => exportSave(false));
  $("export-newest").addEventListener("click", () => exportSave(true));
  for (const id of ["export-context", "export-from", "export-to"]) $(id).addEventListener("change", exportChanged);
  for (const name of ["export-format", "export-names", "export-look"]) {
    for (const r of document.querySelectorAll('input[name="' + name + '"]')) r.addEventListener("change", exportChanged);
  }
  $("export-source").addEventListener("change", exportChanged);
  $("saveraw").addEventListener("click", saveRaw);
  $("export-help-link").addEventListener("click", () => {
    // Closing the window puts focus back where it was; the Help box's
    // summary takes it once Settings is on screen, so the keyboard ends
    // there (v0.23.4).
    $("export").close();
    whenSettingsShown(() => openSectionFor("export-help", { focus: true }));
  });
}

// ---------- the Calendar and the rezday banner (v0.16.0) ----------

// The Calendar page shows one month: the rezdays the user typed in their
// friends' notes (Yours), the anniversaries of the first day they talked
// (Anniversary*) and the dates Keepsake guessed from chat (Guess ?), each
// drawn differently so colour is never the only sign. It only reads:
// nothing is saved. A name opens that friend's profile.

const CAL_KINDS = {
  yours: { cls: "k-yours", word: "Yours", mark: "", what: "rezday you typed" },
  anniversary: { cls: "k-anniv", word: "Anniversary*", mark: "*", what: "anniversary of the first day you talked, from your chat logs" },
  guess: { cls: "k-guess", word: "Guess ?", mark: "?", what: "guess from chat, not a real date" },
};
const CAL_DAY_CHIPS = 2; // chips a day shows before "+N more"
const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
let calSeq = 0;

// localDay is this computer's date, "YYYY-MM-DD".
function localDay(d) {
  d = d || new Date();
  return d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0") + "-" + String(d.getDate()).padStart(2, "0");
}

// calShort is "Dec 3", or "3 Dec" where this computer writes the day
// first (v0.23.0: it was always month first).
function calShort(day) {
  const [y, m, d] = day.split("-");
  return new Date(Date.UTC(+y, m - 1, +d)).toLocaleDateString(REGION.locale, { month: "short", day: "numeric", timeZone: "UTC" });
}

// openCalendar goes to the Calendar page (#calendar), on the month of
// today unless one is given. showView draws it.
function openCalendar(year, month) {
  if (year) state.calMonth = { year, month };
  if (location.hash !== "#calendar") location.hash = "#calendar"; else loadCalendar();
}

// leaveCalendar goes back to Search on the Friends tab, so a chat opened
// from the Calendar shows beside the Friends list. The Calendar stays in
// the history, so Back returns to it.
function leaveCalendar() {
  location.hash = "#search";
  showView();
  if (state.panel !== "friends") showPanel("friends");
}

function calGo(delta) {
  let { year, month } = state.calMonth;
  month += delta;
  if (month < 1) { month = 12; year--; }
  if (month > 12) { month = 1; year++; }
  state.calMonth = { year, month };
  loadCalendar();
}

function calToday() {
  const n = new Date();
  state.calMonth = { year: n.getFullYear(), month: n.getMonth() + 1 };
  loadCalendar();
}

// CAL_LOADING_MS: a month that takes longer than this to arrive gets the
// loading line. The first open on a big archive looks through the chats
// for dates (seconds); later opens take milliseconds and show no line.
const CAL_LOADING_MS = 250;

async function loadCalendar() {
  if (!state.calMonth) { const n = new Date(); state.calMonth = { year: n.getFullYear(), month: n.getMonth() + 1 }; }
  const { year, month } = state.calMonth;
  const seq = ++calSeq;
  $("cal-month").textContent = MONTHS[month - 1] + " " + year;
  const want = year + "-" + month + "\n" + state.avatar;
  if (state.cal && state.calFor !== want) { state.cal = null; renderCalendar(); }
  $("cal-msg").hidden = true;
  const slow = setTimeout(() => { if (seq === calSeq) $("cal-loading").hidden = false; }, CAL_LOADING_MS);
  let res;
  try { res = await api("/api/calendar", { avatar: state.avatar, year, month }); } catch (e) {
    clearTimeout(slow);
    if (seq !== calSeq) return;
    $("cal-loading").hidden = true;
    $("cal-msg").replaceChildren(el("span", {}, "Couldn't open the Calendar: " + e.message),
      el("button", { type: "button", class: "ghost pill small-btn", onclick: () => loadCalendar() }, "Try again"));
    $("cal-msg").hidden = false;
    return;
  }
  clearTimeout(slow);
  if (seq !== calSeq) return;
  $("cal-loading").hidden = true;
  $("cal-msg").hidden = true;
  state.cal = res.calendar;
  state.calFor = want;
  renderCalendar();
}

// calPerson is the row to open a profile for.
function calPerson(key) {
  const c = state.cal || state.rezBanner;
  return (c && c.people && c.people[key]) || null;
}

function openCalProfile(key) {
  const p = calPerson(key);
  if (!p) return;
  if ($("cal-day").open) $("cal-day").close();
  openProfile(p);
}

// calChip is one entry as a chip: the friend's picture or first letter,
// their name and the kind's mark. Pressing it opens their profile.
function calChip(e) {
  const k = CAL_KINDS[e.kind];
  const p = calPerson(e.key);
  const dot = p && p.picture
    ? el("img", { class: "chip-dot", src: picURL(p.picture), alt: "" })
    : el("span", { class: "chip-dot", "aria-hidden": "true" }, (Array.from(e.name.trim())[0] || "?").toUpperCase());
  return el("button", {
    type: "button", class: "chip-cal " + k.cls,
    "aria-label": e.name + (e.feb29 ? " (Feb 29)" : "") + ": " + k.what + ". Open profile",
    onclick: (ev) => { ev.stopPropagation(); openCalProfile(e.key); },
  }, dot, el("span", { class: "chip-name" }, e.name + (e.feb29 ? " (Feb 29)" : "")), k.mark ? el("span", { class: "chip-mark", "aria-hidden": "true" }, k.mark) : null);
}

// calDetail is the small print of an entry in a list: years, the reading
// used, the other reading of a guess, Feb 29.
function calDetail(e) {
  const bits = [];
  if (e.feb29) bits.push("Feb 29, shown on Feb 28");
  if (e.kind === "yours" && e.years) bits.push(plural(e.years, "year"));
  if (e.kind === "yours" && e.readAs) bits.push("read as " + e.readAs);
  if (e.kind === "anniversary") bits.push(plural(e.years, "year"));
  if (e.kind === "guess" && e.or) bits.push("or " + e.or);
  return bits.join(" · ");
}

function renderCalendar() {
  const c = state.cal;
  const { year, month } = state.calMonth;
  $("cal-month").textContent = MONTHS[month - 1] + " " + year;
  const grid = $("cal-grid");
  grid.replaceChildren();
  const head = el("div", { class: "cal-row cal-wk", role: "row" });
  for (const d of ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"]) head.append(el("div", { class: "cal-wd", role: "columnheader" }, d));
  grid.append(head);
  const byDay = {};
  for (const e of (c && c.entries) || []) (byDay[e.date] = byDay[e.date] || []).push(e);
  const today = (c && c.today) || localDay();
  const first = new Date(Date.UTC(year, month - 1, 1));
  const start = new Date(first);
  start.setUTCDate(1 - first.getUTCDay()); // Sunday first
  const days = new Date(Date.UTC(year, month, 0)).getUTCDate();
  const weeks = Math.ceil((first.getUTCDay() + days) / 7);
  for (let w = 0; w < weeks; w++) {
    const row = el("div", { class: "cal-row", role: "row" });
    for (let i = 0; i < 7; i++) {
      const d = new Date(start);
      d.setUTCDate(start.getUTCDate() + w * 7 + i);
      const day = d.toISOString().slice(0, 10);
      const inMonth = d.getUTCMonth() === month - 1;
      const es = inMonth ? byDay[day] || [] : [];
      const cell = el("div", { class: "cal-day" + (inMonth ? "" : " out") + (day === today ? " today" : ""), role: "gridcell" });
      const label = d.toLocaleDateString(REGION.locale, { month: "long", day: "numeric", timeZone: "UTC" }) + (day === today ? ", today" : "") +
        (es.length ? ": " + plural(es.length, "date") : "");
      if (es.length) {
        cell.classList.add("has");
        cell.addEventListener("click", () => openCalDay(day, es));
        cell.append(el("button", { type: "button", class: "cal-num", "aria-label": label + ". Show the list", onclick: (ev) => { ev.stopPropagation(); openCalDay(day, es); } }, String(d.getUTCDate())));
      } else {
        cell.append(el("span", { class: "cal-num", "aria-label": label }, String(d.getUTCDate())));
      }
      const shown = es.length > CAL_DAY_CHIPS ? 1 : es.length;
      for (const e of es.slice(0, shown)) cell.append(calChip(e));
      if (es.length > shown) {
        cell.append(el("button", { type: "button", class: "cal-more link", "aria-label": (es.length - shown) + " more. Show the list", onclick: (ev) => { ev.stopPropagation(); openCalDay(day, es); } },
          "+" + (es.length - shown), el("span", { class: "cal-more-words" }, " more")));
      }
      row.append(cell);
    }
    grid.append(row);
  }
  renderCalSide(c);
}

function renderCalSide(c) {
  const up = $("cal-up");
  up.replaceChildren();
  if (!c) {
    up.append(el("p", { class: "muted small" }, "Looking…"));
  } else if (!c.friends) {
    up.append(el("p", { class: "muted small" }, "No friends yet. Friends are the people you have sent instant messages to; once Keepsake has their chats, their dates show here."));
  } else if (!c.entries.length) {
    up.append(el("p", { class: "muted small" }, "Nobody has a date this month."));
  } else {
    for (const e of c.entries) {
      const detail = calDetail(e);
      up.append(el("div", { class: "cal-up-row" },
        el("span", { class: "cal-up-date" }, calShort(e.date)),
        el("span", { class: "cal-up-who" },
          el("button", { type: "button", class: "link cal-up-name", onclick: () => openCalProfile(e.key) }, e.name),
          detail ? el("span", { class: "cal-up-detail muted small" }, detail) : null),
        el("span", { class: "cal-up-kind " + CAL_KINDS[e.kind].cls }, CAL_KINDS[e.kind].word)));
    }
  }
  const bad = $("cal-bad");
  bad.replaceChildren();
  if (c && !c.unread.length) bad.append(el("p", { class: "muted small cal-none" }, "Every rezday typed in a profile could be read."));
  for (const u of (c && c.unread) || []) {
    bad.append(el("div", { class: "cal-bad-row" },
      el("button", { type: "button", class: "link", onclick: () => openCalProfile(u.key) }, u.name),
      el("span", { class: "muted" }, " · “" + u.text + "”")));
  }
}

// openCalDay lists every entry of one day.
function openCalDay(day, es) {
  const d = new Date(day + "T12:00:00Z");
  $("cal-day-title").textContent = d.toLocaleDateString(REGION.locale, { weekday: "long", month: "long", day: "numeric", timeZone: "UTC" });
  const list = $("cal-day-list");
  list.replaceChildren();
  for (const e of es) {
    const detail = calDetail(e);
    list.append(el("li", {}, calChip(e),
      el("span", { class: "cal-day-kind" }, CAL_KINDS[e.kind].word + (detail ? " · " + detail : ""))));
  }
  $("cal-day").showModal();
}

// ----- the banner -----

async function loadRezBanner() {
  let b;
  try { b = await api("/api/calendar/banner"); } catch { return; }
  state.rezBanner = b;
  const box = $("rezbanner");
  box.hidden = !b.show;
  if (!b.show) return;
  const names = $("rez-names");
  names.replaceChildren();
  b.rezdays.forEach((r, i) => {
    if (i) names.append(" · ");
    names.append(el("button", { type: "button", class: "link", onclick: () => openCalProfile(r.key) }, r.name), ", " + r.when);
  });
  $("rez-head").textContent = b.rezdays.length ? "Rezdays this week:" : "This week:";
  const a = b.anniversaries;
  const anniv = $("rez-anniv");
  anniv.replaceChildren();
  if (a) {
    anniv.append((b.rezdays.length ? " · " : "") + plural(a, "anniversary", "anniversaries") + "*");
    anniv.setAttribute("data-tip", "* Based on chat logs available, could be off.");
  }
}

async function rezNotToday() {
  $("rezbanner").hidden = true;
  try {
    await api("/api/calendar/banner", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action: "nottoday" }) });
  } catch { /* hidden for now either way; it may show again next start */ }
}

function wireCalendar() {
  $("cal-prev").addEventListener("click", () => calGo(-1));
  $("cal-next").addEventListener("click", () => calGo(1));
  $("cal-today").addEventListener("click", calToday);
  $("cal-day-close").addEventListener("click", () => $("cal-day").close());
  $("rez-open").addEventListener("click", () => { const n = new Date(); openCalendar(n.getFullYear(), n.getMonth() + 1); });
  $("rez-later").addEventListener("click", rezNotToday);
}
window.loadRezBanner = loadRezBanner;

// The page has three views, Search, Calendar and Settings (the top bar's
// order), picked by the address's "#" (#search, #calendar, #settings), so
// the browser's Back button works between them. Settings can name a tab
// ("#settings/storage") and, since v0.23.3, a section on it, which opens
// by itself ("#settings/storage/backup"); "#firestorm" is the Firestorm
// help on the Chats tab, which the nearby-chat warning links to.
function showView() {
  const [view, tab, section] = location.hash.slice(1).split("/");
  const help = view === "firestorm";
  const settings = view === "settings" || help;
  const calendar = view === "calendar";
  const travel = view === "travel";
  const wasCalendar = calendarOn();
  const wasTravel = !$("view-travel").hidden;
  const wasSettings = !$("view-settings").hidden;
  const now = settings ? "settings" : calendar ? "calendar" : travel ? "travel" : "search";
  $("view-search").hidden = settings || calendar || travel;
  $("view-calendar").hidden = !calendar;
  $("view-travel").hidden = !travel;
  $("view-settings").hidden = !settings;
  // Every view opens at its top (v0.99.3), never where the last one was
  // scrolled to; a section named in the address is gone to further down.
  if (state.view !== now) { state.view = now; window.scrollTo({ top: 0 }); }
  if (calendar && !wasCalendar) loadCalendar();
  if (travel && !wasTravel && window.openTravel) openTravel();
  for (const [id, on] of [["nav-search", !settings && !calendar && !travel], ["nav-calendar", calendar], ["nav-travel", travel], ["nav-settings", settings]]) {
    $(id).classList.toggle("active", on);
    if (on) $(id).setAttribute("aria-current", "page"); else $(id).removeAttribute("aria-current");
  }
  // Coming into Settings from another view starts the Danger zone folded
  // again (v0.23.3), before a section named in the address is opened.
  if (settings && !wasSettings && window.settingsEntered) settingsEntered();
  if (settings && window.showSettingsTab) showSettingsTab(tab || null, help, section || null);
  if (settings && window.loadSettings) loadSettings();
  if (settings) loadComputers();
}

// ---------- wiring ----------

function wire() {
  $("search-form").addEventListener("submit", (e) => { e.preventDefault(); searchOrClear(true); });
  for (const id of ["ftype", "fsince", "funtil", "fhide"]) $(id).addEventListener("change", () => searchOrClear(false));
  for (const id of ["fperson", "fregex"]) $(id).addEventListener("keydown", (e) => { if (e.key === "Enter") searchOrClear(true); });
  // Clearing the search box (typing it empty, or its own clear button)
  // takes the Results tab away and goes back to the list.
  // With Everywhere on, it goes back to everything Everywhere finds.
  for (const id of ["q", "fregex"]) $(id).addEventListener("input", () => {
    if (!state.searched) return;
    if (!hasSearch()) clearSearch();
    else if (state.pick && state.everywhere && !$(id).value.trim()) searchOrClear(false);
  });
  $("tab-friends").addEventListener("click", () => showPanel("friends"));
  $("tab-conferences").addEventListener("click", () => showPanel("conferences"));
  $("tab-groups").addEventListener("click", () => showPanel("groups"));
  $("tab-system").addEventListener("click", () => showPanel("system"));
  $("tab-nearby").addEventListener("click", () => showPanel("nearby"));
  wireFind();
  wireCalendar();
  wireExport();
  $("hidden-back").addEventListener("click", () => showPanel(state.lastTab || "friends"));
  $("tabs-menu").addEventListener("click", () => openTabsMenu($("tabs-menu")));
  wireSorting();
  $("tab-results").addEventListener("click", () => showPanel("results"));
  $("people").addEventListener("keydown", listKeys);
  $("with-clear").addEventListener("click", () => setPick(null));
  $("scope-our").addEventListener("click", () => setEverywhere(false));
  $("scope-every").addEventListener("click", () => setEverywhere(true));
  $("conv-lines").addEventListener("scroll", convScrolled, { passive: true });
  $("conv-jump").addEventListener("click", openMonths);
  $("months-close").addEventListener("click", () => $("months").close());
  for (const b of document.querySelectorAll("[data-insert]")) b.addEventListener("click", () => insertAtCursor(b.dataset.insert));
  $("more").addEventListener("click", () => runSearch(true));
  $("cancel").addEventListener("click", () => { cancelSearch(); $("summary").textContent = "Search cancelled."; });
  $("update").addEventListener("click", () => startUpdate());
  // The read problems' window (v0.23.6): Look again is Check for new chats.
  $("check-warn-see").addEventListener("click", () => openUnread(state.warnUnread || []));
  $("unread-again").addEventListener("click", () => { $("unread").close(); startUpdate(); });
  $("unread-close").addEventListener("click", () => $("unread").close());
  $("quit").addEventListener("click", quitApp);
  $("closing-skip").addEventListener("click", skipParcel);
  $("closing").addEventListener("cancel", (e) => e.preventDefault()); // Escape does not skip by accident
  $("run-warn-hide").addEventListener("click", () => hideForNow("runfrom", "run-warn"));
  $("copied-ok").addEventListener("click", () => hideForNow("firstcopy", "copied"));
  // The menu's word for the page already open goes back to its top.
  for (const a of document.querySelectorAll(".nav a")) a.addEventListener("click", () => { if (location.hash === a.getAttribute("href")) window.scrollTo({ top: 0 }); });
  $("prev").addEventListener("click", () => step(-1));
  $("next").addEventListener("click", () => step(1));
  $("earlier").addEventListener("click", () => loadMore(true));
  $("later").addEventListener("click", () => loadMore(false));
  $("ctx").addEventListener("change", () => { if (state.anchor) openLine(state.anchor); });
  $("wholeday").addEventListener("click", wholeDay);
  $("wholeconv").addEventListener("click", wholeConversation);
  $("openraw").addEventListener("click", openRaw);
  $("reveal").addEventListener("click", reveal);
  $("raw-close").addEventListener("click", () => $("raw").close());
  $("raw-save").addEventListener("click", saveRawWindow);
}

applyWords();
wire();
wireBell();
wireFilters();
wireTips();
window.addEventListener("hashchange", showView);
// The page decides where a view starts (its top), not the browser's memory
// of an earlier visit (v0.99.3).
if ("scrollRestoration" in history) history.scrollRestoration = "manual";
showView();
renderPanels();
Promise.all([loadPage(), refreshStatus()]).then(([, st]) => {
  if (st) state.indexLines = st.stats.lines;
  // The first-run guide (v0.21.1) on a fresh install, or with -welcome.
  // welcome.js may not have run yet (the page's scripts load one after
  // another): then it opens the guide itself when it does.
  if (st && st.welcome) { if (window.openWelcome) openWelcome(false); else window.welcomeWanted = true; }
  // The bell pulses once if something is new, after the Same chat?
  // check has had a moment to answer.
  setTimeout(pulseBell, 1500);
  loadPeople();
  loadRezBanner();
  if (st && st.running) poll();
  watchStatus();
});
