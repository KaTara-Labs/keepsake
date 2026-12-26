// travel.js: the Travel page (v0.19.0, #travel).
//
// Where the avatars arrived by teleport, read by the app from Firestorm's
// own teleport_history.txt (only ever read) and Keepsake's copy of it,
// travel.json. Trips shows the list, newest first, 100 at a time, one
// line per trip in day groups (Today, Yesterday, the five days before,
// then months) under a Pinned group; a line opens to show the rest. Stats
// counts them. Edit saves the user's own name, notes, tags, people and
// pictures for a trip; every save is in Change History and can be undone.
// Like the rest of the page it builds everything with el() and svg(): no
// HTML is ever parsed from text, and nothing is fetched from anywhere but
// Keepsake itself.

const TR_PAGE = 100;
const TRIP_PICTURES = 2;
const TRIP_PEOPLE = 20;
const tr = {
  trips: [], total: 0, all: 0, regions: {}, view: null, seq: 0,
  show: "trips", statsSeq: 0, edit: null, suggest: null, startedAt: 0,
  // The list's state while the page is used, never kept: the group
  // being filled (cur), groups the user folded or opened (groupOpen, by
  // key), the trip lines opened (opened, kept only across a reload after
  // a save), "Show all pinned" and a counter for element ids.
  cur: null, groupOpen: {}, opened: new Set(), pinnedAll: false, ids: 0, refocus: "",
};

// pinnedOn is the "Pinned places" button: only pinned trips are listed.
const pinnedOn = () => $("tr-pinned").getAttribute("aria-pressed") === "true";

const travelOn = () => !$("view-travel").hidden;

// trParams are the Trips list's filters, as the app reads them.
function trParams(extra) {
  const p = {
    avatar: state.avatar, q: $("tr-q").value.trim(), since: $("tr-since").value, until: $("tr-until").value,
    hidden: $("tr-hidden").value, pinned: pinnedOn() ? "1" : "", pinnedAll: tr.pinnedAll ? "1" : "", ...extra,
  };
  for (const k of Object.keys(p)) if (p[k] === "" || p[k] == null) delete p[k];
  return p;
}

const trFiltered = () => !!($("tr-q").value.trim() || $("tr-since").value || $("tr-until").value || pinnedOn() || $("tr-hidden").value === "only");

// place is "Parcel, Region", or whichever of the two is known.
function tripPlace(t) {
  if (t.parcel && t.region) return t.parcel + ", " + t.region;
  return t.region || t.parcel || "Place unknown";
}

// tripTitle is the trip as a heading: the user's own name for it first.
const tripTitle = (t) => t.details && t.details.name ? t.details.name : tripPlace(t);

// stayText is an approximate stay in words, as the export writes it.
function stayText(sec) {
  if (sec == null || sec < 0) return "";
  const m = Math.floor((sec + 30) / 60);
  if (m < 1) return "about a moment";
  if (m < 60) return "about " + m + " min";
  if (m < 48 * 60) {
    const h = Math.floor(m / 60), mm = m % 60;
    return "about " + h + " h" + (mm ? " " + mm + " min" : "");
  }
  return "about " + Math.floor(m / (24 * 60)) + " days";
}

const posText = (p) => p ? p.join(", ") : "";

// fromText is where the hop started, in words, or "".
function fromText(f) {
  if (!f || !f.region) return "";
  return f.region + (f.hasPos ? " (" + posText(f.pos) + ")" : "");
}

// ---------- the Trips list ----------

// loadTravel loads the first page again (more: the next page). keep loads
// as many trips as are shown now, so a save keeps the place in the list.
async function loadTravel(more, keep) {
  const seq = ++tr.seq;
  if (!more && !keep) {
    // New filters: the groups start as the rule says again.
    tr.groupOpen = {};
    tr.opened.clear();
    tr.pinnedAll = false;
  }
  if (keep) tr.refocus = (document.activeElement && document.activeElement.dataset && document.activeElement.dataset.focus) || "";
  const offset = more ? tr.trips.length : 0;
  const limit = keep ? Math.min(500, Math.max(TR_PAGE, tr.trips.length)) : TR_PAGE;
  const slow = setTimeout(() => { if (seq === tr.seq) $("tr-loading").hidden = false; }, 250);
  let r;
  try {
    r = await api("/api/travel", trParams({ offset, limit }));
  } catch (e) {
    if (seq !== tr.seq) return;
    clearTimeout(slow);
    $("tr-loading").hidden = true;
    trMessage(e.message);
    return;
  } finally {
    clearTimeout(slow);
  }
  if (seq !== tr.seq) return;
  $("tr-loading").hidden = true;
  trMessage("");
  const v = r.travel;
  tr.view = v;
  tr.total = v.total;
  tr.all = v.all;
  if (more) tr.trips.push(...v.trips); else tr.trips = v.trips;
  Object.assign(tr.regions, v.regions || {});
  travelNotices(v);
  renderTrips(more ? v.trips : null);
}

function trMessage(text) {
  $("tr-msg").textContent = text;
  $("tr-msg").hidden = !text;
}

// travelNotices puts Travel's notices in the bell: the teleport file not
// found, and travel.json damaged or locked.
function travelNotices(v) {
  if (v.notice) {
    setNotice("travel", { id: "travel-" + (v.folder && v.folder.exists ? "file" : "folder"), text: v.notice, warm: false,
      actions: [{ label: "Open Settings", href: "#settings/chats/firestorm", primary: true }] });
  } else if (v.warn) {
    setNotice("travel", { id: "travel-warn", text: "Travel: " + v.warn, warm: true, actions: [{ label: "Open Travel", href: "#travel" }] });
  } else {
    setNotice("travel", null);
  }
}

// countWords says how many trips are listed, and since when.
function countWords(v) {
  if (!v.all) return "";
  const parts = [];
  parts.push(v.total === v.all ? plural(v.total, "trip") : plural(v.total, "trip") + " of " + num(v.all));
  if (v.since) parts.push("history starts " + fmtDay(v.since));
  if (v.hidden && $("tr-hidden").value === "") parts.push(plural(v.hidden, "hidden trip") + " left out");
  if (v.bad) parts.push(plural(v.bad, "line") + " of Firestorm's list could not be read");
  return parts.join(" · ");
}

// renderTrips draws the list again, or adds the page just loaded. The
// app gives every trip its day group and every group's count over all
// the trips the filters keep, so a header counts right before its later
// pages are loaded.
function renderTrips(added) {
  const v = tr.view;
  const list = $("tr-list");
  $("tr-count").textContent = countWords(v);
  $("tr-export").hidden = !v.total;
  if (!added) {
    list.replaceChildren();
    tr.cur = null;
    if (v.pinned && v.pinned.length) list.append(pinnedGroup(v));
  }
  const groups = {};
  for (const g of v.groups || []) groups[g.key] = g;
  const rows = added || tr.trips;
  for (const t of rows) {
    if (!tr.cur || tr.cur.key !== t.group) {
      tr.cur = dayGroup(groups[t.group] || { key: t.group || t.day, kind: "day", day: t.day, count: 0, open: true }, v);
      list.append(tr.cur.box);
    }
    tr.cur.rows.append(tripRow(t, tr.cur.dated, "d"));
  }
  if (!tr.trips.length) list.append(el("p", { class: "tr-empty" }, emptyWords(v)));
  const left = v.total - tr.trips.length;
  $("tr-more").hidden = left <= 0;
  $("tr-more").textContent = left > 0 ? "Show " + num(Math.min(TR_PAGE, left)) + " more (" + num(left) + " left)" : "";
  if (!added && tr.refocus) {
    // The button pressed may be gone (a guess added or removed): then
    // the focus goes back to its trip's line.
    const b = list.querySelector('[data-focus="' + CSS.escape(tr.refocus) + '"]') ||
      (tr.refocusAlt ? list.querySelector('[data-focus="' + CSS.escape(tr.refocusAlt) + '"]') : null);
    if (b) b.focus({ preventScroll: true });
    tr.refocus = "";
  }
  if (!added) tr.refocusAlt = "";
}

// TRAVEL_AURORA is Travel's honest line for Aurora (v0.21.2), as Help says.
const TRAVEL_AURORA = "Chat search works for Aurora (Beta); the Travel tab for Aurora is not supported yet.";

// emptyWords says why there is nothing to list, honestly.
function emptyWords(v) {
  if (v.all && trFiltered()) return "No trip matches. Clear the search or change the dates.";
  if (v.all) return "Every trip here is hidden. Choose “Show them too” under Hidden trips to see them.";
  const found = (v.avatars || []).some((a) => a.found);
  // Aurora's accounts (v0.21.2): Travel doesn't read their teleports yet,
  // so a missing file is not a fault to report for them.
  const pick = (v.avatars || []).filter((a) => !state.avatar || a.name === state.avatar);
  if (!found && pick.length && pick.every((a) => a.account)) return TRAVEL_AURORA;
  if (!v.folder || !v.folder.path || !v.folder.exists) {
    return "Keepsake can't find Firestorm's own folder, so it has no trips to show. Choose it in Settings, Chats: “Firestorm's own folder (for Travel)”.";
  }
  if (!found) return "Firestorm's teleport list (teleport_history.txt) was not found for " + (state.avatar ? avLabel(state.avatar) : "any of your avatars") + ". It is written after the first teleport while logged in with Firestorm.";
  return "Firestorm's teleport list has no trips yet.";
}

// ---------- icons ----------

// The row's icons: small line drawings made here, in the text colour, so
// they follow every look. No icon font, no picture file.
const TR_ICONS = {
  chevron: ["M9 6l6 6-6 6"],
  edit: ["M4 20h4L19 9l-4-4L4 16v4z", "M14 6l4 4"],
  pin: ["M9 3h6l-1 7 4 4H6l4-4-1-7z", "M12 14v7"],
  chat: ["M4 5h16v11H10l-5 4v-4H4z"],
  link: ["M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1", "M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"],
  check: ["M5 12l5 5 9-10"],
  picture: ["M4 5h16v14H4z", "M4 16l5-5 4 4 3-3 4 4"],
  hidden: ["M3 12s3.5-6 9-6 9 6 9 6-3.5 6-9 6-9-6-9-6z", "M4 4l16 16"],
};

// icon draws one, hidden from screen readers: its button or mark says
// the words.
function icon(name, cls) {
  return svg("svg", { viewBox: "0 0 24 24", width: 18, height: 18, class: "tr-ico" + (cls ? " " + cls : ""), "aria-hidden": "true", focusable: "false" },
    ...TR_ICONS[name].map((d) => svg("path", { d })));
}

// ---------- groups ----------

// groupLabel is a day group's header: Today, Yesterday, "Thursday, Dec 3"
// or "November 2026" ("Earlier in December 2026" for this month).
function groupLabel(g, today) {
  if (g.kind === "today") return "Today";
  if (g.kind === "yesterday") return "Yesterday";
  if (g.kind === "month") {
    const m = /^(\d{4})-(\d{2})$/.exec(g.month || "");
    if (!m) return "Date unknown";
    const name = chartMonth(g.month);
    return today && today.slice(0, 7) === g.month ? "Earlier in " + name : name;
  }
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(g.day || "");
  if (!m) return "Date unknown";
  return new Date(Date.UTC(+m[1], m[2] - 1, +m[3]))
    .toLocaleDateString(REGION.locale, { weekday: "long", month: "short", day: "numeric", year: today && today.slice(0, 4) !== m[1] ? "numeric" : undefined, timeZone: "UTC" });
}

// groupBox is a folding group: a header button (with the count) and its
// list of trip lines. onToggle hears the new state.
function groupBox(cls, label, count, open, onToggle) {
  const id = "tr-g" + (++tr.ids);
  const rows = el("ul", { class: "tr-rows", id, hidden: open ? null : "" });
  const btn = el("button", { type: "button", class: "tr-group-btn", "aria-expanded": String(open), "aria-controls": id },
    icon("chevron", "tr-chev"), el("span", { class: "tr-group-name" }, label), el("span", { class: "tr-group-n" }, "(" + num(count) + ")"));
  btn.addEventListener("click", () => {
    const on = btn.getAttribute("aria-expanded") !== "true";
    btn.setAttribute("aria-expanded", String(on));
    rows.hidden = !on;
    onToggle(on);
  });
  const box = el("section", { class: "tr-group " + cls }, el("h3", { class: "tr-group-h" }, btn), rows);
  return { box, rows };
}

// dayGroup is one day's (or month's) group. Month groups' lines carry the
// date as well as the time.
function dayGroup(g, v) {
  const open = g.key in tr.groupOpen ? tr.groupOpen[g.key] : !!g.open;
  const { box, rows } = groupBox("tr-group-day", groupLabel(g, v.today), g.count, open, (on) => { tr.groupOpen[g.key] = on; });
  return { key: g.key, box, rows, dated: g.kind === "month" };
}

// pinnedGroup is the Pinned group at the top: the pinned trips the
// filters keep, newest first, 10 until "Show all pinned". Each of them is
// also in its own day. Folding it is remembered (Reset settings opens it).
function pinnedGroup(v) {
  const { box, rows } = groupBox("tr-group-pinned", "Pinned", v.pinnedTotal, !page.travelPinnedFolded, (on) => {
    page.travelPinnedFolded = !on;
    api("/api/page", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ travelPinnedFolded: !on }) })
      .catch(() => { /* only a convenience */ });
  });
  for (const t of v.pinned) rows.append(tripRow(t, true, "p"));
  if (v.pinned.length < v.pinnedTotal) {
    rows.append(el("li", { class: "tr-allpinned" }, el("button", { type: "button", class: "ghost pill small-btn", "data-focus": "allpinned",
      onclick: () => { tr.pinnedAll = true; loadTravel(false, true); } }, "Show all pinned (" + num(v.pinnedTotal) + ")")));
  }
  return box;
}

// ---------- one trip ----------

// shortDay is "Dec 3" (with the year when it is not this year's).
function shortDay(day) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day || "");
  if (!m) return "";
  const thisYear = tr.view && tr.view.today ? tr.view.today.slice(0, 4) : String(new Date().getFullYear());
  return new Date(Date.UTC(+m[1], m[2] - 1, +m[3]))
    .toLocaleDateString(REGION.locale, { month: "short", day: "numeric", year: m[1] === thisYear ? undefined : "numeric", timeZone: "UTC" });
}

// tripRow is one trip on one line: the time, the place, small marks, then
// icon buttons. The line (or its arrow) opens the rest below it. dated
// adds the date before the time (month groups and Pinned); where is "p"
// for the Pinned group and "d" for the dated list, so the same trip in
// both has its own ids.
function tripRow(t, dated, where) {
  const d = t.details || {};
  const rk = where + ":" + t.key;
  const detailId = "tr-r" + (++tr.ids);
  const detail = el("div", { class: "tr-detail", id: detailId, hidden: "" });
  const note = el("p", { class: "tr-note small", role: "status", hidden: "" });
  const title = tripTitle(t);

  const marks = [];
  const says = []; // what the row's marks mean, for its hint
  const mark = (name, words) => says.push(words + ".") && marks.push(el("span", { class: "tr-mark tr-mark-" + name }, icon(name), el("span", { class: "visually-hidden" }, ", " + words.toLowerCase())));
  if (t.pinned) mark("pin", "Pinned");
  if (t.pictures && t.pictures.length) mark("picture", t.pictures.length === 1 ? "Has a picture" : "Has " + t.pictures.length + " pictures");
  if (t.hidden) mark("hidden", "Hidden");

  const when = el("span", { class: "tr-when" },
    dated ? el("span", { class: "tr-date" }, shortDay(t.day)) : null,
    el("span", { class: "tr-time" }, fmtTime(t.time)));
  const opener = el("button", { type: "button", class: "tr-open", "aria-expanded": "false", "aria-controls": detailId, "data-focus": rk + ":open", "data-tip": says.length ? says.join("\n") : null },
    icon("chevron", "tr-chev"), when, el("span", { class: "tr-title" }, title), ...marks);

  const locked = tr.view && tr.view.locked;
  const iconBtn = (name, label, tip, run, extra) => el("button", {
    type: "button", class: "tr-icon", "aria-label": label, "data-tip": tip, "data-focus": rk + ":" + name, disabled: extra && extra.disabled ? "" : null,
    "aria-pressed": extra && extra.pressed != null ? String(extra.pressed) : null, onclick: run,
  }, icon(name, extra && extra.pressed ? "filled" : ""));
  const editWords = d.name || d.notes ? "Edit" : "Notes / Edit";
  const copyBtn = iconBtn("link", "Copy link", "Copy link: a map link for this place, copied as text. Nothing is opened.", (e) => copyTripLink(t, e.currentTarget, note), { disabled: !t.link });
  const icons = el("div", { class: "tr-icons" },
    iconBtn("edit", editWords, editWords + ": your name, notes, tags, people and pictures for this trip.", () => openTripEdit(t), { disabled: locked }),
    iconBtn("pin", t.pinned ? "Unpin" : "Pin", t.pinned ? "Unpin: take it out of Pinned at the top." : "Pin: keep it in Pinned at the top.", () => pinTrip(t), { disabled: locked, pressed: !!t.pinned }),
    iconBtn("chat", "Chats around then", "Chats around then: open the chat line saved nearest this time.", () => chatsAround(t, note)),
    copyBtn);

  const li = el("li", { class: "tr-row" + (t.hidden ? " is-hidden" : "") + (t.pinned ? " is-pinned" : "") },
    el("div", { class: "tr-line" }, opener, icons), note, detail);
  let filled = false;
  const toggle = (on) => {
    if (on && !filled) {
      detail.append(...tripDetail(t, rk));
      filled = true;
    }
    opener.setAttribute("aria-expanded", String(on));
    detail.hidden = !on;
    li.classList.toggle("is-open", on);
    if (on) tr.opened.add(rk); else tr.opened.delete(rk);
  };
  opener.addEventListener("click", () => toggle(opener.getAttribute("aria-expanded") !== "true"));
  // A click on the line's empty space opens it too; the buttons keep
  // their own clicks.
  li.querySelector(".tr-line").addEventListener("click", (e) => { if (e.target === e.currentTarget) opener.click(); });
  if (tr.opened.has(rk)) toggle(true);
  return li;
}

// tripDetail is what an opened line shows: what the old two-line row
// showed, built only when it is first opened.
function tripDetail(t, rk) {
  const d = t.details || {};
  const reg = tr.regions[t.region];
  const facts = [];
  facts.push(el("span", {}, "at " + posText(t.pos)));
  const stay = stayText(t.staySec);
  if (stay) facts.push(el("span", { "data-tip": "The time until the next arrival: a guess, because a logout or a failed teleport makes it wrong." }, "stayed " + stay));
  const from = fromText(t.from);
  if (from) facts.push(el("span", { "data-tip": t.from.how === "you" ? "Typed by you." : "Read from the nearby chat line “Teleport completed from…”." }, "from " + from));
  if (reg && reg.count > 1) {
    facts.push(el("span", { "data-tip": "Arrivals in this region among the trips of your avatars shown." },
      plural(reg.count, "visit") + " here, " + fmtRange(reg.first, reg.last)));
  } else if (reg) {
    facts.push(el("span", {}, "first visit here"));
  }
  if (!state.avatar && t.avatar) facts.push(el("span", {}, avLabel(t.avatar)));
  const out = [];
  if (d.name) out.push(el("p", { class: "tr-place" }, tripPlace(t)));
  out.push(el("p", { class: "tr-facts muted small" }, ...facts.flatMap((f, i) => i ? [el("span", { class: "tr-dot", "aria-hidden": "true" }, " · "), f] : [f])));
  if (d.notes) out.push(el("p", { class: "tr-notes" }, d.notes));
  if (d.tags && d.tags.length) out.push(el("ul", { class: "tr-tags", "aria-label": "Tags" }, ...d.tags.map((x) => el("li", { class: "tr-tag" }, x))));
  if (d.with && d.with.length) out.push(el("p", { class: "tr-with" }, "With " + d.with.join(", ")));
  out.push(...withGuesses(t, rk));
  const thumbs = (t.pictures || []).map((name, i) => el("button", { type: "button", class: "tr-thumb", "aria-label": "Show picture " + (i + 1) + " of " + tripTitle(t), onclick: () => showTripPicture(t, name, i) },
    el("img", { src: picURL(name), alt: "", loading: "lazy", decoding: "async" })));
  if (thumbs.length) out.push(el("div", { class: "tr-thumbs" }, ...thumbs));
  return out;
}

// ---------- "With" guesses (v0.19.1) ----------

// GUESS_LABEL marks everything Keepsake guessed, wherever it is shown.
const GUESS_LABEL = "guessing using logs";

// guessWords says how sure a guess is: "likely with" for an offer to this
// place or one the user sent just after arriving at a place they then
// stayed at (high), "may have joined" for another offer the user sent,
// "also nearby" for nearby chat; and the confidence.
function guessWords(g) {
  const kind = g.evidence && g.evidence[0] ? g.evidence[0].kind : "";
  const what = g.level === "low" ? "also nearby" : kind === "offer-out" && g.level !== "high" ? "may have joined" : "likely with";
  return what + " · " + ({ high: "high", medium: "medium", low: "low" }[g.level] || g.level);
}

// evidenceWords is one piece of evidence: its kind and time only, never
// what the line said.
function evidenceWords(e) {
  if (e.kind === "nearby") return plural(e.lines || 0, "line") + " in nearby chat during this stay";
  const when = fmtDay(e.day) + ", " + fmtTime(e.time);
  const m = Math.abs(e.min || 0);
  const gap = m < 1 ? "as you arrived" : (m < 60 ? m + " min" : Math.floor(m / 60) + " h" + (m % 60 ? " " + (m % 60) + " min" : "")) + ((e.min || 0) < 0 ? " before you arrived" : " after you arrived");
  if (e.kind === "offer-in") return "Teleport offer from them to this place: " + when + " (" + gap + ")";
  // Amendments 2: offered more than once, the stay after an early offer,
  // and when they wrote back (times only).
  let more = "";
  if (e.offers > 1) more += e.offers === 2 ? ", offered twice" : ", offered " + e.offers + " times";
  if (e.early) more += "; you stayed " + minWords(e.stayed || 0) + " more";
  if (e.wrote != null) more += "; they wrote to you " + (e.wrote < 1 ? "less than a minute" : minWords(e.wrote)) + " later";
  return "Teleport offer you sent them: " + when + " (" + gap + ")" + more;
}

// minWords is "3 min", "1 h", "1 h 5 min".
function minWords(m) {
  return m < 60 ? m + " min" : Math.floor(m / 60) + " h" + (m % 60 ? " " + (m % 60) + " min" : "");
}

// guessLabel is the small dashed "guessing using logs" mark.
const guessLabel = () => el("span", { class: "tr-guess-tag", "data-tip": "Worked out from your logs (teleport offers and nearby chat). An offer is a clue, not proof: the logs never say whether it was accepted." }, GUESS_LABEL);

// guessItem is one guessed person with Add, Remove and Why?. rk keeps
// the focus on the same button after the list is drawn again.
function guessItem(t, g, rk, opts) {
  const locked = tr.view && tr.view.locked;
  const evId = "tr-ev" + (++tr.ids);
  const ev = el("ul", { class: "tr-ev muted small", id: evId, hidden: "" }, ...(g.evidence || []).map((e) => el("li", {}, evidenceWords(e))));
  const why = el("button", { type: "button", class: "ghost pill small-btn tr-why", "aria-expanded": "false", "aria-controls": evId,
    "aria-label": "Why? The clues for " + g.name, "data-focus": rk + ":why:" + g.name }, "Why?");
  why.addEventListener("click", () => {
    const on = why.getAttribute("aria-expanded") !== "true";
    why.setAttribute("aria-expanded", String(on));
    ev.hidden = !on;
  });
  const btn = (label, aria, run, focus) => el("button", { type: "button", class: "ghost pill small-btn", "aria-label": aria, "data-tip": aria + ".", disabled: locked ? "" : null,
    "data-focus": rk + ":" + focus + ":" + g.name, onclick: run }, label);
  return el("li", { class: "tr-guess-item tr-guess-" + g.level },
    el("span", { class: "tr-guess-name" }, g.name),
    el("span", { class: "tr-guess-level muted small" }, guessWords(g)),
    el("span", { class: "tr-guess-acts" },
      btn("Add", "Add " + g.name + " to With", opts.add, "add"),
      btn("Remove", "Remove the guess " + g.name, opts.remove, "remove"),
      why),
    el("span", { class: "tr-guess-why muted small" }, g.why),
    ev);
}

// guessAct saves Add (with) or Remove (notwith) for one person at once;
// Undo is in Change History.
async function guessAct(action, t, name, rowRk) {
  tr.refocusAlt = rowRk + ":open";
  if (await trAct({ action, key: t.key, person: name })) loadTravel(false, true);
}

// withGuesses is the opened line's guesses: the offers' guesses, then
// "Also nearby" (folded, read only when opened), then Add person.
function withGuesses(t, rowRk) {
  const out = [];
  const rk = rowRk + ":g";
  const gs = t.guess || [];
  if (gs.length) {
    out.push(el("div", { class: "tr-guess", role: "group", "aria-label": "Maybe with, " + GUESS_LABEL },
      el("p", { class: "tr-guess-h" }, el("span", {}, "Maybe with "), guessLabel()),
      el("ul", { class: "tr-guess-list" }, ...gs.map((g) => guessItem(t, g, rk, {
        add: () => guessAct("with", t, g.name, rowRk), remove: () => guessAct("notwith", t, g.name, rowRk),
      })))));
  }
  const body = el("div", { class: "tr-nearby-body" }, el("p", { class: "muted small" }, "Reading nearby chat…"));
  const near = el("details", { class: "tr-nearby" },
    el("summary", {}, "Also nearby ", guessLabel()), body);
  let read = false;
  near.addEventListener("toggle", async () => {
    if (!near.open || read) return;
    read = true;
    let r;
    try { r = await api("/api/travel/nearby", { key: t.key }); } catch (e) {
      body.replaceChildren(el("p", { class: "note" }, e.message));
      read = false;
      return;
    }
    if (!r.chat) { body.replaceChildren(el("p", { class: "muted small" }, NEARBY_NONE)); return; }
    if (!r.nearby.length) { body.replaceChildren(el("p", { class: "muted small" }, "Nobody else spoke in nearby chat during this stay.")); return; }
    body.replaceChildren(
      el("p", { class: "muted small" }, "People who spoke in nearby chat while you were here. Keepsake never adds them to With by itself."),
      ...nearbyTiers(t, r.nearby, rk, rowRk),
      el("div", { class: "tr-guess-more" }, nearbyChatBtn(t, rk + ":nc-in")));
  });
  out.push(near);
  const locked = tr.view && tr.view.locked;
  out.push(el("div", { class: "tr-guess-more" },
    nearbyChatBtn(t, rk + ":nc"),
    el("button", { type: "button", class: "ghost pill small-btn", disabled: locked ? "" : null, "data-focus": rk + ":addperson",
      "data-tip": "Write down who was with you. It opens this trip's notes; nothing is kept until you press Save.",
      onclick: () => { openTripEdit(t); $("te-person").focus(); } }, "Add person…")));
  return out;
}

// ---------- "Who was really with me?" (v0.24.0) ----------

// The three groups of "Also nearby", in this order; each person is in
// one only. The app sorts them in (see travel/nearby.go): a private chat
// (IM) with the trip's avatar from 2 hours before the arrival to 2 hours
// after the stay, one at another time, or none (or a name it could not
// match for certain). The third group is folded, and never left out:
// sometimes the companion is a stranger.
const NEARBY_TIERS = Object.freeze({
  talked: "Talked to you around then",
  known: "You have chatted with them before",
  others: (n) => n === 1 ? "1 other who spoke nearby" : num(n) + " others who spoke nearby",
});

// The window's marks for a line's speaker, and the no-chat sentence (the
// same as the fold's).
const NEARBY_MARKS = Object.freeze({ you: "you", talked: "private chat with you around then", known: "you have chatted before" });
const NEARBY_NONE = "No nearby chat was saved for this stay.";

// nearbyWhy is a person's reason in plain words: how close the private
// chat was, or the day of the last one, written the user's way.
function nearbyWhy(g) {
  if (g.tier === "known") return "You have private chats with them" + (g.lastIM ? " (last: " + fmtDay(g.lastIM) + ")" : "");
  if (g.tier === "talked") {
    const m = g.gap || 0;
    return "Private chat with you " + (m === 0 ? "during your stay" : minWords(Math.abs(m)) + (m < 0 ? " before you arrived" : " after you left"));
  }
  return g.why;
}

// nearbyTiers draws the groups: a heading and a list for each of the
// first two, and the third as a fold of its own, closed.
function nearbyTiers(t, list, rk, rowRk) {
  const item = (g) => {
    const li = guessItem(t, { ...g, why: nearbyWhy(g) }, rk + ":n", {
      add: () => guessAct("with", t, g.name, rowRk), remove: () => guessAct("notwith", t, g.name, rowRk),
    });
    return li;
  };
  const out = [];
  for (const tier of ["talked", "known"]) {
    const gs = list.filter((g) => g.tier === tier);
    if (!gs.length) continue;
    const id = "tr-tier" + (++tr.ids);
    out.push(el("p", { class: "tr-tier-h", id }, NEARBY_TIERS[tier]),
      el("ul", { class: "tr-guess-list", "aria-labelledby": id }, ...gs.map(item)));
  }
  const others = list.filter((g) => g.tier !== "talked" && g.tier !== "known");
  if (others.length) {
    out.push(el("details", { class: "tr-nearby tr-others" },
      el("summary", {}, NEARBY_TIERS.others(others.length)),
      el("ul", { class: "tr-guess-list" }, ...others.map(item))));
  }
  return out;
}

// nearbyChatBtn is "Show nearby chat" for one stay.
function nearbyChatBtn(t, focus) {
  return el("button", { type: "button", class: "ghost pill small-btn", "aria-haspopup": "dialog", "data-focus": focus,
    "data-tip": "Read this stay's nearby chat, from 5 minutes before you arrived to 5 minutes after you left. Nothing is saved.",
    onclick: (e) => showNearbyChat(t, e.currentTarget) }, "Show nearby chat");
}

// showNearbyChat opens the window with a stay's nearby chat: time, who
// and what, oldest first, the user's own lines and the people of the
// first two groups marked. At most a few hundred lines; the rest open in
// the reader. It only reads: nothing is saved, copied or sent.
async function showNearbyChat(t, from) {
  const d = $("nearby-chat");
  tr.ncFrom = from;
  $("nc-sub").textContent = tripTitle(t) + ", " + fmtDay(t.day) + (t.time ? ", " + fmtTime(t.time) : "");
  $("nc-msg").textContent = "Reading nearby chat…";
  $("nc-lines").replaceChildren();
  $("nc-key").hidden = $("nc-more").hidden = $("nc-rest").hidden = true;
  if (!d.open) d.showModal();
  let r;
  try { r = await api("/api/travel/nearbychat", { key: t.key }); } catch (e) {
    $("nc-msg").textContent = e.message;
    return;
  }
  if (!r.lines.length) { $("nc-msg").textContent = NEARBY_NONE; return; }
  $("nc-msg").textContent = "";
  const marked = r.lines.some((l) => l.mark && l.mark !== "you");
  $("nc-key").textContent = "Lines marked “you” are yours" + (marked ? "; a marked name is someone you have private chats with." : ".");
  $("nc-key").hidden = false;
  let day = "";
  $("nc-lines").replaceChildren(...r.lines.map((l) => {
    const when = (l.day !== day ? fmtDay(l.day) + ", " : "") + fmtTime(l.time);
    day = l.day;
    const said = l.kind === "emote" ? " " + l.text : l.kind === "system" ? ": " + l.text : ": " + l.text;
    // The user's own lines (v0.24.1): the name in the accent and an
    // accent bar, with the "you" tag kept (colour is never the only sign).
    return el("li", { class: "nc-line" + (l.mark ? " nc-" + l.mark : "") + (l.mine || l.mark === "you" ? " mine" : "") },
      el("span", { class: "nc-time muted small" }, when), " ",
      el("b", { class: "nc-who" }, l.speaker || "Viewer"),
      l.mark ? el("span", { class: "nc-mark small" }, NEARBY_MARKS[l.mark] || "") : null,
      el("span", { class: "nc-text" }, said),
      ...whoButtons(l, () => showNearbyChat(t, from)).flatMap((b) => [" ", b]));
  }));
  if (r.total > r.lines.length) {
    $("nc-more").textContent = plural(r.total - r.lines.length, "more line") + " in this stay's nearby chat.";
    $("nc-more").hidden = false;
    if (r.rest) {
      $("nc-rest").hidden = false;
      tr.ncRest = r.rest;
    }
  }
}

// closeNearbyChat puts the keyboard back on the button that opened it.
function closeNearbyChat() {
  $("nearby-chat").close();
}

// copyTripLink copies the trip's map link. Nothing is opened or fetched.
// The icon turns into a tick and the line says "Copied" for a moment.
async function copyTripLink(t, btn, note) {
  let ok = false;
  try {
    await navigator.clipboard.writeText(t.link);
    ok = true;
  } catch {
    const box = el("textarea", { class: "visually-hidden", readonly: "" });
    box.value = t.link;
    document.body.append(box);
    box.select();
    try { ok = document.execCommand("copy"); } catch { ok = false; }
    box.remove();
    // Selecting the hidden box took the focus: give it back.
    btn.focus({ preventScroll: true });
  }
  const said = ok ? "Copied" : "Couldn't copy";
  btn.setAttribute("aria-label", said);
  if (ok) btn.replaceChildren(icon("check"));
  note.textContent = said;
  note.hidden = false;
  clearTimeout(btn._copied);
  btn._copied = setTimeout(() => {
    btn.setAttribute("aria-label", "Copy link");
    btn.replaceChildren(icon("link"));
    if (note.textContent === said) note.hidden = true;
  }, 1800);
}

async function trAct(body) {
  try {
    await api("/api/travel/act", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  } catch (e) {
    trMessage(e.message);
    return false;
  }
  return true;
}

async function pinTrip(t) {
  if (await trAct({ action: t.pinned ? "unpin" : "pin", key: t.key })) loadTravel(false, true);
}

// chatsAround opens the chat line saved nearest the trip's time on the
// Search page, or says honestly that there is none.
async function chatsAround(t, note) {
  note.hidden = true;
  let r;
  try { r = await api("/api/travel/around", { key: t.key }); } catch (e) {
    note.textContent = e.message;
    note.hidden = false;
    return;
  }
  if (!r.line) {
    note.textContent = "No chat saved around that time.";
    note.hidden = false;
    return;
  }
  location.hash = "#search";
  showView();
  await showLineFromProfile(r.line);
}

// ---------- the picture viewer ----------

function showTripPicture(t, name, i) {
  const n = (t.pictures || []).length;
  $("tp-title").textContent = tripTitle(t) + (n > 1 ? " (" + (i + 1) + " of " + n + ")" : "");
  $("tp-img").src = picURL(name);
  $("tp-img").alt = "Picture " + (i + 1) + " saved for the trip to " + tripPlace(t) + " on " + fmtDay(t.day);
  $("trip-pic").showModal();
}

// ---------- the Edit dialog ----------

const teChars = (s) => Array.from(s || "").length;

function openTripEdit(t) {
  const d = t.details || {};
  tr.edit = {
    trip: t, tags: [...(d.tags || [])], with: [...(d.with || [])], pictures: [...(t.pictures || [])],
    notWith: [...(t.notWith || [])], guess: [...(t.guess || [])],
    start: null,
  };
  $("te-title").textContent = d.name ? "Edit “" + d.name + "”" : "Edit trip";
  const facts = [
    ["When", fmtDay(t.day) + ", " + fmtTime(t.time)],
    ["Place", tripPlace(t)],
    ["Position", posText(t.pos)],
  ];
  const reg = tr.regions[t.region];
  if (reg) facts.push(["Visits here", plural(reg.count, "visit") + (reg.count > 1 ? ", first " + fmtDay(reg.first) + ", last " + fmtDay(reg.last) : "")]);
  const stay = stayText(t.staySec);
  facts.push(["Stayed", stay || "not known (the last trip saved)"]);
  if (t.avatar) facts.push([YOUR_AVATAR.row, avLabel(t.avatar)]);
  $("te-facts").replaceChildren(...facts.flatMap(([k, v]) => [el("dt", {}, k), el("dd", {}, v)]));
  $("te-name").value = d.name || "";
  $("te-notes").value = d.notes || "";
  $("te-origin").value = d.origin || "";
  const worked = t.from && t.from.how === "chat" ? fromText(t.from) : "";
  $("te-origin").placeholder = worked || "Where you teleported from, if you know";
  $("te-origin-hint").textContent = worked
    ? "Keepsake worked out “" + worked + "” from nearby chat. What you type here is used instead."
    : "Keepsake could not tell from nearby chat. You can type it.";
  $("te-pinned").checked = !!t.pinned;
  $("te-hidden").checked = !!t.hidden;
  $("te-tag").value = $("te-person").value = "";
  teMessage("");
  renderTeChips();
  renderTePictures();
  teHints();
  tr.edit.start = teSnapshot();
  const locked = tr.view && tr.view.locked;
  for (const id of ["te-name", "te-notes", "te-origin", "te-tag", "te-tag-add", "te-person", "te-person-add", "te-pinned", "te-hidden", "te-save"]) $(id).disabled = !!locked;
  if (locked) teMessage("Your trips can't be saved just now: " + (tr.view.warn || "travel.json is locked") + ".");
  loadSuggest();
  $("trip-edit").showModal();
  $("te-name").focus();
}

// loadSuggest fills the tag and friend suggestions, once.
async function loadSuggest() {
  if (tr.suggest) return;
  try { tr.suggest = await api("/api/travel/suggest"); } catch { return; }
  $("te-tag-list").replaceChildren(...tr.suggest.tags.map((x) => el("option", { value: x })));
  $("te-friend-list").replaceChildren(...tr.suggest.friends.map((x) => el("option", { value: x })));
}

function teSnapshot() {
  return JSON.stringify([$("te-name").value.trim(), $("te-notes").value.trim(), $("te-origin").value.trim(), tr.edit.tags, tr.edit.with, tr.edit.notWith, $("te-pinned").checked, $("te-hidden").checked]);
}

const teDirty = () => !!tr.edit && teSnapshot() !== tr.edit.start;

function teMessage(text) {
  $("te-msg").textContent = text;
}

function teHints() {
  const hint = (id, n, max) => {
    const h = $(id);
    h.textContent = n > max * 0.8 ? num(n) + " of " + num(max) + " characters" : "";
    h.classList.toggle("over", n > max);
  };
  hint("te-name-hint", teChars($("te-name").value), NOTE_FIELD);
  hint("te-notes-hint", teChars($("te-notes").value), NOTES_MAX);
}

// renderTeChips draws the tags and people, each with a button to take it
// off.
function renderTeChips() {
  const chips = (listId, items, what, inputId) => {
    const ul = $(listId);
    ul.replaceChildren(...items.map((x, i) => el("li", { class: "pf-tag" }, x,
      el("button", { type: "button", class: "pf-tag-x", "aria-label": "Remove " + what + x, onclick: () => { items.splice(i, 1); renderTeChips(); $(inputId).focus(); } }, "×"))));
    ul.hidden = !items.length;
  };
  chips("te-tags", tr.edit.tags, "the tag ", "te-tag");
  chips("te-with", tr.edit.with, "", "te-person");
  chips("te-notwith", tr.edit.notWith, "“not with you” for ", "te-person");
  $("te-notwith-box").hidden = !tr.edit.notWith.length;
  renderTeGuesses();
}

// sameName compares names as the app does: case, accents and spaces aside.
const nameKey = (s) => (s || "").normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase().split(/\s+/).filter(Boolean).join(" ");
const hasName = (list, name) => list.some((x) => nameKey(x) === nameKey(name));

// renderTeGuesses lists the trip's guesses not yet settled in the dialog:
// Add puts the person in With, Not with me hides the guess; both are
// saved with Save.
function renderTeGuesses() {
  const e = tr.edit;
  const open = e.guess.filter((g) => !hasName(e.with, g.name) && !hasName(e.notWith, g.name));
  const box = $("te-guess");
  box.hidden = !open.length;
  if (!open.length) { box.replaceChildren(); return; }
  const locked = tr.view && tr.view.locked;
  const item = (g) => el("li", { class: "tr-guess-item tr-guess-" + g.level },
    el("span", { class: "tr-guess-name" }, g.name),
    el("span", { class: "tr-guess-level muted small" }, guessWords(g)),
    el("span", { class: "tr-guess-acts" },
      el("button", { type: "button", class: "ghost pill small-btn", "aria-label": "Add " + g.name + " to With", "data-tip": "Add " + g.name + " to With.", disabled: locked ? "" : null,
        onclick: () => { if (e.with.length >= TRIP_PEOPLE) { teMessage("A trip can have at most " + TRIP_PEOPLE + " people. Remove one first."); return; } e.with.push(g.name); renderTeChips(); $("te-person").focus(); } }, "Add"),
      el("button", { type: "button", class: "ghost pill small-btn", "aria-label": g.name + " was not with me", "data-tip": "Drop this guess: " + g.name + " was not with me.", disabled: locked ? "" : null,
        onclick: () => { e.notWith.push(g.name); renderTeChips(); $("te-person").focus(); } }, "Not with me")),
    el("span", { class: "tr-guess-why muted small" }, g.why));
  box.replaceChildren(
    el("p", { class: "tr-guess-h" }, el("span", {}, "Maybe with "), guessLabel()),
    el("ul", { class: "tr-guess-list" }, ...open.map(item)));
}

// teAdd adds what is typed in a chip box (a tag or a person).
function teAdd(inputId, items, max, what, whats) {
  const box = $(inputId);
  const t = box.value.trim().split(/\s+/).join(" ");
  if (!t) { box.focus(); return; }
  if (teChars(t) > NOTE_FIELD) { teMessage("That is " + num(teChars(t)) + " characters, and at most " + num(NOTE_FIELD) + " fit. It is still in the box."); return; }
  if (items.some((x) => x.toLowerCase() === t.toLowerCase())) { teMessage("That " + what + " is already there."); return; }
  if (items.length >= max) { teMessage("A trip can have at most " + max + " " + whats + ". Remove one first."); return; }
  items.push(t);
  if (items === tr.edit.with) tr.edit.notWith = tr.edit.notWith.filter((x) => nameKey(x) !== nameKey(t));
  box.value = "";
  teMessage("");
  renderTeChips();
  box.focus();
}

function renderTePictures() {
  const e = tr.edit;
  const locked = tr.view && tr.view.locked;
  const items = e.pictures.map((name, i) => el("div", { class: "te-pic" },
    el("button", { type: "button", class: "tr-thumb te-thumb", "aria-label": "Show picture " + (i + 1), onclick: () => showTripPicture({ ...e.trip, pictures: e.pictures }, name, i) },
      el("img", { src: picURL(name), alt: "" })),
    el("button", { type: "button", class: "ghost pill small-btn", disabled: locked ? "" : null, onclick: () => removeTripPicture(name) }, "Remove")));
  if (e.pictures.length < TRIP_PICTURES) {
    items.push(el("button", { type: "button", class: "ghost pill small-btn pf-chip-add te-add-pic", disabled: locked ? "" : null, onclick: () => $("te-file").click() }, "+ Add picture"));
  }
  $("te-pics").replaceChildren(...items);
  $("te-pics-hint").textContent = "Up to " + TRIP_PICTURES + " pictures, saved at once (Undo is in Change History). Keepsake keeps a smaller copy, its whole shape, and never changes your own file.";
}

async function addTripPicture() {
  const input = $("te-file");
  const f = input.files && input.files[0];
  input.value = "";
  if (!f || !tr.edit) return;
  if (f.size > 15 * 1024 * 1024) { teMessage("That picture is too big (more than 15 MB). Choose a smaller one: Keepsake only keeps a smaller copy anyway."); return; }
  teMessage("Saving the picture…");
  let r;
  try {
    r = await api("/api/travel/picture", { key: tr.edit.trip.key }, { method: "POST", headers: { "Content-Type": "application/octet-stream" }, body: f });
  } catch (e) {
    teMessage("That picture was not saved: " + e.message);
    return;
  }
  tePicturesSaved(r, "Picture saved.");
}

async function removeTripPicture(name) {
  if (!tr.edit) return;
  let r;
  try {
    r = await api("/api/travel/act", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ action: "removepicture", key: tr.edit.trip.key, picture: name }) });
  } catch (e) {
    teMessage(e.message);
    return;
  }
  tePicturesSaved(r, "Picture removed.");
}

// tePicturesSaved shows the pictures the save left, and says whether the
// rest of the dialog still waits for Save.
function tePicturesSaved(r, said) {
  const last = (r.added || []).filter((x) => x.kind === "trippictures").pop();
  if (last) tr.edit.pictures = last.pictures || [];
  renderTePictures();
  teMessage(said + (teDirty() ? " Your other changes are not saved yet." : " Undo is in Change History."));
  loadTravel(false, true);
}

async function saveTripEdit() {
  const e = tr.edit;
  if (!e) return;
  const name = $("te-name").value.trim(), notes = $("te-notes").value.trim(), origin = $("te-origin").value.trim();
  const long = (what, len, max) => what + " is too long: " + num(len) + " characters, and at most " + num(max) + " fit. Nothing was saved, and your text is still in the box.";
  if (teChars(name) > NOTE_FIELD) { teMessage(long("The name", teChars(name), NOTE_FIELD)); return; }
  if (teChars(notes) > NOTES_MAX) { teMessage(long("The notes", teChars(notes), NOTES_MAX)); return; }
  if (teChars(origin) > NOTE_FIELD) { teMessage(long("“From”", teChars(origin), NOTE_FIELD)); return; }
  if ($("te-tag").value.trim()) { teMessage("A tag is typed but not added yet. Press Add tag, or empty the tag box, then Save."); return; }
  if ($("te-person").value.trim()) { teMessage("A name is typed but not added yet. Press Add person, or empty the box, then Save."); return; }
  const body = { key: e.trip.key, details: { name, notes, origin, tags: e.tags, with: e.with }, notWith: e.notWith.filter((x) => !hasName(e.with, x)), pinned: $("te-pinned").checked, hidden: $("te-hidden").checked };
  $("te-save").disabled = true;
  try {
    await api("/api/travel/trip", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  } catch (err) {
    teMessage(err.message);
    $("te-save").disabled = false;
    return;
  }
  $("te-save").disabled = false;
  tr.edit.start = teSnapshot();
  $("trip-edit").close();
  loadTravel(false, true);
}

// closeTripEdit closes the dialog, asking first while changes are not
// saved.
async function closeTripEdit() {
  if (teDirty()) {
    const leave = await confirmBox("Leave without saving?", ["Your changes to this trip are not saved. Pictures you added or removed are already saved."], "Leave without saving", "Keep editing", true);
    if (!leave) return;
  }
  tr.edit = null;
  $("trip-edit").close();
}

// ---------- Export ----------

function exportTrips() {
  const v = tr.view;
  if (!v) return;
  const who = state.avatar ? avLabel(state.avatar) : "all my avatars";
  const scopes = [{ id: "shown", label: "The trips shown (" + num(v.total) + ")", params: () => trParams({ scope: "shown" }) }];
  scopes.push({ id: "pinned", label: "Pinned trips only", params: () => trParams({ scope: "pinned" }) });
  scopes.push({ id: "all", label: "Every trip of " + who, params: () => ({ avatar: state.avatar, scope: "all" }) });
  openExport({ title: "Export trips", what: "Travel · " + who, endpoint: "/api/travel/export", unit: "trip", noSource: true, scopes });
}

// ---------- Stats ----------

function showTravelPart(part) {
  tr.show = part;
  $("tr-show-trips").setAttribute("aria-pressed", String(part === "trips"));
  $("tr-show-stats").setAttribute("aria-pressed", String(part === "stats"));
  $("tr-trips").hidden = part !== "trips";
  $("tr-stats").hidden = part !== "stats";
  if (part === "stats") loadTravelStats(); else loadTravel();
}

async function loadTravelStats() {
  const seq = ++tr.statsSeq;
  let r;
  try {
    r = await api("/api/travel/stats", { avatar: state.avatar, since: $("ts-since").value, until: $("ts-until").value });
  } catch (e) {
    if (seq === tr.statsSeq) $("ts-body").replaceChildren(pfCard(null, null, el("p", { class: "note" }, e.message)));
    return;
  }
  if (seq !== tr.statsSeq) return;
  tr.stats = r;
  renderTravelStats(r.stats, r.since);
}

// countGuesses is the Stats switch "Count guesses" (on by default, not
// kept): whether the logs' guesses count in the people cards.
const countGuesses = () => $("ts-guesses").getAttribute("aria-pressed") === "true";

// asText is a chart's words, folded under it, for reading and printing.
const asText = (items) => el("details", { class: "ts-text" }, el("summary", {}, "As text"),
  el("ul", {}, ...items.map((x) => el("li", {}, x))));

function renderTravelStats(s, since) {
  const box = $("ts-body");
  const filtered = $("ts-since").value || $("ts-until").value;
  if (!s.trips) {
    box.replaceChildren(pfCard(null, null, el("p", { class: "pf-none" }, filtered
      ? "No trips between these dates. Hidden trips are left out of Stats."
      : "No trips to count yet. Trips appear once Keepsake has read Firestorm's teleport list.")));
    return;
  }
  const out = [];
  out.push(el("p", { class: "muted small ts-span" }, "Counted from " + fmtRange(s.first, s.last) + ". " +
    (since ? "Firestorm's list, and so this history, starts " + fmtDay(since) + ". " : "") + "Hidden trips are left out. Times are this computer's local time."));
  out.push(el("div", { class: "pf-tiles" },
    pfTile(num(s.trips), "c-main", s.trips === 1 ? "trip" : "trips", fmtRange(s.first, s.last), "Arrivals by teleport that Firestorm saved."),
    pfTile(num(s.regions), "c-hi", s.regions === 1 ? "place" : "places", "different regions", "Regions, counting different spellings of one name once."),
    pfTile(num(s.busiest.count), "c-lav", "on your busiest day", fmtDay(s.busiest.day), "The day with the most arrivals saved."),
    pfTile(num(s.thisMonth), "", "this month", "last month: " + num(s.lastMonth), "Trips this calendar month so far.")));
  out.push(topCard(s.top));
  out.push(...withCards(s, countGuesses()));
  if (s.months && s.months.length > 1) out.push(tripMonthCard(s.months));
  out.push(heatCard(s.heat, s.heatMax));
  out.push(el("div", { class: "pf-pair" },
    stayCard("Stays", "Longest stays", s.longest, "No stay of 24 hours or less is known yet.", s.longOut),
    stayCard("Hops", "Quickest hops", s.quickest, "No hop is known yet.", s.longOut)));
  out.push(newCard(s));
  out.push(pfCard("Yours", "What you added", el("dl", { class: "pf-facts" },
    ...[["Pinned", s.pinned], ["With a name, notes, tags or people", s.noted], ["With pictures", s.pictured], ["Hidden (not counted above)", s.hidden]]
      .map(([k, n]) => el("div", { class: "pf-fact" }, el("dt", {}, k), el("dd", {}, num(n)))))));
  box.replaceChildren(...out);
}

// topCard: the most visited places, as bars that are also text.
function topCard(top) {
  if (!top || !top.length) return pfCard("Places", "Most visited places", el("p", { class: "pf-none" }, "No place is known yet."));
  const most = Math.max(...top.map((t) => t.count));
  const ol = el("ol", { class: "ts-top" }, ...top.map((t, i) => {
    const bar = sized("span", "ts-bar" + (i === 0 ? " hi" : ""), "width", Math.max(2, Math.round((t.count * 100) / most)) + "%");
    return el("li", {},
      el("div", { class: "ts-top-row" }, el("span", { class: "ts-top-name" }, t.region), el("span", { class: "ts-top-n" }, plural(t.count, "visit"))),
      el("div", { class: "ts-track", "aria-hidden": "true" }, bar),
      el("div", { class: "muted small" }, t.count > 1 ? "first " + fmtDay(t.first) + ", last " + fmtDay(t.last) : fmtDay(t.first)));
  }));
  return pfCard("Places", "Most visited places", ol, pfCaption("The top " + plural(top.length, "region") + " by arrivals."));
}

// withCards (v0.19.1): "Most trips with …" as bars (the people the user
// added, solid; the logs' guesses, lighter and marked) and "Who you
// travel with" in numbers. count leaves the guesses out when false.
function withCards(s, count) {
  const people = (s.people || []).map((p) => ({ ...p, guessed: count ? p.guessed : 0 }))
    .map((p) => ({ ...p, n: p.yours + p.guessed })).filter((p) => p.n > 0)
    .sort((a, b) => b.n - a.n || b.yours - a.yours || a.name.localeCompare(b.name));
  const top = people.slice(0, 8);
  const anyGuess = top.some((p) => p.guessed > 0);
  let most;
  if (!top.length) {
    most = pfCard("People", "Most trips with …", el("p", { class: "pf-none" }, count
      ? "No one yet. Add the people you were with on a trip with Edit, or open a trip to see who the logs guess."
      : "No one you added yet. Add the people you were with on a trip with Edit, or switch on Count guesses."));
  } else {
    const max = top[0].n;
    const ol = el("ol", { class: "ts-top" }, ...top.map((p, i) => {
      const yours = sized("span", "ts-bar" + (i === 0 ? " hi" : ""), "width", (p.yours * 100) / max + "%");
      const guessed = sized("span", "ts-bar ts-bar-guess", "width", (p.guessed * 100) / max + "%");
      return el("li", {},
        el("div", { class: "ts-top-row" }, el("span", { class: "ts-top-name" }, p.name), el("span", { class: "ts-top-n" }, plural(p.n, "trip"))),
        el("div", { class: "ts-track ts-track-two", "aria-hidden": "true" }, p.yours ? yours : null, p.guessed ? guessed : null),
        el("div", { class: "muted small" }, (p.yours ? plural(p.yours, "trip") + " you added" : "none you added") +
          (p.guessed ? " · " + num(p.guessed) + " " + GUESS_LABEL : "") + " · last " + fmtDay(p.last)));
    }));
    most = pfCard("People", "Most trips with …", ol,
      anyGuess ? pfLegend(["", "you added"], ["k-guess", GUESS_LABEL]) : null,
      pfCaption(count
        ? "The people you added with Edit, and the logs' guesses from teleport offers (lighter, “" + GUESS_LABEL + "”). Nearby chat is never counted."
        : "Only the people you added with Edit. Switch on Count guesses to add the logs' guesses."),
      asText(top.map((p) => p.name + ": " + plural(p.n, "trip") + (p.guessed ? " (" + num(p.guessed) + " " + GUESS_LABEL + ")" : ""))));
  }
  const known = s.withYours + (count ? s.withGuess : 0);
  const facts = [
    ["People", num(people.length)],
    ["Trips with someone you added", num(s.withYours)],
  ];
  if (count) facts.push(["Trips with someone only by guess (" + GUESS_LABEL + ")", num(s.withGuess)]);
  facts.push(["Trips with nobody known", num(Math.max(0, s.trips - known))]);
  if (people.length) facts.push(["Most often with", people[0].name + (people[0].yours ? "" : " (" + GUESS_LABEL + ")")]);
  const who = pfCard("People", "Who you travel with", el("dl", { class: "pf-facts" },
    ...facts.map(([k, v]) => el("div", { class: "pf-fact" }, el("dt", {}, k), el("dd", {}, v)))),
    pfCaption(s.trips ? pct(known, s.trips) + "% of these trips have someone " + (count ? "added or guessed" : "added") + "." : ""));
  return [most, who];
}

// tripMonthCard: trips per month. A month with none saved inside the span
// is drawn faint, because Firestorm may simply not have kept it.
function tripMonthCard(months) {
  const n = months.length;
  const step = Math.max(6, Math.min(40, Math.floor(880 / n)));
  const barW = Math.max(3, step - Math.max(2, Math.round(step / 4)));
  const W = step * n, base = 100, room = 84;
  const most = Math.max(1, ...months.map((m) => m.count));
  const best = busiest(months.map((m) => m.count));
  const parts = [];
  months.forEach((m, i) => {
    const h = m.count ? Math.max(2, (m.count * room) / most) : 4;
    const cls = m.gap ? "pc-off" : i === best ? "pc-peak" : "pc-bar";
    parts.push(svg("rect", { x: i * step, y: +(base - h).toFixed(1), width: barW, height: +h.toFixed(1), rx: Math.min(4, barW / 3), class: cls },
      svg("title", {}, chartMonth(m.month) + ": " + (m.gap ? "no trips saved" : plural(m.count, "trip")))));
  });
  const every = Math.max(1, Math.ceil(n / 8));
  months.forEach((m, i) => {
    if ((n - 1 - i) % every !== 0) return;
    parts.push(svg("text", { x: i * step + barW / 2, y: base + 16, "font-size": 11, class: "pc-axis", "text-anchor": i === n - 1 ? "end" : i === 0 ? "start" : "middle" },
      chartMonth(m.month, true, i === n - 1)));
  });
  const gaps = months.filter((m) => m.gap).length;
  const words = "Bar chart of trips per month, " + chartMonth(months[0].month) + " to " + chartMonth(months[n - 1].month) +
    (best >= 0 ? ". Busiest: " + chartMonth(months[best].month) + ", " + plural(months[best].count, "trip") : "") + ".";
  return pfCard("Over time", "Trips per month", chartSvg(W, 122, words, ...parts),
    pfLegend(["", "trips"], ["k-hi", "busiest month"], ["k-off", "no trips saved"]),
    pfCaption(gaps ? plural(gaps, "month") + " in between " + (gaps === 1 ? "has" : "have") + " no trips saved. That may be quiet time, or Firestorm not keeping them." : "Every month in this span has trips saved."),
    asText(months.map((m) => chartMonth(m.month) + ": " + (m.gap ? "no trips saved" : num(m.count)))));
}

// heatCard: trips by weekday and hour, a strip per day.
function heatCard(heat, max) {
  const cell = 20, gap = 3, left = 34, top = 4;
  const W = left + 24 * (cell + gap), H = top + 7 * (cell + gap) + 18;
  const letter = (i) => new Date(Date.UTC(2023, 0, 1 + i)).toLocaleDateString(REGION.locale, { weekday: "short", timeZone: "UTC" });
  const parts = [];
  for (let d = 0; d < 7; d++) {
    const y = top + d * (cell + gap);
    parts.push(svg("text", { x: 0, y: y + cell - 6, "font-size": 11, class: "pc-axis" }, letter(d)));
    for (let h = 0; h < 24; h++) {
      const n = heat[d][h];
      const op = n ? +(0.25 + (0.75 * n) / Math.max(1, max)).toFixed(2) : 1;
      parts.push(svg("rect", { x: left + h * (cell + gap), y, width: cell, height: cell, rx: 4, class: n ? (n === max ? "pc-peak" : "pc-on") : "pc-off", "fill-opacity": op },
        svg("title", {}, WEEKDAYS[d] + ", " + fmtHour(h) + ": " + plural(n, "trip"))));
    }
  }
  for (const h of [0, 6, 12, 18]) {
    parts.push(svg("text", { x: left + h * (cell + gap), y: H - 2, "font-size": 11, class: "pc-axis" }, fmtHour(h)));
  }
  let bd = 0, bh = 0;
  for (let d = 0; d < 7; d++) for (let h = 0; h < 24; h++) if (heat[d][h] > heat[bd][bh]) { bd = d; bh = h; }
  const said = max ? "Busiest: " + WEEKDAYS[bd] + "s around " + fmtHour(bh) + " (" + plural(max, "trip") + ")." : "No trip times known.";
  const text = [];
  for (let d = 0; d < 7; d++) {
    const total = heat[d].reduce((a, b) => a + b, 0);
    const peak = busiest(heat[d]);
    text.push(WEEKDAYS[d] + ": " + plural(total, "trip") + (peak >= 0 ? ", most around " + fmtHour(peak) : ""));
  }
  return pfCard("Rhythm", "When you travel", chartSvg(W, H, "Grid of trips by weekday and hour, local time. " + said, ...parts),
    pfLegend(["k-off", "none"], ["", "some (brighter is more)"], ["k-hi", "the most"]),
    pfCaption(said + " Local time on this computer."),
    asText(text));
}

// stayCard lists stays of 24 hours or less: a longer "stay" is most
// likely time logged out, so it is not counted, and the caption says how
// many were left out.
function stayCard(eyebrow, title, stays, none, longOut) {
  const out = longOut ? " " + plural(longOut, "stay") + " over 24 hours " + (longOut === 1 ? "is" : "are") + " not counted: most likely time logged out." : " Stays over 24 hours are not counted.";
  if (!stays || !stays.length) return pfCard(eyebrow, title, el("p", { class: "pf-none" }, none), pfCaption(out.trim()));
  return pfCard(eyebrow, title, el("ol", { class: "ts-list" }, ...stays.map((x) => el("li", {},
    el("b", {}, stayText(x.sec)), " · " + (x.name ? x.name + " (" + (x.parcel ? x.parcel + ", " : "") + x.region + ")" : x.parcel ? x.parcel + ", " + x.region : x.region || "Place unknown"),
    el("span", { class: "muted small" }, " · " + fmtDay(x.day))))),
  pfCaption("A stay is the time until the next arrival, so a logout can make it look longer." + out));
}

function newCard(s) {
  const parts = [];
  const names = (list) => list.map((t) => t.region).join(", ");
  if (s.newMonth && s.newMonth.length) parts.push(el("p", {}, el("b", {}, plural(s.newMonth.length, "new place") + " this month: "), names(s.newMonth)));
  else parts.push(el("p", { class: "pf-none" }, "No new place this month."));
  if (s.newYearCount) {
    parts.push(el("p", {}, el("b", {}, plural(s.newYearCount, "new place") + " this year"),
      s.newYear && s.newYear.length ? ", the newest: " + names(s.newYear) : ""));
  }
  return pfCard("Discoveries", "Newest places", ...parts, pfCaption("A place counts as new in the month of its first saved visit."));
}

// ---------- wiring ----------

// travelChanged reloads the page if it is shown (Settings changed the
// folder, a picture or note was undone in Change History).
function travelChanged() {
  if (!travelOn()) return;
  if (tr.show === "stats") loadTravelStats(); else loadTravel(false, true);
}

// openTravel is called when the page is shown.
function openTravel() {
  if (tr.show === "stats") loadTravelStats(); else loadTravel();
}

// travelStartup reads the teleport files once at start, quietly, so the
// bell can say when Firestorm's list is not found.
async function travelStartup() {
  if (travelOn()) return;
  try {
    const r = await api("/api/travel", { limit: 1 });
    travelNotices(r.travel);
  } catch { /* the page says it when opened */ }
}

function wireTravel() {
  $("tr-search").addEventListener("submit", (e) => { e.preventDefault(); loadTravel(); });
  for (const id of ["tr-since", "tr-until", "tr-hidden"]) $(id).addEventListener("change", () => loadTravel());
  $("tr-pinned").addEventListener("click", () => {
    const on = !pinnedOn();
    $("tr-pinned").setAttribute("aria-pressed", String(on));
    $("tr-pinned").classList.toggle("on", on);
    loadTravel();
  });
  $("tr-history").addEventListener("click", () => openInbox("travel"));
  $("tr-q").addEventListener("input", () => { if (!$("tr-q").value) loadTravel(); });
  $("tr-more").addEventListener("click", () => loadTravel(true));
  $("tr-export").addEventListener("click", exportTrips);
  $("tr-show-trips").addEventListener("click", () => showTravelPart("trips"));
  $("tr-show-stats").addEventListener("click", () => showTravelPart("stats"));
  for (const id of ["ts-since", "ts-until"]) $(id).addEventListener("change", loadTravelStats);
  $("ts-guesses").addEventListener("click", () => {
    const on = !countGuesses();
    $("ts-guesses").setAttribute("aria-pressed", String(on));
    $("ts-guesses").classList.toggle("on", on);
    if (tr.stats) renderTravelStats(tr.stats.stats, tr.stats.since);
  });
  $("te-form").addEventListener("submit", (e) => { e.preventDefault(); saveTripEdit(); });
  $("te-save").addEventListener("click", saveTripEdit);
  $("te-cancel").addEventListener("click", closeTripEdit);
  $("trip-edit").addEventListener("cancel", (e) => { e.preventDefault(); closeTripEdit(); });
  for (const id of ["te-name", "te-notes"]) $(id).addEventListener("input", teHints);
  // Enter in a one-line box adds the chip instead of saving the dialog.
  $("te-tag-add").addEventListener("click", () => teAdd("te-tag", tr.edit.tags, TAGS_MAX, "tag", "tags"));
  $("te-tag").addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); teAdd("te-tag", tr.edit.tags, TAGS_MAX, "tag", "tags"); } });
  $("te-person-add").addEventListener("click", () => teAdd("te-person", tr.edit.with, TRIP_PEOPLE, "name", "people"));
  $("te-person").addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); teAdd("te-person", tr.edit.with, TRIP_PEOPLE, "name", "people"); } });
  for (const id of ["te-name", "te-origin"]) $(id).addEventListener("keydown", (e) => { if (e.key === "Enter") e.preventDefault(); });
  $("te-file").addEventListener("change", addTripPicture);
  $("tp-close").addEventListener("click", () => $("trip-pic").close());
  // Show nearby chat (v0.24.0): Close, Esc, and the rest in the reader.
  $("nc-close").addEventListener("click", closeNearbyChat);
  $("nearby-chat").addEventListener("close", () => { if (tr.ncFrom && tr.ncFrom.isConnected) tr.ncFrom.focus(); });
  $("nc-rest").addEventListener("click", async () => {
    const line = tr.ncRest;
    tr.ncFrom = null;
    $("nearby-chat").close();
    if (!line) return;
    location.hash = "#search";
    showView();
    await showLineFromProfile(line);
  });
  $("trip-pic").addEventListener("click", (e) => { if (e.target === $("trip-pic")) $("trip-pic").close(); });
  // A printed Stats page carries every chart's words: the folded "As
  // text" boxes open for printing and close again after.
  window.addEventListener("beforeprint", () => {
    for (const d of document.querySelectorAll(".ts-text:not([open])")) { d.open = true; d.dataset.printOpened = "1"; }
  });
  window.addEventListener("afterprint", () => {
    for (const d of document.querySelectorAll(".ts-text[data-print-opened]")) { d.open = false; delete d.dataset.printOpened; }
  });
}

wireTravel();
// app.js shows the page asked for before this file has run, so a start on
// #travel loads it here.
if (travelOn()) openTravel();
setTimeout(travelStartup, 2000);
