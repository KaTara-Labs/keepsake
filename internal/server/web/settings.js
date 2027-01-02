// Keepsake: Settings screen.
//
// Uses the helpers in app.js ($, el, api, num, fmtBytes, fmtDuration, poll).
// Like the search page, every name and path is put on the page as text,
// never as HTML.
"use strict";

const PLACE_TEXT = {
  data: {
    title: "Your archive",
    about: "Every chat line Keepsake has copied, in compressed notebooks. This is the one part that cannot be replaced if your original logs are gone, so keep it in a folder on this computer, not in a cloud folder, and back it up.",
    move: "Keepsake copies the whole archive to the new folder, checks every file, then switches. The old folder is left exactly where it is, and is listed here afterwards with Clean up… for when you are happy. If other computers share this archive, change the folder on each of them too.",
  },
  index: {
    title: "Search index",
    about: "A speed-up copy of your archive that makes searches fast. It is big and Keepsake can rebuild it at any time, so keep it on this computer, never in a synced folder. You can put it on another drive if this one is short of space.",
    move: "Keepsake copies the index to the new folder, checks it, switches, then deletes the old index files (they are only a cache).",
  },
  identity: {
    title: "Computer ID",
    about: "A tiny file that tells Keepsake which notebook in the archive belongs to this computer. Keep it on this computer, never in a synced folder: two computers sharing one ID would write to the same notebook.",
    move: "Keepsake copies the file, checks it, then switches. The old copy is left where it was.",
  },
  settings: {
    title: "Settings",
    about: "This screen's choices, kept in this computer's own app folder. It is small and stays put, so Keepsake can always find it.",
  },
};

// CLOUD_WORDS are the warning about a cloud folder for the archive or the
// backups (v0.99.14), in one place: Settings, the guide, a move, a new
// backup folder and the page's own folder list.
const CLOUD_WORDS = Object.freeze({
  first: "Do not use a cloud folder here.",
  data: (service) => "This folder is inside " + service + ". " + service + " can hold a file while Keepsake is writing it, and that can interrupt Keepsake. Your chats are then stored in its cloud too, and they are not encrypted. Keep your archive in a folder on this computer. If you want a copy in the cloud, back up to a local folder and copy that to the cloud yourself.",
  backup: (service) => "This folder is inside " + service + ". " + service + " can hold a file while Keepsake is writing it, and that can stop a backup partway. Your chats are then stored in its cloud too, and they are not encrypted. Back up to a local folder, best on another drive. If you want a copy in the cloud, copy that folder there yourself.",
  inUse: "Nothing is lost, and your archive keeps working where it is. To move it, press Change… and choose a folder on this computer.",
  what: "cloud folder",
  anyway: "Use it anyway",
  other: "Choose another folder",
});

// cloudWarnBox is that warning in the pink box, its first sentence bold so
// it never relies on colour alone. kind is "data" or "backup"; more is what
// goes after it.
function cloudWarnBox(kind, service, id, ...more) {
  return el("p", { class: "keep-warn cloud-warn", id: id || null, tabindex: "-1" }, el("strong", {}, CLOUD_WORDS.first), " " + CLOUD_WORDS[kind](service), ...more);
}

// backupTyped is true while the backup folder box holds something the user
// typed and has not used yet; until then the box shows the current folder.
const set = { view: null, changing: null, awaiting: false, tab: "chats", tabFromServer: true, about: {}, backupTyped: false, stuckHidden: {} };
const MOVE_NAMES = { data: "your archive", index: "the search index", identity: "the computer ID" };

// ---------- look: theme and text size ----------

// applyLook sets the theme and text size on the page. "system" follows the
// computer's light or dark mode, and changes with it: it only ever picks
// plum or light, never KaTara Labs. KaTara Labs is the look Keepsake
// starts in when no theme is saved (v0.13.5).
const darkQuery = window.matchMedia("(prefers-color-scheme: dark)");
let lookNow = { theme: "katara", text: "normal" };
function applyLook(theme, text) {
  lookNow = { theme: theme || "katara", text: text || "normal" };
  const light = lookNow.theme === "light" || (lookNow.theme === "system" && !darkQuery.matches);
  document.documentElement.dataset.look = lookNow.theme === "katara" ? "katara" : light ? "light" : "plum";
  document.documentElement.dataset.text = lookNow.text;
  try { localStorage.setItem("keepsake-look", JSON.stringify(lookSaved())); } catch (e) { /* private window */ }
  for (const [id, v] of [["theme", lookNow.theme], ["text-size", lookNow.text]]) {
    for (const b of $(id).querySelectorAll(".seg")) b.setAttribute("aria-pressed", String(b.dataset.v === v));
  }
  // The Display section's folded line follows the look (v0.23.3); before
  // Settings has loaded there is nothing to fill.
  renderSectionHeads();
}
darkQuery.addEventListener("change", () => applyLook(lookNow.theme, lookNow.text));

// The Welcome guide's look (v0.21.1 fix). In the guide a look is only
// previewed: it is saved at Start. lookHeld is that preview while the guide
// is open ({ theme, saved }, saved being the look really saved), else null.
// Everything that brings the saved look back (each status refresh, Settings
// loading) goes through applySavedLook, which keeps the preview while it is
// held, with the text size as it is now; otherwise a status refresh just
// after a pick put the saved look back ("Rose, then back to another
// theme"). The text size keys save the size with the saved theme, never
// the preview.
let lookHeld = null;
function holdLook(theme) {
  if (!lookHeld) lookHeld = { theme, saved: { theme: lookNow.theme, text: lookNow.text } };
  lookHeld.theme = theme;
  applyLook(theme, lookNow.text);
}
// releaseLook ends the preview: with Start the guide's look stays (it was
// saved), without it the saved look comes back. Either way at today's text
// size.
function releaseLook(started) {
  if (!lookHeld) return;
  const held = lookHeld;
  lookHeld = null;
  applyLook(started ? held.theme : held.saved.theme, lookNow.text);
}
function applySavedLook(theme, text) {
  if (lookHeld) {
    lookHeld.saved = { theme: theme || "katara", text: text || "normal" };
    applyLook(lookHeld.theme, lookNow.text);
    return;
  }
  applyLook(theme, text);
}
// lookSaved is the look to save with other settings: the saved one while
// the guide previews another.
const lookSaved = () => lookHeld ? { theme: lookHeld.saved.theme, text: lookNow.text } : lookNow;
// The server stamps the saved look on the page (no data-look means Match my
// computer), and that wins: a look this browser kept from another run, or
// another settings folder, must not flash up first (v0.13.5). The kept one
// is used only on a page the server did not stamp.
try {
  const root = document.documentElement;
  const saved = root.dataset.text ? { theme: root.dataset.look || "system", text: root.dataset.text }
    : JSON.parse(localStorage.getItem("keepsake-look") || "null");
  if (saved) applyLook(saved.theme, saved.text);
} catch (e) { /* nothing saved */ }

// Ctrl+Plus and Ctrl+Minus (Cmd on a Mac) make the text bigger or smaller
// through the same sizes as Settings, and Ctrl+0 goes back to normal, as
// in other programs. The choice is saved like one made in Settings. In
// Keepsake's own window the web view's zoom is off, so these are the zoom
// keys; in a browser they take the place of its zoom on this page.
const TEXT_ORDER = ["small", "normal", "large", "xlarge"];
document.addEventListener("keydown", async (e) => {
  if (!(e.ctrlKey || e.metaKey) || e.altKey) return;
  const step = { "+": 1, "=": 1, "-": -1, "_": -1, "0": 0 }[e.key];
  if (step === undefined) return;
  e.preventDefault();
  const i = Math.max(0, TEXT_ORDER.indexOf(lookNow.text));
  const next = step === 0 ? "normal" : TEXT_ORDER[Math.min(TEXT_ORDER.length - 1, Math.max(0, i + step))];
  if (next === lookNow.text) return;
  // Saving sends the size warnings too, so they must be known first.
  if (!set.view) await loadSettings();
  if (set.view) savePrefs(lookSaved().theme, next);
});

// ---------- loading ----------

// message shows how something went. Good news and "choose a folder in the
// window that opened" go in the line at the top of the page. A refusal, an
// error or a warning is a popup the user has to dismiss, so it cannot be
// missed (a line at the top of a long page easily is).
function message(text, bad, title) {
  const m = $("set-msg");
  if (bad && text) {
    m.hidden = true;
    noticeBox(title || "Keepsake could not do that", text);
    return;
  }
  m.textContent = text;
  m.className = "set-msg";
  m.hidden = !text;
  if (text) m.scrollIntoView({ block: "nearest" });
}

// noticeBox shows a message in a popup with one OK button and resolves
// when it is closed (OK, Escape or the close gesture all count).
function noticeBox(title, text) {
  const d = $("notice");
  if (d.open) d.close();
  $("notice-title").textContent = title;
  // Messages from the app start in lower case, to fit after "could not";
  // on their own they read better as a sentence.
  const sentence = (t) => t.charAt(0).toUpperCase() + t.slice(1) + (/[.!?]$/.test(t) ? "" : ".");
  $("notice-text").replaceChildren(...String(text).split("\n").filter(Boolean).map((t) => el("p", {}, sentence(t))));
  d.showModal();
  return new Promise((resolve) => d.addEventListener("close", () => resolve(), { once: true }));
}

async function loadSettings() {
  // Only the newest load is drawn (v0.23.6). Settings is asked for from
  // many places, and an answer worked out while a backup was still
  // running could arrive after the one asked for when it ended, and put
  // "No backup to this folder yet." back for a while (seen once on the
  // Windows release candidate).
  const seq = set.loadSeq = (set.loadSeq || 0) + 1;
  let v;
  try { v = await api("/api/settings"); } catch (e) { if (seq === set.loadSeq) message(e.message, true); return; }
  if (seq !== set.loadSeq) return;
  set.view = v;
  loadLeftovers();
  // The first load after opening Settings without a tab named in the
  // address opens the tab used last on this computer.
  if (set.tabFromServer) { set.tabFromServer = false; selectTab(v.tab, false); }
  // Each part is drawn on its own (v0.21.1 fix): one that fails must never
  // stop the parts after it. A name clash with the guide's code once made
  // the third part throw, so Imported chats always said "No imports yet".
  // The warning gives a count only.
  let failed = 0;
  const parts = settingsParts(v);
  for (const draw of parts) {
    try { draw(); } catch (e) { failed++; }
  }
  if (failed) console.warn("Settings: " + failed + " of " + parts.length + " parts could not be shown");
  // v0.23.3: each section's one-line summary and badge, then, for a jump
  // to a section, the scroll again now that the lists above it are drawn.
  renderSectionHeads();
  if (set.pendingScroll) {
    const at = set.pendingScroll;
    set.pendingScroll = null;
    if (document.contains(at)) scrollToSection(at);
  }
}

// renderSearchMode shows when the search box looks (v1.2.7), on the line
// under the box and in Settings alike. app.js calls it with every status
// too, so the gold tag comes as soon as the archive is that big.
let searchNow = null;
window.searchSaves = 0; // goes up with every press, for refreshStatus
function renderSearchMode(m) {
  if (!m) return;
  searchNow = m;
  for (const r of $("search-mode").querySelectorAll("input")) r.checked = r.value === m.mode;
  for (const b of $("search-when").querySelectorAll(".when")) b.setAttribute("aria-pressed", String(b.dataset.when === m.mode));
  $("search-tag").hidden = $("search-when-tag").hidden = !m.recommend;
  $("search-note").hidden = $("search-when-note").hidden = !m.switched;
}

// saveSearchMode is a click on either choice. Clicking the one that is on
// already counts too: from then on it is the user's own.
async function saveSearchMode(mode) {
  try {
    window.searchSaves++;
    const m = await postJSON("/api/settings/search", { mode });
    window.searchSaves++;
    if (state.status) state.status.search = m;
    renderSearchMode(m);
    renderSectionHeads();
    searchModeChanged();
    if (!$("view-settings").hidden) message(mode === "type" ? "Saved. Names that match appear while you type. Pick one, or press Enter to search every line." : "Saved. Keepsake searches when you press Enter.");
  } catch (e) { renderSearchMode(searchNow); message(e.message, true); }
}

// settingsParts lists what loadSettings draws, in order, each on its own.
function settingsParts(v) {
  return [
    () => renderLogs(v),
    () => renderAvatarList(v),
    () => renderPlaces(v),
    () => renderSize(v),
    () => renderFirestorm(v),
    () => renderComputers(v),
    () => renderImports(v),
    () => renderAuto(v),
    () => { $("rezbanner-on").checked = !!v.rezdayBanner; },
    () => renderSearchMode(v.search),
    () => { renderAppCheck(); loadAppCheck(); },
    () => loadDebug(),
    () => { renderDates(); loadDates(); },
    () => renderBackup(v),
    () => renderParcels(v),
    () => renderTidy(v),
    () => { if (v.lastCheck && !set.checkShown) renderCheck(v.lastCheck); },
    () => renderNearbyWarning(),
    () => applySavedLook(v.theme, v.textSize),
    () => {
      const sec = Math.max(5, Math.round(v.lines / 600000 * 40));
      $("rebuild-time").textContent = v.lines
        ? "For your " + num(v.lines) + " lines it takes roughly " + fmtDuration(sec) + " on a typical PC, with a progress bar. You can keep searching meanwhile."
        : "";
    },
  ];
}

// ---------- chat log folders ----------

// VIEWER_NAMES are what a chat log folder is called by its viewer (the
// picker's rows).
const VIEWER_NAMES = Object.freeze({ secondlife: "Second Life Viewer", firestorm: "Firestorm", aurora: "Aurora", other: "A folder of your own" });

// logsPath is a folder on one line: where there is no room for all of it
// the middle is cut, never the end, which tells folders apart.
function logsPath(path, id) {
  const cut = Math.max(0, path.length - 24);
  return el("span", { class: "path logs-path", id: id || null }, el("span", {}, path.slice(0, cut)), el("span", {}, path.slice(cut)));
}

// renderLogs lists what Keepsake reads (v0.99.7): under each chat log
// folder's name one line per avatar, with its tick, name, chat files and
// folder. An avatar with several folders has a line for each under its name.
function renderLogs(v) {
  $("logs-locked").hidden = !v.logsLocked;
  $("logs-locked").textContent = v.logsLocked
    ? "These folders were set with the " + v.logsLocked + " option for this run. Start Keepsake without it to change them here." : "";
  $("logs-pick").hidden = !!v.logsLocked;
  const list = $("logs");
  list.replaceChildren();
  showJustAdded();
  if (!v.logs || !v.logs.length) list.append(el("li", {}, el("span", { class: "muted" }, "No chat log folder yet. Press Add chats below.")));
  (v.logs || []).forEach((f, n) => {
    // line is one avatar, or one of its folders (sub) under its name.
    const line = (r, i, sub) => {
      const id = "logs-folder-" + n + "-" + i;
      const box = el("input", { type: "checkbox", id, "data-ref": r.ref });
      box.checked = !!r.read;
      box.disabled = !!v.logsLocked || !f.exists;
      box.setAttribute("aria-label", "Read " + r.label + (sub ? ", " + (r.sub || "its own folder") : "") + ", " + (r.files === 1 ? "1 chat file" : num(r.files) + " chat files"));
      box.addEventListener("change", () => r.kind === "folder" ? setLogFolder(f.path, r, box) : useAvatar({ name: r.ref, label: r.label }, box));
      return el("li", { class: "logs-line" + (sub ? " logs-sub" : "") },
        el("label", { class: "check", for: id }, box, " ", sub ? el("span", { class: "path" }, r.sub || "its own folder") : el("b", {}, r.label)),
        !sub && r.keyEnd ? el("span", { class: "acct-end" }, keyEnd(r.keyEnd)) : null,
        el("span", { class: "muted small logs-files" }, r.files === 1 ? "1 chat file" : num(r.files) + " chat files"),
        r.new ? el("span", { class: "badge plain" }, "new") : null,
        sub ? null : logsPath(r.where, "logs-where-" + n + "-" + i),
        showFolderLink(r.folder, "logs-show-" + n + "-" + i));
    };
    const lines = folderGroups(f.folders).flatMap((g) => {
      if (g.items.length === 1) return [line(g.items[0].r, g.items[0].i, false)];
      const { r, i } = g.items[0];
      return [el("li", { class: "logs-line", id: "logs-group-" + n + "-" + i },
        groupHead(r, g.items.length, "logs-head-" + n + "-" + i), logsPath(r.home || r.where, "logs-where-" + n + "-" + i)),
      ...g.items.map((it) => line(it.r, it.i, true))];
    });
    const fresh = set.justAdded && samePath(set.justAdded.path, f.path);
    list.append(el("li", { class: "logs-row" + (fresh ? " just-added" : "") },
      el("div", { class: "logs-head" },
        el("b", {}, f.viewer || VIEWER_NAMES[f.pick] || VIEWER_NAMES.other),
        f.beta ? betaPill("logs-beta-" + n) : null,
        f.default ? el("span", { class: "badge plain", "data-tip": "Firestorm's usual folder, which Keepsake uses because no folder was chosen. Press Add chats to choose your own." }, "Usual folder") : null,
        f.exists ? null : el("span", { class: "badge gone" }, "Folder not found"),
        // Its own path only where no avatar's line shows one.
        lines.length ? null : logsPath(shownPath(f.path)),
        el("span", { class: "grow" }),
        f.exists && !lines.length ? showFolderLink(f.ref, "logs-show-" + n) : null,
        // Remove takes the folder off the list; it asks first and says so.
        v.logsLocked ? null : el("button", { type: "button", class: "ghost pill small-btn", id: "logs-remove-" + n, "aria-label": "Remove from Keepsake's list: " + shownPath(f.path),
          "data-tip": "Take this folder off Keepsake's list. No files are deleted: nothing in the folder is changed, and chats already copied stay in your archive.", onclick: () => removeLog(f.path) }, "Remove")),
      lines.length ? el("ul", { class: "logs-lines", id: "logs-folders-" + n, "aria-label": "Avatars in " + shownPath(f.path) }, ...lines) : null,
      // A folder that is there but holds no chats yet gets the same calm
      // panel as the picker (v0.22.6), so nobody is left wondering.
      f.exists && !f.avatars && !set.stuckHidden[f.path] ? logsStuck(f, n) : null));
  });
}

// logsStuck is the stuck-proof panel for a chat log folder with no
// avatars yet: choose the right folder opens the picker at its viewer's
// step, Hide this for now folds it away for this visit. Nothing is removed.
function logsStuck(f, n) {
  const pick = f.pick || "other";
  return el("div", { class: "logs-stuck" }, stuckPanel({
    id: "logs-stuck-" + n, viewer: pick, name: pick === "other" ? "this folder" : VIEWER_NAMES[pick] || "this folder", kind: pick === "other" ? "folder" : "found",
    chooseLabel: HELP_WORDS.settingsChoose, onChoose: () => openPicker(pick),
    stillLabel: HELP_WORDS.settingsStill, stillSays: HELP_WORDS.settingsStillSays,
    onStill: () => { set.stuckHidden[f.path] = true; loadSettings(); },
  }));
}

// setLogFolder ticks or unticks one folder inside a chat log folder read
// with its subfolders (v0.22.2). Untick asks first, as Stop reading does.
async function setLogFolder(root, r, box) {
  if (!box.checked) {
    const ok = await confirmBox("Stop reading this folder?",
      [r.label + ": " + (r.sub || "its own folder"), "Keepsake will stop reading new chats from it. Everything already copied into your archive stays, and nothing in the folder is changed."],
      "Stop reading it");
    if (!ok) { box.checked = true; return; }
  }
  try {
    const res = await postJSON("/api/settings/logs", { action: "folder", path: root, ref: r.ref, on: box.checked });
    message(box.checked ? "Keepsake reads this folder from now on." : "Stopped. Chats already archived from it are kept.");
    if (box.checked && res && res.reading) { state.refreshAfter = true; poll(); }
  } catch (e) { message(e.message, true); box.checked = !box.checked; }
  loadSettings();
}

async function removeLog(path) {
  const ok = await confirmBox("Stop reading this folder?",
    [shownPath(path), "Keepsake will stop reading new chats from it. Everything already copied into your archive stays, and nothing in the folder is changed."],
    "Stop reading it");
  if (!ok) return false;
  try { await postJSON("/api/settings/logs", { action: "remove", path }); message("Removed. Chats already archived from it are kept."); }
  catch (e) { message(e.message, true); loadSettings(); return false; }
  if (set.justAdded && samePath(set.justAdded.path, path)) set.justAdded = null;
  loadSettings();
  return true;
}

// samePath says whether two folder paths are the same words, whatever the
// letter case and the slashes.
function samePath(a, b) {
  const plain = (p) => String(p || "").replace(/\\/g, "/").replace(/\/+$/, "").toLowerCase();
  return plain(a) === plain(b);
}

// ---------- avatars (v0.21.0) ----------

// HONEST is said wherever an avatar is turned off: what is already saved
// stays, and can't be separated out.
const HONEST = "Chats Keepsake has already saved stay in your archive. Turning an avatar off stops new lines and hides it from search, but its saved lines can't be separated out. Delete everything is the only way to remove them.";

// renderAvatarList is Settings, Chats, Avatars: one row per avatar with
// its chat files, newest chat and a "Use this avatar" switch.
function renderAvatarList(v) {
  const av = v.avatars || {};
  const list = $("avatars-list");
  $("avatars-warn").hidden = !av.warn;
  $("avatars-warn").textContent = av.warn || "";
  list.replaceChildren();
  const rows = av.avatars || [];
  if (!rows.length) list.append(el("li", {}, el("span", { class: "muted" }, "No avatar found yet. Keepsake lists your avatars here once it finds their chat folders.")));
  rows.forEach((a, n) => {
    const facts = [];
    facts.push(a.here ? (a.files === 1 ? "1 chat file" : num(a.files) + " chat files") : "No folder on this computer");
    if (a.newest) facts.push("newest chat " + new Date(a.newest).toLocaleDateString(REGION.locale, { day: "numeric", month: "long", year: "numeric" }));
    const id = "av-use-" + n;
    const box = el("input", { type: "checkbox", id, class: "av-use" });
    box.checked = !!a.on;
    box.disabled = !!a.locked;
    box.addEventListener("change", () => useAvatar(a, box));
    // An Aurora account (v0.21.2) shows its label, never its key, with
    // its key's ending beside it (v0.23.2: "Aurora account 1 ending in
    // 3ff23") and the Beta tag. Every avatar (v0.23.2) can be given a name
    // Keepsake shows: Name this account, or Show this avatar as; its
    // original name stays in the small print ("known as …"). Since v0.23.3
    // the row has ONE Rename button, which opens the same Rename window as
    // the chip's right-click (no name box and Save on every row).
    const label = a.label || avLabel(a.name);
    const renameId = "av-rename-" + n;
    // data-avatar is the avatar's own name (its folder or account key),
    // which a rename never changes: the list re-sorts by shown name, so
    // the id's number may belong to another avatar after the redraw.
    const rename = el("button", { type: "button", class: "ghost pill small-btn av-rename", id: renameId, "data-avatar": a.name,
      "aria-label": NAME_WORDS.renameLabel(label), "data-tip": NAME_WORDS.renameTip(!!a.account),
      onclick: () => renameAvatar(a.name, { via: "", info: a, done: (r) => renamedHere(r, a.name) }) }, NAME_WORDS.rename);
    list.append(el("li", { class: "av-row" },
      el("span", { class: "grow" },
        el("b", {}, label), " ",
        a.account && a.keyEnd ? el("span", { class: "acct-end", id: "av-end-" + n }, keyEnd(a.keyEnd)) : null, a.account && a.keyEnd ? " " : null,
        a.beta ? betaPill("av-beta-" + n) : null, a.beta ? " " : null,
        a.new ? el("span", { class: "badge plain", "data-tip": YOUR_AVATAR.newTip }, "New") : null,
        !a.on && !a.new ? el("span", { class: "badge gone", "data-tip": "Not read, and hidden from search." }, "Off") : null,
        el("br"), el("span", { class: "muted small" }, facts.join(" · ")),
        a.own ? el("span", { class: "muted small known-as", id: "av-known-" + n }, " · " + NAME_WORDS.knownAs(a.default)) : null,
        // The names it had before (v1.2.3).
        (a.also || []).length ? el("span", { class: "small known-as av-also-names" }, OWN_NAMES.row(a.also)) : null,
        ...(a.where || []).map((w, i) => whereLine(w, "av-where-" + n + "-" + i)),
        a.beta ? betaNote("av-beta-note-" + n) : null,
        // Don't show again (v1.2.1), turned back on here.
        a.nearbyQuiet ? nearbyQuietLine(a.name, label, n) : null),
      rename,
      el("button", { type: "button", class: "ghost pill small-btn av-also", "data-avatar": a.name, "aria-label": OWN_NAMES.buttonLabel(label), "data-tip": OWN_NAMES.tip,
        onclick: () => openOwnNames(a) }, OWN_NAMES.button),
      el("label", { class: "inline", for: id, "data-tip": a.locked ? "Keepsake needs at least one avatar to read." : "On: Keepsake reads this avatar. Off: it is not read and is hidden from search." }, box, " Use this avatar")));
  });
}

// settingsAvatar is an avatar's row as Settings last loaded it.
function settingsAvatar(name) {
  return (((set.view || {}).avatars || {}).avatars || []).find((a) => a.name === name) || null;
}

// nearbyQuietLine is the line on an avatar's row while its nearby chat
// warning is off.
function nearbyQuietLine(name, label, n) {
  return el("span", { class: "small nearby-quiet" }, NEARBY_WARN.off + ". ",
    el("button", { type: "button", class: "link small", id: "av-nearby-" + n, "aria-label": NEARBY_WARN.again + " about nearby chat: " + label, onclick: () => warnNearbyAgain(name, label) }, NEARBY_WARN.again));
}

// warnNearbyAgain turns an avatar's nearby chat warning back on.
async function warnNearbyAgain(name, label) {
  try { await postJSON("/api/avatars/nearby", { name, on: true }); } catch (e) { message(e.message, true); return; }
  message("Keepsake warns you again if nearby chat stops being saved for " + label + ".");
  await refreshStatus();
  await loadSettings();
}

// renamedHere is how a name given with a Settings row's Rename button is
// told: the usual line at the top, the list drawn again, and the keyboard
// back on that avatar's Rename button. The list is sorted by shown name,
// so a new name (or Back to the original name) can move the avatar to
// another row: its button is found by the avatar's own name, never by
// its row number (v0.23.4). Focus is only moved when the redraw lost it,
// and not at all if the avatar's row is gone.
async function renamedHere(r, name) {
  message(NAME_WORDS.saved(r));
  await loadSettings();
  const again = avatarRenameButton(name);
  if (again && (document.activeElement === document.body || !document.contains(document.activeElement))) again.focus();
}

// avatarRenameButton is the Rename button on an avatar's row in Settings,
// Chats, Your avatars, by the avatar's own name.
function avatarRenameButton(name) {
  return [...document.querySelectorAll("#avatars-list .av-rename")].find((b) => b.dataset.avatar === name) || null;
}

// useAvatar turns an avatar on or off. Both ask first: off with the honest
// words about what stays in the archive, on with the warning that reading
// it in can't be undone (AVATAR_ON). Cancel leaves the switch as it was.
async function useAvatar(a, box) {
  const on = box.checked;
  const label = a.label || avLabel(a.name);
  if (!on) {
    const ok = await confirmBox(YOUR_AVATAR.offTitle(label),
      ["Keepsake will stop reading this avatar's chats and teleports, and hide it from search, the Your avatar row and the lists on the Search page. Nothing in your chat log folders is changed.", HONEST],
      "Turn it off");
    if (!ok) { box.checked = true; return; }
  } else if (!(await confirmAvatarOn(label))) { box.checked = false; return; }
  let r;
  try { r = await postJSON("/api/avatars/use", { name: a.name, on }); }
  catch (e) { box.checked = !on; message(e.message, true); return; }
  message(on
    ? (r.reading ? "Turned on. Keepsake is reading " + label + "'s chats now." : "Turned on. " + label + "'s chats are read the next time Keepsake checks for new chats.")
    : "Turned off. " + label + " is no longer read and is hidden from search. Its saved chats stay in your archive.");
  if (window.avatarsChanged) avatarsChanged(); else loadSettings();
}

// ---------- where Keepsake keeps things ----------

// renderPlaces shows each folder as one compact row: name, tags, size,
// path and buttons. The longer explanation of what the folder is waits
// behind a small "What is this?" link, so the four rows fit on one screen.
function renderPlaces(v) {
  const box = $("places");
  box.replaceChildren();
  for (const p of v.places) {
    const t = PLACE_TEXT[p.key];
    const badges = [];
    const badge = (cls, text, tipText) => el("span", { class: "badge " + cls, "data-tip": tipText }, text);
    // The chat log folder's tag says "you have not chosen one"; these say
    // "you have not moved it", which is what Default means for them.
    if (p.default) badges.push(badge("plain", p.key === "settings" ? "Fixed place" : "Default place (you have not moved it)",
      p.key === "settings" ? "This folder always stays in this computer's own app folder, so Keepsake can find it." : "Keepsake's standard place for this. Use Change… to move it."));
    if (p.cloud) badges.push(badge("cloud", "In " + p.cloud, "This folder is inside " + p.cloud + ", which copies it to the internet and your other computers."));
    if (p.key === "data") badges.push(badge("ok", "Backed up by the Backup button", "Back up now (below) copies this folder. It is the one part that cannot be rebuilt."));
    if (p.key === "index") badges.push(badge("plain", "Not backed up: rebuildable", "Not needed in a backup: Keepsake can build it again from your archive."));
    // A warning is never tucked away behind "What is this?".
    const warn = p.cloud && p.key === "data" ? cloudWarnBox("data", p.cloud, "cloud-data", " " + CLOUD_WORDS.inUse) : p.cloud && (p.key === "index" || p.key === "identity")
      ? el("p", { class: "note small" }, "This is inside " + p.cloud + ". It should stay on this computer only. Move it to a folder that is not synced.") : null;
    const locked = p.locked ? el("p", { class: "note small" }, "Set with the " + p.locked + " option for this run. Start Keepsake without it to change it here.") : null;
    const aboutId = "about-" + p.key;
    const about = el("p", { class: "muted small about", id: aboutId }, t.about);
    about.hidden = !set.about[p.key];
    const whatBtn = el("button", { type: "button", class: "link small", "aria-expanded": String(!!set.about[p.key]), "aria-controls": aboutId,
      onclick: (e) => {
        set.about[p.key] = !set.about[p.key];
        about.hidden = !set.about[p.key];
        e.currentTarget.setAttribute("aria-expanded", String(!!set.about[p.key]));
      } }, "What is this?");
    const row = el("div", { class: "place-row", id: "place-" + p.key },
      el("div", { class: "place-head" },
        el("h3", {}, t.title), ...badges, el("span", { class: "grow" }),
        el("span", { class: "muted small size" }, fmtBytes(p.bytes))),
      el("div", { class: "place-body" },
        el("span", { class: "path grow" }, shownPath(p.path)),
        el("button", { type: "button", class: "ghost pill small-btn", onclick: () => revealFolder(p.key, 0) }, "Show in folder"),
        p.movable ? el("button", { type: "button", class: "ghost pill small-btn", onclick: () => openChange(p.key) }, "Change…") : null,
        whatBtn),
      warn, locked, about);
    if (set.changing === p.key) row.append(changeBox(p));
    box.append(row);
  }
}

// changeBox is the inline form for choosing a new folder.
function changeBox(p) {
  const id = "move-" + p.key;
  return el("div", { class: "change" },
    el("p", { class: "small" }, PLACE_TEXT[p.key].move),
    el("div", { class: "pick-row" },
      el("label", { for: id, class: "visually-hidden" }, "New folder for " + PLACE_TEXT[p.key].title),
      el("input", { id, type: "text", spellcheck: "false", placeholder: "New folder path" }),
      el("button", { type: "button", class: "ghost pill small-btn", "data-browse": id, onclick: () => browse(id), "data-tip": "Open your computer's folder window to pick the new folder." }, "Browse…"),
      el("button", { type: "button", class: "primary pill small-btn", onclick: () => startMove(p.key, $(id).value.trim(), false), "data-tip": "Asks first, then copies, checks and switches." }, "Move here"),
      el("button", { type: "button", class: "ghost pill small-btn", onclick: () => { set.changing = null; renderPlaces(set.view); }, "data-tip": "Close this without moving anything." }, "Cancel")));
}

// openChange shows the move form and opens the system folder window at
// once; the form stays for typing a path or trying again.
function openChange(key) {
  set.changing = key;
  renderPlaces(set.view);
  $("move-" + key).focus();
  browse("move-" + key);
}

async function startMove(what, to, allowCloud) {
  if (!to) { message("Type or browse to a folder first.", true); return; }
  if (!allowCloud) {
    const t = PLACE_TEXT[what];
    const ok = await confirmBox("Move " + MOVE_NAMES[what] + "?",
      ["To: " + to, t.move, "Nothing changes until the copy has been checked, and you can cancel at any point."], "Move");
    if (!ok) return;
  }
  let r;
  const waiting = busyNote("the move");
  try { r = await postJSON("/api/move", { what, to, allowCloud }); } catch (e) { waiting(); message(e.message, true); return; }
  waiting();
  if (r.cloud) {
    const go = await confirmBox("That folder is in " + r.cloud,
      what === "data" ? [cloudWarnBox("data", r.cloud)] : [r.warning, what === "index"
        ? "The search index is big, changes all the time and can be rebuilt, so it should never be synced: it would slow syncing and could be damaged by it. Choose a folder that is not synced."
        : "The computer ID must stay on this computer. If it synced, another computer could pick it up and both would write to the same notebook."],
      "Move there anyway", CLOUD_WORDS.other, true);
    if (go) startMove(what, to, true);
    return;
  }
  set.changing = null;
  set.awaiting = true;
  // A small job can end before the page first looks; this makes poll
  // report it anyway instead of taking it for an automatic update.
  state.refreshAfter = true;
  message("");
  window.scrollTo({ top: 0 }); // the progress panel is at the top
  poll();
}

function moveResult(r) {
  if (!r || r.job !== "move") return;
  const t = PLACE_TEXT[r.what];
  if (r.ok) {
    // v0.23.6: nothing is left for the user to clear away outside the
    // app. The archive's old copy is listed under Where Keepsake keeps
    // things, with Clean up…; the computer ID's old file names this same
    // computer and does no harm.
    const old = !r.oldKept ? ""
      : r.what === "data" ? " The old copy is still at " + r.from + ". It is listed under Where Keepsake keeps things, with Show me this folder and Clean up… for when you are happy."
      : " The old copy is still at " + r.from + "; it names this same computer and does no harm.";
    message(t.title + " moved to " + r.to + "." + old);
    if (r.oldKept && r.what === "data") openSectionFor("oldcopies", { scroll: false });
  } else if (r.cancelled) {
    message("Move cancelled. Nothing was changed: Keepsake still uses " + r.from + ".");
  } else {
    message("The move did not finish, so nothing was changed: " + r.error, true);
  }
}

// ---------- archive size ----------

function renderSize(v) {
  const w = v.watch;
  $("size-notice").value = v.noticeMB;
  $("size-warn").value = v.warnMB;
  if (!w) { $("size-now").textContent = "The size is checked after each check for new chats."; return; }
  const bits = ["Your archive is " + fmtBytes(w.bytes) + (w.cloud ? ", inside " + w.cloud + "." : ", in a folder that is not synced.")];
  if (w.growth && w.growth.days > 0) {
    bits.push(w.growth.bytes > 0
      ? "It grew " + fmtBytes(w.growth.bytes) + " in the last " + (w.growth.days === 1 ? "day" : w.growth.days + " days") + "."
      : "It has not grown in the last " + (w.growth.days === 1 ? "day" : w.growth.days + " days") + ".");
  }
  if (w.level === "notice" || w.level === "warning") {
    bits.push("Move the archive to a folder on this computer that is not synced: Where Keepsake keeps things, Your archive, Change….");
  } else if (w.level === "disk") {
    bits.push("That is large for one drive; make sure it has room, or move the archive to a bigger drive.");
  } else if (w.cloud) {
    bits.push("Notice at " + fmtBytes(w.notice) + ", warning at " + fmtBytes(w.warn) + ".");
  }
  $("size-now").textContent = bits.join(" ");
}

// ---------- Firestorm's own folder, for Travel (v0.19.0) ----------

// renderFirestorm says which folder Travel reads teleport_history.txt
// from, and whether it is there. The folder is only ever read.
function renderFirestorm(v) {
  const f = v.firestorm || {};
  const where = f.path ? (f.chosen ? "Travel reads from the folder you chose: " : "Travel reads from Firestorm's usual folder: ") : "";
  const parts = [];
  if (f.path) parts.push(where, el("span", { class: "path" }, shownPath(f.path)), f.exists ? "." : ". That folder is not there right now.");
  else parts.push("Keepsake doesn't know Firestorm's usual folder on this computer. Choose it below.");
  if (v.picturesBytes > 0) parts.push(" Pictures (friends' and trips') use " + fmtBytes(v.picturesBytes) + ".");
  $("fs-now").replaceChildren(...parts);
  $("firestorm-default").hidden = !f.chosen;
}

async function setFirestorm(path) {
  try {
    await postJSON("/api/settings/firestorm", { path });
    $("firestorm-path").value = "";
    message(path ? "Saved. Travel reads Firestorm's teleport list from that folder. Nothing in it is changed." : "Saved. Travel reads from Firestorm's usual folder again.");
    if (window.travelChanged) travelChanged();
  } catch (e) { message(e.message, true); }
  loadSettings();
}

async function saveLevels(noticeMB, warnMB) {
  try {
    await postJSON("/api/settings/prefs", { textSize: lookNow.text, theme: lookSaved().theme, noticeMB, warnMB });
    message("Size levels saved.");
  } catch (e) { message(e.message, true); }
  loadSettings();
  refreshStatus();
}

// ---------- computers ----------

function renderComputers(v) {
  const body = $("computers");
  body.replaceChildren();
  for (const c of v.computers || []) {
    const when = c.updated && !c.updated.startsWith("0001") ? fmtStamp(c.updated) : "Not yet";
    body.append(el("tr", {},
      el("td", {}, c.name, " ", c.id === v.thisComputer ? el("span", { class: "badge ok", "data-tip": "The computer you are using now." }, "This computer") : null),
      el("td", {}, when),
      el("td", { class: "num" }, num(c.files)),
      el("td", { class: "num" }, fmtBytes(c.bytes))));
  }
}

// ---------- import chats (v0.20.0) ----------

// renderImports lists the imports in Settings, Storage and backup.
function renderImports(v) {
  const list = v.imports || [];
  $("imports-none").hidden = list.length > 0;
  $("imports-wrap").hidden = !list.length;
  $("imports").replaceChildren(...list.map((im) => el("tr", {},
    el("td", {}, new Date(im.at).toLocaleDateString(REGION.locale, { day: "numeric", month: "long", year: "numeric" })),
    el("td", { class: "num" }, num(im.lines)),
    el("td", { class: "num" }, num(im.files)),
    el("td", { class: "num" }, fmtBytes(im.bytes)))));
}

const imp = { checked: "", typed: "", look: null }; // the folder the preview shown is for, as checked and as typed

// importOpen opens the Import chats window, empty.
function importOpen() {
  imp.checked = "";
  imp.typed = "";
  $("import-path").value = "";
  $("import-result").replaceChildren();
  $("import-add").disabled = true;
  $("import").showModal();
  $("import-path").focus();
}

// importLook reads the folder in the box and shows what it holds. Nothing
// is written.
async function importLook() {
  const path = $("import-path").value.trim();
  const box = $("import-result");
  if (imp.look) return;
  imp.checked = "";
  $("import-add").disabled = true;
  if (!path) { box.replaceChildren(el("p", { class: "note" }, "Type or browse to a folder first.")); return; }
  const look = imp.look = startLook({ id: "import-working", words: LOOK_WORDS.chats, counts: true });
  box.replaceChildren(look.box);
  look.box.scrollIntoView({ block: "nearest" });
  lookBusy("import", true);
  let v;
  try { v = await postJSON("/api/import/preview", { path, look: look.id }, look.signal); }
  catch (e) { if (!look.over) box.replaceChildren(el("p", { class: "note" }, sentence(e.message))); return; }
  finally {
    look.end();
    if (imp.look === look) { imp.look = null; lookBusy("import", false); }
  }
  if (look.over) return; // Cancel was pressed meanwhile
  box.replaceChildren(...importWords(v));
  imp.checked = v.path;
  imp.typed = path;
  imp.have = v.have || 0; // lines already in the archive: the import skips them
  $("import-add").disabled = !(v.new > 0);
}

// sentence starts a message with a capital and ends it with a full stop.
function sentence(t) {
  t = String(t || "").trim();
  if (!t) return "";
  t = t[0].toUpperCase() + t.slice(1);
  return /[.!?]$/.test(t) ? t : t + ".";
}

// importWords says what the preview found, in plain words.
function importWords(v) {
  const about = v.about ? "about " : "";
  const out = [];
  const lines = (n) => n === 1 ? "1 line" : num(n) + " lines";
  const files = (n) => n === 1 ? "1 chat file" : num(n) + " chat files";
  if (v.new > 0) {
    out.push(el("p", {}, el("b", {}, sentence((v.about ? "About " : "") + lines(v.new) + " would be added to your archive"))));
  } else {
    out.push(el("p", { class: "ok-line" }, "Nothing new: every line in this folder is already in your archive."));
  }
  const facts = [
    "Found " + files(v.files) + " with " + lines(v.lines) + ".",
    sentence(about + lines(v.new) + " new"),
    sentence(about + lines(v.have) + " already in your archive"),
  ];
  if (v.twice) facts.push(sentence(lines(v.twice) + " in this folder more than once (counted once)"));
  if (v.unreadable) facts.push(sentence((v.unreadable === 1 ? "1 file" : num(v.unreadable) + " files") + " could not be read (left out)"));
  if (v.notChat) facts.push(sentence((v.notChat === 1 ? "1 file" : num(v.notChat) + " files") + " named like chat logs are Firestorm's own lists (left out)"));
  out.push(el("ul", { class: "import-facts" }, ...facts.map((f) => el("li", {}, f))));
  const avs = v.avatars || [];
  if (avs.length) {
    out.push(el("p", { class: "small" }, (avs.length === 1 ? YOUR_AVATAR.row + ": " : YOUR_AVATAR.section + ": "),
      ...avs.flatMap((a, i) => [i ? ", " : "", el("b", {}, avLabel(a.name)), " (" + (a.guessed || v.building ? "about " : "") + lines(a.new) + " new" + (a.known ? "" : "; new to Keepsake, added under this folder name") + (a.off ? "; hidden: you turned this avatar off" : "") + ")"])));
  }
  if (v.guessed) out.push(el("p", { class: "muted small" }, "Why “about”: " + (v.guessed === 1 ? "1 new line here has" : num(v.guessed) + " new lines here have") +
    " only a time, so " + (v.guessed === 1 ? "its" : "their") + " date comes from the file name or the line before. A copy of the same chat can get another date that way, so " +
    (v.guessed === 1 ? "it may already be" : "some of them may already be") + " in your archive."));
  if (v.building) out.push(el("p", { class: "muted small" }, "The search index is still being built, so “already in your archive” may be too low. Adding saves your newest chats and finishes the index first, so nothing is added twice."));
  if (v.new > 0) out.push(el("p", { class: "muted small" }, "Add the new lines keeps them apart in your archive, with today's date (Settings, Storage and backup, Imported chats). Lines already there are not added again. Stop is safe: nothing is added until the import is complete."));
  return out;
}

// ---------- Find my chat logs myself (v0.21.2) ----------

// For a viewer Keepsake doesn't look for by itself, or a moved folder. The
// folder is read and described first (/api/logfolder/preview); nothing is
// added until Add this folder. In Settings that adds it as a chat log
// folder with the ticks shown; in the Welcome guide it joins the folders
// to read, saved at Start. The picker's Other step opens this same window
// (v0.99.4).
//
// Since v0.99.3 the window closes once a folder is added, and the page
// behind shows it: the guide's (and the picker's) "Added chats", or the
// folder list in Settings. A window that stayed open and empty looked as
// if nothing had been added. It says less, too: a verdict, one line of
// what was found and the avatars to tick; the rest is under Details.
const manual = { mode: "settings", checked: "", typed: "", done: null, step: null, ticks: null, look: null };

// MANUAL_WORDS are the window's words, in one place.
const MANUAL_WORDS = Object.freeze({
  looks: "Looks like chat logs.",
  tick: "Tick the avatars Keepsake should read:",
  tickOne: "Tick at least one avatar to add this folder.",
  details: "Details",
  already: "Good news: this folder is already on your list. Nothing more to do.",
  anyway: "Add it anyway",
  anywaySays: "If your viewer will save its chats here later, you can add the folder now. Keepsake reads new chats once there are any.",
  anywayDone: "Added. There are no chats in it yet; Keepsake reads them once there are.",
  holds: "Part of this folder is already on your list, so Keepsake can't add all of it. If something is missing, choose just that folder inside it.",
});

// manualOpen opens the window. done, when given, is told what was added:
// the guide keeps it for Start (mode "welcome"), the picker's own window
// shows it. path, when given, is looked at at once.
function manualOpen(mode, done, path) {
  manual.mode = mode || "settings";
  manual.done = done || null;
  manualClear();
  manual.typed = "";
  $("manual-path").value = path || "";
  $("manual-result").replaceChildren();
  $("manual-format").hidden = true;
  manualFinished(false);
  $("manual").showModal();
  $("manual-path").focus();
  if (path) manualLook();
}
window.manualOpen = manualOpen;

// manualClear forgets the folder looked at, so nothing can be added.
function manualClear() {
  manual.checked = "";
  manual.step = null;
  manual.ticks = null;
  $("manual-add").disabled = true;
}

// manualFinished swaps the buttons when there is nothing more to do: one
// Done, no greyed Add.
function manualFinished(yes) {
  $("manual-add").hidden = yes;
  $("manual-cancel").hidden = yes;
  $("manual-done").hidden = !yes;
}

// lookBusy puts away what can't be used while a folder is read; Cancel
// always works, and gives the look up.
function lookBusy(win, on) {
  for (const b of $(win).querySelectorAll('[data-browse], #' + win + '-look')) b.disabled = on;
  $(win + "-path").readOnly = on;
}

// manualLook reads the folder in the box and says what it holds, with a
// plain verdict. Nothing is added or written.
async function manualLook() {
  const path = $("manual-path").value.trim();
  const box = $("manual-result");
  if (manual.look) return;
  manualClear();
  manualFinished(false);
  $("manual-format").hidden = true;
  if (!path) { box.replaceChildren(el("p", { class: "note" }, "Type or browse to a folder first.")); return; }
  const look = manual.look = startLook({ id: "manual-working", words: LOOK_WORDS.chats, counts: true });
  box.replaceChildren(look.box);
  look.box.scrollIntoView({ block: "nearest" });
  lookBusy("manual", true);
  let v, st;
  try {
    v = await postJSON("/api/logfolder/preview", { path, look: look.id }, look.signal);
    // The picker's ticked list for it (v0.22.2), read like Aurora's: the
    // folder and its subfolders, never written to.
    if (v.looks && !v.already) st = await postJSON("/api/picker/look", { viewer: "other", path }, look.signal);
  } catch (e) {
    if (!look.over) box.replaceChildren(el("p", { class: "note" }, sentence(e.message)));
    return;
  } finally {
    look.end();
    if (manual.look === look) { manual.look = null; lookBusy("manual", false); }
  }
  if (look.over) return; // Cancel was pressed meanwhile
  manual.typed = path;
  // Already there: in the settings (the app says so), or kept for Start.
  const how = v.alreadyHow || (v.looks && manual.mode === "welcome" && window.pickerHas ? pickerHas(v.path) : "");
  if (how) {
    box.replaceChildren(el("p", { class: how === "holds" ? "note" : "ok-line", id: "manual-already" }, el("b", {}, how === "holds" ? MANUAL_WORDS.holds : MANUAL_WORDS.already)));
    manualFinished(true);
    $("manual-done").focus();
    return;
  }
  box.replaceChildren(...manualWords(v));
  // A folder with no chats yet can still be added, as a typed path always
  // could (v0.99.7); the guide only keeps folders with something to tick.
  if (!v.looks && manual.mode !== "welcome") {
    $("manual-verdict").after(el("p", { class: "small", id: "manual-anyway-line" }, MANUAL_WORDS.anywaySays, " ",
      el("button", { type: "button", class: "ghost pill small-btn", id: "manual-anyway", onclick: () => manualAnyway(v.path) }, MANUAL_WORDS.anyway)));
  }
  manual.checked = v.path;
  manual.step = st || null;
  manual.ticks = new Map();
  if (st && st.found) {
    for (const r of st.rows) manual.ticks.set(r.ref, r.ticked);
    $("manual-details").before(el("p", { class: "small", id: "manual-rows-line" }, MANUAL_WORDS.tick),
      pickerRows(st, manual.ticks, manualCanAdd, "manual-r"),
      el("p", { class: "muted small", id: "manual-tick-one", hidden: "" }, MANUAL_WORDS.tickOne));
  }
  manualCanAdd();
  if (document.activeElement === document.body) $("manual-path").focus({ preventScroll: true });
}

// manualCanAdd greys Add until an avatar is ticked, and says so.
function manualCanAdd() {
  const st = manual.step;
  const any = !!manual.ticks && [...manual.ticks.values()].some(Boolean);
  $("manual-add").disabled = !st || !st.found || !any;
  if ($("manual-tick-one")) $("manual-tick-one").hidden = any;
}

// manualWords says what the folder holds: the verdict, one line of what
// was found, and everything else folded under Details.
function manualWords(v) {
  const n = (k, one, many) => k === 1 ? "1 " + one : num(k) + " " + many;
  const out = [];
  if (v.looks) out.push(el("p", { id: "manual-verdict", class: "ok-line" }, el("b", {}, MANUAL_WORDS.looks)));
  else out.push(el("p", { id: "manual-verdict", class: "note" }, el("b", {}, "This doesn't look like chat logs: "), v.reason || "", " ",
    el("button", { type: "button", class: "link small", id: "manual-format-link-verdict", "aria-label": "What format does Keepsake read?", onclick: showFormatHere }, "What format does Keepsake read?")));
  const avs = v.avatars || [];
  const day = (d) => new Date(d + "T12:00:00").toLocaleDateString(REGION.locale, { day: "numeric", month: "short", year: "numeric" });
  if (v.looks) {
    out.push(el("p", { id: "manual-sum" }, n(avs.length, "avatar", "avatars") + ", " + n(v.files, "chat file", "chat files") +
      (v.first && v.last ? v.first === v.last ? ", all from " + day(v.first) : ", from " + day(v.first) + " to " + day(v.last) : "") + "."));
  }
  const facts = [n(v.lines, "line", "lines") + " of chat."];
  if (v.files) facts.push(sentence((v.about ? "about " : "") + n(v.new, "line", "lines") + " not in your archive yet; " + n(v.have, "line", "lines") + " already there"));
  const s = v.skipped || {};
  const why = [];
  if (s.notText) why.push(n(s.notText, "file is", "files are") + " not .txt");
  if (s.lists) why.push(n(s.lists, "file is a viewer's own list", "files are a viewer's own lists") + " (such as teleport_history.txt)");
  if (s.notChat) why.push(n(s.notChat, ".txt file holds", ".txt files hold") + " settings, not chat lines");
  if (s.hidden) why.push(n(s.hidden, "hidden file", "hidden files"));
  if (s.unreadable) why.push(n(s.unreadable, "file", "files") + " could not be read");
  if (s.folders) why.push(n(s.folders, "folder has", "folders have") + " no chat files");
  facts.push(why.length ? "Skipped: " + why.join("; ") + "." : "Nothing skipped.");
  // Show me this folder (v0.22.4): the folder chosen, to check it.
  out.push(el("details", { class: "help-box", id: "manual-details" }, el("summary", {}, MANUAL_WORDS.details),
    v.ref ? el("p", { class: "small", id: "manual-where" }, el("span", { class: "path" }, shownPath(v.path)), " ", showFolderLink(v.ref, "manual-show")) : null,
    v.lone && v.loneName ? el("p", { class: "small", id: "manual-lone" }, "The chat files are directly inside this folder, so Keepsake reads it as one avatar, named “", el("b", {}, v.loneName), "” after the folder. To keep several avatars apart, choose the folder above it, which holds one folder per avatar.") : null,
    el("ul", { class: "import-facts", id: "manual-facts" }, ...facts.map((f) => el("li", {}, f)))));
  return out;
}

// manualAdd adds the ticked avatars of the folder looked at, then closes
// the window; the page behind shows what was added (v0.99.3).
async function manualAdd() {
  const path = manual.checked;
  if (!path || $("manual-path").value.trim() !== manual.typed || !manual.step) {
    $("manual-result").replaceChildren(el("p", { class: "note" }, "The folder changed: press Look at this folder first."));
    $("manual-add").disabled = true;
    return;
  }
  const ticks = pickerTicks(manual.ticks);
  if (!ticks.ticked.length) return;
  const added = { viewer: "other", path: manual.step.path || path, deep: manual.step.deep, pathRef: manual.step.pathRef, rows: manual.step.rows, ticks: manual.ticks, reading: false };
  $("manual-add").disabled = true;
  if (manual.mode !== "welcome") {
    let r;
    try { r = await postJSON("/api/picker/add", { viewer: "other", path, ticked: ticks.ticked, unticked: ticks.unticked }); }
    catch (e) {
      const old = $("manual-problem");
      if (old) old.remove();
      $("manual-result").append(el("p", { class: "note", id: "manual-problem", role: "alert" }, sentence(e.message)));
      $("manual-problem").scrollIntoView({ block: "nearest" });
      manualCanAdd();
      return;
    }
    added.reading = !!r.reading;
    if (!manual.done) set.justAdded = { path: added.path, text: "Added: " + pickerCounts(added.rows, added.ticks) + ". " + (r.reading ? "Keepsake is reading them now." : "Keepsake reads them from now on.") };
  }
  const done = manual.done;
  $("manual").close();
  if (manual.mode !== "welcome") {
    if (added.reading) { state.refreshAfter = true; poll(); }
    if (!$("view-settings").hidden) loadSettings();
    if (window.avatarsChanged) avatarsChanged();
    refreshStatus();
  }
  if (done) await done(added);
}

// manualAnyway adds a folder that holds no chats yet.
async function manualAnyway(path) {
  $("manual-anyway").disabled = true;
  try { await postJSON("/api/settings/logs", { action: "add", path, deep: true }); }
  catch (e) {
    $("manual-anyway").disabled = false;
    $("manual-anyway-line").after(el("p", { class: "note", role: "alert" }, sentence(e.message)));
    return;
  }
  set.justAdded = { path, text: MANUAL_WORDS.anywayDone };
  $("manual").close();
  if ($("picker-window").open) $("picker-window").close();
  if (!$("view-settings").hidden) loadSettings();
  refreshStatus();
}

// showJustAdded draws the green line for a folder just added over the
// folder list in Settings, and brings it into view once (v0.99.3).
function showJustAdded() {
  const a = set.justAdded;
  $("logs-added").hidden = !a;
  if (!a) return;
  $("logs-added-text").textContent = a.text;
  if (a.seen) return;
  a.seen = true;
  // After the rest of Settings is drawn, so nothing moves it again.
  setTimeout(() => openSectionFor("logs-added", { focus: true }), 0);
}

// showFormatHere shows Help's "What format does Keepsake read?" inside
// the window, so the Welcome guide (or Settings) is not left: a copy of
// the Help section (#format-help), never a second text to keep in step.
function showFormatHere() {
  const help = $("format-help"), box = $("manual-format");
  const copy = [...help.children].filter((c) => c.tagName !== "SUMMARY").map((c) => {
    const k = c.cloneNode(true);
    k.removeAttribute("id");
    for (const x of k.querySelectorAll("[id]")) x.removeAttribute("id");
    return k;
  });
  box.replaceChildren(el("h3", {}, "What format does Keepsake read?"), ...copy);
  box.hidden = false;
  box.scrollIntoView({ block: "nearest" });
}

// importAdd starts the import of the folder the preview was for.
async function importAdd() {
  const path = imp.checked;
  if (!path || $("import-path").value.trim() !== imp.typed) {
    $("import-result").replaceChildren(el("p", { class: "note" }, "The folder changed: press Look at this folder first."));
    $("import-add").disabled = true;
    return;
  }
  $("import-add").disabled = true;
  // The grimlins may say the import skips what is already there, but
  // only when the look just before counted some (v0.22.0).
  state.importHave = imp.have || 0;
  const waiting = busyNote("the import");
  try { await postJSON("/api/import/run", { path }); }
  catch (e) { waiting(); $("import-result").append(el("p", { class: "note" }, sentence(e.message))); return; }
  waiting();
  $("import").close();
  set.awaiting = true;
  state.refreshAfter = true; // as for a tidy
  message("");
  window.scrollTo({ top: 0 }); // the progress panel is at the top
  poll();
}

// importResult says how the import ended, here and in the bell.
function importResult(r) {
  const im = r.import || {};
  const lines = (n) => n === 1 ? "1 line" : num(n) + " lines";
  if (r.ok && im.added > 0) {
    const text = "Import finished: " + lines(im.added) + " added to your archive" + (im.have ? " (" + lines(im.have) + (im.have === 1 ? " was" : " were") + " already there)" : "") + ".";
    message(text + " They are listed under Imported chats in Storage and backup.");
    setNotice("import", { id: "import-" + (im.id || "done"), text, warm: false,
      actions: [{ label: "Show imports", href: "#settings/storage/imports", primary: true }, { label: "OK", run: () => setNotice("import", null) }] });
  } else if (r.ok) {
    message("Nothing was added: every line in that folder is already in your archive.");
  } else if (r.cancelled) {
    message("Import stopped. Nothing was added; the folder you chose was only read. Import chats… starts again from the beginning.");
  } else {
    message("The import did not finish: " + r.error + ". Nothing was added unless it says so above.", true, "The import did not finish");
  }
}

// ---------- checking for new chats by itself ----------

function renderAuto(v) {
  $("auto-locked").hidden = !v.autoLocked;
  $("auto-locked").textContent = v.autoLocked
    ? "Checking for new chats by itself is off for this run, because Keepsake was started with the " + v.autoLocked + " option. Your choice below applies next time." : "";
  for (const b of $("auto-update").querySelectorAll(".seg")) b.setAttribute("aria-pressed", String(b.dataset.v === v.autoUpdate));
}

async function saveAuto(choice) {
  const v = set.view || {};
  try {
    await postJSON("/api/settings/prefs", { textSize: lookNow.text, theme: lookSaved().theme, noticeMB: v.noticeMB || 1024, warnMB: v.warnMB || 5120, autoUpdate: choice });
    message(choice === "off" ? "Checking for new chats by itself is off. Keepsake reads new chats when it starts and when you press Check for new chats." : "Saved. Keepsake looks for new chats by itself while it is open.");
  } catch (e) { message(e.message, true); }
  loadSettings();
  refreshStatus();
}

// renderNearbyWarning says at the top of Chat log folders when the last
// update found an avatar whose local chat does not seem to be saved, with
// a way to the Firestorm help for a Firestorm one. Avatars are shown by
// label, never a key (nearbyWords).
function renderNearbyWarning() {
  const gaps = (state.status && state.status.last && state.status.last.noNearby) || [];
  $("nearby-warn").hidden = !gaps.length;
  let firestorm = false;
  $("nearby-warn").replaceChildren(...gaps.map((g, n) => {
    const words = nearbyWords(g), label = avLabel(g.avatar);
    firestorm = firestorm || words.firestorm;
    const btn = (id, text, run) => el("button", { type: "button", class: "ghost pill small-btn", id: id + "-" + n, "aria-label": text + ": " + label, onclick: run }, text);
    return el("div", { class: "nearby-gap" }, el("p", {}, words.text), el("div", { class: "pick-row" },
      btn("nearby-show", NEARBY_WARN.show, () => showGapFolder(g)),
      words.firestorm ? btn("nearby-how", NEARBY_WARN.fix, () => openSectionFor("firestorm-help", { focus: true })) : null,
      btn("nearby-never", NEARBY_WARN.never, () => quietNearby(g.avatar))));
  }));
  // Firestorm's steps open only for a Firestorm avatar (v0.21.2).
  if (firestorm) $("firestorm-help").open = true;
}

// ---------- the parcel drop (v1.2.0) ----------

const PARCEL_CLOUD = Object.freeze({
  first: "Your chats will be in that cloud.",
  says: (service) => "This folder is inside " + service + ". That works for the parcel drop: only finished copies go there, never your live archive. But the parcels are not encrypted, and " + service + " then stores your chats, notes and pictures too.",
  yes: "Use it",
});

const PARCEL_NONE = "Off. Choose a folder below that your other computer can see too.";
function parcelBadge(service) {
  return el("span", { class: "badge cloud", "data-tip": "This folder is inside " + service + ", which copies it to the internet and your other computers." }, "In " + service);
}

function renderParcels(v) {
  const p = v.parcels;
  $("parcels-folder").textContent = p ? p.folder : PARCEL_NONE;
  $("parcels-folder").classList.toggle("muted", !p);
  $("parcels-folder").classList.toggle("path", !!p);
  $("parcels-show").hidden = $("parcels-off").hidden = !p;
  $("parcels-sync").parentElement.hidden = !p;
  $("parcels-badges").replaceChildren(...(p && p.cloud ? [parcelBadge(p.cloud)] : []));
  if (!set.parcelTyped) $("parcel-path").value = p ? p.folder : "";
  typedParcelChanged();
  $("parcels-last").textContent = !p ? "" : (p.lastDrop ? "Last dropped off: " + fmtStamp(p.lastDrop) + "." : "Nothing dropped off in this folder yet.") +
    (p.lastPick ? " Last picked up: " + fmtStamp(p.lastPick) + "." : "");
  const what = p && p.arrived ? PARCEL_WORDS.arrived(p.arrived) : "";
  $("parcels-arrived").hidden = !what;
  $("parcels-arrived").textContent = what ? "Arrived " + fmtStamp(p.arrived.at) + ": " + what + "." : "";
  const list = p ? p.computers : [];
  $("parcels-others").hidden = !p;
  $("parcels-list").replaceChildren(...(list.length ? list.map(parcelRow)
    : [el("li", { class: "muted" }, "No parcel from another computer yet. Open Keepsake there, pick the same drop-off folder, and close it.")]));
}

function parcelRow(c) {
  const says = { ready: c.onlineOnly ? "Yours. Its parcel is not on this computer yet." : "Yours. Picked up each time Keepsake opens.",
    ask: "New: Keepsake has not picked anything up from it yet.",
    changed: "Another installation of Keepsake with an ID you said yes to before.",
    refused: "You said no: nothing is picked up from it.",
    newer: "Its parcel is from a newer Keepsake" + (c.app ? " (" + c.app + ")" : "") + ". Update Keepsake here to pick it up.",
    waiting: "Its parcel has not arrived in full yet. Keepsake looks again next time." }[c.status] || "";
  const btn = (label, primary, run) => el("button", { type: "button", class: (primary ? "primary" : "ghost") + " pill small-btn", "aria-label": label + ": " + (c.name || "unnamed computer"), onclick: run }, label);
  return el("li", {},
    el("div", { class: "grow" }, el("b", {}, c.name || "A computer without a name yet"),
      el("div", { class: "muted small" }, says + (c.at ? " Dropped off " + fmtStamp(c.at) + ", " + fmtBytes(c.bytes || 0) + "." : ""))),
    c.status === "ask" || c.status === "changed" ? btn("Look at it…", true, () => askParcel(c)) : null,
    c.status === "ready" ? btn("Stop picking up", false, () => stopPicking(c)) : null,
    c.status === "refused" ? btn("Pick up after all…", false, () => askParcel(c)) : null);
}

async function stopPicking(c) {
  const ok = await confirmBox("Stop picking up from “" + c.name + "”?",
    ["Nothing new is picked up from it. What arrived before stays in your archive, and its parcel stays in the drop-off folder."], "Stop picking up");
  if (ok) await answerParcel(c, false);
}

// parcelCloudOK asks before a drop-off folder in a cloud folder is used,
// here and in the setup guide.
function parcelCloudOK(service) {
  return confirmBox("That folder is in " + service, [el("p", { class: "keep-warn cloud-warn" }, el("strong", {}, PARCEL_CLOUD.first), " " + PARCEL_CLOUD.says(service))], PARCEL_CLOUD.yes, CLOUD_WORDS.other, true);
}

// setParcelFolder makes the folder in the box the drop-off folder, as
// setBackupFolder does for backups; the first parcel goes there at once.
async function setParcelFolder(allowCloud, picked) {
  const path = $("parcel-path").value.trim();
  if (!path) { message("Type or browse to a folder first.", true); return; }
  let r;
  try { r = await postJSON("/api/parcels/folder", { path, allowCloud }); } catch (e) {
    if (picked) showCurrentParcel();
    message(e.message, true);
    return;
  }
  if (r.cloud) {
    if (await parcelCloudOK(r.cloud)) setParcelFolder(true, picked);
    else showCurrentParcel();
    return;
  }
  set.parcelTyped = false;
  $("parcel-path").value = r.path;
  loadSettings();
  if (r.started) followSync();
  else { message("Saved. Press Sync now when the job that is running has finished."); refreshStatus(); }
}

function showCurrentParcel() {
  set.parcelTyped = false;
  $("parcel-path").value = (set.view && set.view.parcels && set.view.parcels.folder) || "";
  typedParcelChanged();
}

function typedParcelChanged() {
  const typed = $("parcel-path").value.trim();
  $("parcels-set").disabled = !typed || typed === ((set.view && set.view.parcels && set.view.parcels.folder) || "");
}

async function turnOffParcels() {
  const ok = await confirmBox("Turn the parcel drop off?",
    ["Keepsake stops dropping off and picking up on this computer. Nothing is deleted: the parcels stay in the drop-off folder, and what was picked up stays in your archive."], "Turn off");
  if (!ok) return;
  try { await postJSON("/api/parcels/folder", { off: true }); } catch (e) { message(e.message, true); return; }
  set.parcelTyped = false;
  message("The parcel drop is off.");
  loadSettings();
  refreshStatus();
}

async function syncNow() {
  const waiting = busyNote("the sync");
  try { await postJSON("/api/parcels/sync", {}); } catch (e) { waiting(); message(e.message, true); return; }
  waiting();
  followSync();
}

// followSync follows a sync that has started, as for a backup.
function followSync() {
  set.awaiting = true;
  state.refreshAfter = true;
  message("");
  window.scrollTo({ top: 0 });
  poll();
}

// syncResult says what a sync did, and asks about a computer it found.
async function syncResult(r, st) {
  const d = r.parcels || {}, p = st.parcels;
  const what = PARCEL_WORDS.arrived(d.arrived || {});
  const came = what ? "Arrived: " + what + ". " : "";
  if (r.cancelled) message("Sync stopped. " + came + "The next one carries on from here.");
  else if (r.error || d.problem) message(came + (d.problem || "The sync did not finish: " + r.error), true);
  else message((came || "Nothing new to pick up. ") + "Your own parcel is up to date." +
    (p && p.onlineOnly ? "\n" + plural(p.onlineOnly, "file is", "files are") + " only online so far. Set the folder “Keepsake parcels” to stay on this computer, then press Sync now again."
      : p && p.waiting ? "\n" + plural(p.waiting, "file has", "files have") + " not arrived yet. Keepsake looks again next time." : "") +
    (p && p.damaged ? "\n" + plural(p.damaged, "file was", "files were") + " left out because they are damaged here. Run Check archive health." : ""));
  const ask = p && p.computers.find((c) => c.status === "ask" || c.status === "changed");
  if (ask && !$("notice").open) await askParcel(ask);
}

// ---------- backup ----------

function renderBackup(v) {
  const b = v.backup || {};
  $("backup-folder").textContent = b.folder || "Not chosen yet. Choose a folder below, best on another drive or a USB stick.";
  $("backup-folder").classList.toggle("muted", !b.folder);
  $("backup-folder").classList.toggle("path", !!b.folder);
  $("backup-show").hidden = !b.folder;
  $("backup-badges").replaceChildren(...(b.cloud
    ? [el("span", { class: "badge cloud", "data-tip": "This folder is inside " + b.cloud + ", which copies it to the internet and your other computers." }, "In " + b.cloud)]
    : []));
  $("backup-warn").hidden = !b.cloud;
  $("backup-warn").replaceChildren(...(b.cloud ? cloudWarnBox("backup", b.cloud).childNodes : []));
  if (!set.backupTyped) $("backup-path").value = b.folder || "";
  typedBackupChanged();
  $("backup-now").disabled = !b.folder;
  if (!b.folder) $("backup-last").textContent = "";
  else if (!b.last) $("backup-last").textContent = "No backup to this folder yet.";
  else {
    const days = Math.floor((Date.now() - new Date(b.last)) / 86400000);
    $("backup-last").textContent = "Last backup to this folder: " + fmtStamp(b.last) +
      (days === 0 ? " (today)." : days === 1 ? " (yesterday)." : " (" + days + " days ago).") +
      (b.due ? " That is over 30 days ago; back up again soon." : "");
  }
  for (const s of $("backup-every").querySelectorAll(".seg")) s.setAttribute("aria-pressed", String(s.dataset.v === b.every));
}

// setBackupFolder makes the folder in the box the backup folder, after
// the app's checks. picked says it came from a folder window rather than
// typing: if it is refused, the box goes back to the current folder, so it
// never looks as if a refused folder had been chosen. A typed path is left
// in the box to be corrected.
async function setBackupFolder(allowCloud, picked) {
  const path = $("backup-path").value.trim();
  if (!path) { message("Type or browse to a folder first.", true); return; }
  let r;
  try { r = await postJSON("/api/backup/folder", { path, allowCloud }); } catch (e) {
    if (picked) showCurrentBackup();
    message(e.message, true);
    return;
  }
  if (r.cloud) {
    const go = await confirmBox("That folder is in " + r.cloud, [cloudWarnBox("backup", r.cloud)], CLOUD_WORDS.anyway, CLOUD_WORDS.other, true);
    if (go) setBackupFolder(true, picked);
    else showCurrentBackup();
    return;
  }
  set.backupTyped = false;
  $("backup-path").value = r.path;
  message("Backups will go to " + shownPath(r.path) + ". Press Back up now to make the first one.");
  loadSettings();
  refreshStatus();
}

// showCurrentBackup puts the current backup folder back in the box.
function showCurrentBackup() {
  set.backupTyped = false;
  const b = (set.view && set.view.backup) || {};
  $("backup-path").value = b.folder || "";
  typedBackupChanged();
}

// typedBackupChanged offers "Use typed path" only when the box holds a
// path that is not already the backup folder.
function typedBackupChanged() {
  const b = (set.view && set.view.backup) || {};
  const typed = $("backup-path").value.trim();
  $("backup-set").disabled = !typed || typed === (b.folder || "");
}

async function backupNow() {
  const waiting = busyNote("the backup");
  try { await postJSON("/api/backup", {}); } catch (e) { waiting(); message(e.message, true); return; }
  waiting();
  set.awaiting = true;
  // A small job can end before the page first looks; this makes poll
  // report it anyway instead of taking it for an automatic update.
  state.refreshAfter = true;
  message("");
  window.scrollTo({ top: 0 }); // the progress panel is at the top
  poll();
}

async function saveBackupEvery(every) {
  try {
    await postJSON("/api/backup/every", { every });
    message(every === "off" ? "Backing up by itself is off. Press Back up now whenever you like." : "Saved. Keepsake backs up by itself while it is open, when a backup is due.");
  } catch (e) { message(e.message, true); }
  loadSettings();
}

function backupResult(r) {
  const b = r.backup;
  if (r.ok) {
    message(b.copied === 0
      ? "Backup finished: nothing new since the last backup. All " + num(b.files) + " archive files are in the backup folder."
      : "Backup finished: " + num(b.copied) + (b.copied === 1 ? " file" : " files") + " copied and checked, " + num(b.unchanged) + " already there. Every copy was read back and matches your archive.");
  } else if (r.cancelled) {
    message("Backup stopped. The files already copied and checked are kept; the next backup carries on from there.");
  } else if (r.error) {
    message("The backup did not finish: " + r.error, true, "The backup did not finish");
  } else {
    const n = (b && b.problems) ? b.problems.length : 0;
    message(["The backup finished, but " + (n === 1 ? "1 file was" : num(n) + " files were") + " not backed up. Everything else was copied and checked. Nothing in your archive was changed."]
      .concat(b ? b.problems : []).join("\n"), true, "Some files were not backed up");
  }
}

// ---------- tidy archive ----------

function renderTidy(v) {
  const td = v.tidy || {};
  $("tidy-last").textContent = td.last ? "Last tidy: " + fmtStamp(td.last) + "." : "Not tidied yet.";
}

// tidyPreview asks the app what a tidy would do now and shows it, with
// Tidy now only when a tidy may start. Nothing changes until that is
// pressed.
async function tidyPreview() {
  const box = $("tidy-preview");
  let v;
  try { v = await api("/api/tidy"); } catch (e) { message(e.message, true); return; }
  const out = [];
  const files = (n) => n === 1 ? "1 small file" : num(n) + " small files";
  if (v.error) {
    out.push(el("p", { class: "note" }, "Keepsake cannot tidy now: " + v.error + "."));
    box.replaceChildren(...out);
    return;
  }
  if (!v.work) {
    out.push(el("p", { class: "ok-line" }, "Nothing to tidy yet. Small files are merged once there are enough of them that are more than a week old."));
    box.replaceChildren(...out);
    return;
  }
  if (v.small > 0) out.push(el("p", {}, el("b", {}, files(v.small) + " would become " + (v.into === 1 ? "1 larger file" : num(v.into) + " larger files") + ".")));
  if (v.unfinished > 0) out.push(el("p", {}, "An earlier tidy did not finish (for example the computer turned off). Tidy now finishes it; nothing was lost."));
  if (v.next) {
    out.push(el("p", { class: "note" }, "The archive was tidied less than a day ago. Tidying at most once a day is plenty; you can tidy again from " + fmtStamp(v.next) + "."));
    box.replaceChildren(...out);
    return;
  }
  const backupBtn = () => el("button", { type: "button", class: "primary pill small-btn", onclick: () => { box.replaceChildren(); backupNow(); },
    "data-tip": "Copy what is new in your archive to the backup folder, and check every copy. Then press Tidy archive… again." }, "Back up now");
  if (v.noBackup) {
    const b = (set.view && set.view.backup) || {};
    out.push(el("p", { class: "note" }, "A tidy needs a backup first, in case anything goes wrong. " +
      (b.folder ? "Press Back up now, then Tidy archive… again." : "Choose a backup folder above, press Back up now, then Tidy archive… again.")));
    if (b.folder) out.push(el("div", { class: "pick-row" }, backupBtn()));
    box.replaceChildren(...out);
    return;
  }
  if (v.backupOld) {
    out.push(el("p", { class: "note" }, "Your last backup was " + Math.floor((Date.now() - new Date(v.backup)) / 86400000) + " days ago. Back up now first, so the backup holds your newest chats too."));
  }
  if (v.older && v.older.length) {
    out.push(el("p", { class: "note" }, "Another computer that shares this archive may still use an older Keepsake: " + v.older.join(", ") +
      ". Update Keepsake there first: an older Keepsake still finds every chat, but its Check archive health would call the moved files missing. If you no longer use that computer, you can go ahead."));
  }
  out.push(el("p", { class: "muted small" }, "First Keepsake saves any new chat lines and checks your archive; if anything is wrong it stops and changes nothing. " +
    "Then it merges, checks each merged file against the small ones, moves the small ones into merged-originals, and checks the archive again. You can keep searching meanwhile."));
  out.push(el("div", { class: "pick-row" },
    el("button", { type: "button", class: "primary pill small-btn", onclick: () => tidyNow(v),
      "data-tip": "Merge the small files now. Your chats are not changed." }, "Tidy now"),
    v.backupOld ? backupBtn() : null,
    el("button", { type: "button", class: "ghost pill small-btn", onclick: () => box.replaceChildren(), "data-tip": "Close this without changing anything." }, "Cancel")));
  box.replaceChildren(...out);
}

// tidyNow asks about each warning the preview gave, then starts the tidy.
async function tidyNow(v) {
  const ask = { backupOld: false, older: false };
  if (v.backupOld) {
    ask.backupOld = await confirmBox("Tidy without a new backup?",
      ["Your last backup is more than 7 days old. A tidy is safe on its own, but a fresh backup is the best way to be sure of your newest chats."],
      "Tidy anyway", "Back up first", true);
    if (!ask.backupOld) { $("tidy-preview").replaceChildren(); backupNow(); return; }
  }
  if (v.older && v.older.length) {
    ask.older = await confirmBox("Tidy before updating the other computers?",
      ["These computers may still use an older Keepsake: " + v.older.join(", ") + ".",
        "They would still find every chat, but their Check archive health would call the moved files missing until they are updated."],
      "Tidy anyway", "Not now", true);
    if (!ask.older) return;
  }
  const waiting = busyNote("the tidy");
  try { await postJSON("/api/tidy", ask); } catch (e) { waiting(); message(e.message, true); return; }
  waiting();
  $("tidy-preview").replaceChildren();
  set.awaiting = true;
  state.refreshAfter = true; // as for a backup
  message("");
  window.scrollTo({ top: 0 }); // the progress panel is at the top
  poll();
}

async function tidyResult(r) {
  const td = r.tidy;
  if (r.check) renderCheck(r.check);
  const parts = (n) => n === 1 ? "1 file" : num(n) + " files";
  if (r.ok) {
    const lines = [];
    if (td.merged > 0) lines.push("Tidy finished: " + parts(td.merged) + " merged into " + (td.into === 1 ? "1" : num(td.into)) + ". Archive is intact.");
    else lines.push("Tidy finished. Archive is intact.");
    if (td.finished > 0) lines.push("It also finished " + (td.finished === 1 ? "1 step" : num(td.finished) + " steps") + " an earlier tidy had left undone.");
    // v0.23.6: exactly where, how many, how big and when, and Clean up…
    // in the box under Tidy archive: nothing is left for the user to
    // clear away outside the app.
    if (td.moved > 0) {
      const v = await api("/api/leftovers").then((x) => x.setAside, () => null);
      lines.push(v && v.files ? setAsideLine(v) + ". Keepsake no longer needs them; Clean up… in the box under Tidy archive deletes them when you are ready, after checking every merged file again."
        : "The small files were set aside in a folder called merged-originals; the box under Tidy archive says where and offers Clean up…");
    }
    if (td.kept > 0) lines.push((td.kept === 1 ? "1 small file" : num(td.kept) + " small files") + " could not be moved and stayed where they were; that is harmless, and the next tidy tries again.");
    message(lines.join("\n"));
    if (td.moved > 0) openSectionFor("setaside", { scroll: false });
  } else if (r.cancelled) {
    message("Tidy stopped." + (td && td.merged ? " " + parts(td.merged) + " were merged into " + num(td.into) + " before that; that is kept." : " Nothing was merged.") +
      " Your archive is complete either way. Tidy archive… carries on later.");
  } else {
    const started = td && (td.merged || td.finished);
    message((started ? "The tidy did not finish: " : "The tidy did not start: ") + r.error + "." +
      (td && td.merged ? " " + parts(td.merged) + " were merged and checked before that; your archive is complete." : ""),
    true, started ? "The tidy did not finish" : "The tidy did not start");
  }
}

// ---------- Clean up (v0.23.6) ----------
//
// The app never leaves a delete to the user outside the app: what Keepsake left
// behind on purpose (the small files Tidy archive set aside, the old copy
// a move of the archive left) is listed here with Show me this folder and
// Clean up…, which says what goes and asks first. The page never sends a
// path: the app works out each folder itself and checks everything again
// before it deletes anything.

// setAsideLine is the one line about merged-originals, the same in the
// Tidy message and in the box under Tidy archive.
function setAsideLine(v) {
  return "Small files set aside by Tidy archive: " + plural(v.files, "file", "files") + ", " + fmtBytes(v.bytes) +
    (v.tidied ? ", tidied " + fmtStamp(v.tidied) : "") + ", in: " + v.path;
}

// loadLeftovers asks what is left over now; only the newest answer is drawn.
async function loadLeftovers() {
  const seq = set.leftSeq = (set.leftSeq || 0) + 1;
  let r;
  try { r = await api("/api/leftovers"); } catch (e) { return; } // the rest of Settings still shows
  if (seq !== set.leftSeq) return;
  set.leftovers = r;
  renderSetAside(r.setAside);
  renderOldCopies(r.oldCopies || []);
}

// renderSetAside is the box under Tidy archive. It is hidden when the
// folder is not there or holds nothing.
function renderSetAside(v) {
  const box = $("setaside");
  if (!v || !v.files) { box.hidden = true; box.replaceChildren(); return; }
  box.hidden = false;
  box.replaceChildren(
    el("p", { id: "setaside-line" }, setAsideLine(v)),
    el("div", { class: "pick-row" },
      el("button", { type: "button", class: "ghost pill small-btn", id: "setaside-show", onclick: () => revealFolder("setaside", 0) }, FOLDER_WORDS.show),
      el("button", { type: "button", class: "ghost pill small-btn", id: "setaside-clean", disabled: v.can ? null : "", "aria-describedby": v.can ? null : "setaside-why",
        onclick: () => cleanSetAside(v) }, "Clean up…")),
    ...(v.can ? [] : [el("p", { class: "note small", id: "setaside-why" }, "Clean up is not available just now: " + v.why + ".")]));
}

// cleanSetAside is the plain confirm: what goes, that Keepsake no longer
// needs it, and that it cannot be undone.
async function cleanSetAside(v) {
  const ok = await confirmBox("Clean up the small files Tidy archive set aside?", [
    "This deletes " + plural(v.files, "file", "files") + " (" + fmtBytes(v.bytes) + ") and then the empty folder: " + v.path,
    "Keepsake no longer needs them: the merged files hold the same chat lines. Before it deletes anything, Keepsake reads every merged file again and checks it, and stops if one does not pass.",
    "Your backup keeps its own copies; Clean up does not touch the backup.",
    el("p", {}, el("b", {}, "This cannot be undone."), " The files are deleted for good, not moved to the Recycle Bin or the Trash."),
  ], "Clean up");
  if (!ok) return;
  const waiting = busyNote("the clean-up");
  try { await postJSON("/api/cleanup/setaside", {}); } catch (e) { waiting(); message(e.message, true, "Nothing was deleted"); return; }
  waiting();
  set.awaiting = true;
  state.refreshAfter = true; // as for a backup
  message("");
  window.scrollTo({ top: 0 }); // the progress panel is at the top
  poll();
}

// renderOldCopies lists the old copies of the archive that moves left
// behind, under Where Keepsake keeps things. None: hidden.
function renderOldCopies(list) {
  const box = $("oldcopies");
  if (!list.length) { box.hidden = true; box.replaceChildren(); return; }
  box.hidden = false;
  box.replaceChildren(el("h3", {}, list.length === 1 ? "Old copy of your archive" : "Old copies of your archive"),
    ...list.map((v, i) => el("div", { class: "oldcopy", id: "oldcopy-" + i },
      el("p", { class: "oldcopy-line" }, "Left behind when you moved your archive on " + fmtStamp(v.movedAt) + ": " +
        plural(v.files, "file", "files") + ", " + fmtBytes(v.bytes) + ", in: " + v.path),
      el("div", { class: "pick-row" },
        el("button", { type: "button", class: "ghost pill small-btn", onclick: () => revealOldCopy(v.id) }, FOLDER_WORDS.show),
        el("button", { type: "button", class: "ghost pill small-btn", disabled: v.can ? null : "", "aria-describedby": v.can ? null : "oldcopy-why-" + i,
          onclick: () => oldCopyOpen(v) }, "Clean up…")),
      v.can ? null : el("p", { class: "note small", id: "oldcopy-why-" + i }, "Clean up is not available for this folder: " + v.why + "."))));
}

async function revealOldCopy(id) {
  try { await postJSON("/api/reveal-folder", { key: "oldcopy", ref: id }); } catch (e) { message(e.message, true); }
}

// oldCopyOpen is the danger box (the same as Reset settings uses): what
// goes, and the word Delete typed before the button unlocks.
function oldCopyOpen(v) {
  const out = [
    el("p", {}, "This deletes the old copy of your archive that Keepsake left behind when you moved it on " + fmtStamp(v.movedAt) + ". Your archive in its new place, your search index, your settings and your backup are not touched."),
    el("p", {}, el("b", {}, "This will be deleted: " + plural(v.files, "file", "files") + ", " + fmtBytes(v.bytes) + ", and then the folder: "), el("span", { class: "path" }, v.path)),
  ];
  if (v.others && v.others.length) out.push(el("p", { class: "note" }, "This old copy also holds other computers' archives: " + v.others.join(", ") +
    ". They are deleted with it. Clean up only if those computers use the archive in its new place now."));
  if (v.cloud) out.push(el("p", { class: "note" }, "This old copy is in " + v.cloud + ". Deleting it here also deletes it on your other computers."));
  out.push(el("p", { class: "small" }, el("b", {}, "This cannot be undone."), " Files are deleted for good, not moved to the Recycle Bin or the Trash."));
  $("danger-title").textContent = "Delete the old copy of your archive?";
  $("danger-text").replaceChildren(...out);
  $("danger-lock").hidden = false;
  $("danger-word").value = "";
  $("danger-yes").textContent = "Delete old copy";
  $("danger-yes").hidden = false;
  $("danger-yes").disabled = true;
  const d = $("danger");
  d.dataset.level = "oldcopy";
  d.dataset.id = v.id;
  d.returnValue = "";
  d.showModal();
  $("danger-no").focus(); // Cancel is the default
}

// cleanupResult says what a clean-up did.
function cleanupResult(r) {
  const c = r.cleanup || {};
  const what = plural(c.deleted || 0, "file", "files") + " (" + fmtBytes(c.bytes || 0) + ")";
  const name = c.what === "oldcopy" ? "the old copy of your archive" : "the small files Tidy archive set aside";
  if (r.ok) {
    message("Clean up finished: deleted " + what + ", " + name + (c.gone ? ", and the empty folder." : ".") +
      (c.what === "oldcopy" ? " Your archive in its new place was not touched." : " Your archive is intact, and your backup keeps its own copies."));
    return;
  }
  message("Clean up stopped: " + r.error + "." +
    (c.deleted ? "\n" + what + " were deleted before that; " : "\nNothing was deleted; ") +
    "everything else was left as it was.", true, "Clean up stopped");
}

// ---------- danger zone: delete all data ----------

const DANGER = {
  settings: {
    title: "Reset settings?",
    what: "Every choice in Settings goes back to its default: chat log folders, backup folder, drop-off folder (the parcel drop is off again; the parcels stay), checking for new chats by itself, look, size levels, the rezday banner (back on), the search filters (folded again), Firestorm's own folder for Travel (back to the usual one) and which notifications the bell has shown. Your archive, your search index, your sorting decisions (Change History: rows you moved, hid, merged or named, and the names you gave friends in Also called…), your friends' pictures and notes and your trips stay exactly as they are.",
    button: "Reset settings",
  },
  index: {
    title: "Delete the search index?",
    what: "Only the search index is deleted. Keepsake builds it again from your archive straight away, with a progress bar; searches may miss lines until it finishes. Your archive, your sorting decisions (Change History), your friends' pictures and notes and your trips (Travel) are not touched.",
    button: "Delete search index",
  },
  everything: {
    title: "Delete everything?",
    what: "This computer's archive (every chat line Keepsake copied on it, and the chats imported on this computer), your sorting decisions (Change History, with the names from Also called…), your friends' pictures and notes (profiles.json and the pictures folder), your trips with their notes and pictures (travel.json), the search index, the settings and the computer ID are deleted. Keepsake then starts again as on its first launch, and copies nothing until you press Check for new chats. If Firestorm no longer has some old chats, they will be gone for good.",
    button: "Delete everything",
  },
};

// dangerOpen shows exactly what a level would delete, as the app lists it
// from its own file names, and waits for the word.
async function dangerOpen(level) {
  let v;
  try { v = await api("/api/reset", { level }); } catch (e) { message(e.message, true); return; }
  const t = DANGER[level];
  const out = [el("p", {}, t.what)];
  const files = (n) => n === 1 ? "1 file" : num(n) + " files";
  let can = !v.refused && !v.busy && v.files > 0;
  if (v.refused) {
    out.push(el("p", { class: "note" }, "Keepsake will not do this: " + v.refused + "."));
  } else if (!v.files) {
    out.push(el("p", { class: "ok-line" }, level === "settings" ? "Nothing to reset: the settings are already the defaults." : "Nothing to delete: Keepsake has no files of this kind on this computer."));
  } else {
    out.push(el("p", {}, el("b", {}, (level === "settings" ? "This will be reset: " : "This will be deleted: ") + files(v.files) + ", " + fmtBytes(v.bytes) + " in all.")));
    out.push(el("ul", { class: "danger-list" }, ...v.groups.map((g) =>
      el("li", {}, el("b", {}, g.what), " (" + files(g.files) + ", " + fmtBytes(g.bytes) + "): ", el("span", { class: "path" }, shownPath(g.path))))));
  }
  if (level === "everything") out.push(el("p", {}, el("b", {}, "Your sorting decisions: " + num(v.decisions || 0)),
    v.decisions ? " (rows you moved, hid, merged or named, and “My other computers”). They are deleted with the archive; Back up now keeps a copy." : " (none saved)."));
  if (level === "everything") out.push(el("p", {}, el("b", {}, "Your friends' pictures and notes: " + num(v.profiles || 0) + " saved, " + num(v.pictures || 0) + (v.pictures === 1 ? " picture" : " pictures")),
    v.profiles || v.pictures ? " (profiles.json and the pictures folder). They are deleted with the archive; Back up now keeps a copy. Your own picture files elsewhere on this computer are never touched." : " (none saved)."));
  if (level === "everything") out.push(el("p", {}, el("b", {}, "Your trips: " + num(v.trips || 0) + " kept, " + num(v.tripChanges || 0) + (v.tripChanges === 1 ? " change" : " changes") + " of your own"),
    v.trips || v.tripChanges ? " (travel.json). Deleted with the archive; Back up now keeps a copy. Firestorm's own teleport list is never touched." : " (none saved)."));
  if (level === "everything" && v.imports && v.imports.length) out.push(el("p", {}, el("b", {}, "Imported chats deleted with the archive: " + num(v.imports.length)),
    " (" + v.imports.join("; ") + "). The folders you imported from are never touched."));
  if (level === "everything" && v.parcelFolder) out.push(el("p", { class: "note" }, "The parcel drop is turned off. The parcels in your drop-off folder stay, this computer's included, and your other computers keep what they picked up. If you pick that folder again later, Keepsake asks about each computer before anything comes back. The drop-off folder: ",
    el("span", { class: "path" }, shownPath(v.parcelFolder))));
  if (v.keepPlaces) out.push(el("p", { class: "small" }, "Where your archive, search index and computer ID are kept is remembered, so Keepsake still finds them."));
  if (v.kept) out.push(el("p", { class: "small" }, (v.kept === 1 ? "1 other item" : num(v.kept) + " other items") +
    " in this computer's archive folder " + (v.kept === 1 ? "was" : "were") + " not made by Keepsake. " + (v.kept === 1 ? "It stays" : "They stay") + ", and so does the folder."));
  if (v.leftAlone && v.leftAlone.length) {
    out.push(el("p", { class: "small" }, "Other computers' archives in this folder are not deleted; reset them from those computers. Left alone: " + v.leftAlone.join(", ") + "."));
  }
  if (level === "everything") {
    out.push(el("p", { class: "small" }, "Also left alone: your backup folder, Keepsake's own log file (it holds counts, never chats) and its window's settings."));
    if (v.cloud) out.push(el("p", { class: "note" }, "Your archive is in " + v.cloud + ". Deleting here will also delete these files on your other computers."));
  }
  if (level !== "settings" && v.files) {
    const when = v.backup ? "Your last backup was on " + fmtStamp(v.backup) + "." : "There is no backup yet.";
    const backup = [el("p", {}, when + (level === "everything" ? " A backup first keeps a copy of your archive you can bring back by hand." : ""))];
    if (level === "everything") {
      backup.push(v.backupFolder
        ? el("div", { class: "pick-row" }, el("button", { type: "button", class: "ghost pill small-btn", onclick: () => { $("danger").close("backup"); backupNow(); },
          "data-tip": "Close this box and back up first. Then open Delete everything… again." }, "Back up now"))
        : el("p", { class: "small" }, "To back up first, close this box and choose a backup folder under “Keep your originals, and back up” above."));
    }
    out.push(...backup);
  }
  if (v.busy) out.push(el("p", { class: "note" }, "Keepsake is busy with another job just now. Wait for it to finish, then try again."));
  if (can) out.push(el("p", { class: "small" }, el("b", {}, "This cannot be undone."), " Files are deleted for good, not moved to the Recycle Bin or the Trash."));

  $("danger-title").textContent = t.title;
  $("danger-text").replaceChildren(...out);
  $("danger-lock").hidden = !can;
  $("danger-word").value = "";
  $("danger-yes").textContent = t.button;
  $("danger-yes").hidden = !can;
  $("danger-yes").disabled = true;
  const d = $("danger");
  d.dataset.level = level;
  d.returnValue = "";
  d.showModal();
  $("danger-no").focus(); // Cancel is the default
}

// dangerTyped unlocks the button only for the exact word.
function dangerTyped() {
  $("danger-yes").disabled = $("danger-word").value !== "Delete";
}

async function dangerGo(e) {
  // Only a single, deliberate press: never a second click of a double
  // click, and never with the word not typed.
  if (e.detail > 1 || $("danger-word").value !== "Delete") return;
  const level = $("danger").dataset.level;
  const word = $("danger-word").value;
  $("danger").close("yes");
  const waiting = busyNote(level === "oldcopy" ? "the clean-up" : "the delete");
  // v0.23.6: the old copy of the archive uses this same box.
  const ask = level === "oldcopy" ? ["/api/cleanup/oldcopy", { id: $("danger").dataset.id, word }] : ["/api/reset", { level, word }];
  try { await postJSON(...ask); } catch (e) { waiting(); message(e.message, true, "Nothing was deleted"); return; }
  waiting();
  set.awaiting = true;
  state.refreshAfter = true; // as for a backup
  message("");
  window.scrollTo({ top: 0 }); // the progress panel is at the top
  poll();
}

function resetResult(r) {
  const x = r.reset || {};
  const what = (x.deleted === 1 ? "1 file" : num(x.deleted || 0) + " files") + " (" + fmtBytes(x.bytes || 0) + ")";
  // The search index removes its two small companion files itself when it
  // closes, so they are often gone by the time their turn comes.
  const gone = x.gone ? " " + (x.gone === 1 ? "1 listed file had" : num(x.gone) + " listed files had") +
    " already gone by then (the search index tidies its small companion files away when it closes)." : "";
  if (r.ok) {
    if (x.level === "settings") {
      message("Settings reset to their defaults. Your archive and search index were not changed. Your original chat logs were not touched.");
      offerSetup();
    }
    else if (x.level === "index") message("Deleted " + what + ": the search index." + gone + " Keepsake built it again from your archive. Your original chat logs were not touched.");
    else {
      // Back to the start, as on a first launch; the popup says what was
      // done, since the Settings line would not be seen there.
      location.hash = "#search";
      noticeBox("Everything was deleted", "Deleted " + what + "." + gone + " Your original chat logs were not touched.\nKeepsake copies nothing until you press Check for new chats.");
    }
    return;
  }
  message("The delete stopped: " + r.error + "." +
    (x.deleted ? "\n" + what + " were deleted before that; " : "\nNothing was deleted; ") +
    "everything else was left as it was. Your original chat logs were not touched. Open the box again to finish once the problem is fixed.", true, "The delete stopped");
}

// ---------- archive health ----------

async function checkArchive() {
  const waiting = busyNote("the check");
  try { await postJSON("/api/check", {}); } catch (e) { waiting(); message(e.message, true); return; }
  waiting();
  set.awaiting = true;
  state.refreshAfter = true; // as above
  $("check-result").replaceChildren();
  message("");
  window.scrollTo({ top: 0 }); // the progress panel is at the top
  poll();
}

const KIND_WORDS = { damaged: "Damaged", missing: "Missing", stray: "Not part of the archive", leftover: "Leftover temporary file", note: "Friend picture" };

// renderCheck shows what Check Archive Health found, in plain words.
function renderCheck(r) {
  set.checkShown = true;
  const box = $("check-result");
  if (!r) { box.replaceChildren(); return; }
  const out = [];
  const problems = r.problems || [], others = r.others || [], notes = r.notes || [];
  if (r.stopped) {
    out.push(el("p", { class: "note" }, "The check was stopped before the end. Nothing was changed. Run it again to check every file."));
  } else if (problems.length) {
    out.push(el("p", { class: "note" }, (problems.length === 1 ? "1 file has a problem" : num(problems.length) + " files have a problem") +
      " (" + num(r.intact) + " of " + num(r.files) + " files are intact). The check changed nothing."));
  } else {
    out.push(el("p", { class: "ok-line" }, r.files === 0 ? "Your archive has no files yet." : r.files === 1 ? "The 1 archive file is intact." : "All " + num(r.files) + " archive files are intact."));
  }
  const list = (items) => el("ul", { class: "check-list" }, ...items.map((p) =>
    el("li", {}, el("b", {}, KIND_WORDS[p.kind] || p.kind), ": ", el("span", { class: "path" }, shownPath(p.path)), el("div", { class: "small muted" }, p.what))));
  if (problems.length) out.push(list(problems));
  // Friend pictures (v0.15.0): a missing one is a plain note, never a
  // problem with the archive.
  if (notes.length) {
    out.push(el("p", { class: "small" }, notes.length === 1 ? "A note about 1 friend picture. The rest is fine:" : "A note about " + num(notes.length) + " friend pictures. The rest is fine:"));
    out.push(list(notes));
  } else if (r.pictures > 0) {
    out.push(el("p", { class: "muted small" }, (r.pictures === 1 ? "Your 1 friend picture is" : "All " + num(r.pictures) + " friend pictures are") + " there and can be read."));
  }
  if (others.length) {
    out.push(el("p", { class: "small" }, "Also found " + (others.length === 1 ? "1 file that is not part of your archive. It is harmless and was left alone:"
      : num(others.length) + " files that are not part of your archive. They are harmless and were left alone:")));
    out.push(list(others));
  }
  if (r.setAside > 0) {
    out.push(el("p", { class: "muted small" }, (r.setAside === 1 ? "1 small file" : num(r.setAside) + " small files") +
      " merged by Tidy archive " + (r.setAside === 1 ? "was" : "were") + " not checked: " + (r.setAside === 1 ? "its" : "their") + " chat lines are in the merged files, which were checked."));
  }
  if (r.basic > 0) {
    out.push(el("p", { class: "muted small" }, (r.basic === 1 ? "1 file" : num(r.basic) + " files") +
      " from another computer's notebook could only be checked with its own built-in checksum, because that computer has not run Keepsake 0.8.0 or later yet."));
  }
  out.push(el("p", { class: "muted small" }, "Checked " + fmtStamp(r.at) + " in " + fmtDuration(r.seconds) + "."));
  box.replaceChildren(...out);
}

// ---------- display ----------

async function savePrefs(theme, text) {
  // While the guide previews a look, only the text size shows at once.
  if (lookHeld) applyLook(lookHeld.theme, text); else applyLook(theme, text);
  const v = set.view || {};
  try { await postJSON("/api/settings/prefs", { textSize: text, theme, noticeMB: v.noticeMB || 1024, warnMB: v.warnMB || 5120 }); }
  catch (e) { message(e.message, true); }
}

// ---------- rebuild ----------

async function rebuild() {
  const ok = await confirmBox("Rebuild the search index?",
    [$("rebuild-time").textContent,
      ...(state.status && state.status.oldIndex
        ? ["Keepsake builds a new search index from your archive, and keeps the old one until the new one is ready. Your archive and your original chat logs are not touched.",
          "Searches work as they do now until it finishes. Cancel is safe: the old search index stays."]
        : ["Keepsake throws away the search index and builds a new one from your archive. Your archive and your original chat logs are not touched.",
          "Until it finishes, searches may miss some lines. Stop is safe: the next launch carries on."])],
    "Rebuild now");
  if (!ok) return;
  const waiting = busyNote("the rebuild");
  try { await postJSON("/api/rebuild", {}); } catch (e) { waiting(); message(e.message, true); return; }
  waiting();
  set.awaiting = true;
  // A small job can end before the page first looks; this makes poll
  // report it anyway instead of taking it for an automatic update.
  state.refreshAfter = true;
  message("");
  window.scrollTo({ top: 0 }); // the progress panel is at the top
  poll();
}

// busyNote is for a rebuild or move asked for while an automatic update
// is running. The app then waits for that update to end (normally a few
// seconds) and starts the job straight after, instead of refusing it as
// busy; meanwhile the page says why nothing has happened yet. It returns a
// function to call once the app has answered.
function busyNote(job) {
  let answered = false;
  const show = () => {
    if (!answered) message("An automatic check for new chats is running; it should take a few seconds. Keepsake starts " + job + " as soon as it ends.");
  };
  if (state.status && state.status.running && state.status.auto) show();
  // The update may have started since the page last asked. Starting a job
  // takes the app a moment, so an answer that has not come within half a
  // second means it is waiting for the update. (Asking for the status
  // instead can itself be slow while an update fills the index.)
  const timer = setTimeout(show, 500);
  return () => { answered = true; clearTimeout(timer); };
}

// ---------- tabs ----------

const TABS = ["chats", "storage", "look", "troubleshooting", "about"];

// Browsers that can find text in a hidden tab (Ctrl+F) and open it get the
// tabs hidden that way; the others hide them fully.
const findInHidden = "onbeforematch" in document.body;

// selectTab shows one Settings tab. With save, the choice is remembered on
// this computer (in the settings file, since the page's address changes
// every run) and put in the address, so Reload stays on it.
function selectTab(tab, save, focus) {
  if (!TABS.includes(tab)) tab = "chats";
  set.tab = tab;
  for (const name of TABS) {
    const on = name === tab;
    const b = $("tab-" + name), panel = $("panel-" + name);
    b.setAttribute("aria-selected", String(on));
    b.tabIndex = on ? 0 : -1;
    if (on) panel.removeAttribute("hidden");
    else panel.setAttribute("hidden", findInHidden ? "until-found" : "");
  }
  if (focus) $("tab-" + tab).focus();
  if (/^#(settings|firestorm)/.test(location.hash) && location.hash !== "#settings/" + tab) history.replaceState(null, "", "#settings/" + tab);
  if (save) {
    set.tabFromServer = false;
    // Saved a moment later, once: arrowing through the tabs would
    // otherwise send several saves that can arrive out of order.
    clearTimeout(set.tabSave);
    set.tabSave = setTimeout(() => postJSON("/api/settings/tab", { tab: set.tab }).catch(() => { /* only a convenience */ }), 400);
  }
}

// showSettingsTab is how the page's address picks a tab (see showView in
// app.js): a named tab, or with none the one used last. help opens the
// Firestorm help on Chats. section (v0.23.3) opens one section on the tab
// by itself, and goes there: its short name ("backup" for #sec-backup) or
// the id of something in it ("viewers-look"). A tab alone stays folded.
function showSettingsTab(tab, help, section) {
  if (help) {
    selectTab("chats", true);
    openSectionFor("firestorm-help", { focus: true, again: true });
    return;
  }
  if (tab) selectTab(tab, true);
  else selectTab(set.tab, false);
  const target = sectionTarget(section);
  if (target) openSectionFor(target, { focus: true, again: true });
}

// Arrow keys move between tabs, as in any tab row; Home and End go to the
// first and last.
function tabKeys(e) {
  const i = TABS.indexOf(set.tab);
  const to = { ArrowRight: i + 1, ArrowLeft: i - 1, Home: 0, End: TABS.length - 1 }[e.key];
  if (to === undefined) return;
  e.preventDefault();
  selectTab(TABS[(to + TABS.length) % TABS.length], true, true);
}

// ---------- sections that fold (v0.23.3) ----------

// Every section on every Settings tab folds down to its header, like the
// Help boxes on About (a <details> with its heading in the summary row and
// the same chevron): it "keeps it clean as it grows". Each starts folded
// and shows, while folded, one line of plain words from what the page
// already has (counts and settings, never a key, a path or a chat line)
// and a quiet badge when something waits inside, so folding never hides
// news. The sections left open are kept with the page's other choices (the
// settings file, through /api/page); the Danger zone never is, and starts
// folded every visit. Opening or closing one is no change: nothing goes in
// Change History and there is nothing to undo.
const SEC = Object.freeze({ danger: "sec-danger" });
const secState = { loaded: false, early: false, save: null };

// SECTION_WORDS are the folded headers' words, in one place.
const SECTION_WORDS = Object.freeze({
  count: (n, one, many) => n === 1 ? "1 " + one : num(n) + " " + many,
  ago: (when) => {
    const days = Math.floor((Date.now() - new Date(when)) / 86400000);
    return days <= 0 ? "today" : days === 1 ? "yesterday" : num(days) + " days ago";
  },
  // A badge says what waits inside in a few words, and the line at the top
  // of its section the rest (v0.99.7).
  newBadge: (what) => "New: " + what,
  checkBadge: (what) => "Check: " + what,
  badgeLabel: (text) => text + ". Open this section and show it.",
  gone: { what: "folder not found", says: (paths) => "Keepsake cannot find " + (paths.length === 1 ? "this folder" : "these folders") + " right now: " + paths.join("; ") + ". Chats already copied from " + (paths.length === 1 ? "it" : "them") + " are safe. If it is on a drive that is not plugged in, plug it in. If you moved it, press Add chats and choose it again." },
  nearby: { what: "nearby chat", at: "nearby-warn" }, // its warning is a line of its own
  viewer: { what: "viewer found", says: "Keepsake found chats of a viewer it is not reading yet. The bell at the top offers them, or press Add chats." },
  folder: { what: "folder found", says: "Keepsake found a new chat folder it is not reading yet: tick it below, where it says “new”." },
  avatar: { what: "avatar found", says: (names) => "Keepsake found chats of " + names.map((n) => "“" + n + "”").join(", ") + ", which it is not reading yet. Tick Use this avatar below to read them." },
  dateOrder: { what: "day or month first", says: (n) => "Keepsake cannot tell whether the day or the month comes first in " + SECTION_WORDS.count(n, "folder", "folders") + ". Choose Day first or Month first below." },
  fsGone: { what: "folder not found", says: "Keepsake cannot find Firestorm's own folder right now, so Travel has no new trips. Choose the folder below." },
  backupDue: { none: "no backup yet", old: "backup is old", says: (last) => !last ? "Your archive is not backed up yet. " + "Choose a backup folder below, then press Back up now." : "The last backup was " + SECTION_WORDS.ago(last) + ". Press Back up now below." },
  tidyDue: { what: "time to tidy", says: "Your archive has many small files. Press Tidy archive… below: it shows first what it would do." },
  sizeUp: { what: "archive is big", says: "Your archive has passed one of the sizes set below. It keeps working; a very big archive can slow a sync service down." },
  damaged: { what: "file problem", says: (n) => SECTION_WORDS.count(n, "file has a problem", "files have a problem") + ". The list below says which, and what to do." },
  logs: (viewers, folders) => folders ? SECTION_WORDS.count(viewers, "viewer", "viewers") + ", " + SECTION_WORDS.count(folders, "folder", "folders") : "No chat log folder yet",
  avatars: (n, accounts) => n ? [SECTION_WORDS.count(n, "avatar", "avatars"), accounts ? SECTION_WORDS.count(accounts, "Aurora account", "Aurora accounts") : ""].filter(Boolean).join(", ") : "No avatar found yet",
  dates: (folders, chosen, open) => !folders ? "No chats folders yet"
    : open ? SECTION_WORDS.count(open, "folder", "folders") + " not decided"
    : chosen ? "Your choice for " + SECTION_WORDS.count(chosen, "folder", "folders") + ", the rest Automatic" : "Automatic",
  importLine: "Copy in chats from another computer or an old backup",
  firestorm: (known, chosen, there) => !known ? "Not found on this computer" : (chosen ? "A folder you chose" : "Firestorm's usual folder") + (there ? "" : ", not there right now"),
  autoLocked: "Off for this run",
  sorting: "Every change is kept in Change History",
  places: (data, index) => "Archive " + fmtBytes(data) + ", search index " + fmtBytes(index),
  backup: (setUp, last) => !setUp ? "Not set up" : !last ? "Set up, nothing backed up yet" : "Set up, last backup " + SECTION_WORDS.ago(last),
  parcels: (p) => !p ? "Off" : p.lastDrop ? "On, last dropped off " + SECTION_WORDS.ago(p.lastDrop) : "On, nothing dropped off yet",
  parcelAsk: { what: "new computer", says: "A parcel from a computer Keepsake does not know yet is in your drop-off folder. Look at it below." },
  parcelProblem: "drop-off folder",
  tidy: (td) => td.last ? "Last tidied " + SECTION_WORDS.ago(td.last) : "Not tidied yet",
  size: (files, bytes) => SECTION_WORDS.count(files, "chat file", "chat files") + ", " + fmtBytes(bytes),
  computers: (n) => SECTION_WORDS.count(n, "computer", "computers"),
  imports: (n, lines) => n ? SECTION_WORDS.count(n, "import", "imports") + ", " + SECTION_WORDS.count(lines, "line", "lines") : "No imports yet",
  danger: "Be careful in here",
  debug: "For when something is slow or looks wrong",
  display: (theme, text) => theme + ", " + text.toLowerCase() + " text",
  rezbanner: (on) => on ? "On" : "Off",
  search: { type: "As I type", enter: "When I press Enter" },
  trouble: "Rebuild the search index",
  setup: "Open the first-run guide again",
  app: (a) => a.auto ? "Checks each time Keepsake starts" : "Checks only when you press the button",
  appNew: (version) => "version " + version,
  health: (r) => !r ? "Not checked yet" : r.stopped ? "The last check was stopped"
    : (r.problems || []).length ? SECTION_WORDS.count(r.problems.length, "file has a problem", "files have a problem") : "Every file intact at the last check",
});

// panelSections are a tab's sections: its Settings cards and, on About,
// its Help boxes. The boxes inside a section stay as they are.
function panelSections(panel) {
  return [...panel.querySelectorAll(":scope > section.set-sec > details.sec, :scope > details.help-box")];
}
function allSections() {
  return TABS.flatMap((t) => panelSections($("panel-" + t)));
}

// sectionTarget is what #settings/<tab>/<section> names: a section's short
// name ("backup") or the id of something in Settings ("viewers-look").
function sectionTarget(name) {
  if (!name || !/^[a-z][a-z0-9-]{0,40}$/.test(name)) return null;
  const t = $("sec-" + name) || $(name);
  return t && $("view-settings").contains(t) ? t : null;
}

// scrollToSection brings a target into view below the sticky header: a
// whole section by its card. The header's height is measured, because it
// grows when the top bar wraps on a narrow window.
function scrollToSection(t) {
  const at = t.matches("details.sec") ? t.parentElement : t;
  const head = document.querySelector("header.top");
  const clear = head && getComputedStyle(head).position === "sticky" ? Math.ceil(head.getBoundingClientRect().height) + 12 : 0;
  if (clear) at.style.scrollMarginTop = clear + "px";
  at.scrollIntoView({ block: "start" });
}

// openSectionFor is the one way into Settings with a target (an element
// or its id): it shows the target's tab, opens the section holding it and
// any box inside that holds it, and goes there. how: scroll false to only
// open; focus true to put the keyboard on the target (a section: its
// header) or an element to focus; save to remember the tab, as a click
// would; again to scroll once more after Settings has drawn its lists.
// Every jump uses it: the address (#settings/<tab>/<section>,
// #firestorm), the bell's Settings buttons, the Help links, and results
// written in a section.
function openSectionFor(target, how) {
  how = how || {};
  let t = typeof target === "string" ? $(target) : target;
  if (!t || !$("view-settings").contains(t)) return null;
  if (t.matches("section.set-sec")) t = t.querySelector(":scope > details.sec");
  const panel = t.closest(".tab-panel");
  const tab = panel ? panel.id.replace(/^panel-/, "") : "";
  if (panel && panel.hidden && TABS.includes(tab)) selectTab(tab, !!how.save);
  for (let d = t.closest("details"); d; d = d.parentElement ? d.parentElement.closest("details") : null) d.open = true;
  if (how.scroll !== false) {
    scrollToSection(t);
    if (how.again) set.pendingScroll = t;
  }
  if (how.focus) {
    const f = how.focus === true ? (t.matches("details") ? t.querySelector(":scope > summary") : t) : how.focus;
    if (f && f.focus) f.focus({ preventScroll: true });
  }
  return t;
}

// settingsEntered runs when Settings is shown from another view: the
// Danger zone starts folded every visit.
function settingsEntered() {
  const d = $(SEC.danger);
  if (d) d.open = false;
  // The line about a folder just added is for that visit only (v0.99.3).
  if (set.justAdded && set.justAdded.seen) set.justAdded = null;
}

// openIds are the open sections to keep: never the Danger zone.
function openIds() {
  return allSections().filter((d) => d.open && d.id !== SEC.danger).map((d) => d.id);
}

// saveOpenSections keeps the open sections, once, a moment after the last
// change (Open all toggles many at once). Before what was kept has been
// read, a change only waits, so it never overwrites it.
function saveOpenSections() {
  if (!secState.loaded) { secState.early = true; return; }
  clearTimeout(secState.save);
  secState.save = setTimeout(() => {
    api("/api/page", null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ settingsOpen: openIds() }) })
      .catch(() => { /* only a convenience: this visit keeps them anyway */ });
  }, 400);
}

// applyOpenSections opens the sections kept open last time (app.js gives
// them from /api/page). A section opened already, by a jump, stays open.
function applyOpenSections(ids) {
  if (secState.loaded) return;
  const keep = new Set(ids || []);
  for (const d of allSections()) if (keep.has(d.id) && d.id !== SEC.danger) d.open = true;
  secState.loaded = true;
  if (secState.early) saveOpenSections();
}

// renderSectionHeads fills every folded header's summary line and badge
// from what the page already has: Settings' answer, the status and the
// dates view. A part it cannot work out is left empty.
function renderSectionHeads() {
  const v = set.view;
  if (!v) return;
  const st = (typeof state !== "undefined" && state.status) || {};
  const W = SECTION_WORDS;
  const pressed = (id) => { const b = $(id) && $(id).querySelector('.seg[aria-pressed="true"]'); return b ? b.textContent.trim() : ""; };
  const logs = v.logs || [];
  const avatars = (v.avatars && v.avatars.avatars) || [];
  const dates = (datesView && datesView.folders) || [];
  const b = v.backup || {}, td = v.tidy || {}, f = v.firestorm || {};
  const comps = v.computers || [], imps = v.imports || [];
  const place = (k) => ((v.places || []).find((p) => p.key === k) || {}).bytes || 0;
  const gone = logs.filter((l) => !l.exists).map((l) => shownPath(l.path));
  const newAvatars = avatars.filter((a) => a.new).map((a) => a.label || avLabel(a.name));
  const undecided = dates.filter((x) => x.why === "open" && x.answer !== "unsure").length;
  const problems = v.lastCheck ? (v.lastCheck.problems || []).length : 0;
  // check and fresh are what a badge names, each { what, says }; a Check
  // goes before anything new.
  const heads = {
    logs: { sum: W.logs(new Set(logs.map((l) => l.pick || "other")).size, logs.length),
      check: [gone.length ? { what: W.gone.what, says: W.gone.says(gone) } : null, $("nearby-warn").hidden ? null : W.nearby],
      fresh: [(st.newViewers || []).length ? W.viewer : null, logs.some((l) => (l.folders || []).some((r) => r.new)) ? W.folder : null] },
    avatars: { sum: W.avatars(avatars.length, avatars.filter((a) => a.account).length),
      fresh: [newAvatars.length ? { what: W.avatar.what, says: W.avatar.says(newAvatars) } : null] },
    dates: { sum: datesView ? W.dates(dates.length, dates.filter((x) => x.answer === "dmy" || x.answer === "mdy").length, dates.filter((x) => x.why === "open").length) : "",
      check: [undecided ? { what: W.dateOrder.what, says: W.dateOrder.says(undecided) } : null] },
    import: { sum: W.importLine },
    firestorm: { sum: W.firestorm(!!f.path, !!f.chosen, !!f.exists), check: [!!f.path && !f.exists ? W.fsGone : null] },
    auto: { sum: v.autoLocked ? W.autoLocked : pressed("auto-update") },
    search: { sum: searchNow ? W.search[searchNow.mode] : "" },
    sorting: { sum: W.sorting },
    places: { sum: (v.places || []).length ? W.places(place("data"), place("index")) : "",
      check: [(v.places || []).some((p) => p.key === "data" && p.cloud) ? { what: CLOUD_WORDS.what, at: "cloud-data" } : null] },
    backup: { sum: W.backup(!!b.folder, b.last), check: [b.due && v.lines > 0 ? { what: b.last ? W.backupDue.old : W.backupDue.none, says: W.backupDue.says(b.last) } : null, b.cloud ? { what: CLOUD_WORDS.what, at: "backup-warn" } : null] },
    parcels: { sum: W.parcels(v.parcels), check: [v.parcels && v.parcels.problem ? { what: W.parcelProblem, says: v.parcels.problem } : null,
      v.parcels && v.parcels.computers.some((c) => c.status === "ask" || c.status === "changed") ? W.parcelAsk : null] },
    tidy: { sum: W.tidy(td), check: [td.due && v.lines > 0 ? W.tidyDue : null] },
    size: { sum: comps.length ? W.size(comps.reduce((n, c) => n + (c.files || 0), 0), v.watch ? v.watch.bytes : comps.reduce((n, c) => n + (c.bytes || 0), 0)) : "",
      check: [v.watch && v.watch.level ? W.sizeUp : null] },
    computers: { sum: comps.length ? W.computers(comps.length) : "" },
    imports: { sum: W.imports(imps.length, imps.reduce((n, im) => n + (im.lines || 0), 0)) },
    danger: { sum: W.danger },
    debug: { sum: W.debug },
    display: { sum: pressed("theme") && pressed("text-size") ? W.display(pressed("theme"), pressed("text-size")) : "" },
    rezbanner: { sum: W.rezbanner($("rezbanner-on").checked) },
    trouble: { sum: W.trouble },
    setup: { sum: W.setup },
    app: { sum: appView ? W.app(appView) : "", fresh: [appNewer() ? { what: W.appNew(appNewer()), at: "app-result" } : null] },
    health: { sum: W.health(v.lastCheck), check: [problems ? { what: W.damaged.what, says: W.damaged.says(problems) } : null] },
  };
  for (const [k, h] of Object.entries(heads)) {
    const sum = $("sum-" + k), badge = $("badge-" + k), warn = $("warn-" + k);
    if (sum) sum.textContent = h.sum || "";
    if (!badge) continue;
    const check = (h.check || []).filter(Boolean), fresh = (h.fresh || []).filter(Boolean);
    const now = check.length ? check : fresh;
    const what = now.map((x) => x.what).join(", ");
    badge.hidden = !now.length;
    badge.textContent = !now.length ? "" : check.length ? W.checkBadge(what) : W.newBadge(what);
    if (now.length) badge.setAttribute("aria-label", W.badgeLabel(badge.textContent)); else badge.removeAttribute("aria-label");
    // Pressing it goes to the line about the thing it names first
    // (v0.99.9), not to another warning that happens to be above it.
    badge.dataset.at = !now.length ? "" : now[0].at || "warn-" + k;
    if (!warn) continue;
    const says = [...check, ...fresh].map((x) => x.says).filter(Boolean);
    warn.hidden = !says.length;
    warn.replaceChildren(...says.map((t) => el("p", {}, t)));
  }
}

// openBadge opens the section of a badge and goes to the line about what
// it names (renderSectionHeads).
function openBadge(k) {
  const at = $($("badge-" + k).dataset.at || "");
  openSectionFor("sec-" + k, { focus: at && !at.hidden ? at : true });
}

// ---------- App updates (v0.99.9) ----------

// appView is the last answer of /api/appcheck. Asking for it never goes
// online; only pressing the button does (action "check").
let appView = null;

// APP_WORDS are the section's own words; how a check ended is said by the
// app itself (internal/appcheck, words).
const APP_WORDS = Object.freeze({
  check: "Check for app update",
  checking: "Checking…",
  noNotes: "The release page says what changed.",
  on: "Saved. Keepsake will check for a new version each time it starts, beginning with the next start.",
  off: "Saved. Keepsake checks for a new version only when you press the button.",
  bell: (version) => "Version " + version + " of Keepsake is out.",
});

function appNewer() {
  return appView && appView.result && appView.result.kind === "newer" ? appView.result.version : "";
}

async function loadAppCheck() {
  try { appView = await api("/api/appcheck"); } catch (e) { return; }
  renderAppCheck();
}

// renderAppCheck shows the section. What GitHub sent is only ever text.
function renderAppCheck() {
  const a = appView;
  if (!a) return;
  $("app-auto").checked = !!a.auto;
  const r = a.result, version = appNewer();
  $("app-result").hidden = !r;
  $("app-said").textContent = r ? r.words : "";
  $("app-new").hidden = !version;
  $("app-notes").textContent = version ? r.notes || APP_WORDS.noNotes : "";
  renderSectionHeads();
}

async function checkApp() {
  const b = $("app-check");
  if (b.disabled) return;
  b.disabled = true;
  b.textContent = APP_WORDS.checking;
  try {
    appView = await postJSON("/api/appcheck", { action: "check" });
    renderAppCheck();
    refreshStatus();
  } catch (e) { message(e.message, true); }
  b.disabled = false;
  b.textContent = APP_WORDS.check;
  if (document.activeElement === document.body) b.focus();
}

async function saveAppAuto(on) {
  try {
    appView = await postJSON("/api/appcheck", { action: on ? "on" : "off" });
    message(on ? APP_WORDS.on : APP_WORDS.off);
  } catch (e) { message(e.message, true); }
  renderAppCheck();
}

// openAppPage opens the release page in the user's own browser. The app
// knows the address; the page only asks.
async function openAppPage() {
  try { await postJSON("/api/appcheck", { action: "open" }); } catch (e) { message(e.message, true); }
}

// openLink opens "website" or "feedback" (About, v0.99.10) the same way.
async function openLink(which) {
  try { await postJSON("/api/open", { page: which }); } catch (e) { message(e.message, true); }
}

// ---------- debug report (v1.2.4) ----------

// DEBUG_WORDS are the section's own words; what went wrong is said by the
// app itself (internal/app/debugrun.go).
const DEBUG_WORDS = Object.freeze({
  make: "Make a debug report",
  step: (v) => (v.stopping ? "Stopping" : v.step) + "… " + num(v.percent) + "%",
  cancelled: "Cancelled. Nothing was saved.",
  saved: (path) => "The report is saved as " + path,
});

// debugTimer asks again while a report is being made, and only then.
let debugTimer = 0;

async function loadDebug() {
  try { renderDebug(await api("/api/debug")); } catch (e) { if (debugTimer) debugSoon(); }
}

function debugSoon() {
  clearTimeout(debugTimer);
  debugTimer = setTimeout(loadDebug, 500);
}

function renderDebug(v) {
  const was = debugTimer;
  clearTimeout(debugTimer);
  debugTimer = 0;
  $("debug-make").disabled = v.running;
  $("debug-cancel").hidden = !v.running;
  $("debug-cancel").disabled = !!v.stopping;
  $("debug-step").textContent = v.running ? DEBUG_WORDS.step(v) : v.cancelled ? DEBUG_WORDS.cancelled : !v.text ? v.error || "" : "";
  $("debug-result").hidden = !v.text;
  $("debug-said").textContent = v.text ? v.error || DEBUG_WORDS.saved(v.path) : "";
  $("debug-show").hidden = !v.path;
  if ($("debug-text").textContent !== (v.text || "")) $("debug-text").textContent = v.text || "";
  if (v.running) { debugSoon(); return; }
  // Done: to what it made, if nothing else is being used.
  if (was && (document.activeElement === document.body || document.activeElement === $("debug-cancel"))) {
    (v.text ? $("debug-result") : $("debug-make")).focus();
  }
}

async function debugAct(action) {
  try { renderDebug(await postJSON("/api/debug", { action })); } catch (e) { message(e.message, true); }
}

// showAppUpdate is the bell's notice of a newer Keepsake an automatic
// check found; one that failed says nothing.
function showAppUpdate(st) {
  const version = st.appUpdate || "", id = "app-update-" + version;
  if (!version || sessionHidden(id)) { setNotice("app", null); return; }
  if (appNewer() !== version && !showAppUpdate.asked) { showAppUpdate.asked = true; loadAppCheck(); }
  setNotice("app", { id, text: APP_WORDS.bell(version) + " You have " + $("ver-now").textContent + ".",
    actions: [{ label: "What changed", href: "#settings/about/app", primary: true },
      { label: "Open the release page", run: openAppPage },
      { label: "Not now", run: () => { hideForVisit(id); setNotice("app", null); } }] });
}

// wireSections gives every tab its Open all and Close all, and keeps the
// open sections as they change.
function wireSections() {
  for (const b of document.querySelectorAll(".sec-all [data-all]")) {
    b.addEventListener("click", () => {
      const open = b.dataset.all === "open";
      for (const d of panelSections(b.closest(".tab-panel"))) d.open = open;
    });
  }
  for (const d of allSections()) d.addEventListener("toggle", saveOpenSections);
  for (const b of document.querySelectorAll(".sec-badge")) {
    b.addEventListener("click", (e) => { e.preventDefault(); e.stopPropagation(); openBadge(b.id.replace(/^badge-/, "")); });
  }
  // app.js may have read the kept sections before this file loaded.
  if (page.settingsOpen) applyOpenSections(page.settingsOpen);
}

// ---------- folder picker ----------

let pickerFor = null;

// browse opens the computer's own folder window (File Explorer's folder
// picker on Windows, Choose Folder on a Mac) through the app, which hands
// the chosen path back. A browser's own dialogs never tell a page the full
// path, so the app has to open it. If the system window cannot be opened,
// the page's own folder list is used instead. Typing a path still works.
async function browse(inputId) {
  const start = $(inputId).value.trim() || startFolder(inputId);
  const buttons = document.querySelectorAll('[data-browse="' + inputId + '"]');
  for (const b of buttons) b.disabled = true;
  const hint = "Choose a folder in the window that opened." + (MAC_WINDOW ? "" : " If you cannot see it, look behind this window or " + (ON_MAC ? "in the Dock." : "on the taskbar."));
  // Inside the Import chats window the page's own message line is hidden
  // behind it, so the hint shows in the window itself, and what was there
  // comes back if the folder window is cancelled (v0.20.1).
  // The same in Find my chat logs myself (v0.21.2).
  // The same in the viewer picker (v0.22.2), in its message line.
  const resultBox = { "import-path": "import-result", "manual-path": "manual-result", "vp-path": "vp-msg" }[inputId];
  const inImport = !!resultBox;
  const kept = inImport ? [...$(resultBox).childNodes] : null;
  const unhint = () => {
    if (inImport) $(resultBox).replaceChildren(...kept); else message("");
    if (inputId === "vp-path") $(resultBox).hidden = !kept.length;
  };
  if (inputId === "vp-path") $(resultBox).hidden = false;
  if (inImport) $(resultBox).replaceChildren(el("p", { class: "muted" }, hint));
  else message(hint);
  let r;
  try {
    r = await postJSON("/api/pick-folder", { purpose: { "backup-path": "backup", "firestorm-path": "firestorm", "import-path": "import", "manual-path": "manual" }[inputId] || inputId.replace("move-", ""), start });
  } catch (e) {
    unhint();
    message(e.message, true);
    return;
  } finally {
    for (const b of buttons) b.disabled = false;
  }
  unhint();
  if (!$(inputId)) return; // the box was closed while the window was open
  const win = { "import-path": "import", "manual-path": "manual" }[inputId];
  if (win && !$(win).open) return; // so was its window
  if (r.path) { await usePicked(inputId, r.path); return; }
  if (r.cancelled) { $(inputId).focus(); return; }
  await browseInPage(inputId, start);
}

// usePicked acts on a folder chosen in a folder window. Choosing it there is
// the choice, so no second button has to be pressed: the backup folder is
// set at once, with the same checks as a typed path. Only a move, which copies data, still asks first.
async function usePicked(inputId, path) {
  $(inputId).value = path;
  if (inputId === "backup-path") return setBackupFolder(false, true);
  if (inputId === "parcel-path") return setParcelFolder(false, true);
  if (inputId === "firestorm-path") return setFirestorm(path);
  if (inputId === "import-path") return importLook();
  if (inputId === "manual-path") return manualLook();
  if (inputId === "vp-path" && window.pickerPicked) return pickerPicked(path);
  if (inputId.startsWith("move-")) return startMove(inputId.slice("move-".length), path, false);
  if (inputId.startsWith("welcome-") && window.welcomePicked) return welcomePicked(inputId, path);
  $(inputId).focus();
}

// browseInPage is the page's own folder list, kept for when the system
// window cannot be opened.
async function browseInPage(inputId, start) {
  pickerFor = inputId;
  $("picker-err").hidden = true;
  await pickerOpen(start);
  $("picker").showModal();
}

// startFolder opens the picker next to the folder being changed.
function startFolder(inputId) {
  const v = set.view;
  if (!v) return "";
  if (inputId === "backup-path") return (v.backup && v.backup.folder) || "";
  if (inputId === "firestorm-path") return (v.firestorm && v.firestorm.path) || "";
  if (inputId === "import-path" || inputId === "manual-path" || inputId === "parcel-path" || inputId === "welcome-parcel-path" || inputId === "vp-path") return "";
  const key = inputId.replace("move-", "");
  const p = v.places.find((x) => x.key === key);
  if (p) return p.path;
  return v.logs && v.logs[0] ? v.logs[0].path : "";
}

async function pickerOpen(path) {
  let r;
  try { r = await api("/api/folders", path ? { path } : null); }
  catch (e) {
    $("picker-err").textContent = e.message + " Try another folder.";
    $("picker-err").hidden = false;
    if (!path) return;
    r = await api("/api/folders");
  }
  const sc = $("picker-shortcuts");
  // For the archive and backups: no cloud folder offered, and the pink
  // warning inside one. For a chat log folder, which is only read, neither.
  const kind = { "move-data": "data", "welcome-archive-path": "data", "backup-path": "backup", "welcome-backup-path": "backup" }[pickerFor];
  const own = pickerFor === "move-index" || pickerFor === "move-identity";
  sc.replaceChildren(...(r.shortcuts || []).filter((s) => !s.cloud || !(kind || own)).map((s) =>
    el("button", { type: "button", class: "chip", onclick: () => pickerOpen(s.path) }, s.label)));
  const l = r.listing;
  const list = $("picker-list");
  list.replaceChildren();
  if (!l) { $("picker-path").value = path || ""; return; }
  $("picker-err").hidden = true;
  $("picker-path").value = l.path;
  $("picker-up").disabled = !l.parent;
  $("picker-up").onclick = () => pickerOpen(l.parent);
  $("picker-cloud").replaceChildren(...(!r.cloud ? [] : kind ? [cloudWarnBox(kind, r.cloud)]
    : own ? [el("p", { class: "note small" }, "This folder is inside " + r.cloud + ", which syncs it to the internet and your other computers.")] : []));
  if (!l.folders.length) list.append(el("li", { class: "empty" }, "No folders inside this one."));
  for (const name of l.folders) {
    const sep = l.path.includes("\\") ? "\\" : "/";
    const next = l.path.endsWith(sep) ? l.path + name : l.path + sep + name;
    list.append(el("li", {}, el("button", { type: "button", onclick: () => pickerOpen(next) }, "📁 " + shownPath(name))));
  }
}

function pickerChoose() {
  const path = $("picker-path").value.trim();
  $("picker").close();
  if (!path || !$(pickerFor)) return;
  usePicked(pickerFor, path);
}

// offerSetup asks after Reset settings whether to run the guide again
// (v0.21.1).
async function offerSetup() {
  if (await confirmBox("Run setup again?", ["The setup guide asks which viewer, which of your avatars and where to keep things, with your current choices filled in. It never deletes anything."], "Yes", "No")) openWelcome(true);
}

// lookForViewersAgain runs viewer detection now (Settings, Chats). A
// viewer folder found that was never answered is offered in the bell.
async function lookForViewersAgain() {
  let v;
  try { v = await api("/api/viewers", { look: "1" }); } catch (e) { message(e.message, true); return; }
  const fresh = (v.viewers || []).filter((x) => x.new).length;
  message(!v.looked ? "This run was started with its own chat folders, so Keepsake doesn't look for viewers."
    : (v.found === 1 ? "Found 1 viewer folder" : "Found " + num(v.found) + " viewer folders") + ", " + num(v.confirmed) + " in use. " +
      (fresh ? (fresh === 1 ? "1 new one is" : num(fresh) + " new ones are") + " in the bell." : "Nothing new."));
  await refreshStatus();
}

// ---------- small helpers ----------

// signal, when given, gives the request up (startLook's abort).
async function postJSON(path, body, signal) {
  return api(path, null, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), signal });
}

async function revealFolder(key, n) {
  try { await postJSON("/api/reveal-folder", { key, n }); } catch (e) { message(e.message, true); }
}

// ---------- dates in your chats (v0.23.0) ----------

// renderDates is Settings, Chats, Dates in your chats (v0.23.1: always
// shown, one row per chat log folder, so the order can be changed even
// where Keepsake never asked): what Keepsake decided for the folder's
// dates and why, and Automatic (the default), Day first or Month first to
// change it. The words are DATE_WORDS (app.js).
function renderDates() {
  const folders = (datesView && datesView.folders) || [];
  $("dates-box").hidden = false;
  $("dates-intro").textContent = DATE_WORDS.intro;
  if (!folders.length) {
    $("dates-list").replaceChildren(el("li", { class: "muted", id: "date-none" }, datesView ? DATE_WORDS.noFolders : DATE_WORDS.loading));
    renderSectionHeads();
    return;
  }
  renderSectionHeads();
  $("dates-list").replaceChildren(...folders.map((f, i) => el("li", { class: "date-row", id: "date-row-" + i },
    el("div", { class: "grow" },
      el("div", {}, el("b", {}, f.name)),
      el("div", { class: "small", id: "date-why-" + i }, DATE_WORDS.why(f)),
      el("div", { class: "muted small", id: "date-now-" + i }, DATE_WORDS.detail(f)),
      el("div", { class: "date-choice", role: "group", "aria-label": DATE_WORDS.choiceLabel(f) },
        dateChoice(f, "auto", DATE_WORDS.auto, i), dateChoice(f, "dmy", DATE_WORDS.dayFirst, i), dateChoice(f, "mdy", DATE_WORDS.monthFirst, i))))));
}

// dateChoice is one choice's button; the one in effect is pressed.
// "I am not sure" (the bell's) shows as Automatic, as nothing is chosen.
function dateChoice(f, order, label, i) {
  const now = f.answer === "dmy" || f.answer === "mdy" ? f.answer : "auto";
  return el("button", { type: "button", class: "ghost pill small-btn", id: "date-" + order + "-" + i, "aria-pressed": String(now === order),
    "aria-label": label + ": " + DATE_WORDS.choiceTip(f, order),
    "data-tip": DATE_WORDS.choiceTip(f, order),
    onclick: () => { if (now !== order) setDateOrder(f, order, ""); } }, label);
}

// showFormatHelp opens About's "What format does Keepsake read?" at one
// of its parts (v0.23.0: the bell's note on date styles).
// The keyboard ends on that Help box's summary (v0.23.4): the part named
// may be a line inside it, which cannot take focus itself.
function showFormatHelp(id) {
  location.hash = "#settings/about";
  whenSettingsShown(() => {
    const t = $(id) || $("format-help");
    const box = t && t.closest("details.help-box");
    openSectionFor(t, { focus: box ? box.querySelector(":scope > summary") : true });
  });
}

// whenSettingsShown runs go a moment after Settings is on screen (v0.23.4).
// A link from another view (the Export window, the bell on Search) changes
// the address first and Settings is shown by the hashchange that follows:
// until then nothing in it can take focus, which was left on the page.
function whenSettingsShown(go) {
  if (!$("view-settings").hidden) { setTimeout(go, 0); return; }
  window.addEventListener("hashchange", () => setTimeout(go, 0), { once: true });
}

// confirmBox asks a yes or no question in a dialog and resolves to the
// answer. Each paragraph is plain text. With safeFirst, "no" is the
// highlighted button, for warnings where going ahead is the risky choice.
function confirmBox(title, paragraphs, yes, no, safeFirst) {
  $("confirm-title").textContent = title;
  // A paragraph is words, or an element made already (the warning box).
  $("confirm-text").replaceChildren(...paragraphs.filter(Boolean).map((t) => typeof t === "string" ? el("p", {}, t) : t));
  $("confirm-yes").textContent = yes;
  $("confirm-no").textContent = no || "Cancel";
  $("confirm-yes").className = (safeFirst ? "ghost" : "primary") + " pill small-btn";
  $("confirm-no").className = (safeFirst ? "primary" : "ghost") + " pill small-btn";
  const d = $("confirm");
  d.returnValue = "";
  d.showModal();
  return new Promise((resolve) => {
    d.addEventListener("close", () => resolve(d.returnValue === "yes"), { once: true });
  });
}

// ---------- wiring ----------

function wireSettings() {
  for (const name of TABS) {
    $("tab-" + name).addEventListener("click", () => selectTab(name, true));
    $("panel-" + name).addEventListener("beforematch", () => selectTab(name, true));
  }
  $("set-tabs").addEventListener("keydown", tabKeys);
  wireSections();
  // About's "Your privacy" link moves to the privacy section below it.
  $("privacy-link").addEventListener("click", (e) => {
    e.preventDefault();
    openSectionFor("privacy", { focus: $("h-privacy") });
  });
  if (ON_MAC) {
    // The page's own examples are Windows ones.
    for (const [id, words] of Object.entries({
      "firestorm-path": "Folder path, for example /Users/someone/Library/Application Support/Firestorm",
      "backup-path": "Backup folder, for example /Volumes/USB stick/Keepsake backup",
      "parcel-path": "Drop-off folder, for example /Volumes/USB stick/Keepsake drop-off",
      "welcome-parcel-path": "Drop-off folder, for example /Volumes/USB stick/Keepsake drop-off",
      "import-path": "Folder path, for example /Volumes/USB stick/Old Firestorm logs",
      "manual-path": "Folder path, for example /Users/someone/My viewer/logs",
    })) $(id).placeholder = words;
  }
  for (const b of document.querySelectorAll('[data-browse="firestorm-path"]')) b.addEventListener("click", () => browse("firestorm-path"));
  $("firestorm-set").addEventListener("click", () => { const p = $("firestorm-path").value.trim(); if (p) setFirestorm(p); else message("Type or browse to a folder first.", true); });
  $("firestorm-path").addEventListener("keydown", (e) => { if (e.key === "Enter") $("firestorm-set").click(); });
  $("firestorm-default").addEventListener("click", () => setFirestorm(""));
  for (const b of $("text-size").querySelectorAll(".seg")) b.addEventListener("click", () => savePrefs(lookNow.theme, b.dataset.v));
  for (const b of $("theme").querySelectorAll(".seg")) b.addEventListener("click", () => savePrefs(b.dataset.v, lookNow.text));
  $("rezbanner-on").addEventListener("change", async (e) => {
    const on = e.target.checked;
    try {
      await postJSON("/api/calendar/banner", { action: on ? "on" : "off" });
      message(on ? "Saved. The rezday banner shows when something is coming up." : "Saved. The rezday banner will not show when Keepsake opens.");
      if (window.loadRezBanner) loadRezBanner();
    } catch (err) { e.target.checked = !on; message(err.message, true); }
  });
  for (const b of $("auto-update").querySelectorAll(".seg")) b.addEventListener("click", () => saveAuto(b.dataset.v));
  for (const r of $("search-mode").querySelectorAll("input")) r.addEventListener("click", () => saveSearchMode(r.value));
  for (const b of $("search-when").querySelectorAll(".when")) b.addEventListener("click", () => saveSearchMode(b.dataset.when));
  $("app-check").addEventListener("click", checkApp);
  $("app-auto").addEventListener("change", (e) => saveAppAuto(e.target.checked));
  $("app-open").addEventListener("click", openAppPage);
  $("debug-make").addEventListener("click", () => debugAct("start"));
  $("debug-cancel").addEventListener("click", () => debugAct("cancel"));
  $("debug-show").addEventListener("click", () => debugAct("show"));
  $("debug-save").addEventListener("click", () => debugAct("save"));
  $("about-website").addEventListener("click", () => openLink("website"));
  $("about-feedback").addEventListener("click", () => openLink("feedback"));
  $("notice-ok").addEventListener("click", () => $("notice").close());
  $("size-save").addEventListener("click", () => saveLevels(+$("size-notice").value, +$("size-warn").value));
  $("size-reset").addEventListener("click", () => saveLevels(1024, 5120));
  $("rebuild").addEventListener("click", rebuild);
  $("check").addEventListener("click", checkArchive);
  $("tidy").addEventListener("click", tidyPreview);
  $("backup-set").addEventListener("click", () => setBackupFolder(false, false));
  $("backup-path").addEventListener("keydown", (e) => { if (e.key === "Enter" && !$("backup-set").disabled) setBackupFolder(false, false); });
  $("backup-path").addEventListener("input", () => { set.backupTyped = true; typedBackupChanged(); });
  // Leaving the box unused puts the current folder back, so the box never
  // shows a folder that is not the backup folder.
  $("backup-path").addEventListener("change", () => { if (!$("backup-path").value.trim()) showCurrentBackup(); });
  for (const b of document.querySelectorAll("#backup-pick [data-browse]")) b.addEventListener("click", () => browse(b.dataset.browse));
  $("backup-now").addEventListener("click", backupNow);
  $("backup-show").addEventListener("click", () => revealFolder("backup", 0));
  for (const b of $("backup-every").querySelectorAll(".seg")) b.addEventListener("click", () => saveBackupEvery(b.dataset.v));
  $("picker-close").addEventListener("click", () => $("picker").close());
  $("picker-go").addEventListener("click", () => pickerOpen($("picker-path").value.trim()));
  $("picker-path").addEventListener("keydown", (e) => { if (e.key === "Enter") pickerOpen($("picker-path").value.trim()); });
  $("picker-ok").addEventListener("click", pickerChoose);
  // Avatars' "More about avatars" opens its help in About (v0.21.0).
  $("avatars-help-link").addEventListener("click", () => {
    whenSettingsShown(() => openSectionFor("avatars-help", { focus: true }));
  });
  $("confirm-yes").addEventListener("click", () => $("confirm").close("yes"));
  $("import-open").addEventListener("click", importOpen);
  $("import-look").addEventListener("click", importLook);
  for (const b of document.querySelectorAll('[data-browse="import-path"]')) b.addEventListener("click", () => browse("import-path"));
  // Find my chat logs myself (v0.21.2).
  $("logs-picker").addEventListener("click", () => openPicker());
  for (const b of document.querySelectorAll('[data-browse="manual-path"]')) b.addEventListener("click", () => browse("manual-path"));
  $("manual-look").addEventListener("click", manualLook);
  $("manual-add").addEventListener("click", manualAdd);
  // "Look at a folder first." under the greyed Add button (v0.22.0),
  // until the button is on or a look's own words say why it is off.
  const manualHint = () => { $("manual-add-hint").hidden = !$("manual-add").disabled || $("manual-result").childElementCount > 0; };
  new MutationObserver(manualHint).observe($("manual-add"), { attributes: true, attributeFilter: ["disabled"] });
  new MutationObserver(manualHint).observe($("manual-result"), { childList: true });
  manualHint();
  $("manual-cancel").addEventListener("click", () => $("manual").close());
  $("manual-done").addEventListener("click", () => $("manual").close());
  // Closing a window (Cancel, Escape) gives up a look still running. The
  // event comes a moment late, so not one opened again meanwhile.
  $("manual").addEventListener("close", () => { if (manual.look && !$("manual").open) { manual.look.abort(); manual.look = null; lookBusy("manual", false); } });
  $("import").addEventListener("close", () => { if (imp.look && !$("import").open) { imp.look.abort(); imp.look = null; lookBusy("import", false); } });
  $("manual-format-link").addEventListener("click", showFormatHere);
  $("manual-path").addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); manualLook(); } });
  $("manual-path").addEventListener("input", () => { if ($("manual-path").value.trim() !== manual.typed) { $("manual-add").disabled = true; manualFinished(false); } });
  // The first-run guide's Browse… buttons (v0.21.1).
  for (const b of document.querySelectorAll("#view-welcome [data-browse]")) b.addEventListener("click", () => browse(b.dataset.browse));
  // Run setup again opens the guide with the current choices; it never
  // deletes anything.
  $("run-setup").addEventListener("click", () => openWelcome(true));
  // Look for viewers again (v0.21.1): looks now and offers anything new
  // in the bell.
  $("viewers-look").addEventListener("click", lookForViewersAgain);
  $("import-path").addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); importLook(); } });
  $("import-path").addEventListener("input", () => { if ($("import-path").value.trim() !== imp.typed) $("import-add").disabled = true; });
  $("import-add").addEventListener("click", importAdd);
  // Import chats says, next to Add the new lines, that added chats stay.
  $("import-add").closest(".pick-row").before(avatarWarnBox("import-warn", "import"));
  $("import-cancel").addEventListener("click", () => $("import").close());
  for (const b of document.querySelectorAll(".danger-open")) b.addEventListener("click", () => dangerOpen(b.dataset.level));
  for (const b of document.querySelectorAll('[data-browse="parcel-path"]')) b.addEventListener("click", () => browse("parcel-path"));
  $("parcel-path").addEventListener("input", () => { set.parcelTyped = true; typedParcelChanged(); });
  $("parcel-path").addEventListener("keydown", (e) => { if (e.key === "Enter" && !$("parcels-set").disabled) setParcelFolder(false, false); });
  $("parcels-set").addEventListener("click", () => setParcelFolder(false, false));
  $("parcels-sync").addEventListener("click", syncNow);
  $("parcels-off").addEventListener("click", turnOffParcels);
  $("parcels-show").addEventListener("click", () => revealFolder("parcels", 0));
  $("parcels-help-link").addEventListener("click", (e) => { e.preventDefault(); openSectionFor("parcels-help", { focus: true }); });
  $("danger-word").addEventListener("input", dangerTyped);
  // Enter in the box, or on the button, never deletes: only a click (or
  // Space on the focused button) after typing the word.
  $("danger-word").addEventListener("keydown", (e) => { if (e.key === "Enter") e.preventDefault(); });
  $("danger-yes").addEventListener("keydown", (e) => { if (e.key === "Enter") e.preventDefault(); });
  $("danger-yes").addEventListener("click", dangerGo);
  $("danger-no").addEventListener("click", () => $("danger").close("no"));
  $("confirm-no").addEventListener("click", () => $("confirm").close("no"));
  jobDone.push(async () => {
    const st = await api("/api/status").catch(() => null);
    if (!set.awaiting || !st || !st.job) { if (!$("view-settings").hidden) loadSettings(); return; }
    set.awaiting = false;
    moveResult(st.job);
    if (st.job.job === "check") {
      renderCheck(st.job.check);
      if (st.job.error) message("The check could not run: " + st.job.error, true);
      else if (st.job.cancelled) message("Check stopped. Nothing was changed.");
      else if (st.job.ok) message(st.job.check.problems && st.job.check.problems.length ? "Check finished: see the result under Check archive health." : "Check finished: every archive file is intact.");
      // The result is written in Check archive health: never left inside
      // a folded section (v0.23.3).
      openSectionFor("check-result", { scroll: false });
    }
    if (st.job.job === "backup") backupResult(st.job);
    if (st.job.job === "parcel") syncResult(st.job, st);
    if (st.job.job === "tidy") await tidyResult(st.job);
    if (st.job.job === "cleanup") cleanupResult(st.job);
    if (st.job.job === "import") importResult(st.job);
    if (st.job.job === "reset") resetResult(st.job);
    if (st.job.job === "rebuild") {
      message(st.job.ok ? "The search index was rebuilt." : st.job.cancelled ? "Rebuild stopped. Nothing is lost: the next check for new chats carries on." : "The rebuild did not finish: " + st.job.error, !st.job.ok);
    }
    if (st.job.job === "reindex" && !st.job.ok) {
      message(st.job.cancelled ? "Rebuild cancelled. Your old search index is as it was." : st.job.error, !st.job.cancelled);
    }
    if (!$("view-settings").hidden) loadSettings();
  });
}

wireSettings();
// app.js showed the view before this file had loaded; now the tab can be
// picked too.
if (!$("view-settings").hidden) showView();
