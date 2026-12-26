// Keepsake: the viewer picker (v0.22.2).
//
// One component, used in every place: the first-run guide's step 2
// ("Where does your viewer keep your chats?"), the Add my chats and Add
// Aurora chats buttons on the empty search page, Settings' Add chats, and the
// bell's "Found a new chat folder". In the guide it sits inside the
// guide's step; everywhere else in its own window (#picker-window). It is
// the same element (#vp), moved, never a copy.
//
// First screen: four rows, always (Second Life Viewer, Firestorm, Aurora,
// Other). A viewer found in its usual place is ticked, with its counts
// (labels and counts only); one not found can still be ticked ("not in the
// usual place") and its step asks where its chats are. Continue is greyed
// until one row is ticked. Then one step per row ticked, in the list's
// order, each a ticked list: avatars for a viewer read flat (Firestorm,
// the official viewer), folders for one read with its subfolders (Aurora,
// Other). Each step ends with Add the ticked ones; the guide only keeps
// the ticks until Start, everywhere else they are added at once.
//
// Every folder added by hand (v0.99.3) is listed under "Added chats", on
// the first screen under the viewers and on each step: its avatars with
// their counts and ticks, its path and Remove. In the guide those are kept
// here until Start; folders added before are listed there too, to look at
// (Settings, Chats changes them).
//
// Other (v0.99.4) is the one way in for a folder somewhere else: its step
// opens Find my chat logs myself (settings.js) by itself, the same window
// Settings uses, never a chooser of its own. Added chats then shows what
// was added, with Add another folder and Continue.
//
// Nothing is read until a clear button is pressed, and no chat folder is
// ever written to. Every name and path is put on the page as text.
//
// Uses app.js ($, el, api, num, betaPill, avatarWarnBox, shownPath, poll,
// HELP_WORDS, countsLine, stuckPanel, NAME_WORDS, keyEnd, folderGroups,
// groupHead, refreshStatus, avatarsChanged, startLook, whereLine,
// LOOK_WORDS, state) and settings.js (postJSON, browse,
// manualOpen, message, confirmBox). Everything is inside one function; only
// openPicker, mountPicker, pickerRows, pickerTicks, pickerCounts,
// pickerHas and pickerPicked are shared, through window.
(() => {
  "use strict";

  const TITLE = "Where does your viewer keep your chats?";
  const PICK_AURORA = "aurora";
  const PICK_OTHER = "other";

  // vp is the picker's state.
  const vp = {
    mode: "window", // "welcome": inside the guide, ticks kept until Start
    viewers: [], ticked: new Set(), steps: [], at: -1, // -1: the first screen
    looks: {},   // per viewer: the step's list (from /api/picker/look)
    ticks: {},   // per viewer: Map ref -> ticked
    names: {},   // per viewer: Map account ref -> the name typed (v0.23.1)
    paths: {},   // per viewer: the folder chosen ("" the usual place)
    picks: {},   // per viewer: what Add the ticked ones kept (welcome)
    extra: [],   // folders added by hand in the guide, kept for Start:
                 // { viewer, path, pathRef, deep, rows, ticks, names }
    byHand: [],  // folders added by hand before (from /api/picker), to look at
    fresh: "",   // the path of the one just added: highlighted
    reading: false, // Keepsake is reading the one just added (outside the guide)
    added: false, // a folder was added from here since the window opened
    look: null,  // the look under way, if any (startLook)
    wrong: {},   // per viewer: Wrong folder? was pressed
    onDone: null, onBack: null, onLater: null,
  };

  const n = (k, one, many) => k === 1 ? "1 " + one : num(k) + " " + many;
  const newest = (iso) => iso ? "newest " + new Date(iso).toLocaleDateString(REGION.locale, { day: "numeric", month: "short", year: "numeric" }) : "";

  // middle shortens a long folder path in the middle, keeping its start
  // and its end (the part that tells folders apart).
  function middle(p) {
    if (!p || p.length <= 44) return p || "";
    return p.slice(0, 16) + "…" + p.slice(-26);
  }

  // ---------- opening ----------

  // mountPicker puts the picker inside the guide's step 2 and starts it
  // there. onDone gets the guide's picks when the last step is done.
  async function mountPicker(slot, opts) {
    vp.mode = "welcome";
    vp.onDone = opts.onDone; vp.onBack = opts.onBack; vp.onLater = opts.onLater;
    slot.append($("vp"));
    if (!opts.keep || !vp.viewers.length) await start(null, "");
    else draw();
  }
  window.mountPicker = mountPicker;

  // openPicker opens the picker in its own window. start, when given, goes
  // straight to that viewer's step (Add Aurora chats, the bell), with path
  // for a folder chosen before.
  async function openPicker(startAt, path) {
    vp.mode = "window";
    vp.onDone = null; vp.onBack = null; vp.onLater = null;
    $("picker-window-body").append($("vp"));
    if (!$("picker-window").open) $("picker-window").showModal();
    await start(startAt || null, path || "");
  }
  window.openPicker = openPicker;

  async function start(startAt, path) {
    if (vp.look) vp.look.abort();
    vp.looks = {}; vp.ticks = {}; vp.names = {}; vp.paths = {}; vp.picks = {}; vp.extra = []; vp.byHand = []; vp.fresh = ""; vp.wrong = {}; vp.added = false;
    // Until the look answers, nothing of the last drawing stays (v0.22.3):
    // the guide's Do this later must never show in the window.
    $("vp-progress").textContent = "";
    $("vp-title").textContent = TITLE;
    say("");
    const look1 = working({ words: LOOK_WORDS.viewers, calm: LOOK_WORDS.soon }, true, () => { if (vp.onBack) vp.onBack(); else close(); });
    let r, bad = "";
    try { r = await api("/api/picker", { look: "1" }, { signal: look1.signal }); }
    catch (e) { r = { viewers: [] }; bad = e.message; }
    if (!done(look1)) return;
    vp.viewers = r.viewers || [];
    vp.byHand = r.byHand || [];
    vp.ticked = new Set(vp.viewers.filter((v) => v.found).map((v) => v.id));
    if (startAt) {
      vp.ticked = new Set([startAt]);
      vp.steps = [startAt];
      vp.paths[startAt] = path || "";
      vp.at = 0;
      if (!(await look(startAt, close))) return;
    } else {
      vp.steps = [];
      vp.at = -1;
    }
    arrive();
    if (bad) say(bad);
  }

  // working shows that a look is under way (v0.99.3): the shared box with
  // its spinner and moving bar takes the step's place, so it is in view
  // and nothing under it can be pressed twice. A look that is over in a
  // moment never flashes it, unless now is given. back, when given, is
  // what Cancel does.
  function working(o, now, back) {
    const look = vp.look = startLook({ id: "vp-working", ...o, cancel: back ? () => { look.abort(); vp.look = null; back(); } : null });
    const show = () => {
      if (look.over || vp.look !== look) return;
      say("");
      $("vp-body").replaceChildren(look.box);
      look.box.scrollIntoView({ block: "nearest" });
    };
    if (now) show(); else look.timer = setTimeout(show, 150);
    return look;
  }

  // done ends a look; false when it was given up meanwhile, so its answer
  // is dropped.
  function done(look) {
    look.end();
    clearTimeout(look.timer);
    const mine = vp.look === look && !look.over;
    if (vp.look === look) vp.look = null;
    return mine;
  }

  function close() {
    if ($("picker-window").open) $("picker-window").close();
  }

  // ---------- drawing ----------

  function draw() {
    say("");
    if (vp.at < 0) drawChoose(); else if (onOther()) drawOther(); else drawStep();
  }

  // onOther: this is Other's own step. With a folder given (the bell's
  // "Found a new chat folder") it is that folder's list to tick instead.
  const onOther = () => vp.steps[vp.at] === PICK_OTHER && !vp.paths[PICK_OTHER];

  // arrive draws a step reached by going forward (v0.99.4). On Other's the
  // folder window opens by itself, unless a folder was added there already;
  // Back never opens it.
  function arrive() {
    draw();
    const had = vp.mode === "welcome" ? vp.extra.some((x) => x.viewer === PICK_OTHER) : vp.added;
    if (onOther() && !had) addFolder();
  }

  function say(text, bad) {
    const m = $("vp-msg");
    m.hidden = !text;
    m.textContent = text || "";
    m.classList.toggle("bad", !!bad);
  }

  // progress is "Step n of m": the first screen and one step per viewer
  // ticked.
  function progress() {
    const total = 1 + (vp.at < 0 ? vp.ticked.size : vp.steps.length);
    const now = vp.at < 0 ? 1 : vp.at + 2;
    $("vp-progress").textContent = total > 1 ? "Step " + now + " of " + total : "";
  }

  function heading(text) {
    $("vp-title").textContent = text;
    $("vp-title").focus();
  }

  function button(id, text, cls, run, label) {
    const b = el("button", { type: "button", id, class: cls || "ghost pill small-btn", "aria-label": label || text }, text);
    b.addEventListener("click", run);
    return b;
  }

  // The first screen: the four rows, always.
  function drawChoose() {
    const body = $("vp-body");
    const list = el("ul", { id: "vp-viewers", class: "place-list vp-list", "aria-label": "Viewers" });
    for (const v of vp.viewers) {
      const id = "vp-v-" + v.id;
      const box = el("input", { type: "checkbox", id });
      box.checked = vp.ticked.has(v.id);
      box.addEventListener("change", () => {
        if (box.checked) vp.ticked.add(v.id); else vp.ticked.delete(v.id);
        canContinue();
        progress();
      });
      const who = v.id === "aurora" ? n(v.avatars, "account", "accounts") : n(v.avatars, "avatar", "avatars");
      const line = v.id === PICK_OTHER ? HELP_WORDS.otherAbout : v.found ? "found: " + who + ", " + n(v.files, "chat file", "chat files") : "not in the usual place";
      const pill = v.id === "aurora" ? betaPill("vp-beta-" + v.id) : null;
      box.setAttribute("aria-label", v.name + ": " + line);
      list.append(el("li", { class: "vp-row" + (v.found ? " found" : "") },
        el("label", { class: "check", for: id }, box, " ", el("b", {}, v.name)), pill ? " " : null, pill,
        el("span", { class: "muted small vp-line" + (v.id === PICK_OTHER ? " vp-about" : ""), id: "vp-line-" + v.id }, line + (v.added ? " · read already" : ""))));
    }
    const nav = el("div", { class: "vp-acts" },
      vp.mode === "welcome" ? button("vp-back", "Back", "ghost pill small-btn", () => vp.onBack && vp.onBack(), "Back to the step before") : null,
      el("span", { class: "grow" }),
      vp.mode === "welcome"
        ? button("vp-later", "Do this later", "ghost pill small-btn", later, "Do this later: start with an empty archive")
        : button("vp-close", "Close", "ghost pill small-btn", close, "Close: add nothing"),
      button("vp-continue", "Continue", "primary pill", go, "Continue"));
    // Only what is there: replaceChildren writes a null as the word (v0.99.3).
    body.replaceChildren(...[
      el("p", { class: "muted small", id: "vp-intro" }, "Keepsake looked in the usual places on this computer. It only read folder names, counts and dates. Tick every viewer you use; nothing is read until you say."),
      list,
      addedSection(),
      el("p", { class: "vp-first-line", id: "vp-first-line" }, HELP_WORDS.firstLine),
      el("p", { class: "muted small vp-hint", id: "vp-hint" }, "Tick at least one, or choose Do this later."),
      nav,
      vp.mode === "welcome" ? el("p", { class: "muted small", id: "vp-later-says" }, HELP_WORDS.laterSays) : null,
    ].filter(Boolean));
    if (vp.mode !== "welcome") $("vp-hint").textContent = "Tick at least one.";
    canContinue();
    progress();
    heading(TITLE);
    showFresh();
  }

  // canContinue: a viewer ticked, or a folder added by hand (v0.99.3).
  function canContinue() {
    const none = vp.ticked.size === 0 && !vp.extra.length;
    $("vp-continue").disabled = none;
    $("vp-hint").hidden = !none;
  }

  // go leaves the first screen for the first step.
  async function go() {
    if (vp.look || (!vp.ticked.size && !vp.extra.length)) return;
    vp.fresh = "";
    vp.paths[PICK_OTHER] = ""; // the bell's folder was for that visit only
    vp.steps = vp.viewers.map((v) => v.id).filter((id) => vp.ticked.has(id));
    // Only folders added by hand: there is no step to show.
    if (!vp.steps.length) { finish(); return; }
    vp.at = 0;
    if (!(await look(vp.steps[0], () => { vp.at = -1; draw(); }))) return;
    arrive();
  }

  // later is Do this later: it starts with an empty archive, so anything
  // chosen already is asked about first (v0.99.3), never dropped quietly.
  async function later() {
    if (!vp.onLater) return;
    if ((vp.extra.length || vp.steps.some((id) => vp.picks[id])) && !(await confirmBox("Start with an empty archive?",
      ["You have already chosen chats to read. Do this later leaves them out, and Keepsake starts empty. Nothing in your folders is changed."], "Start empty", "Go back", true))) return;
    vp.onLater();
  }

  // look reads one step's list: the usual place, or the folder chosen.
  // Other has no usual place: there is nothing to read until a folder is
  // chosen. It says false when Cancel (back) gave the look up.
  async function look(id, back) {
    const path = vp.paths[id] || "";
    if (id === PICK_OTHER && !path) { vp.looks[id] = null; return true; }
    const w = working({ words: LOOK_WORDS.folder, calm: LOOK_WORDS.soon }, false, back);
    let st;
    try {
      st = await postJSON("/api/picker/look", { viewer: id, path }, w.signal);
    } catch (e) {
      st = { viewer: id, found: false, rows: [], error: e.message, path };
    }
    if (!done(w)) return false;
    vp.looks[id] = st;
    const ticks = new Map();
    for (const r of vp.looks[id].rows || []) ticks.set(r.ref, r.ticked);
    vp.ticks[id] = ticks;
    // The names typed so far stay when the step looks again.
    if (!vp.names[id]) vp.names[id] = new Map();
    return true;
  }

  // Other's step (v0.99.4): the folders added, a button that opens the
  // folder window again, as often as wanted, and Continue. With nothing
  // added it says so, and Continue goes on without: never a dead end.
  function drawOther() {
    const W = HELP_WORDS;
    const v = vp.viewers.find((x) => x.id === PICK_OTHER) || { name: "Other" };
    const guide = vp.mode === "welcome" && vp.onLater;
    const go = vp.mode !== "welcome" && vp.at === vp.steps.length - 1 ? "Done" : "Continue";
    $("vp-body").replaceChildren(...[
      el("p", { id: "vp-step-line" }, W.otherStart),
      hasAdded() ? null : el("p", { class: "note small", id: "vp-other-none" }, W.otherNone(go)),
      addedSection(true) || el("p", {}, moreButton(W.otherAdd)),
      el("div", { class: "vp-acts", id: "vp-forward", role: "group", "aria-label": W.forwardTitle },
        button("vp-back", "Back", "ghost pill small-btn", back, "Back to the step before"),
        el("span", { class: "grow" }),
        guide ? button("vp-later", W.later, "ghost pill small-btn", later, "Do this later: start with an empty archive") : null,
        button("vp-next", go, "primary pill", () => next())),
      guide ? el("p", { class: "muted small", id: "vp-later-says" }, W.laterSays) : null,
    ].filter(Boolean));
    progress();
    heading(v.name);
    showFresh();
  }

  // moreButton opens the folder window, on Other's step only.
  function moreButton(text) {
    return button("vp-add-more", text, "ghost accent pill small-btn", addFolder);
  }

  // A viewer's step (v0.22.6: "a hand-hold walk-through"): three parts, in
  // this order, each in short plain sentences. What we found: the folder
  // looked in, with Show me this folder, and its counts. Is this right?:
  // Add the ticked ones is the yes, Wrong folder? Choose another the no
  // (v0.99.8). Where
  // next: Back, Skip this viewer and (in the guide) Do this later, always
  // there. A viewer or folder with no chats shows the stuck-proof panel
  // instead of Is this right?, so nobody meets a dead end.
  function drawStep() {
    const W = HELP_WORDS;
    const id = vp.steps[vp.at];
    const v = vp.viewers.find((x) => x.id === id) || { id, name: id };
    // The rows of a folder added by hand meanwhile are left to Added chats
    // (v0.99.3): one place for each folder, never two.
    const st = openRows(vp.looks[id]);
    const body = $("vp-body");
    const parts = [];
    const found = !!(st && st.found);
    const covered = !!(st && st.covered);
    // Nothing left to tick here, and something added: just go on.
    const passOn = vp.mode === "welcome" && covered && vp.extra.length > 0;
    const part = (pid, title, ...kids) => el("section", { class: "vp-part", id: pid, "aria-labelledby": pid + "-title" },
      el("h3", { class: "vp-part-title", id: pid + "-title" }, title), ...kids);

    // a) What we found.
    const what = [];
    if (found && id === PICK_AURORA) what.push(betaNote("vp-aurora-note"));
    if (st && st.looked) {
      what.push(el("p", { class: "small vp-step-path" }, W.lookedIn + " ", el("span", { class: "path", id: "vp-step-path" }, shownPath(st.looked)), " ", showFolderLink(st.lookedRef, "vp-step-show")));
    } else {
      what.push(el("p", { id: "vp-step-line" }, W.lookedNowhere(v.name)));
    }
    if (found) {
      what.push(el("p", { id: "vp-counts", class: "vp-counts" }, el("b", {}, countsLine(id, st.avatars, st.files))));
      if (st.path) what.push(el("p", { id: "vp-sees", class: "ok-line small" }, W.sees(st.files)));
      what.push(el("p", { id: "vp-step-line" }, st.deep
        ? "We looked and these are the places we found chat logs:"
        : "We looked and found chat logs for these avatars:"));
      // The honest words come before the ticks, as everywhere an avatar
      // is turned on: what is saved can't be taken out again.
      what.push(avatarWarnBox("vp-warn", "short"));
      // Aurora's accounts (v0.23.1): one plain line, then a name box
      // under each account.
      if ((st.rows || []).some((r) => r.account)) what.push(el("p", { class: "small vp-name-hint", id: "vp-name-hint" }, NAME_WORDS.hint));
      what.push(pickerRows(st, vp.ticks[id], () => canAdd(id), "vp-r", vp.names[id]));
      if (st.already && st.path) what.push(el("p", { class: "note small", id: "vp-already" }, "Already added: this folder, or one inside it or holding it, is one of your chat folders."));
    } else if (covered) {
      what.push(el("p", { class: "ok-line", id: "vp-covered" }, "You added this folder yourself, or one inside it: see Added chats below. To use " + v.name + "'s own list instead, press Remove there."));
    } else if (st) {
      if (st.error) what.push(el("p", { class: "note small", id: "vp-step-error" }, st.error));
      else if (st.path) what.push(el("p", { class: "note small", id: "vp-sees" }, W.seesNone));
      else if (st.looked) what.push(el("p", { class: "note small", id: "vp-sees" }, W.seesNone));
      if (st.inner) {
        what.push(el("div", { class: "vp-inner", id: "vp-inner" },
          el("p", { class: "small" }, el("b", {}, W.inner), " ", el("span", { class: "path" }, shownPath(st.inner)),
            " (" + (st.innerFiles === 1 ? "1 chat file" : num(st.innerFiles) + " chat files") + ")"),
          button("vp-inner-use", W.innerBtn, "primary pill", () => lookAt(st.inner), W.innerBtn + ": look at the folder inside")));
      }
    }
    parts.push(part("vp-found", W.foundTitle, ...what));

    // The folder box: open for a viewer or folder with no chats, folded
    // for a viewer that was found until Wrong folder? is pressed. A folder opened from
    // the bell (Other) has none: another one is added with the window.
    const given = id === PICK_OTHER;
    const input = el("input", { id: "vp-path", type: "text", spellcheck: "false", placeholder: W.folderBox });
    input.value = vp.paths[id] || "";
    input.addEventListener("keydown", (e) => { if (e.key === "Enter") lookAt(input.value); });
    const row = el("div", { class: "pick-row", id: "vp-pick" },
      el("label", { for: "vp-path", class: "visually-hidden" }, W.folderLabel), input,
      el("button", { type: "button", class: "ghost pill small-btn", "data-browse": "vp-path", id: "vp-browse", "aria-label": "Browse for your chats folder", onclick: () => browse("vp-path") }, "Browse…"),
      button("vp-look", "Look at this folder", "ghost pill small-btn", () => lookAt(input.value)));

    // b) Is this right? One button for a wrong folder, or the stuck-proof panel.
    if (found && !given) {
      const wrong = !!vp.wrong[id];
      const fold = el("details", { class: "vp-other-folder", id: "vp-other-folder" }, el("summary", {}, "Look in another folder for " + v.name), row);
      if (wrong) fold.open = true;
      parts.push(part("vp-right", W.rightTitle,
        el("p", { class: "small" }, W.rightAsk),
        el("div", { class: "vp-wrong" }, button("vp-no", W.no, "ghost pill small-btn", () => wrongFolder(id))),
        wrong ? el("p", { class: "small", id: "vp-sure", role: "status" }, W.noDone) : null,
        fold));
    } else if (!found && !covered) {
      if (!given) parts.push(row);
      if (st) {
        parts.push(stuckPanel({ id: "vp-stuck", viewer: id, name: v.name,
          kind: st.path ? "folder" : st.looked ? "found" : "notfound",
          onChoose: () => given ? addFolder() : browse("vp-path"), onStill: () => next() }));
      }
    }

    // c) Where next: always there.
    const add = passOn ? button("vp-next", "Continue", "primary pill", () => { delete vp.picks[id]; next(); }, "Continue")
      : button("vp-add", "Add the ticked ones", "primary pill", () => addTicked(id), "Add the ticked ones");
    const added = addedSection();
    if (added) parts.push(added);
    parts.push(el("p", { class: "muted small vp-hint", id: "vp-add-hint" }, "Tick at least one to add."));
    parts.push(el("div", { class: "vp-acts", id: "vp-forward", role: "group", "aria-label": W.forwardTitle },
      button("vp-back", "Back", "ghost pill small-btn", back, "Back to the step before"),
      el("span", { class: "grow" }),
      passOn ? null : button("vp-skip", W.skip, "link small", () => { delete vp.picks[id]; next(); }, "Skip " + v.name + ": add nothing from it"),
      vp.mode === "welcome" && vp.onLater ? button("vp-later", W.later, "ghost pill small-btn", later, "Do this later: start with an empty archive") : null,
      add));
    if (vp.mode === "welcome" && vp.onLater) parts.push(el("p", { class: "muted small", id: "vp-later-says" }, W.laterSays));
    body.replaceChildren(...parts);
    canAdd(id);
    progress();
    heading(v.name);
    showFresh();
  }

  // ---------- Added chats (v0.99.3) ----------

  const ADDED_WORDS = {
    title: "Added chats",
    kept: "Folders you added yourself. Keepsake reads the ticked avatars when you press Start.",
    before: "Folders you added yourself. To change or remove one, use Settings > Chats.",
    none: "Nothing is ticked here, so this folder is left out.",
    more: "Add another folder",
    atStart: "Keepsake reads them when you press Start.",
    now: "Keepsake is reading them now.",
    already: "On your list already.",
  };

  // hasAdded says whether there is anything to list there.
  const hasAdded = () => (vp.mode === "welcome" && vp.extra.length > 0) || vp.byHand.length > 0;

  // addedSection lists every folder added by hand: its avatars, each with
  // its chat files, folder and tick, then the folder itself and Remove
  // (off Keepsake's list only). Folders added before are there to look at.
  // more adds Add another folder: on Other's step, the one place for it.
  function addedSection(more) {
    if (!hasAdded()) return null;
    const mine = vp.mode === "welcome" ? vp.extra : [];
    return el("section", { class: "vp-part vp-added", id: "vp-added", "aria-labelledby": "vp-added-title" },
      el("h3", { class: "vp-part-title", id: "vp-added-title", tabindex: "-1" }, ADDED_WORDS.title),
      mine.length ? el("p", { class: "muted small" }, ADDED_WORDS.kept) : null,
      ...mine.map((x, i) => addedOne(x, "vp-a" + i, true)),
      vp.byHand.length ? el("p", { class: "muted small" }, ADDED_WORDS.before) : null,
      ...vp.byHand.map((x, i) => addedOne(x, "vp-b" + i, false)),
      more ? el("p", {}, moreButton(ADDED_WORDS.more)) : null);
  }

  function addedOne(x, id, mine) {
    const fresh = vp.fresh && norm(vp.fresh) === norm(x.path);
    const line = el("p", { class: "ok-line", id: id + "-said", role: fresh ? "status" : null });
    const none = el("p", { class: "note small", id: id + "-none", hidden: "" }, ADDED_WORDS.none);
    const both = el("p", { class: "note small", id: id + "-both", hidden: "" });
    const changed = () => {
      const any = !mine || [...x.ticks.values()].some(Boolean);
      line.hidden = !fresh || !any;
      line.replaceChildren(el("b", {}, "Added: " + pickerCounts(x.rows, mine ? x.ticks : null) + "."), " " + (mine ? ADDED_WORDS.atStart : vp.reading ? ADDED_WORDS.now : ADDED_WORDS.already));
      none.hidden = any;
      both.textContent = mine ? clash(x) : "";
      both.hidden = !both.textContent;
    };
    changed();
    return el("div", { class: "vp-added-one" + (fresh ? " just-added" : ""), id },
      line,
      pickerRows({ rows: x.rows, deep: x.deep }, mine ? x.ticks : null, changed, id),
      none, both,
      el("div", { class: "vp-added-foot" },
        el("span", { class: "small" }, "Folder: ", el("span", { class: "path", id: id + "-path" }, shownPath(x.path))),
        showFolderLink(x.pathRef, id + "-show"),
        mine ? button(id + "-remove", "Remove", "ghost pill small-btn", () => removeAdded(x), "Remove from Keepsake's list: " + shownPath(x.path)) : null));
  }

  // clash is the honest line when an avatar ticked here was left out in a
  // viewer's own list: an avatar is read or not by its name, so ticking it
  // here reads it there too.
  function clash(x) {
    for (const id of vp.steps) {
      const p = vp.picks[id], st = vp.looks[id];
      if (!p || !p.ticked.length || !st || st.deep) continue;
      const r = x.rows.find((y) => x.ticks.get(y.ref) && p.unticked.includes(y.group || y.ref));
      if (r) return "You left " + r.label + " out of " + ((vp.viewers.find((v) => v.id === id) || {}).name || id) + ", but ticked it here. Keepsake reads or skips an avatar by its name, so it will read both folders.";
    }
    return "";
  }

  // removeAdded takes a folder off the guide's list. No file is touched.
  function removeAdded(x) {
    vp.extra = vp.extra.filter((y) => y !== x);
    vp.fresh = "";
    draw();
    const next = $("vp-added-title") || $("vp-add-more") || $("vp-title");
    if (next) next.focus();
  }

  // keep puts a folder on the guide's list and marks it as the new one.
  function keep(x) {
    vp.extra = vp.extra.filter((y) => !nested(y.path, x.path)).concat([x]);
    vp.fresh = x.path;
  }

  // showFresh brings the folder just added into view, once per drawing,
  // with the keyboard on the section's title.
  function showFresh() {
    if (!vp.fresh || !$("vp-added")) return;
    const one = $("vp-added").querySelector(".just-added");
    if (!one) return;
    $("vp-added-title").focus({ preventScroll: true });
    one.scrollIntoView({ block: one.offsetHeight > window.innerHeight * 0.7 ? "start" : "nearest" });
  }

  // openRows is a step's list without the rows of folders added by hand:
  // every row of a folder that is one of them, holds one or is inside one.
  // covered says that nothing else is left.
  function openRows(st) {
    if (!st || !st.found || vp.mode !== "welcome" || !vp.extra.length) return st;
    const roots = st.path ? [st.path] : st.usual || [];
    const taken = roots.filter((r) => vp.extra.some((x) => nested(x.path, r))).map(shownPath);
    if (!taken.length) return st;
    const rows = st.rows.filter((r) => !taken.some((t) => within(r.where, t)));
    return { ...st, rows, found: rows.length > 0, covered: !rows.length,
      avatars: new Set(rows.map((r) => r.group || r.ref)).size, files: rows.reduce((k, r) => k + r.files, 0) };
  }

  // pickerCounts says what is ticked in a list, "4 avatars, 91 chat
  // files"; with no ticks, what is read now.
  function pickerCounts(rows, ticks) {
    const on = (rows || []).filter((r) => ticks ? ticks.get(r.ref) : r.read);
    return n(new Set(on.map((r) => r.group || r.ref)).size, "avatar", "avatars") + ", " + n(on.reduce((k, r) => k + r.files, 0), "chat file", "chat files");
  }
  window.pickerCounts = pickerCounts;

  // wrongFolder opens the folder box with the focus in it.
  function wrongFolder(id) {
    vp.wrong[id] = true;
    drawStep();
    $("vp-browse").focus();
  }

  // pickerRows draws a step's ticked list: one row per avatar, or per
  // folder holding chats (an account's own folder or one of its
  // chat_logs folders). ticks is a Map ref -> ticked, changed in place.
  // Since v0.23.2 an avatar's folders sit under ONE heading for it (its
  // label, an account's key ending, "N folders"), each folder an indented
  // row with its own tick: the picker's Aurora step, and Find my chat
  // logs myself's list, which draws with this too.
  // names, when given, is a Map account ref -> the name typed: each
  // account (v0.23.1) gets one "Name this account" box, in its heading.
  // Since v0.99.3 every avatar has its folder under its name, one with a
  // single folder is one row, and with no ticks (null) the list is only to
  // look at.
  function pickerRows(st, ticks, changed, prefix, names) {
    const list = el("ul", { class: "place-list vp-list", id: prefix + "-rows", "aria-label": st.deep ? "Folders with chat logs" : "Avatars with chat logs" });
    for (const g of folderGroups(st.rows)) {
      const { r, i } = g.items[0];
      if (!g.key || (g.items.length === 1 && !(names && r.account))) {
        list.append(row(r, i, true));
        continue;
      }
      const head = groupHead(r, g.items.length, prefix + "-head-" + i, names && r.account ? nameBox(r, i) : null);
      const folders = el("ul", { class: "vp-folders", id: prefix + "-folders-" + i, "aria-label": "Folders of " + r.label });
      for (const it of g.items) folders.append(row(it.r, it.i, false));
      list.append(el("li", { class: "vp-group", id: prefix + "-group-" + i }, head, whereLine(r.home || r.where, prefix + "-where-" + i), folders));
    }
    return list;

    // row is one row with its tick: an avatar's own row (alone, its name
    // in bold), or a folder under its avatar's heading (the folder).
    function row(r, i, alone) {
      const id = prefix + "-" + i;
      const box = ticks ? el("input", { type: "checkbox", id, "data-ref": r.ref }) : null;
      if (box) {
        box.checked = !!ticks.get(r.ref);
        box.addEventListener("change", () => {
          ticks.set(r.ref, box.checked);
          // The same avatar in two of a viewer's folders has one tick.
          for (const b of list.querySelectorAll("input[data-ref]")) if (b.dataset.ref === r.ref) b.checked = box.checked;
          if (changed) changed();
        });
      }
      const sub = r.kind === "folder" ? (r.sub ? middle(r.sub) : "its own folder") : "";
      const facts = [n(r.files, "chat file", "chat files"), newest(r.newest)].filter(Boolean).join(", ");
      if (box) box.setAttribute("aria-label", r.label + (sub ? ", " + sub : "") + ": " + facts);
      const what = alone
        ? [box ? el("label", { class: "check", for: id }, box, " ", el("b", {}, r.label)) : el("b", {}, r.label), r.keyEnd ? el("span", { class: "acct-end" }, keyEnd(r.keyEnd)) : null]
        : !box ? [el("span", { class: "path vp-sub" }, sub)] : [el("label", { class: "check", for: id }, box, " ", el("span", { class: "path vp-sub" }, sub))];
      return el("li", { class: "vp-row" + (alone ? "" : " vp-indent") },
        ...what,
        el("span", { class: "muted small vp-line" }, facts),
        r.new ? el("span", { class: "badge plain" }, "new") : null,
        r.read ? el("span", { class: "muted small" }, "read now") : !box ? el("span", { class: "muted small" }, "not read") : null,
        showFolderLink(r.folder, prefix + "-show-" + i),
        alone ? whereLine(r.where, prefix + "-where-" + i) : null);
    }

    // nameBox is an account's one name box, in its heading. What is typed
    // is kept in names until Add the ticked ones.
    function nameBox(r, i) {
      const acct = r.group || r.ref;
      const id = prefix + "-name-" + i;
      const input = el("input", { type: "text", id, class: "acct-name", spellcheck: "false", maxlength: "60", "data-acct": acct,
        placeholder: r.default || NAME_WORDS.box, "aria-label": NAME_WORDS.box + ": " + (r.default || r.label) + (r.keyEnd ? ", " + keyEnd(r.keyEnd) : ""),
        "aria-describedby": "vp-name-hint" });
      input.value = names.has(acct) ? names.get(acct) : (r.own || "");
      input.addEventListener("input", () => names.set(acct, input.value));
      return el("div", { class: "vp-name acct-name-row" },
        el("label", { for: id, class: "small" }, NAME_WORDS.box + " "), input);
    }
  }
  window.pickerRows = pickerRows;

  // pickerNames is a step's names typed that differ from the account's
  // own name now, by account ref; null for none.
  function pickerNames(id) {
    const st = vp.looks[id];
    const typed = vp.names[id];
    if (!st || !typed || !typed.size) return null;
    const own = new Map((st.rows || []).filter((r) => r.account).map((r) => [r.group || r.ref, r.own || ""]));
    const out = {};
    for (const [acct, v] of typed) {
      const name = (v || "").trim().replace(/\s+/g, " ");
      if (own.has(acct) && name !== own.get(acct) && name !== "") out[acct] = name;
    }
    return Object.keys(out).length ? out : null;
  }

  // pickerTicks splits a list's refs into ticked and unticked.
  function pickerTicks(ticks) {
    const ticked = [], unticked = [];
    for (const [ref, on] of ticks) (on ? ticked : unticked).push(ref);
    return { ticked, unticked };
  }
  window.pickerTicks = pickerTicks;

  function canAdd(id) {
    if (!$("vp-add")) { $("vp-add-hint").hidden = true; return; } // Continue is there instead
    const ticks = vp.ticks[id];
    const st = openRows(vp.looks[id]);
    const any = !!ticks && !!st && (st.rows || []).some((r) => ticks.get(r.ref));
    const blocked = !!(st && st.already && st.path && !st.rows.some((r) => r.read));
    $("vp-add").disabled = !any || !(st && st.found) || blocked;
    $("vp-add-hint").hidden = any || !(st && st.found);
  }

  async function lookAt(path) {
    path = (path || "").trim();
    const id = vp.steps[vp.at];
    if (vp.look) return;
    if (!path) { say("Type or browse to a folder first.", true); return; }
    const before = vp.paths[id];
    vp.paths[id] = path;
    vp.fresh = "";
    delete vp.wrong[id];
    if (!(await look(id, () => { vp.paths[id] = before || ""; draw(); }))) return;
    const st = vp.looks[id];
    if (st && st.path && vp.mode === "welcome" && kept(st.path, id)) st.already = true;
    draw();
  }

  // pickerPicked is a folder chosen with Browse… (settings.js).
  window.pickerPicked = (path) => lookAt(path);

  async function back() {
    vp.fresh = "";
    if (vp.at <= 0) { vp.at = -1; draw(); return; }
    vp.at--;
    draw();
  }

  async function next() {
    if (vp.look) return;
    vp.fresh = "";
    if (vp.at < vp.steps.length - 1) {
      vp.at++;
      const id = vp.steps[vp.at];
      if (!vp.looks[id] && !(await look(id, () => { vp.at--; draw(); }))) return;
      arrive();
      return;
    }
    finish();
  }

  function finish() {
    if (vp.mode === "welcome") {
      if (vp.onDone) vp.onDone(guidePicks());
      return;
    }
    close();
  }

  // guidePicks are the picks the guide sends with Start.
  function guidePicks() {
    const out = [];
    for (const id of vp.steps) if (vp.picks[id]) out.push(vp.picks[id]);
    return out.concat(vp.extra.map((x) => {
      const pick = { viewer: x.viewer, path: x.path, ...pickerTicks(x.ticks) };
      if (x.names) pick.names = x.names;
      return pick;
    }));
  }
  window.pickerGuidePicks = guidePicks;

  // addTicked is Add the ticked ones: in the guide the ticks are kept
  // until Start; anywhere else they are added and read at once.
  async function addTicked(id) {
    const st = openRows(vp.looks[id]);
    if (!st || !st.found) return;
    const ticks = new Map(st.rows.map((r) => [r.ref, !!vp.ticks[id].get(r.ref)]));
    const { ticked, unticked } = pickerTicks(ticks);
    if (!ticked.length) return;
    delete vp.wrong[id]; // adding from this folder says it is the right one
    const pick = { viewer: id, path: st.path || "", ticked, unticked };
    // The names typed (v0.23.1) go with the ticks: the app saves only the
    // names of accounts with something ticked, as nothing else is read.
    const names = pickerNames(id);
    if (names) pick.names = names;
    if (vp.mode === "welcome" && pick.path) {
      // A folder chosen on the step is added by hand too: it goes to Added
      // chats, highlighted, and the step goes back to its usual place.
      keep({ viewer: id, path: pick.path, pathRef: st.pathRef, deep: st.deep, rows: st.rows, ticks, names: pick.names });
      delete vp.picks[id];
      vp.paths[id] = "";
      vp.looks[id] = null;
      if (!(await look(id, draw))) return;
      draw();
      return;
    }
    if (vp.mode === "welcome") {
      vp.picks[id] = pick;
      await next();
      return;
    }
    $("vp-add").disabled = true;
    let r;
    try { r = await postJSON("/api/picker/add", pick); }
    catch (e) { say(e.message, true); $("vp-add").disabled = false; return; }
    vp.picks[id] = pick;
    if (window.message) message("Added. " + (r.reading ? "Keepsake is reading the ticked ones now." : "Keepsake reads the ticked ones from now on.") + " Nothing in the folders is changed." +
      (pick.names ? " The names you typed are saved; change them any time in Settings > Chats." : ""));
    if (pick.names) await refreshStatus();
    if (window.avatarsChanged) avatarsChanged();
    if (r.reading) { state.refreshAfter = true; poll(); }
    if (window.loadSettings && !$("view-settings").hidden) loadSettings();
    await next();
  }

  // addFolder is Other's step and its Add another folder (v0.99.4):
  // Find my chat logs myself's window, over this one. It closes once a
  // folder is added, and Added chats shows it (v0.99.3): in the guide kept
  // until Start, anywhere else added and being read.
  function addFolder() {
    if (!window.manualOpen) return;
    if (vp.mode === "welcome") {
      manualOpen("welcome", (x) => { keep(x); draw(); });
      return;
    }
    manualOpen("settings", async (x) => {
      try { vp.byHand = (await api("/api/picker")).byHand || []; } catch { /* the list shows it next time */ }
      vp.fresh = x.path;
      vp.reading = x.reading;
      vp.added = true;
      draw();
    });
  }

  // kept says how a folder is already on the guide's list for Start, apart
  // from the step except: "same", "inside" (it is inside one) or "holds"
  // (one is inside it), else "". Outside the guide the app itself says so.
  const norm = (p) => (p || "").replace(/[\\/]+$/, "").replace(/\\/g, "/").toLowerCase();
  const within = (a, b) => { a = norm(a); b = norm(b); return !!a && !!b && (a === b || a.startsWith(b + "/")); };
  const nested = (a, b) => within(a, b) || within(b, a);
  function kept(path, except) {
    const all = vp.extra.map((x) => x.path);
    for (const id of vp.steps) {
      if (id !== except && vp.picks[id] && vp.looks[id]) all.push(...(vp.looks[id].usual || []));
    }
    if (all.some((p) => norm(p) === norm(path))) return "same";
    if (all.some((p) => within(path, p))) return "inside";
    return all.some((p) => within(p, path)) ? "holds" : "";
  }
  window.pickerHas = (path) => vp.mode === "welcome" ? kept(path) : "";

  // ---------- wiring ----------

  $("empty-add-chats").addEventListener("click", () => openPicker());
  $("empty-add-aurora").addEventListener("click", () => openPicker(PICK_AURORA));
  $("picker-window").addEventListener("close", () => {
    // Closing the window gives up a look still running.
    if (vp.look && vp.mode === "window" && !$("picker-window").open) { vp.look.abort(); vp.look = null; }
    if (window.refreshStatus) refreshStatus();
  });
})();
