// Keepsake: the first-run Welcome guide (v0.21.1).
//
// A full page in seven steps, shown only on a fresh install (no settings
// yet), or when Settings, Troubleshooting, Run setup again opens it (with
// the current choices filled in). Every step has Back and Skip this step;
// nothing is saved until Start, which sends every answer at once.
//
// Step 2 is the viewer picker (v0.22.2, picker.js): "Where does your
// viewer keep your chats?", one step per viewer ticked, each a ticked
// list; its Do this later starts with an empty archive. Avatars are
// ticked there, so step 4 (Which of your avatars?) is no longer asked,
// and the guide counts six steps; five once the parcel drop (step 6,
// v1.2.1) was asked about, which happens once. Its Set it up opens the
// folder setup right there (v1.2.2).
//
// Uses the helpers in app.js ($, el, api, num, poll, refreshStatus),
// settings.js (postJSON, holdLook, releaseLook, lookNow, PLACE_TEXT and
// the parcel drop's parcelCloudOK, parcelBadge and PARCEL_NONE) and
// picker.js (mountPicker).
//
// The look picked in step 5 is only previewed until Start: holdLook keeps
// it on the page while the guide is open, even when a status refresh or
// Settings brings the saved look (v0.21.1 fix), and releaseLook puts the
// saved one back when the guide closes without Start.
//
// Everything that names or pictures the product comes from the brand
// folder (internal/brand), through the page: the server fills {{shortName}}
// and {{company}} in index.html, and the pictures are /brand/art.png and
// /brand/logo.png. Nothing here names it. Every name and path is put
// on the page as text, never as HTML.
//
// Everything here is inside one function (v0.21.1 fix), so none of its
// names can replace one of the same name in app.js or settings.js: the
// guide's renderPlaces once did, which stopped Settings before Imported
// chats (and its checkArchive shared a name with Settings' own). Only
// openWelcome and welcomePicked are shared, through window.
(() => {
  "use strict";

  const WELCOME_STEPS = 7;
  const WELCOME_TITLES = {
    1: "Welcome to " + (document.querySelector(".brand-name") || {}).textContent,
    2: "Your chats",
    3: "First, make sure your viewer is taking notes.",
    4: "Which of your avatars?",
    5: "Where to keep things",
    6: "Keepsake on another computer too?",
    7: "Ready when you are",
  };
  const LOOK_NAMES = { katara: "KaTara Labs", plum: "Plum (dark)", light: "Rose (light)" };

  // wz is the guide's state: what was found and every answer so far.
  const wz = {
    step: 1, view: null, picks: [], mounted: false,
    dataDir: "", useExisting: false, backupDir: "", theme: "katara",
    cloud: { data: "", backup: "" }, // the sync service each folder is in
    agreed: { data: "", backup: "" }, // a cloud folder the user chose anyway (v0.99.14)
    saving: null, busy: false,
    parcels: "", // the answer in step 6: "yes", "no", or "" while not asked
    parcelDir: "", parcelCloud: "", // the drop-off folder chosen there, and the sync service it is in
  };

  // stepUsed: step 4 (Which of your avatars?) is not asked since v0.22.2,
  // the picker in step 2 ticks avatars.
  const stepUsed = (n) => n !== 4 && (n !== 6 || !!(wz.view && wz.view.askParcels));
  const usedSteps = () => Array.from({ length: WELCOME_STEPS }, (_, i) => i + 1).filter(stepUsed);

  // ---------- opening and closing ----------

  // openWelcome shows the guide, filled with the current choices.
  async function openWelcome(again) {
    let v;
    try { v = again ? await postJSON("/api/welcome", { action: "open" }) : await api("/api/welcome"); }
    catch (e) { if (window.showNotice) showNotice("The setup guide could not open", e.message); return; }
    wz.view = v;
    wz.step = 1;
    standardPlaces();
    wz.agreed = { data: "", backup: "" };
    wz.theme = LOOK_NAMES[v.theme] ? v.theme : "katara";
    holdLook(lookNow.theme);
    wz.picks = [];
    wz.parcels = wz.parcelDir = wz.parcelCloud = "";
    $("welcome-parcel-path").value = "";
    wz.mounted = false;
    document.body.classList.add("welcome-on");
    fitHeader();
    $("view-welcome").hidden = false;
    $("welcome-leave").hidden = v.fresh;
    showStep(1);
  }
  window.openWelcome = openWelcome;

  // closeWelcome puts the page back as it was: the Firestorm help goes home,
  // the look goes back unless Start saved one.
  function closeWelcome(saved) {
    putSavingBack();
    releaseLook(saved);
    document.body.classList.remove("welcome-on");
    fitHeader();
    $("view-welcome").hidden = true;
  }

  async function leaveWelcome() {
    try { await postJSON("/api/welcome", { action: "close" }); } catch (e) { showError(e.message); return; }
    closeWelcome(false);
    location.hash = "#settings/troubleshooting/setup";
  }

  // ---------- steps ----------

  // showStep draws step n. The section's data-step lets the page style the
  // first step as the welcome (the brand picture, the name) and the rest as
  // the guide's cards; the dots show how far along it is. The new step
  // fades in (not with reduced motion), and the title takes the focus for
  // keyboards and screen readers, with only a quiet mark (app.css).
  function showStep(n) {
    wz.step = n;
    for (let i = 1; i <= WELCOME_STEPS; i++) $("welcome-step-" + i).hidden = i !== n;
    const view = $("view-welcome");
    view.dataset.step = String(n);
    view.classList.remove("welcome-fade");
    void view.offsetWidth; // so the fade starts again
    view.classList.add("welcome-fade");
    const USED = usedSteps(), at = USED.indexOf(n);
    $("welcome-progress").textContent = "Step " + (at + 1) + " of " + USED.length;
    $("welcome-dots").querySelectorAll("li").forEach((d, i) => {
      const k = USED.indexOf(i + 1);
      d.hidden = k < 0;
      d.classList.toggle("done", k >= 0 && k < at);
      d.classList.toggle("now", k === at);
    });
    // Step 2 is the picker, with its own steps, Back and Continue: the
    // guide's own line, dots and buttons wait until it is done.
    const picking = n === 2;
    $("welcome-progress").hidden = picking;
    $("welcome-dots").hidden = picking;
    document.querySelector("#view-welcome .welcome-nav").hidden = picking;
    $("welcome-title").textContent = WELCOME_TITLES[n];
    $("welcome-next").textContent = n === 1 ? "Let's begin" : "Next";
    $("welcome-next").setAttribute("aria-label", n === 1 ? "Let's begin" : "Next step");
    $("welcome-back").disabled = n === 1;
    // Step 6's own two buttons are its answer; after Set it up, Next is
    // the way on (renderParcelStep).
    $("welcome-skip").hidden = n === WELCOME_STEPS || n === 6;
    $("welcome-next").hidden = n === WELCOME_STEPS;
    $("welcome-start").hidden = n !== WELCOME_STEPS;
    $("welcome-error").hidden = true;
    if (n === 3) showSaving(); else putSavingBack();
    ({ 5: renderWelcomePlaces, 6: renderParcelStep, 7: renderSummary }[n] || (() => {}))();
    window.scrollTo({ top: 0 });
    if (picking) { showPicker(); return; } // the picker puts the focus on its heading
    $("welcome-title").focus();
  }

  function go(delta) {
    let n = wz.step + delta;
    while (n > 1 && n < WELCOME_STEPS && !stepUsed(n)) n += delta;
    showStep(Math.min(WELCOME_STEPS, Math.max(1, n)));
  }

  // standardPlaces sets the folders as they were. A new user whose
  // Documents is in a cloud folder gets a folder on this computer in place
  // of the standard one (v0.99.14).
  function standardPlaces() {
    const v = wz.view;
    wz.dataDir = v.localDir || v.dataDir;
    wz.useExisting = false;
    wz.backupDir = v.backupDir || "";
    wz.cloud = { data: v.localDir ? "" : v.dataCloud || "", backup: "" };
  }

  // skipStep goes on with this step's defaults: the archive folder and
  // look as they were (step 5). Step 2 (the picker) has its own Do this
  // later instead.
  function skipStep() {
    if (wz.step === 5) {
      standardPlaces();
      wz.theme = LOOK_NAMES[wz.view.theme] ? wz.view.theme : "katara";
      holdLook(wz.theme);
    }
    go(1);
  }

  // ---------- step 2: the viewer picker (v0.22.2) ----------

  // showPicker puts the picker in step 2: from its first screen the first
  // time, where it was when coming Back from step 3.
  async function showPicker() {
    const keep = wz.mounted;
    wz.mounted = true;
    await mountPicker($("welcome-picker"), {
      keep,
      onBack: () => showStep(1),
      onDone: (picks) => { wz.picks = picks; go(1); },
      onLater: () => startSetup(true),
    });
  }

  // ---------- step 3: is the viewer saving ----------

  // The Firestorm help panel from Settings is shown here, then put back.
  function showSaving() {
    const panel = $("firestorm-help");
    if (!panel || $("welcome-saving").contains(panel)) return;
    wz.saving = document.createComment("firestorm-help");
    panel.before(wz.saving);
    panel.open = true;
    $("welcome-saving").append(panel);
  }

  function putSavingBack() {
    if (!wz.saving) return;
    wz.saving.replaceWith($("firestorm-help"));
    wz.saving = null;
  }

  // ---------- step 5: where to keep things ----------

  function renderWelcomePlaces() {
    const v = wz.view;
    $("welcome-archive-note").textContent = PLACE_TEXT.data.about;
    $("welcome-archive").hidden = v.dataFixed;
    $("welcome-archive-fixed").hidden = !v.dataFixed;
    $("welcome-archive-fixed").textContent = "Your archive: " + v.dataDir + ". " + (v.dataLocked
      ? "It was set with the " + v.dataLocked + " option for this run."
      : "It is in use already; to move it, use Settings, Storage and backup.");
    $("welcome-archive-path").value = wz.dataDir;
    $("welcome-backup-path").value = wz.backupDir;
    renderCloud();
    checkWelcomeBackup(wz.backupDir);
    renderLooks();
  }

  // renderCloud shows the pink warning under each folder that is in a
  // cloud folder, and says why another folder than the standard one is
  // filled in. Chat log folders get none: they are only read.
  function renderCloud() {
    const v = wz.view, offered = !!v.localDir && wz.dataDir === v.localDir;
    $("welcome-archive-local").hidden = !offered;
    $("welcome-archive-local-text").textContent = offered ? "Your Documents folder is inside " + v.dataCloud + ", so Keepsake suggests this folder on your computer instead." : "";
    const use = v.localDir && !offered ? el("button", { type: "button", id: "welcome-archive-use-local", class: "link", onclick: () => pickArchive(v.localDir) }, "Use " + shownPath(v.localDir) + " instead") : null;
    const box = (kind, more) => {
      const at = $(kind === "data" ? "welcome-archive-cloud" : "welcome-backup-cloud"), service = wz.cloud[kind];
      at.hidden = !service;
      at.replaceChildren(...(service ? [cloudWarnBox(kind, service, null, ...more)] : []));
    };
    box("data", v.dataFixed ? [" " + CLOUD_WORDS.inUse] : use ? [" ", use] : []);
    box("backup", []);
  }

  function pickArchive(path) {
    $("welcome-archive-path").value = path;
    $("welcome-archive-path").focus();
    return checkWelcomeArchive(path);
  }

  // checkWelcomeBackup asks whether the backup folder typed or picked is in
  // a cloud folder; the folder itself is checked at Start.
  async function checkWelcomeBackup(path) {
    wz.backupDir = (path || "").trim();
    let service = "";
    if (wz.backupDir) {
      try { service = (await postJSON("/api/welcome", { action: "cloud", path: wz.backupDir })).cloud || ""; }
      catch (e) { showError(e.message, "welcome-backup-path"); return false; }
    }
    wz.cloud.backup = service;
    renderCloud();
    return true;
  }

  // cloudAgreed asks before a cloud folder is used: only a press on Use it
  // anyway goes on, once for each folder.
  async function cloudAgreed() {
    for (const [kind, path, id] of [["data", wz.dataDir, "welcome-archive-path"], ["backup", wz.backupDir, "welcome-backup-path"]]) {
      const service = wz.cloud[kind];
      if (!service || wz.agreed[kind] === path || (kind === "data" ? wz.view.dataFixed : path === (wz.view.backupDir || ""))) continue;
      const go = await confirmBox((kind === "data" ? "Your archive folder is in " : "Your backup folder is in ") + service, [cloudWarnBox(kind, service)], CLOUD_WORDS.anyway, CLOUD_WORDS.other, true);
      if (!go) {
        if (wz.step !== 5) showStep(5);
        $(id).focus();
        return false;
      }
      wz.agreed[kind] = path;
    }
    return true;
  }

  // leavePlaces goes on from step 5 once both folders are answered.
  async function leavePlaces() {
    if (!(await checkWelcomeBackup($("welcome-backup-path").value))) return;
    if (await cloudAgreed()) go(1);
  }

  function renderLooks() {
    for (const b of $("welcome-looks").querySelectorAll(".seg")) b.setAttribute("aria-pressed", String(b.dataset.v === wz.theme));
  }

  // checkWelcomeArchive looks at the archive folder typed or picked: an archive
  // already there is asked about ("Use it?"); a synced folder is said.
  async function checkWelcomeArchive(path) {
    path = (path || "").trim();
    $("welcome-archive-existing").hidden = true;
    if (!path || path === wz.view.dataDir) {
      wz.dataDir = wz.view.dataDir; wz.useExisting = false; wz.cloud.data = wz.view.dataCloud || "";
      $("welcome-archive-path").value = wz.dataDir;
      renderCloud();
      return true;
    }
    let r;
    try { r = await postJSON("/api/welcome", { action: "folder", path }); }
    catch (e) { showError(e.message, "welcome-archive-path"); return false; }
    wz.dataDir = r.path;
    wz.useExisting = false;
    $("welcome-archive-path").value = r.path;
    wz.cloud.data = r.cloud || "";
    renderCloud();
    if (r.archive) { $("welcome-archive-existing").hidden = false; return false; }
    return true;
  }

  // ---------- step 6: the parcel drop ----------

  // renderParcelStep shows the question, and under it the folder setup once
  // Set it up was pressed: the words and the cloud folder warning are the
  // ones in Settings.
  function renderParcelStep() {
    const open = wz.parcels === "yes";
    $("welcome-parcels-setup").hidden = !open;
    $("welcome-next").hidden = !open;
    const yes = $("welcome-parcels-yes");
    yes.setAttribute("aria-expanded", String(open));
    yes.classList.toggle("primary", !open);
    yes.classList.toggle("ghost", open);
    const warn = $("parcels-cloud").cloneNode(true);
    for (const e of warn.querySelectorAll("[id]")) e.removeAttribute("id");
    $("welcome-parcels-cloud").replaceChildren(...warn.childNodes);
    const at = $("welcome-parcels-folder");
    at.textContent = wz.parcelDir ? shownPath(wz.parcelDir) : PARCEL_NONE;
    at.classList.toggle("path", !!wz.parcelDir);
    at.classList.toggle("muted", !wz.parcelDir);
    $("welcome-parcels-badges").replaceChildren(...(wz.parcelCloud ? [parcelBadge(wz.parcelCloud)] : []));
    typedParcel();
  }

  // typedParcel offers Use typed path only for a path not used yet.
  function typedParcel() {
    const typed = $("welcome-parcel-path").value.trim();
    $("welcome-parcels-set").disabled = !typed || typed === wz.parcelDir;
  }

  function setUpParcels() {
    wz.parcels = "yes";
    renderParcelStep();
    $("welcome-parcels-browse").focus({ preventScroll: true });
    $("welcome-parcels-setup").scrollIntoView({ block: "nearest" });
  }

  function notNowParcels() {
    useParcelDir("", "");
    wz.parcels = "no";
    go(1);
  }

  function useParcelDir(path, cloud) {
    wz.parcelDir = path;
    wz.parcelCloud = cloud;
    $("welcome-parcel-path").value = path;
  }

  // checkParcelFolder makes the folder in the box the one Start will save,
  // after the checks and the cloud folder question of Settings. Nothing is
  // saved or made yet. picked says it came from a folder window: refused,
  // the box goes back to the folder chosen before; a typed path stays, to be
  // corrected.
  async function checkParcelFolder(picked) {
    const path = $("welcome-parcel-path").value.trim();
    if (path === wz.parcelDir) return true;
    if (!path) { useParcelDir("", ""); renderParcelStep(); return true; }
    let r;
    try {
      r = await postJSON("/api/welcome", { action: "parcels", path, dataDir: wz.dataDir, backupDir: wz.backupDir });
    } catch (e) {
      if (picked) $("welcome-parcel-path").value = wz.parcelDir;
      typedParcel();
      showError(e.message, "welcome-parcel-path");
      return false;
    }
    if (r.cloud && r.path !== wz.parcelDir && !(await parcelCloudOK(r.cloud))) {
      $("welcome-parcel-path").value = wz.parcelDir;
      typedParcel();
      $("welcome-parcels-browse").focus();
      return false;
    }
    useParcelDir(r.path, r.cloud || "");
    renderParcelStep();
    return true;
  }

  // ---------- step 7: start ----------

  const PICK_NAMES = { secondlife: "the Second Life Viewer", firestorm: "Firestorm", aurora: "Aurora" };

  function renderSummary() {
    const picks = wz.picks.filter((p) => p.ticked.length);
    const from = [...new Set(picks.filter((p) => PICK_NAMES[p.viewer] && !p.path).map((p) => PICK_NAMES[p.viewer]))];
    const others = picks.filter((p) => !PICK_NAMES[p.viewer] || p.path).length;
    if (others) from.push(others === 1 ? "1 other folder" : num(others) + " other folders");
    const ticked = picks.reduce((k, p) => k + p.ticked.length, 0);
    const reading = !from.length ? "No chat folder yet: press Add my chats on the search page, or add one later in Settings, Chats."
      : "Reading the " + (ticked === 1 ? "1 ticked one" : num(ticked) + " ticked ones") + " from " + from.join(" and ") + ".";
    $("welcome-summary").textContent = reading + " Archive: " + (wz.dataDir || wz.view.dataDir) + "." +
      (wz.backupDir ? " Backups: " + wz.backupDir + "." : "") + " Look: " + LOOK_NAMES[wz.theme] + ".";
    $("welcome-parcels-says").hidden = !wz.parcels;
    $("welcome-parcels-says").textContent = wz.parcelDir ? "Parcel drop: " + shownPath(wz.parcelDir) + "."
      : "Parcel drop: " + (wz.parcels === "yes" ? "no folder chosen yet" : "not now") + ". It is in Settings › Storage and backup › Parcel drop between your computers whenever you want it.";
  }

  // startSetup is Start, and the picker's Do this later (later: nothing
  // chosen, the archive empty and working, the rest as it is).
  async function startSetup(later) {
    if (wz.busy) return;
    later = later === true;
    if (!later && !(await cloudAgreed())) return;
    // Do this later leaves every folder as it is, but a new user's archive
    // still goes in the folder on this computer, not in a cloud folder.
    const local = later ? wz.view.localDir || "" : "";
    wz.busy = true;
    $("welcome-start").disabled = true;
    const body = { picks: later ? [] : wz.picks, later, off: [],
      dataDir: later ? local : wz.dataDir === wz.view.dataDir ? "" : wz.dataDir, cloudOK: !later && !!(wz.cloud.data || wz.cloud.backup), useExisting: !later && wz.useExisting,
      backupDir: later || wz.backupDir === (wz.view.backupDir || "") ? "" : wz.backupDir, theme: later ? "" : wz.theme, parcelAsked: !later && !!wz.parcels,
      parcelDir: later ? "" : wz.parcelDir, parcelCloudOK: !later && !!wz.parcelCloud };
    let r;
    try {
      const res = await fetch("/api/welcome/start", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      r = await res.json().catch(() => ({}));
      if (res.status === 409 && r.existing) { if (later) standardPlaces(); showStep(5); $("welcome-archive-existing").hidden = false; return; }
      if (!res.ok) throw new Error(r.error || "Start did not work.");
    } catch (e) {
      showError(e.message);
      return;
    } finally {
      wz.busy = false;
      $("welcome-start").disabled = false;
    }
    closeWelcome(true);
    // The search page from its top (v0.99.3): Start sits at the end of the
    // guide, and that scroll used to carry over to the page behind.
    location.hash = "#search";
    showView();
    window.scrollTo({ top: 0 });
    renderRight(); // "Pick a friend", not "Pick a result": nothing is searched yet
    await refreshStatus();
    if (window.loadPeople) loadPeople();
    if (r.reading) poll();
  }

  function showError(text, focusId) {
    const box = $("welcome-error");
    if (wz.step !== WELCOME_STEPS) {
      if (window.showNotice) showNotice("That didn't work", text);
    } else {
      box.hidden = false;
      box.textContent = text;
    }
    if (focusId && $(focusId)) $(focusId).focus();
  }

  // welcomePicked acts on a folder chosen with Browse… (settings.js).
  async function welcomePicked(inputId, path) {
    if (inputId === "welcome-archive-path") return checkWelcomeArchive(path);
    if (inputId === "welcome-backup-path") return checkWelcomeBackup(path);
    if (inputId === "welcome-parcel-path") return checkParcelFolder(true);
  }
  window.welcomePicked = welcomePicked;

  // ---------- wiring ----------

  function wireWelcome() {
    $("welcome-back").addEventListener("click", () => go(-1));
    $("welcome-next").addEventListener("click", async () => {
      if (wz.step === 5 && !(await checkWelcomeArchive($("welcome-archive-path").value))) return;
      if (wz.step === 5) { leavePlaces(); return; }
      if (wz.step === 6 && !(await checkParcelFolder(false))) return;
      go(1);
    });
    $("welcome-skip").addEventListener("click", skipStep);
    $("welcome-start").addEventListener("click", () => startSetup(false));
    $("welcome-parcels-yes").addEventListener("click", setUpParcels);
    $("welcome-parcels-no").addEventListener("click", notNowParcels);
    $("welcome-parcels-set").addEventListener("click", () => checkParcelFolder(false));
    $("welcome-parcel-path").addEventListener("input", typedParcel);
    $("welcome-parcel-path").addEventListener("keydown", (e) => { if (e.key === "Enter") checkParcelFolder(false); });
    $("welcome-leave").addEventListener("click", leaveWelcome);
    $("welcome-existing-yes").addEventListener("click", () => { wz.useExisting = true; $("welcome-archive-existing").hidden = true; leavePlaces(); });
    $("welcome-archive-path").addEventListener("change", (e) => checkWelcomeArchive(e.target.value));
    $("welcome-backup-path").addEventListener("change", (e) => checkWelcomeBackup(e.target.value));
    $("welcome-archive-standard").addEventListener("click", () => pickArchive(wz.view.dataDir));
    $("welcome-existing-no").addEventListener("click", () => {
      const kept = wz.backupDir;
      standardPlaces();
      wz.backupDir = kept;
      $("welcome-archive-existing").hidden = true;
      $("welcome-archive-path").value = wz.dataDir;
      $("welcome-archive-path").focus();
      checkWelcomeBackup($("welcome-backup-path").value);
    });
    for (const b of $("welcome-looks").querySelectorAll(".seg")) {
      b.addEventListener("click", () => { wz.theme = b.dataset.v; holdLook(wz.theme); renderLooks(); });
    }
  }

  wireWelcome();
  if (window.welcomeWanted) openWelcome(false);
})();
