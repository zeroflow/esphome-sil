// The fault key bank of every port panel (D-17): one backlit key per kind of the fault catalog
// (GET /api/v1/faults), grouped by the catalog's groups. The page is a pure client here. A key is lit
// if and only if its kind is in ports[i].faults of the store (the snapshot, then the folded `fault`
// events); a press, a reply, a timer or a group rule never lights or darkens a key. Pressing an unlit
// key sends one fault.set with the port and the kind and no params, so the server applies its defaults;
// the page validates nothing. Pressing a lit key sends nothing here (the parameter menu opens there).
// DOM is built with createElement and textContent only: catalog strings are server data.
import { ApiError, call } from "./api.js";
import { showError } from "./message.js";
import { getState } from "./store.js";

const ERROR_MS = 5000;

// catalog is the list of kinds of the last GET /api/v1/faults ([{kind, label, group, description,
// params}]): null before the first answer and after a failed fetch (the bank is then empty, a state
// 05-10 gives its words), a list, possibly empty, otherwise.
let catalog = null;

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
// panels about to be inserted).
export function initFaultBank(root) {
  for (const bank of root.querySelectorAll(".bank")) {
    bank.addEventListener("click", (ev) => {
      const key = ev.target instanceof Element ? ev.target.closest("button.fkey") : null;
      if (key !== null && bank.contains(key)) {
        press(key);
      }
    });
  }
}

// press sets the fault of an unlit key with the server's defaults. The key is pending until the reply,
// whatever happens meanwhile, and shows nothing else: it lights when the server's event (or snapshot)
// says so. The repaint that ends the press reads the latest store state, so an event that arrived during
// the request wins over anything the press could suggest. A refusal shows the server's words verbatim
// and the red outline; the key stays as the server reports it.
async function press(key) {
  if (key.disabled || key.getAttribute("aria-pressed") === "true") {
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

// signature identifies what the keys of a bank are built from: the port and the catalog.
function signature(port) {
  return JSON.stringify([port, catalog.map((k) => [k.kind, k.label, k.group, k.description])]);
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
  if (lit !== undefined) {
    key.setAttribute("aria-pressed", lit ? "true" : "false");
  }
  const id = pendKey(Number(key.dataset.port), key.dataset.kind);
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

// renderFaults paints every bank from the store state: keys rebuilt only when the catalog or the port
// changed, then every key lit exactly when its kind is in ports[i].faults.
export function renderFaults(state, linkState) {
  lastLink = linkState;
  document.querySelectorAll("#ports .port").forEach((panel, i) => {
    const bank = panel.querySelector(".bank");
    if (bank === null) {
      return;
    }
    const port = state !== null && state.ports && state.ports[i] ? state.ports[i].port : i + 1;
    bank.setAttribute("aria-label", "Faults on port " + port);
    const sig = catalog === null ? "" : signature(port);
    if (bank.dataset.sig !== sig) {
      if (catalog === null) {
        bank.replaceChildren();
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
}
