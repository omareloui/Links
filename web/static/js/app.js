// Client behavior that used to live in Vue composables: modals, keyboard shortcuts,
// clipboard copy + toasts, and htmx event glue.
(function () {
  "use strict";

  const isAuthed = () => document.querySelector("main[data-authed]") !== null;

  // ---- Toasts ----
  // The toast stack is a manual popover: <dialog>s render in the browser's top layer, above
  // any z-index, so the stack is re-shown (moving it to the top of that layer) whenever a
  // toast or dialog appears.
  function raiseToasts() {
    const el = document.querySelector(".toasts");
    if (!el?.showPopover) return;
    if (el.matches(":popover-open")) el.hidePopover();
    el.showPopover();
  }

  function toast(message, kind) {
    const host = document.getElementById("toaster");
    if (!host) return;
    const el = document.createElement("div");
    el.className = "toast" + (kind === "error" ? " toast--error" : "");
    el.setAttribute("role", kind === "error" ? "alert" : "status");
    el.textContent = message;
    host.appendChild(el);
    raiseToasts();
    setTimeout(() => {
      el.classList.add("toast--leaving");
      setTimeout(() => el.remove(), 300);
    }, 3000);
  }

  raiseToasts();

  // ---- Clipboard ----
  async function copy(text) {
    if (!text) return;
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text);
      } else {
        const ta = document.createElement("textarea");
        ta.value = text;
        ta.style.position = "fixed";
        ta.style.left = ta.style.top = "-999999px";
        document.body.appendChild(ta);
        ta.focus();
        ta.select();
        document.execCommand("copy");
        ta.remove();
      }
      toast(`Copied "${text}"`);
    } catch (e) {
      toast("Something went wrong while copying, please try again later.", "error");
    }
  }

  // ---- Modals ----
  // Modals that need a given auth state; others open either way.
  const modalAuthState = { sign: false, "create-link": true };

  // openModal opens the named dialog, reporting whether it did.
  function openModal(name) {
    if (name in modalAuthState && modalAuthState[name] !== isAuthed()) return false;
    const dialog = document.getElementById("modal-" + name);
    if (!dialog || dialog.open) return false;
    dialog.showModal();
    raiseToasts();
    const first = dialog.querySelector("input:not([type=hidden]):not([type=checkbox])");
    if (first) first.focus();
    return true;
  }

  // The drawer opens immediately; htmx fills #drawer-body from the clicked counter's hx-get.
  function openDrawer() {
    const drawer = document.getElementById("drawer");
    if (!drawer || drawer.open) return;
    const body = document.getElementById("drawer-body");
    const loading = document.createElement("p");
    loading.className = "drawer__loading";
    loading.textContent = "loading…";
    body.replaceChildren(loading);
    drawer.showModal();
    raiseToasts();
  }

  function openDialog() {
    return document.querySelector("dialog[open]");
  }

  function closeModal() {
    const dialog = openDialog();
    if (dialog) dialog.close();
  }

  document.addEventListener("click", e => {
    const target = e.target;
    if (!(target instanceof Element)) return;

    const opener = target.closest("[data-open-modal]");
    if (opener) return openModal(opener.getAttribute("data-open-modal"));

    if (target.closest("[data-open-drawer]")) return openDrawer();

    if (target.closest("[data-close-modal]")) return closeModal();

    // Clicking a row (not one of its controls) opens its link, like clicking the slug.
    // Ctrl/Cmd/middle-style clicks open a new tab; a text selection is left alone.
    const row = target.closest("[data-list-row]");
    if (row && !target.closest("a, button")) {
      if (String(window.getSelection() ?? "")) return;
      const a = row.querySelector("[data-open]");
      if (!a) return;
      if (e.ctrlKey || e.metaKey || e.shiftKey) return window.open(a.href, "_blank", "noopener");
      return a.click();
    }

    // Click on the backdrop (the <dialog> itself, outside its content) closes it.
    if (target instanceof HTMLDialogElement) return target.close();

    const copier = target.closest("[data-copy]");
    if (copier) return copy(location.origin + copier.getAttribute("data-copy"));
  });

  // ---- Keyboard: vim-like navigation (modeled on tyche's list-nav.js) ----
  //
  // Rows are .link[data-list-row] (focusable); a row's "stops" are its focusable controls,
  // which h/l move between. Counts (5j) and two-key sequences (gg, dd, yy, zz) wait SEQ_MS
  // for their next key.
  const SEQ_MS = 1000;
  const ROW = "[data-list-row]";
  const STOPS = "a[href], button:not([disabled])";
  const MODIFIERS = new Set(["Shift", "Control", "Alt", "Meta", "CapsLock", "AltGraph"]);
  const SEQ_PREFIXES = new Set(["g", "d", "y", "z"]);

  let count = 0;
  let countAt = 0;
  let pending = "";
  let pendingAt = 0;

  function isTyping(el = document.activeElement) {
    return !!el && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT" || el.isContentEditable);
  }

  const rows = () => [...document.querySelectorAll(ROW)].filter(r => !r.hidden);
  const currentRow = () => document.activeElement?.closest?.(ROW) ?? null;

  function inView(el) {
    const r = el.getBoundingClientRect();
    return r.bottom > 0 && r.top < window.innerHeight;
  }

  function focusRow(row, block = "nearest") {
    if (!row) return false;
    row.focus({ preventScroll: true });
    row.scrollIntoView({ block, behavior: "smooth" });
    return true;
  }

  // moveRow focuses the row step rows away. With no row focused, j starts at the first row
  // in view and k at the last one in view.
  function moveRow(step) {
    const all = rows();
    if (!all.length) return false;
    const cur = currentRow();
    if (!cur) {
      const visible = all.filter(inView);
      return focusRow(step > 0 ? visible[0] ?? all[0] : visible.at(-1) ?? all.at(-1));
    }
    const i = all.indexOf(cur) + step;
    return focusRow(all[Math.max(0, Math.min(all.length - 1, i))]);
  }

  // moveSide goes between the focused row and its controls (the row itself counts as the
  // first stop), left to right.
  function moveSide(step) {
    const row = currentRow();
    if (!row) return moveRow(step);
    const stops = [row, ...row.querySelectorAll(STOPS)];
    const i = stops.indexOf(document.activeElement);
    const next = stops[Math.max(0, Math.min(stops.length - 1, (i < 0 ? 0 : i) + step))];
    next.focus({ preventScroll: true });
    return true;
  }

  // focusInView focuses the top (H), middle (M) or bottom (L) row on screen.
  function focusInView(key) {
    const visible = rows().filter(inView);
    if (!visible.length) return false;
    const idx = key === "H" ? 0 : key === "L" ? visible.length - 1 : Math.floor((visible.length - 1) / 2);
    return focusRow(visible[idx]);
  }

  // vimScroll scrolls like vim's Ctrl+e/y (a row), d/u (half a screen), f/b (a screen). A
  // focused row left off screen hands focus to the nearest row on screen.
  function vimScroll(key) {
    const page = window.innerHeight;
    const by = { e: 64, y: -64, d: page / 2, u: -page / 2, f: page, b: -page }[key];
    if (by === undefined) return false;
    window.scrollBy({ top: by, behavior: key === "e" || key === "y" ? "instant" : "smooth" });
    const cur = currentRow();
    if (!cur) return true;
    const top = Math.max(0, Math.min(window.scrollY + by, document.documentElement.scrollHeight - page));
    const shift = top - window.scrollY;
    const willShow = el => {
      const r = el.getBoundingClientRect();
      return r.top - shift >= 0 && r.bottom - shift <= page;
    };
    if (willShow(cur)) return true;
    const shown = rows().filter(willShow);
    (by > 0 ? shown[0] : shown.at(-1))?.focus({ preventScroll: true });
    return true;
  }

  // rowAction clicks one of the focused row's controls.
  function rowAction(selector) {
    const el = currentRow()?.querySelector(selector);
    if (!el) return false;
    el.click();
    return true;
  }

  function runKey(seq, n) {
    const repeat = fn => {
      for (let i = 0; i < n; i++) if (!fn()) break;
      return true;
    };
    switch (seq) {
      case "j":
        return repeat(() => moveRow(1));
      case "k":
        return repeat(() => moveRow(-1));
      case "l":
        return repeat(() => moveSide(1));
      case "h":
        return repeat(() => moveSide(-1));
      case "gg":
        return focusRow(rows()[0], "center");
      case "G":
        return focusRow(rows().at(-1), "center");
      case "H":
      case "M":
      case "L":
        return focusInView(seq);
      case "zz": {
        const row = currentRow();
        if (!row) return false;
        row.scrollIntoView({ block: "center", behavior: "smooth" });
        return true;
      }
      case "Enter":
      case "o":
        // Enter on a focused control is the control's own; only the row itself opens the link.
        if (seq === "Enter" && document.activeElement !== currentRow()) return false;
        return rowAction("[data-open]");
      case "yy":
        return rowAction("[data-copy]");
      case "i":
        return rowAction("[data-details]");
      case "dd":
      case "Delete":
      case "Backspace":
        return isAuthed() && deletes.remove(currentRow());
      case "u":
        return deletes.undo();
      case "/":
        document.getElementById("search")?.focus();
        return true;
      case "n":
      case "c":
        return openModal("create-link");
      case "s":
        return openModal("sign");
      case "?":
        return openModal("shortcuts");
      default:
        return false;
    }
  }

  // keydown (not keyup) so we win over browser bindings like Firefox's "/" Quick Find, and
  // e.key (not e.code) so shortcuts follow the character on any keyboard layout.
  document.addEventListener("keydown", e => {
    if (e.isComposing || e.metaKey || e.defaultPrevented) return;
    const t = e.target;

    // In the search box: Escape leaves it, Enter jumps to the first result.
    if (t instanceof Element && t.id === "search") {
      if (e.key === "Escape") {
        e.preventDefault();
        t.blur();
      } else if (e.key === "Enter") {
        e.preventDefault();
        focusRow(rows()[0]);
      }
      return;
    }
    if (openDialog() || isTyping(t)) return;

    // AltGr reports ctrl+alt on some platforms; treat it as a plain character key.
    const altGr = e.getModifierState("AltGraph");
    if (e.ctrlKey && !altGr) {
      if (!e.shiftKey && !e.altKey && vimScroll(e.key)) e.preventDefault();
      return;
    }
    if (e.altKey && !altGr) return;
    if (MODIFIERS.has(e.key)) return;

    if (e.key === "Escape") {
      if (document.activeElement && document.activeElement !== document.body) document.activeElement.blur();
      count = 0;
      pending = "";
      return;
    }

    const now = Date.now();
    // A count (5j) waits for its key a moment.
    if (/^[1-9]$/.test(e.key) || (e.key === "0" && count && now - countAt < SEQ_MS)) {
      count = now - countAt < SEQ_MS ? Math.min(count * 10 + Number(e.key), 999) : Number(e.key);
      countAt = now;
      pending = "";
      e.preventDefault();
      return;
    }

    const seq = (pending && now - pendingAt < SEQ_MS ? pending : "") + e.key;
    pending = "";
    if (seq.length === 1 && SEQ_PREFIXES.has(seq)) {
      pending = seq;
      pendingAt = now;
      if (count) countAt = now;
      e.preventDefault();
      return;
    }

    const n = count && now - countAt < SEQ_MS ? count : 1;
    count = 0;
    if (e.repeat && !["j", "k", "h", "l"].includes(seq)) return;
    // Stop the key from also being typed or acted on by the browser.
    if (runKey(seq, n)) e.preventDefault();
  });

  // Keep the focus on the same spot in the list when htmx re-renders it (search, create,
  // delete): the same row index, or the nearest one left.
  let listFocusIndex = -1;
  document.body.addEventListener("htmx:beforeSwap", e => {
    const target = e.detail.target;
    const row = currentRow();
    listFocusIndex = target?.id === "links" && row ? rows().indexOf(row) : -1;
  });
  document.body.addEventListener("htmx:afterSettle", () => {
    if (listFocusIndex < 0) return;
    const all = rows();
    if (all.length && !openDialog()) all[Math.min(listFocusIndex, all.length - 1)].focus({ preventScroll: true });
    listFocusIndex = -1;
  });

  // ---- Status line + result count ----
  //
  // The bar at the bottom shows the mode, the focused link and its position, and a count or
  // key sequence still waiting for its next key. The search box shows how many links match.
  function renderStatus() {
    const all = rows();
    const countEl = document.querySelector("[data-link-count]");
    if (countEl) countEl.textContent = all.length === 1 ? "1 link" : `${all.length} links`;

    const bar = document.getElementById("status");
    if (!bar) return;
    const active = document.activeElement;
    const mode = active?.id === "search" ? "search" : isTyping(active) ? "insert" : "normal";
    const modeEl = bar.querySelector("[data-status-mode]");
    modeEl.textContent = mode;
    modeEl.dataset.mode = mode;

    const row = currentRow();
    const i = row ? all.indexOf(row) : -1;
    bar.querySelector("[data-status-row]").textContent = row
      ? `${row.dataset.label}  →  ${row.querySelector(".row__url")?.title ?? ""}`
      : "";
    bar.querySelector("[data-status-pos]").textContent = i >= 0 ? `${i + 1}/${all.length}` : `${all.length}`;

    const now = Date.now();
    const keys = (count && now - countAt < SEQ_MS ? String(count) : "") + (pending && now - pendingAt < SEQ_MS ? pending : "");
    bar.querySelector("[data-status-keys]").textContent = keys;
  }

  let statusTimer = null;
  // Runs after the navigation keydown handler (registered later), then once more when a
  // waiting count or sequence expires.
  document.addEventListener("keydown", () => {
    renderStatus();
    clearTimeout(statusTimer);
    statusTimer = setTimeout(renderStatus, SEQ_MS + 20);
  });
  document.addEventListener("focusin", renderStatus);
  document.addEventListener("focusout", () => setTimeout(renderStatus));
  document.body.addEventListener("htmx:afterSettle", renderStatus);
  renderStatus();

  // ---- Deletes with undo (modeled on tyche's makeListDeletes) ----
  //
  // Deleting hides the row at once and waits UNDO_MS before telling the server, so the
  // toast can take it back. Deletes made meanwhile join the same undo and restart the wait.
  // Rows stay hidden until the server answers; a failed delete shows them again.
  const UNDO_MS = 5000;

  const deletes = {
    // pending are the deletes the toast offers to undo: {id, label}.
    pending: [],
    // hidden is every row id hidden: pending ones and ones sent but not answered yet.
    hidden: new Set(),
    timer: null,
    ticker: null,
    deadline: 0,

    remove(row) {
      const id = row?.dataset.id;
      if (!id || this.hidden.has(id)) return false;
      // The focus goes on to the next row (else the previous), as in tyche.
      if (row.contains(document.activeElement)) (neighborRow(row) ?? document.getElementById("search"))?.focus({ preventScroll: true });
      this.pending.push({ id, label: row.dataset.label });
      this.hide([id]);
      clearTimeout(this.timer);
      this.timer = setTimeout(() => this.commit(), UNDO_MS);
      this.showToast();
      return true;
    },

    undo() {
      if (!this.pending.length) return false;
      clearTimeout(this.timer);
      const ids = this.pending.map(p => p.id);
      this.pending = [];
      this.show(ids);
      this.hideToast();
      rowById(ids[0])?.focus({ preventScroll: true });
      return true;
    },

    // commit sends the pending deletes now. keepalive lets it finish while the page unloads.
    commit({ keepalive = false } = {}) {
      clearTimeout(this.timer);
      const ids = this.pending.map(p => p.id);
      this.pending = [];
      this.hideToast();
      if (!ids.length) return;
      const body = new URLSearchParams(ids.map(id => ["id", id]));
      fetch("/links/delete", { method: "POST", body, keepalive, credentials: "same-origin" })
        .then(async res => {
          if (!res.ok) throw new Error((await res.text()).trim() || "Couldn't delete, try again.");
          for (const id of ids) {
            this.hidden.delete(id);
            rowById(id)?.remove();
          }
          updateEmpty();
        })
        .catch(err => {
          this.show(ids);
          toast(err.message || "Couldn't delete, try again.", "error");
        });
    },

    hide(ids) {
      for (const id of ids) {
        this.hidden.add(id);
        const row = rowById(id);
        if (row) row.hidden = true;
      }
      updateEmpty();
    },

    show(ids) {
      for (const id of ids) {
        this.hidden.delete(id);
        const row = rowById(id);
        if (row) row.hidden = false;
      }
      updateEmpty();
    },

    // reapply hides the rows still hidden after htmx re-renders the list.
    reapply() {
      for (const id of this.hidden) {
        const row = rowById(id);
        if (row) row.hidden = true;
      }
      updateEmpty();
    },

    showToast() {
      const el = document.getElementById("undo-toast");
      if (!el) return;
      const n = this.pending.length;
      el.querySelector("[data-undo-text]").textContent =
        n === 1 ? `Deleted “${this.pending[0].label}”` : `Deleted ${n} links`;
      el.hidden = false;
      raiseToasts();
      // Restart the ring's countdown.
      const ring = el.querySelector(".undo-toast__ring");
      ring.style.animation = "none";
      void ring.getBoundingClientRect();
      ring.style.animation = "";
      this.deadline = Date.now() + UNDO_MS;
      const left = el.querySelector("[data-undo-left]");
      const tick = () => (left.textContent = Math.max(0, Math.ceil((this.deadline - Date.now()) / 1000)));
      tick();
      this.ticker ??= setInterval(tick, 200);
    },

    hideToast() {
      clearInterval(this.ticker);
      this.ticker = null;
      const el = document.getElementById("undo-toast");
      if (el) el.hidden = true;
    },
  };

  function rowById(id) {
    return document.querySelector(`[data-list-row][data-id="${CSS.escape(id)}"]`);
  }

  function neighborRow(row) {
    const all = rows();
    const i = all.indexOf(row);
    return i < 0 ? null : all[i + 1] ?? all[i - 1] ?? null;
  }

  // updateEmpty shows the empty message when every row is hidden.
  function updateEmpty() {
    const list = document.getElementById("links");
    if (!list) return;
    let empty = list.querySelector(".list__empty");
    const none = rows().length === 0;
    if (none && !empty) {
      empty = document.createElement("p");
      empty.className = "list__empty";
      empty.textContent = "no links found";
      list.appendChild(empty);
    }
    if (empty) empty.hidden = !none;
    renderStatus();
  }

  document.addEventListener("click", e => {
    const t = e.target;
    if (!(t instanceof Element)) return;
    if (t.closest("[data-delete]")) deletes.remove(t.closest("[data-list-row]"));
    else if (t.closest("[data-undo]")) deletes.undo();
    else if (t.closest("[data-undo-dismiss]")) deletes.commit();
  });

  // htmx re-renders the list (search, create): hide the deleted rows again.
  document.body.addEventListener("htmx:afterSettle", () => deletes.reapply());

  // Leaving the page sends what's pending rather than dropping it.
  window.addEventListener("pagehide", () => deletes.commit({ keepalive: true }));

  // ---- htmx glue ----
  document.body.addEventListener("link-created", e => {
    closeModal();
    copy(e.detail.url);
  });

  document.body.addEventListener("htmx:responseError", e => {
    const xhr = e.detail.xhr;
    toast(xhr.responseText.trim() || "Something went wrong. Please try again later.", "error");
  });

  document.body.addEventListener("htmx:sendError", () => {
    toast("Network error. Please try again.", "error");
  });

  // ---- Times: show in the viewer's locale/timezone ----
  const dateFmt = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
  const relFmt = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });
  const units = [
    ["year", 31536000],
    ["month", 2592000],
    ["week", 604800],
    ["day", 86400],
    ["hour", 3600],
    ["minute", 60],
  ];

  function relative(date) {
    const secs = (date.getTime() - Date.now()) / 1000;
    for (const [unit, size] of units) {
      if (Math.abs(secs) >= size) return relFmt.format(Math.round(secs / size), unit);
    }
    return "just now";
  }

  function localizeTimes(root) {
    root.querySelectorAll("time[datetime]").forEach(el => {
      const date = new Date(el.getAttribute("datetime"));
      if (isNaN(date)) return;
      el.title = dateFmt.format(date);
      el.textContent = el.hasAttribute("data-relative") ? relative(date) : dateFmt.format(date);
    });
  }

  document.body.addEventListener("htmx:afterSwap", e => localizeTimes(e.detail.target));

  // Keep focus in the form after a validation error re-renders it.
  document.body.addEventListener("htmx:afterSwap", () => {
    const dialog = openDialog();
    if (!dialog) return;
    const first = dialog.querySelector("form input:not([type=checkbox])");
    if (first && !dialog.contains(document.activeElement)) first.focus();
  });
})();
