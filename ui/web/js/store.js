// The page's mirror of GET /api/v1/status. A snapshot frame replaces the whole state; every event
// frame after it changes the one field it names. The store holds what the API reported and
// derives nothing: no connected or behind flags, no timing. A tach event sets the port's tach_rpm
// and a load event its airflow_m3h and power_w exactly as the API reported them (null stays null).
// A fault event changes the port's faults list the way the server changed it: set appends the kind (or
// replaces its entry), update replaces the params of its entry, clear removes it. The store knows no
// fault group: a replacement arrives as a clear and a set.

let state = null;

function portAt(port) {
  if (!state || !Array.isArray(state.ports)) {
    return null;
  }
  return state.ports.find((p) => p.port === port) || null;
}

// foldFault applies one fault event to the faults list of port p. The server lists a port's faults
// oldest first and a set of an active kind (not sent today) keeps its place, so the list equals the
// status after any sequence of events.
function foldFault(p, frame) {
  if (!Array.isArray(p.faults)) {
    p.faults = [];
  }
  const params = frame.v !== null && typeof frame.v === "object" ? frame.v : {};
  const at = p.faults.findIndex((f) => f.kind === frame.id);
  switch (frame.action) {
    case "set":
    case "update":
      if (at >= 0) {
        p.faults[at].params = params;
      } else {
        p.faults.push({ kind: frame.id, params });
      }
      break;
    case "clear":
      if (at >= 0) {
        p.faults.splice(at, 1);
      }
      break;
    default:
      break;
  }
}

// apply folds one frame (a parsed /ws message) into the state. It returns {resync: true} when the
// stream can no longer be trusted to match the server (a simulator restart, dropped events, the
// end of the stream), so the caller reconnects and gets a new snapshot.
export function apply(frame) {
  const none = { resync: false };
  if (frame === null || typeof frame !== "object") {
    return none;
  }
  if (frame.k === "snapshot") {
    const next = structuredClone(frame);
    delete next.t;
    delete next.k;
    delete next.seq;
    state = next;
  } else if (state === null) {
    return none;
  }
  if (typeof frame.t === "number" && state.sim) {
    state.sim.time_s = frame.t / 1e6;
  }
  switch (frame.k) {
    case "snapshot":
      return none;
    case "duty":
    case "rpm":
    case "state":
    case "fan": {
      const p = portAt(frame.port);
      if (p) {
        p[frame.k] = frame.v;
      }
      return none;
    }
    case "tach": {
      const p = portAt(frame.port);
      if (p) {
        p.tach_rpm = frame.v === undefined ? null : frame.v;
      }
      return none;
    }
    case "load": {
      const p = portAt(frame.port);
      if (p && frame.v !== null && typeof frame.v === "object") {
        p.airflow_m3h = frame.v.airflow_m3h === undefined ? null : frame.v.airflow_m3h;
        p.power_w = frame.v.power_w === undefined ? null : frame.v.power_w;
      }
      return none;
    }
    case "fault": {
      const p = portAt(frame.port);
      if (p) {
        foldFault(p, frame);
      }
      return none;
    }
    case "button":
      state.buttons = state.buttons || {};
      state.buttons[frame.id] = frame.v;
      return none;
    case "env":
      state.env = state.env || {};
      state.env[frame.id] = frame.v;
      return none;
    case "leds":
      state.leds = state.leds || {};
      state.leds.strip = frame.strip || [];
      return none;
    case "firmware":
      state.firmware = state.firmware || {};
      state.firmware.bus_connected = frame.v;
      return none;
    case "sim":
      if (frame.v === "behind" || frame.v === "in_sync") {
        state.sim = state.sim || {};
        state.sim.behind_real_time = frame.v === "behind";
        return none;
      }
      return frame.v === "restarted" ? { resync: true } : none;
    case "lagged":
    case "stopped":
      return { resync: true };
    default:
      return none;
  }
}

// getState returns a copy of the state, or null before the first snapshot.
export function getState() {
  return state === null ? null : structuredClone(state);
}

// reset forgets the state (back to before the first snapshot).
export function reset() {
  state = null;
}
