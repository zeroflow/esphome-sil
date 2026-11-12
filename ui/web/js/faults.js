// The fault key bank of every port panel (D-17): one backlit key per kind of the fault catalog
// (GET /api/v1/faults), grouped by the catalog's groups. The page is a pure client here. A key is lit
// if and only if its kind is in ports[i].faults of the store (the snapshot, then the folded `fault`
// events); a press, a reply, a timer or a group rule never lights or darkens a key. Pressing an unlit
// key sends one fault.set with the port and the kind and no params, so the server applies its defaults;
// the page validates nothing. Pressing a lit key opens its parameter menu (D-17, the Tek side menu): one
// input per catalog param, pre-filled from ports[i].faults, APPLY PARAMS (a fault.set with every input as
// the text typed, which the server applies in place) and CLEAR FAULT (a fault.clear). The menu and the key
// change only from the server's events: a reply closes the menu, never lights or darkens anything.
// DOM is built with createElement and textContent only: catalog strings are server data.
import { ApiError, call } from "./api.js";
import { showError } from "./message.js";
import { getState } from "./store.js";

const ERROR_MS = 5000;

// catalog is the list of kinds of the last GET /api/v1/faults ([{kind, label, group, description,
// params}]): null before the first answer and after a failed fetch, a list, possibly empty, otherwise.
// catalogFailed tells the two nulls apart: before the first answer the bank is empty (it keeps its
// height); after a failed fetch it says so.
let catalog = null;
let catalogFailed = false;

// The words of a bank that has no keys: the catalog could not be loaded, or it has no kinds.
const UNAVAILABLE = {
  head: "FAULT KEYS UNAVAILABLE",
  body: "The fault catalog could not be loaded. It is fetched again on the next reconnect.",
};
const NO_KINDS = {
  head: "NO FAULT KINDS",
  body: "The simulator reports no fault kinds. Nothing to do.",
};

// pending holds "port:kind" of every key whose fault.set is in flight; it survives a rebuild of the
// keys.
const pending = new Set();

// refused maps "port:kind" to the timer that ends the red outline of a key whose fault.set the server
// refused. It is keyed like pending, so a rebuild of the keys neither drops the outline early nor moves
// it to another key, and a new refusal of the same key restarts its five seconds.
const refused = new Map();

// lastLink is the link state of the latest render, for the repaint that ends a press.
let lastLink = "connecting";

// onCatalog takes the catalog of a (re)connect; null when the fetch failed.
export function onCatalog(res) {
  catalog = res && Array.isArray(res.kinds) ? res.kinds : null;
  catalogFailed = catalog === null;
}

function pendKey(port, kind) {
  return port + ":" + kind;
}

// flagError gives the key of port and kind the red outline for five seconds from now.
function flagError(port, kind) {
  const id = pendKey(port, kind);
  clearTimeout(refused.get(id));
  refused.set(
    id,
    setTimeout(() => {
      refused.delete(id);
      renderFaults(getState(), lastLink);
    }, ERROR_MS),
  );
}

// initFaultBank wires one delegated click handler on every bank under root (a panel or a fragment of
// panels about to be inserted), and, once, the document rules that close the open menu.
export function initFaultBank(root) {
  wireDocument();
  for (const bank of root.querySelectorAll(".bank")) {
    bank.addEventListener("click", (ev) => {
      const key = ev.target instanceof Element ? ev.target.closest("button.fkey") : null;
      if (key !== null && bank.contains(key)) {
        press(key);
      }
    });
  }
}

// press toggles the parameter menu of a lit key; on an unlit key it sets the fault with the server's
// defaults. The key is pending until the reply,
// whatever happens meanwhile, and shows nothing else: it lights when the server's event (or snapshot)
// says so. The repaint that ends the press reads the latest store state, so an event that arrived during
// the request wins over anything the press could suggest. A refusal shows the server's words verbatim
// and the red outline; the key stays as the server reports it.
async function press(key) {
  if (key.disabled) {
    return;
  }
  if (key.getAttribute("aria-pressed") === "true") {
    toggleMenu(key);
    return;
  }
  const port = Number(key.dataset.port);
  const kind = key.dataset.kind;
  const id = pendKey(port, kind);
  if (pending.has(id)) {
    return;
  }
  pending.add(id);
  paintKey(key, lastLink);
  try {
    await call("fault.set", { body: { port, kind } });
  } catch (err) {
    if (err instanceof ApiError) {
      showError(err.message);
      flagError(port, kind);
    }
  } finally {
    pending.delete(id);
    renderFaults(getState(), lastLink);
  }
}

// signature identifies what a bank shows: the port and the catalog, or one of the three states without
// keys (not answered yet, failed, no kinds).
function signature(port) {
  if (catalog === null) {
    return catalogFailed ? "unavailable" : "";
  }
  if (catalog.length === 0) {
    return "no-kinds";
  }
  return JSON.stringify([port, catalog.map((k) => [k.kind, k.label, k.group, k.description])]);
}

// buildEmpty fills a bank with its words instead of keys.
function buildEmpty(bank, words) {
  const box = document.createElement("div");
  box.className = "fempty";
  const head = document.createElement("span");
  head.className = "fempty-head";
  head.textContent = words.head;
  const body = document.createElement("span");
  body.className = "fempty-body";
  body.textContent = words.body;
  box.append(head, body);
  bank.replaceChildren(box);
}

// buildBank (re)creates the groups and keys of one bank. Groups follow the order of first appearance
// in the catalog and keys its table order; no group or kind name is known to the page.
function buildBank(bank, port) {
  const groups = new Map();
  for (const k of catalog) {
    const name = String(k.group);
    if (!groups.has(name)) {
      const group = document.createElement("div");
      group.className = "fgroup";
      group.setAttribute("role", "group");
      group.setAttribute("aria-label", name.toUpperCase() + " faults");
      const legend = document.createElement("span");
      legend.className = "flegend";
      legend.textContent = name.toUpperCase();
      group.appendChild(legend);
      groups.set(name, group);
    }
    const key = document.createElement("button");
    key.type = "button";
    key.className = "fkey";
    key.textContent = String(k.label);
    key.title = String(k.description);
    key.dataset.kind = String(k.kind);
    key.dataset.port = String(port);
    key.setAttribute("aria-label", "Set fault " + String(k.kind).replaceAll("_", " ") + " on port " + port);
    groups.get(name).appendChild(key);
  }
  bank.replaceChildren(...groups.values());
}

// paintKey sets what a key shows: lit from the store only (the caller passes it), disabled while the
// link is not live or while its own press is in flight.
function paintKey(key, linkState, lit) {
  const port = Number(key.dataset.port);
  if (lit !== undefined) {
    key.setAttribute("aria-pressed", lit ? "true" : "false");
    if (lit) {
      key.setAttribute("aria-controls", menuId(port));
      key.setAttribute("aria-expanded", isOpen(port, key.dataset.kind) ? "true" : "false");
    } else {
      key.removeAttribute("aria-controls");
      key.removeAttribute("aria-expanded");
    }
  }
  const id = pendKey(port, key.dataset.kind);
  const busy = pending.has(id);
  key.classList.toggle("error", refused.has(id));
  key.disabled = linkState !== "live" || busy;
  if (busy) {
    key.setAttribute("aria-busy", "true");
  } else {
    key.removeAttribute("aria-busy");
  }
  key.classList.toggle("pending", busy);
}

// renderFaults paints every bank from the store state: keys (or the words of a bank without keys)
// rebuilt only when the catalog or the port changed, then every key lit exactly when its kind is in
// ports[i].faults and disabled (dimmed by the :disabled rule, lit state kept) unless the link is live.
export function renderFaults(state, linkState) {
  lastLink = linkState;
  document.querySelectorAll("#ports .port").forEach((panel, i) => {
    const bank = panel.querySelector(".bank");
    if (bank === null) {
      return;
    }
    const port = state !== null && state.ports && state.ports[i] ? state.ports[i].port : i + 1;
    bank.setAttribute("aria-label", "Faults on port " + port);
    const sig = signature(port);
    if (bank.dataset.sig !== sig) {
      if (catalog === null) {
        if (catalogFailed) {
          buildEmpty(bank, UNAVAILABLE);
        } else {
          bank.replaceChildren();
        }
      } else if (catalog.length === 0) {
        buildEmpty(bank, NO_KINDS);
      } else {
        buildBank(bank, port);
      }
      bank.dataset.sig = sig;
    }
    const active = new Set();
    const faults = state !== null && state.ports && state.ports[i] ? state.ports[i].faults : null;
    if (Array.isArray(faults)) {
      for (const f of faults) {
        active.add(f.kind);
      }
    }
    for (const key of bank.querySelectorAll("button.fkey")) {
      paintKey(key, linkState, active.has(key.dataset.kind));
    }
  });
  paintMenu(state, linkState);
}

// ---- The parameter menu (D-17) ----

// menu is the one open menu of the page, or null: {port, kind, el, busy, inputs: [[name, input]]}. A
// request that ends after its menu was closed finds menu !== its own and does nothing.
let menu = null;
let documentWired = false;

function menuId(port) {
  return "fmenu-p" + port;
}

function isOpen(port, kind) {
  return menu !== null && menu.port === port && menu.kind === kind;
}

function kindWords(kind) {
  return String(kind).replaceAll("_", " ");
}

function keyOf(port, kind) {
  return document.querySelector('#ports button.fkey[data-port="' + port + '"][data-kind="' + kind + '"]');
}

// faultOf is the active fault {kind, params} of a port in the store state, or null.
function faultOf(state, port, kind) {
  if (state === null || !Array.isArray(state.ports)) {
    return null;
  }
  const p = state.ports.find((x) => x.port === port);
  if (!p || !Array.isArray(p.faults)) {
    return null;
  }
  return p.faults.find((f) => f.kind === kind) || null;
}

// serverText is the text of a param of the server's fault, exactly as it was reported ("" when absent).
function serverText(fault, name) {
  const v = fault && fault.params ? fault.params[name] : undefined;
  return v === undefined || v === null ? "" : String(v);
}

// wireDocument installs, once, the rules that close the open menu from outside it: a pointerdown away
// from the menu and its key, and Escape.
function wireDocument() {
  if (documentWired) {
    return;
  }
  documentWired = true;
  document.addEventListener(
    "pointerdown",
    (ev) => {
      if (menu === null || !(ev.target instanceof Node)) {
        return;
      }
      const key = keyOf(menu.port, menu.kind);
      if (!menu.el.contains(ev.target) && !(key !== null && key.contains(ev.target))) {
        closeMenu(false);
      }
    },
    true,
  );
  document.addEventListener("keydown", (ev) => {
    if (ev.key !== "Escape" || menu === null) {
      return;
    }
    const target = ev.target;
    if (target instanceof Node && menu.el.contains(target)) {
      // A dirty input reverts to the server's value; any other control closes the menu.
      if (target instanceof HTMLInputElement && target.classList.contains("dirty")) {
        revertInput(target);
      } else {
        closeMenu(true);
      }
      ev.preventDefault();
      return;
    }
    const key = keyOf(menu.port, menu.kind);
    if (target === document.body || (key !== null && target === key)) {
      closeMenu(true);
    }
  });
}

// toggleMenu opens the menu of a lit key, or closes it when it is that key's own.
function toggleMenu(key) {
  const port = Number(key.dataset.port);
  const kind = key.dataset.kind;
  if (isOpen(port, kind)) {
    closeMenu(true);
    return;
  }
  openMenu(port, kind);
}

// menuElement returns the menu element of a port, created on first use as the last child of its bankwrap.
function menuElement(port) {
  let el = document.getElementById(menuId(port));
  if (el === null) {
    const key = document.querySelector('#ports button.fkey[data-port="' + port + '"]');
    const wrap = key === null ? null : key.closest(".bankwrap");
    if (wrap === null) {
      return null;
    }
    el = document.createElement("div");
    el.id = menuId(port);
    el.className = "fmenu";
    el.setAttribute("role", "group");
    el.hidden = true;
    wrap.appendChild(el);
  }
  return el;
}

// softkey makes one menu button.
function softkey(text, onClick) {
  const b = document.createElement("button");
  b.type = "button";
  b.className = "fsoft";
  b.textContent = text;
  b.addEventListener("click", onClick);
  return b;
}

// openMenu builds the menu of a lit kind from the catalog row and the store's params and shows it.
// Only one menu is open at a time; the first is closed without taking the focus back.
function openMenu(port, kind) {
  const state = getState();
  const row = catalog === null ? null : catalog.find((k) => k.kind === kind);
  const fault = faultOf(state, port, kind);
  if (row === null || row === undefined || fault === null) {
    return;
  }
  closeMenu(false);
  const el = menuElement(port);
  if (el === null) {
    return;
  }
  const m = { port, kind, el, busy: false, inputs: [] };
  el.setAttribute("aria-label", "Parameters of fault " + kindWords(kind) + " on port " + port);

  const title = document.createElement("span");
  title.className = "fmenu-title";
  title.textContent = String(row.label) + " \u00b7 P" + port;
  const body = document.createElement("div");
  body.className = "fmenu-body";
  const params = Array.isArray(row.params) ? row.params : [];
  for (const param of params) {
    body.appendChild(paramRow(m, port, kind, param, fault));
  }
  if (params.length === 0) {
    const none = document.createElement("div");
    none.className = "fmenu-none";
    none.textContent = "No parameters";
    body.appendChild(none);
  }
  const keys = document.createElement("div");
  keys.className = "fmenu-keys";
  if (params.length > 0) {
    keys.appendChild(softkey("APPLY PARAMS", () => applyParams(m)));
  }
  keys.appendChild(softkey("CLEAR FAULT", () => clearFault(m)));
  body.appendChild(keys);
  el.replaceChildren(title, body);

  menu = m;
  paintMenu(state, lastLink);
  el.hidden = false;
  const first = m.inputs.length > 0 ? m.inputs[0][1] : keys.lastElementChild;
  first.focus();
  if (first instanceof HTMLInputElement) {
    first.select();
  }
  renderFaults(state, lastLink);
}

// paramRow is one row: the exact name over its range in a 96 px block, and the input.
function paramRow(m, port, kind, param, fault) {
  const name = String(param.name);
  const range = String(param.min) + "\u2013" + String(param.max);
  const row = document.createElement("div");
  row.className = "fparam";
  row.title = name + " " + range;
  const block = document.createElement("div");
  block.className = "fparam-name";
  const n = document.createElement("span");
  n.className = "fparam-n";
  n.textContent = name;
  const r = document.createElement("span");
  r.className = "fparam-r";
  r.textContent = range;
  block.append(n, r);
  const input = document.createElement("input");
  input.type = "text";
  input.inputMode = "decimal";
  input.autocomplete = "off";
  input.setAttribute("aria-label", name + " of fault " + kindWords(kind) + " on port " + port);
  input.value = serverText(fault, name);
  input.addEventListener("input", () => {
    input.classList.add("dirty");
    input.classList.remove("error");
  });
  input.addEventListener("keydown", (ev) => {
    if (ev.key === "Enter") {
      ev.preventDefault();
      applyParams(m);
    }
  });
  row.append(block, input);
  m.inputs.push([name, input]);
  return row;
}

// revertInput puts the server's value back in a menu input and clears its dirty marker and outline.
function revertInput(input) {
  input.classList.remove("dirty", "error");
  if (menu === null) {
    return;
  }
  const entry = menu.inputs.find((e) => e[1] === input);
  if (entry !== undefined) {
    input.value = serverText(faultOf(getState(), menu.port, menu.kind), entry[0]);
  }
}

// closeMenu hides the open menu. returnFocus puts the focus back on its key (Escape, a second press of the
// key, a successful request); a pointerdown elsewhere or another menu opening leave it where the user put it.
function closeMenu(returnFocus) {
  if (menu === null) {
    return;
  }
  const m = menu;
  menu = null;
  m.el.hidden = true;
  m.el.replaceChildren();
  const key = keyOf(m.port, m.kind);
  if (returnFocus && key !== null && !key.disabled) {
    key.focus();
  }
  renderFaults(getState(), lastLink);
}

// applyParams sends every input as the text typed in one fault.set (an in-place update on the server).
// The menu changes only from the reply (close on success) and the server's events.
async function applyParams(m) {
  if (menu !== m || m.busy || lastLink !== "live") {
    return;
  }
  m.busy = true;
  paintMenu(getState(), lastLink);
  const params = {};
  for (const [name, input] of m.inputs) {
    params[name] = input.value;
  }
  let ok = false;
  try {
    await call("fault.set", { body: { port: m.port, kind: m.kind, params } });
    ok = true;
  } catch (err) {
    if (err instanceof ApiError) {
      showError(err.message);
      if (menu === m) {
        for (const [, input] of m.inputs) {
          input.classList.add("error");
        }
      }
    }
  }
  finishRequest(m, ok);
}

// clearFault sends one fault.clear for the menu's port and kind.
async function clearFault(m) {
  if (menu !== m || m.busy || lastLink !== "live") {
    return;
  }
  m.busy = true;
  paintMenu(getState(), lastLink);
  let ok = false;
  try {
    await call("fault.clear", { body: { port: m.port, kind: m.kind } });
    ok = true;
  } catch (err) {
    if (err instanceof ApiError) {
      showError(err.message);
    }
  }
  finishRequest(m, ok);
}

// finishRequest ends the in-flight state of a menu: closed on success, open and usable again otherwise.
function finishRequest(m, ok) {
  if (menu !== m) {
    return;
  }
  m.busy = false;
  if (ok) {
    closeMenu(true);
  } else {
    paintMenu(getState(), lastLink);
  }
}

// paintMenu follows the store: the menu closes when its kind is no longer active (cleared, replaced, fan
// swap, a catalog without it); a clean, unfocused input takes the server's value, a focused or dirty one
// never changes; every control is disabled while a request is in flight and while the link is not live.
function paintMenu(state, linkState) {
  if (menu === null) {
    return;
  }
  const m = menu;
  const fault = faultOf(state, m.port, m.kind);
  if (state !== null && (fault === null || keyOf(m.port, m.kind) === null)) {
    // The server made the kind inactive: the focus goes to the key when the menu (or a control of it that
    // was just disabled, which drops it on the page body) had it.
    const active = document.activeElement;
    closeMenu(m.el.contains(active) || active === document.body || active === null);
    return;
  }
  const off = linkState !== "live" || m.busy;
  for (const [name, input] of m.inputs) {
    if (fault !== null && !input.classList.contains("dirty") && document.activeElement !== input) {
      input.value = serverText(fault, name);
    }
    input.disabled = off;
  }
  for (const b of m.el.querySelectorAll("button")) {
    b.disabled = off;
  }
}
