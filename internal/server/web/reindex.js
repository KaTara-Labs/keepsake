// Keepsake: the search index has to be built again (v1.2.10).
//
// When an older Keepsake made the search index, this version reads the chats
// better than what is in it. The app then does nothing at all until the user
// has answered this window: Rebuild now, or Not now. The new index is built
// beside the old one, so the old one works until then, and the window can be
// put away meanwhile. When a newer Keepsake made the index, the window says
// so and nothing is touched.
//
// It is asked for before anything else on the page, by itself. The app works
// out how long it takes and whether there is room (internal/app/reindex.go);
// the words are here. Uses the helpers in app.js and postJSON in settings.js.
(() => {
  "use strict";

  const box = $("reindex");
  let now = null;       // what the app said last
  let away = false;     // put away while it runs
  let ran = false;      // a rebuild was seen running
  let error = "";       // why an answer did not work
  let busy = false;     // an answer is on its way
  let timer = 0;

  // INDEX_WORDS are the window's words, in one place.
  const INDEX_WORDS = Object.freeze({
    older: Object.freeze({
      title: "Your search index has to be built again",
      text: Object.freeze([
        "Keepsake reads your chats better now, so your search index has to be built again, once. People with long names in fancy letters, or with square brackets in their name, are now found under their name like everybody else.",
      ]),
    }),
    interrupted: Object.freeze({
      title: "Your new search index was not finished",
      text: Object.freeze([
        "Keepsake closed while it was building your new search index. Nothing is lost: your old one is still here.",
        "Keepsake reads your chats better now, so the index still has to be built again, once. It starts from the beginning.",
      ]),
    }),
    newer: Object.freeze({
      title: "A newer Keepsake was used here",
      text: Object.freeze([
        "Your search index was made by a newer version of Keepsake than this one. Nothing has been changed.",
        "It is best to quit and open the newest version again. If you want to stay with this one, it can build its own search index from your archive.",
      ]),
    }),
    running: "Building your new search index",
    done: "Your new search index is ready",
    doneText: "Everything in your archive is in it. Your chat logs and your archive were not touched.",
    safe: "Your chat logs and your archive are not touched. The search index is only a copy that makes searching fast.",
    measuring: "Working out how long it takes on this computer…",
    takes: (time, lines) => "It takes " + time + (lines > 0 ? " for your " + num(lines) + " lines" : "") + " on this computer.",
    awake: "Keep the computer plugged in and awake until it is done.",
    meanwhile: "You can use Keepsake while it runs. New chats are picked up when it is done.",
    alone: "Your old search index is from a version this one can't use, so Keepsake has to wait until it is done.",
    backup: (last, canWait) => (last ? "Your last backup was made " + ago(last) + ". " : "You have not made a backup yet. ") +
      "A backup first is a good idea" + (canWait ? ": choose Not now and make one in Settings, Backup. The rebuild is in Settings, Troubleshooting." : "."),
    gone: (n) => (n === 1 ? "1 file" : num(n) + " files") + " of your archive that Keepsake has read before " + (n === 1 ? "is" : "are") +
      " not there just now. If your archive is on another drive or in a synced folder, wait until all of it is there: chats in missing files can't be found after the rebuild.",
    later: "Not now keeps your old search index. Keepsake works as it did and asks again the next time it starts.",
    stays: "Cancel is safe: your old search index stays as it is.",
    rebuild: "Rebuild now", rebuildNewer: "Rebuild with this version", not: "Not now", quit: "Quit Keepsake",
    use: "Use Keepsake meanwhile", cancel: "Cancel", cancelling: "Cancelling…", start: "Start using Keepsake",
  });

  const say = (node, t) => { if (node.textContent !== t) node.textContent = t; };

  // ask gets the state and shows it, and keeps doing so while the window has
  // anything to say.
  async function ask() {
    clearTimeout(timer);
    let v;
    try { v = (await api("/api/index")).index; } catch (e) {
      if (!state.closed && (box.open || now)) timer = setTimeout(ask, 1500);
      return;
    }
    take(v);
  }

  function take(v) {
    const was = now;
    now = v;
    if (v && v.state === "running") ran = true;
    if (!v) {
      if (ran && was) finished(); else if (box.open) box.close();
      return;
    }
    if (was && was.state !== v.state) {
      error = "";
      if (v.state === "ask") away = false; // cancelled, or it did not work: the question is open again
    }
    if (!away) show(v);
    clearTimeout(timer);
    timer = setTimeout(ask, v.state === "running" ? 600 : v.time ? 4000 : 400);
  }

  // finished: the new index is in use. If the window was up all the time the
  // page behind it has shown nothing yet, and starts afresh.
  async function finished() {
    ran = false;
    if (away) {
      away = false;
      state.refreshAfter = true;
      poll();
      // One started in Settings and cancelled ends here too: Settings says so.
      const st = await api("/api/status").catch(() => null);
      if (!st || !st.job || st.job.job !== "reindex" || !st.job.ok) return;
      showNotice(INDEX_WORDS.done, INDEX_WORDS.doneText);
      return;
    }
    fill({ title: INDEX_WORDS.done, text: [INDEX_WORDS.doneText], acts: [[INDEX_WORDS.start, () => location.reload(), true]] });
  }

  function show(v) {
    const W = INDEX_WORDS;
    if (v.state === "running") {
      const p = v.progress || {};
      fill({
        title: W.running, progress: p, text: [], small: v.canWait ? W.stays : W.stays + " " + W.alone,
        tips: [W.awake, v.canWait ? W.meanwhile : ""],
        acts: [
          v.canWait ? [W.use, putAway, true] : null,
          [p.stopping ? W.cancelling : W.cancel, cancel, false, p.stopping],
        ],
      });
      return;
    }
    const w = W[v.why] || W.older, newer = v.why === "newer";
    fill({
      title: w.title,
      note: error || v.note, bad: !!error || v.failed,
      text: [...w.text, W.safe],
      time: v.time ? W.takes(v.time, v.lines) : W.measuring, measuring: !v.time,
      warn: [v.noSpace, v.gone ? W.gone(v.gone) : ""],
      tips: [W.awake, v.canWait ? W.meanwhile : newer ? "" : W.alone, W.backup(v.lastBackup, v.canWait)],
      small: v.canWait ? W.later : "",
      acts: newer
        ? [[W.quit, quitApp, true], [W.rebuildNewer, () => answer("rebuild"), false, busy]]
        : [[W.rebuild, () => answer("rebuild"), true, busy], v.canWait ? [W.not, () => answer("later"), false, busy] : [W.quit, quitApp, false]],
    });
  }

  // fill puts one state of the window on the page. Only what changed is
  // written, so a screen reader says nothing twice and the focus stays.
  function fill(f) {
    say($("reindex-title"), f.title);
    lines("reindex-note", f.note ? [f.note] : []);
    $("reindex-note").classList.toggle("warn-box", !!f.bad);
    lines("reindex-text", f.text);
    say($("reindex-time"), f.time || "");
    $("reindex-time").hidden = !f.time;
    $("reindex-time").classList.toggle("muted", !!f.measuring);
    lines("reindex-warn", (f.warn || []).filter(Boolean));
    lines("reindex-tips", (f.tips || []).filter(Boolean), "li");
    say($("reindex-small"), f.small || "");
    $("reindex-small").hidden = !f.small;
    $("reindex-run").hidden = !f.progress;
    if (f.progress) progress(f.progress);
    const acts = f.acts.filter(Boolean), sig = acts.map((a) => a[0]).join("|");
    const row = $("reindex-acts");
    if (row.dataset.sig !== sig) {
      row.dataset.sig = sig;
      row.replaceChildren(...acts.map(([label, , main]) => el("button", { type: "button", class: (main ? "primary" : "ghost") + " pill" }, label)));
    }
    acts.forEach(([, run, , off], i) => { row.children[i].onclick = run; row.children[i].disabled = !!off; });
    if (!box.open) {
      box.showModal();
      $("reindex-title").focus();
    }
  }

  function lines(id, list, tag) {
    const node = $(id), sig = list.join("\n");
    node.hidden = !list.length;
    if (node.dataset.sig === sig) return;
    node.dataset.sig = sig;
    node.replaceChildren(...list.map((t) => el(tag || "p", {}, t)));
  }

  function progress(p) {
    say($("reindex-label"), p.label || "Starting");
    const bar = $("reindex-bar"), known = p.percent >= 0;
    bar.classList.toggle("unknown", !known);
    bar.firstElementChild.style.width = known ? p.percent + "%" : "";
    if (known) bar.setAttribute("aria-valuenow", p.percent); else bar.removeAttribute("aria-valuenow");
    bar.setAttribute("aria-valuetext", known ? p.percent + " percent" : "working");
    const bits = [];
    if (p.done > 0 && p.unit) bits.push(num(p.done) + " " + p.unit);
    bits.push(fmtDuration(p.elapsed || 0) + " so far");
    if (p.left >= 0) bits.push("about " + fmtDuration(p.left) + " left for this step");
    if (p.steps > 1 && p.stepNo) bits.push("step " + p.stepNo + " of " + p.steps);
    say($("reindex-detail"), bits.join(" · "));
  }

  async function answer(what) {
    if (busy) return;
    busy = true;
    error = "";
    if (now) show(now);
    try {
      const v = (await postJSON("/api/index", { do: what })).index;
      busy = false;
      take(v);
      if (what === "later") { box.close(); state.refreshAfter = true; poll(); }
      else if (v && v.state === "running") $("reindex-title").focus();
    } catch (e) {
      busy = false;
      error = e.message;
      if (now) show(now);
    }
  }

  function putAway() {
    away = true;
    box.close();
    state.refreshAfter = true;
    poll();
  }

  async function cancel() {
    try { await postJSON("/api/stop", {}); } catch (e) { error = e.message; }
    ask();
  }

  // Escape puts the window away only where a button would.
  box.addEventListener("cancel", (e) => {
    e.preventDefault();
    if (now && now.state === "running" && now.canWait) putAway();
  });

  // The page's own look at the app carries the same answer, so a rebuild
  // started in Settings, or one that ended meanwhile, shows too.
  window.indexAsked = (v) => {
    if (!v && !now) return;
    if (v && !now && v.state === "running") away = true; // started in Settings: the panel at the top shows it
    take(v || null);
  };

  ask();
})();
