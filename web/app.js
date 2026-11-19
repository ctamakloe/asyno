// Acyno workspace. Talks only to the semantic API in internal/server; no dependencies.
"use strict";

const POLL_MS = 2000;
const CHECK_TIMEOUT_MS = 10000;

const state = {
  devices: [],        // from GET /api/devices
  selectedId: null,
  lastSeen: null,     // last selected device, kept to show "Disconnected"
  status: {},         // id -> status (firmware, key) fetched once per appearance
  detected: {},       // id -> { name, at } from Check key during this page visit
  capture: null,      // { deviceId, timer } while Check key waits for one key press
  checkNote: null,    // { text, warn } shown under the key assignment
  busy: false,
  loadError: null,
  stopped: false,     // after Stop server: the page is inert
  pollTimer: null,
};

const $ = (id) => document.getElementById(id);

function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === "class") node.className = v;
    else node.setAttribute(k, v);
  }
  for (const c of children) node.append(c);
  return node;
}

// Every API call carries X-Acyno-Request; the server rejects /api requests without it
// (see internal/server RequestHeader).
async function api(path, options = {}) {
  const headers = { "X-Acyno-Request": "1", ...(options.headers || {}) };
  const res = await fetch(path, { ...options, headers });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw body.error || { message: `Request failed (${res.status}).` };
  return body;
}

async function loadKeys() {
  const { keys } = await api("/api/keys");
  const select = $("key");
  const groups = new Map([["Recommended", []]]);
  for (const k of keys) {
    const group = k.recommended ? "Recommended" : k.group;
    if (!groups.has(group)) groups.set(group, []);
    groups.get(group).push(k);
  }
  for (const [label, list] of groups) {
    const og = el("optgroup", { label });
    for (const k of list) {
      const opt = el("option", { value: k.name }, k.name);
      opt.dataset.notice = k.notice || "";
      og.append(opt);
    }
    select.append(og);
  }
  select.value = "F13";
  select.addEventListener("change", () => { showNotice(); hideResult(); });
  showNotice();
}

function showNotice() {
  const opt = $("key").selectedOptions[0];
  const notice = $("notice");
  notice.textContent = opt ? opt.dataset.notice : "";
  notice.hidden = !notice.textContent;
}

// KeyboardEvent.code names the physical key, which is what the button sends as a HID
// usage, independent of keyboard layout. Returns Acyno's canonical key name or null.
const CODE_NAMES = {
  Enter: "Enter", NumpadEnter: "Enter", Escape: "Escape", Tab: "Tab", Space: "Space",
  Backspace: "Backspace", Delete: "Delete", Insert: "Insert", Help: "Insert",
  ArrowUp: "Up", ArrowDown: "Down", ArrowLeft: "Left", ArrowRight: "Right",
  Home: "Home", End: "End", PageUp: "Page Up", PageDown: "Page Down",
};

const MODIFIER_CODES = new Set([
  "MetaLeft", "MetaRight", "ControlLeft", "ControlRight", "AltLeft", "AltRight",
  "ShiftLeft", "ShiftRight", "CapsLock", "Fn", "FnLock",
]);

// Modifiers a button can be bound to. CapsLock and Fn aren't HID modifiers.
const MODIFIER_NAMES = {
  MetaLeft: "Left Command", MetaRight: "Right Command", AltLeft: "Left Option",
  AltRight: "Right Option", ControlLeft: "Left Control", ControlRight: "Right Control",
  ShiftLeft: "Left Shift", ShiftRight: "Right Shift",
};

function modifierLabel(e) {
  return (e.ctrlKey ? "⌃" : "") + (e.altKey ? "⌥" : "") + (e.shiftKey ? "⇧" : "") +
    (e.metaKey ? "⌘" : "") + (keyNameFromEvent(e) || e.key || e.code);
}

function keyNameFromEvent(e) {
  const c = e.code;
  if (/^F([1-9]|1[0-9]|2[0-4])$/.test(c)) return c;
  if (/^Key[A-Z]$/.test(c)) return c.slice(3);
  if (/^Digit[0-9]$/.test(c)) return c.slice(5);
  return CODE_NAMES[c] || null;
}

// An app with a global shortcut on the button's key (FluidVoice did this) consumes the
// press system-wide, so the browser never sees it. Acyno deliberately doesn't work
// around that with keystroke-monitoring permissions; it explains it instead.
const CONFLICT_HINT =
  "Another app may be using this shortcut. Temporarily disable its key binding and try again.";

// Check key listens for exactly one key press while the page has focus, never
// continuously: the browser can't tell the button from the real keyboard.
function startCheck() {
  const d = current();
  if (!d) return;
  stopCheck();
  state.capture = {
    deviceId: d.id,
    timer: setTimeout(() => {
      stopCheck();
      const specific = state.checkNote && state.checkNote.warn ? ` ${state.checkNote.text}` : ` ${CONFLICT_HINT}`;
      state.checkNote = { text: `No key detected.${specific}`, warn: true };
      render();
    }, CHECK_TIMEOUT_MS),
  };
  state.checkNote = {
    text: "Make sure no other app is currently using the button's shortcut. If nothing appears, temporarily disable that shortcut and try again.",
  };
  window.addEventListener("keydown", onCheckKey, true);
  window.addEventListener("keyup", onCheckKeyUp, true);
  window.addEventListener("blur", onCheckBlur);
  render();
}

function stopCheck() {
  if (!state.capture) return;
  clearTimeout(state.capture.timer);
  state.capture = null;
  window.removeEventListener("keydown", onCheckKey, true);
  window.removeEventListener("keyup", onCheckKeyUp, true);
  window.removeEventListener("blur", onCheckBlur);
}

function detect(id, name) {
  state.detected[id] = { name, at: Date.now() };
  state.checkNote = null;
}

function onCheckKey(e) {
  if (e.repeat) return;
  // A modifier counts only once it is released with nothing pressed in between (see
  // onCheckKeyUp): ⌘V from another app also starts with a ⌘ keydown.
  if (MODIFIER_CODES.has(e.code)) {
    state.capture.pendingModifier = MODIFIER_NAMES[e.code] ? e.code : null;
    return;
  }
  state.capture.pendingModifier = null;
  // The button sends one plain key or one modifier on its own, never both: binding
  // clears the other tables. So a modified press can't be the button. It is usually
  // another app acting on it, e.g. a dictation app pasting its transcript with ⌘V after
  // reacting to the button (observed with FluidVoice on F13). Keep waiting, but say what
  // happened.
  if (e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) {
    state.checkNote = {
      text: `Ignored ${modifierLabel(e)} sent while waiting. A dictation or shortcut app ` +
        "probably reacted to your button, which means it's using the button's key. " +
        "Temporarily disable that shortcut and try again.",
      warn: true,
    };
    render();
    return;
  }
  e.preventDefault(); // e.g. Space shouldn't scroll, Tab shouldn't move focus
  e.stopPropagation();
  const id = state.capture.deviceId;
  stopCheck();
  const name = keyNameFromEvent(e);
  if (name) {
    detect(id, name);
  } else {
    state.checkNote = { text: `Detected a key Acyno can't bind (${e.code || e.key || "unknown"}).`, warn: true };
  }
  render();
}

// A button bound to a modifier sends it alone: down, then up, with no key in between.
function onCheckKeyUp(e) {
  if (!state.capture || e.code !== state.capture.pendingModifier) return;
  e.preventDefault();
  e.stopPropagation();
  const id = state.capture.deviceId;
  stopCheck();
  detect(id, MODIFIER_NAMES[e.code]);
  render();
}

// Losing focus usually means another app reacted to the button. Cancel rather than keep
// listening, or the next key typed on the real keyboard would be taken for the button.
function onCheckBlur() {
  stopCheck();
  state.checkNote = { text: `Check cancelled: another app took focus. ${CONFLICT_HINT}`, warn: true };
  render();
}

async function poll() {
  if (state.stopped) return;
  try {
    const { devices } = await api("/api/devices");
    state.devices = devices;
    state.loadError = null;
  } catch (err) {
    state.devices = [];
    state.loadError = err;
  }
  const ids = state.devices.map((d) => d.id);
  if (state.selectedId && !ids.includes(state.selectedId)) {
    // Unplugged: forget what was detected; it may be reconfigured before it returns.
    delete state.status[state.selectedId];
    delete state.detected[state.selectedId];
    if (state.capture && state.capture.deviceId === state.selectedId) stopCheck();
    state.checkNote = null;
    state.selectedId = null;
  }
  if (!state.selectedId && state.devices.length === 1) state.selectedId = ids[0];
  if (state.lastSeen && ids.includes(state.lastSeen.id)) state.selectedId = state.lastSeen.id;
  const selected = current();
  if (selected) {
    state.lastSeen = selected;
    if (!(selected.id in state.status)) fetchStatus(selected.id);
  }
  render();
}

async function fetchStatus(id) {
  state.status[id] = null; // pending
  try {
    state.status[id] = await api(`/api/devices/${encodeURIComponent(id)}/status`);
  } catch (err) {
    state.status[id] = { error: err };
  }
  render();
}

function current() {
  return state.devices.find((d) => d.id === state.selectedId) || null;
}

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

// The button can't report its key. The page shows the newest of: a key detected by
// Check key during this visit, or Acyno's own record of its last successful bind
// (kept by the Go side, shared with the CLI). Both are labelled for what they are.
function renderAssignment(d) {
  $("assignment").hidden = !d;
  if (!d) return;
  const key = $("assignment-key");
  const detail = $("assignment-detail");
  const check = $("check");
  const note = state.checkNote;
  detail.className = note && note.warn ? "hint warn" : "hint";

  if (state.capture) {
    key.className = "current-key waiting";
    key.textContent = "Press your USB button";
    check.textContent = "Cancel";
    detail.textContent = note ? note.text : "";
    return;
  }
  check.textContent = "Check key";

  const st = state.status[d.id];
  const detected = state.detected[d.id];
  const lastAt = d.lastSet ? Date.parse(d.lastSet.at) : 0;
  let text;
  if (st && st.key) { // a device that can report its key
    key.className = "current-key";
    key.textContent = st.key.name;
    text = "Reported by the button.";
  } else if (detected && detected.at >= lastAt) {
    key.className = "current-key";
    key.textContent = detected.name;
    text = "Detected key, from a press just now.";
  } else if (d.lastSet) {
    key.className = "current-key";
    key.textContent = d.lastSet.key;
    text = `Last set by Acyno · ${dateFormat.format(new Date(d.lastSet.at))}`;
  } else {
    key.className = "current-key unknown";
    key.textContent = "Unknown";
    text = "Acyno hasn't configured this button yet. Use Check key to find out.";
  }
  detail.textContent = note ? note.text : text;
}

function render() {
  const box = $("device");
  const form = $("bind-form");
  const selected = current();
  box.replaceChildren();

  if (state.loadError) {
    box.append(el("p", { class: "device-name" }, state.loadError.message || "Couldn't reach Acyno."));
    if (state.loadError.hint) box.append(el("p", { class: "hint" }, state.loadError.hint));
    renderAssignment(null);
    form.hidden = true;
    return;
  }

  if (state.devices.length > 1) {
    box.append(el("p", { class: "device-name" }, `${state.devices.length} buttons connected`));
    const picker = el("div", { class: "picker", role: "radiogroup" });
    for (const d of state.devices) {
      const input = el("input", { type: "radio", name: "device", value: d.id });
      input.checked = d.id === state.selectedId;
      input.addEventListener("change", () => {
        stopCheck();
        state.checkNote = null;
        state.selectedId = d.id;
        state.lastSeen = d;
        hideResult();
        if (!(d.id in state.status)) fetchStatus(d.id);
        render();
      });
      picker.append(el("label", {}, input, el("span", {}, `${d.name} · ${d.usbId} · ${d.id}`)));
    }
    box.append(picker);
    if (!selected) box.append(el("p", { class: "hint" }, "Choose which button to configure."));
  }

  if (selected) {
    if (state.devices.length === 1) {
      box.append(el("div", { class: "device-row" },
        el("p", { class: "device-name" }, selected.name),
        el("span", { class: "state" }, "Connected")));
      box.append(el("p", { class: "device-detail" }, `${selected.usbId} · ${selected.id}`));
    }
    const st = state.status[selected.id];
    if (st && st.error) {
      box.append(el("p", { class: "hint" }, `${st.error.message} ${st.error.hint || ""}`));
    }
  } else if (state.devices.length === 0) {
    if (state.lastSeen) {
      box.append(el("div", { class: "device-row" },
        el("p", { class: "device-name" }, state.lastSeen.name),
        el("span", { class: "state off" }, "Disconnected")));
      box.append(el("p", { class: "device-detail" }, "Reconnect it to continue. This page updates automatically."));
    } else {
      box.append(el("p", { class: "device-name" }, "No button connected"));
      box.append(el("p", { class: "device-detail" }, "Plug it in. This page updates automatically."));
    }
  }

  renderAssignment(selected);
  form.hidden = !state.lastSeen && !selected;
  $("stop").disabled = state.busy; // let a bind finish writing to the button first
  $("bind").disabled = !selected || state.busy;
  $("bind").textContent = state.busy ? "Binding…" : "Bind key";
}

function hideResult() { $("result").hidden = true; }

function showResult(ok, message, hint) {
  const r = $("result");
  r.className = `result ${ok ? "ok" : "err"}`;
  r.replaceChildren(el("span", {}, message));
  if (hint) r.append(el("p", { class: "hint" }, hint));
  r.hidden = false;
}

async function bind(event) {
  event.preventDefault();
  const d = current();
  if (!d || state.busy) return;
  const key = $("key").value;
  state.busy = true;
  hideResult();
  render();
  try {
    const res = await api(`/api/devices/${encodeURIComponent(d.id)}/binding`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ key }),
    });
    // Show the new record now rather than on the next poll.
    state.devices = state.devices.map((x) => (x.id === res.device.id ? res.device : x));
    state.checkNote = null;
    showResult(true, `Button bound to ${res.key.name}`, res.warning);
  } catch (err) {
    showResult(false, err.message || "Binding failed.", err.hint);
  } finally {
    state.busy = false;
    render();
  }
}

// Stop server asks the Go side to shut down the same way Ctrl-C does; the server
// answers first, then stops. The dialog confirms because the page can't undo it.
function openStopDialog() {
  stopCheck();
  state.checkNote = null;
  render();
  $("stop-error").hidden = true;
  $("stop-dialog").showModal();
}

async function stopServer() {
  const confirm = $("stop-confirm");
  confirm.disabled = true;
  confirm.textContent = "Stopping…";
  try {
    await api("/api/shutdown", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
    });
  } catch (err) {
    const e = $("stop-error");
    e.textContent = `Couldn't stop Acyno: ${err.message || "no response"}.`;
    e.hidden = false;
    confirm.disabled = false;
    confirm.textContent = "Stop server";
    return;
  }
  state.stopped = true;
  clearInterval(state.pollTimer);
  $("stop-dialog").close();
  $("workspace").hidden = true;
  $("stopped").hidden = false;
  document.title = "Acyno (stopped)";
}

async function start() {
  $("stop").addEventListener("click", openStopDialog);
  $("stop-confirm").addEventListener("click", stopServer);
  $("bind-form").addEventListener("submit", bind);
  $("check").addEventListener("click", () => {
    if (state.capture) stopCheck();
    else startCheck();
    if (!state.capture) state.checkNote = null;
    render();
  });
  try {
    await loadKeys();
  } catch (err) {
    state.loadError = err;
  }
  await poll();
  state.pollTimer = setInterval(poll, POLL_MS);
}

start();
