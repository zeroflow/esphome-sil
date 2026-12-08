# esphome-sil

![sil web UI: four simulated fans driven by real ESPHome firmware, with shaft RPM, duty, stepped tach trace, airflow and power per port](docs/images/web-ui.png)

Software-in-the-loop test bench for ESPHome firmware, in the spirit of an
automotive labcar. The ESPHome `host:` platform runs the real firmware modules
on Linux; simulated IO components (`sim_bus`) connect them over a local socket
to a plant simulator, so control loops can be tested closed-loop, locally and
fast, before firmware reaches real hardware.

First domain: the [WiFi Fan Controller](https://github.com/zeroflow/wifi-fancontroller)
(Rev 3.3 as reference): four PWM fan ports with RPM feedback, temperature and
humidity, three user buttons and a five-LED status strip.

Everything runs on your own machine; no cloud simulator involved.

**Status:** Phase 1 (closed-loop fan skeleton), Phase 2 (full Rev 3.3 bench),
Phase 3 (live web UI) and Phase 4 (fan model v2: schema 2 fan files with
provenance, pulse tach, airflow and power) are implemented. The CLI (`sil`) is
the primary interface and is usable by developers and coding agents alike (one
JSON value on stdout per command, progress and logs on stderr). Phase 3 adds a
live web UI (see [Web UI](#web-ui)); scenarios and the time factor are later
phases. See [docs/initial-idea.md](docs/initial-idea.md) for the idea
behind it.

Test pyramid this fits into: host SiL (this repo) -> hardware-in-the-loop rig
with tach/PWM loopback -> HIL with real fans.

## Requirements

- Linux (the ESPHome `host:` platform does not build elsewhere)
- docker with the pinned image `ghcr.io/esphome/esphome:2026.10.1` (builds the
  firmware; the first build needs network once to fill a local tool cache)
- Go 1.27.3 to build `sil` (a single static binary)
- [uv](https://docs.astral.sh/uv/) for the contract tests

## Quick start

```bash
make build                         # bin/sil, a static binary
bin/sil up dev                     # builds examples/rev33.yaml (first build is slow, later ones are cached); --seed N fixes the tach noise
bin/sil status dev                 # JSON: phase, api, ports (rpm, tach_rpm, airflow_m3h, power_w), env, buttons, leds, firmware, sim
bin/sil set temperature=27 humidity=60 -i dev   # inputs; also port2.fan=noctua-nf-a12x25-pwm
bin/sil press usr1 -i dev          # 200 ms press; --long holds 1500 ms, --down / --up set the level
bin/sil press usr1 --down --max-hold 10s -i dev # held; the simulator releases it by itself after 10 s of sim time
bin/sil watch --kind duty,rpm,tach,load --count 5 -i dev  # NDJSON: one snapshot, then one line per change
bin/sil history --window 60s -i dev # the last 60 s of duty, RPM and tach per port, one sample every 100 ms
bin/sil logs --source all --tail 50 -i dev      # firmware and simulator logs, colour removed, key redacted
bin/sil fans -i dev                # the fan library (JSON, provenance summary on stderr) and what is plugged into each port
bin/sil sim restart dev            # fresh simulator, the firmware keeps running and resyncs
bin/sil fw restart dev             # restart the firmware process with the same program and prefs
bin/sil down dev
```

`-i NAME` (or `$SIL_INSTANCE`) selects the instance of the verbs that take
further arguments; with a single live instance it can be omitted. Instance names
are `a-z`, `0-9` and `-`. Several instances run side by side, each with its own
run directory, API port, MAC and key. Exit codes: 0 ok, 1 the thing under test
failed or the request was refused, 2 the bench itself failed.

Four additions exist for the web page and are available to every client:

- `sil history [--window D] [-i NAME]` prints the plot history as one JSON value
  (`GET /api/v1/history?window_s=W`, `0 < W <= 300`): the simulator keeps the
  last 5 minutes of `sample` events, one per 100 ms of sim time with a duty, an
  RPM and a `tach` value per port (null while the firmware is not on the sim-bus;
  `tach` is also null in a port's first second). The first sample after a
  simulator restart carries `"gap": true`.
- `sample` is an opt-in `sil watch` kind (`sil watch --kind sample`): ten events
  a second, so a default watch never carries it.
- `sim.behind_real_time` in `sil status` is true while the simulator handles its
  ticks 50 ms or more late; `sil watch` shows the changes as `sim` events with
  the value `behind` or `in_sync` (back in sync after 2 s of sim time without a
  late tick).
- `sil press BUTTON --down --max-hold D` (`1ms` to `60s`) releases the button by
  itself after D of sim time with a `button` event `{"v": false, "reason":
  "max_hold"}`, so a client that goes away cannot leave a button held.
- When the simulator stops with a button held (`sil sim restart`, `sil down` or
  an engine failure), the stream first gets the release `{"v": false,
  "reason": "engine_stopped"}` and `sil status` shows the button released. After
  a simulator restart the firmware sees the release when it resyncs with the
  new simulator; after `sil down` or an engine failure the whole instance stops,
  firmware included, so there is no later resync.

A `sim` event with the value `restarted` means the simulator state was rebuilt.
Values set during the restart gap (`sil set`) seed the new simulator but arrive
in no event, so a client re-reads the state after `restarted` (`sil status`, or
the snapshot of a new `sil watch`; the page does this by itself).

## Web UI

Every running instance serves a live page. `sil up` prints the address
(`web UI: http://<lan-ip>:<port>/`) and `sil status` carries it as `web.url`;
open it in a browser on this machine, on another machine of the LAN or on a
phone. The page shows the four fan ports (RPM, duty and a rolling scope with the
last minute, which also draws the tach trace as a stepped dimmer line), the TACH
RPM, AIRFLOW (m3/h) and POWER (W) readouts of every port (`—` when the value is
null, for example AIRFLOW and POWER of a fan without datasheet values), the five
status LEDs, sim time, time factor, the firmware link and whether the simulator
is behind real time. It also drives the bench: choose the
fan of a port, hold the USR1..USR3 caps (a short hold is a click, about 1.5 s is
the long press), and set temperature and humidity. It is a pure client of the
same HTTP/WebSocket API the CLI uses (`sil status`, `sil watch`, `sil history`,
`sil fans`, `sil set`, `sil press`); every value it shows and every action it
takes can be reproduced with `sil`. If the connection is lost, the header reads
`DISCONNECTED, RETRYING`, the values dim, and the page reconnects by itself
(also across `sil sim restart` and `sil down` + `sil up` of the same instance);
no reload is needed. It needs no internet: all assets are inside the `sil`
binary, there is no CDN and no font download.

**The page and the HTTP API are unauthenticated.** By default they listen on all
interfaces (`--listen 0.0.0.0`), so anyone who can reach the address can watch
and drive the bench. This is a decision for a trusted LAN (Phase 3 D-08). `sil up`
prints the same notice. What protects you without a login: a Host allowlist
(IP addresses, `localhost` and this machine's name), cross-origin checks on the
WebSocket and on every state-changing request (a page you visit cannot drive the
bench), limits on connections and streams, `api.key` shown as `<redacted>` on
the network listener, and `down`, `sim restart`, `fw restart` and `sil logs`
refused there.

| Flag of `sil up` | Effect |
|------------------|--------|
| `--listen 127.0.0.1` | keep the page and API on this machine (any other IP picks that interface) |
| `--allow-host NAME` | also accept requests addressed to a DNS name, repeatable (for a reverse proxy or a local DNS entry) |
| `--web-port N` | web port; it is sticky per instance (first free port from 8054, stored next to the API port), so a bookmark or phone shortcut keeps working across `sil down` + `sil up`; a taken port fails with exit 2 instead of moving |
| `--ui-dir DIR` | serve the page from a directory instead of the binary (UI development, no Go rebuild) |

Machine-only operations stay on the private Unix socket: the firmware key
(`api.key`, read it from `sil status` on this machine), `sil down`,
`sil sim restart`, `sil fw restart` and `sil logs`. On shared networks and on CI
runners use `--listen 127.0.0.1` or firewall the web port, like the API port.

## The Rev 3.3 example

`examples/rev33.yaml` (the default of `sil up`) mirrors the product's IO surface
with sim components: four fans on `output` platform `sim_bus` (PWM duty) with
RPM `sensor`s, temperature and humidity (`sensor` platform `sim_bus`), three
`binary_sensor` buttons and an addressable `light` strip of five LEDs with
`partition` lights for the segments. Home Assistant sees 13 entities (Fan 1..4,
Fan 1..4 Speed, Temperature, Humidity, Button USR1..USR3); the LEDs are internal
and visible in `sil status` and `sil watch`. The minimal four-fan config stays
available as `--config examples/fan-skeleton.yaml`.

The example carries a thin, product-like behaviour so the bench can be driven end
to end (it is not the real product code):

| Trigger | Behaviour |
|---------|-----------|
| boot | board LED pulses blue until a real API client connects, then static green (the readiness probe of `sil` itself does not count) |
| a fan turns (RPM above 0) | its LED segment is green, off when it stops |
| USR1 press | all fans +10 % |
| USR3 press | all fans -10 % (0 turns a fan off) |
| USR2 long press (`sil press usr2 --long`) | all fans 100 % |

Inputs: temperature -40..125 degrees Celsius and humidity 0..100 %RH (HDC1080
bounds, an assumption).

## Using the components in your firmware

The simulated IO lives in one ESPHome external component, `sim_bus`, with the
platforms `output`, `sensor`, `binary_sensor` and `light`. The example uses it
from the checkout:

```yaml
external_components:
  - source:
      type: local
      path: ../components
    components: [sim_bus]

sim_bus:
  id: bus
```

A product repo uses the same block pointing at a tagged release once one exists
(there is no tag yet; until then use the local form against a checkout):

```yaml
external_components:
  - source: github://zeroflow/esphome-sil@vX.Y
    components: [sim_bus]
```

`sil up` lints the YAML first and names components that cannot run on the host
platform, with a replacement hint: `ledc` -> `output` platform `sim_bus`,
`pulse_counter` -> `sensor` platform `sim_bus`, `esp32_rmt_led_strip` -> `light`
platform `sim_bus` with `partition` lights, `i2c` -> `sensor` platform `sim_bus`
with `mode: latest` for temperature/humidity. The firmware must keep
`esphome.build_flags: [-static]` and `api: encryption:`; `sil` injects the name,
MAC, port (substitutions `sil_name`, `sil_mac`, `sil_port`) and the key (env
`SIL_API_KEY`).

## Contract tests

`tests/` holds pytest suites that drive real bench instances through the
`sil` CLI and `aioesphomeapi`: a closed-loop contract test (the Rev 3.3 chain
from Home Assistant style fan commands to RPM, buttons, LEDs and inputs), a
smoke test that the entities are visible and commandable, and a tach test
(`test_tach_steps.py`) that reads `Fan 3 Speed` through the native API, like Home
Assistant, and checks that the firmware-visible value moves in the fan's 30 rpm
pulse steps. That is the one place where the plant side is read through
`aioesphomeapi` rather than `sil`: the firmware-visible value exists only there.
The bench uses one session fan library: the pinned v0.1.0 fixtures
(`testdata/fans-v0.1.0`, so the exact v0.1.0 numbers stay testable) plus
`testdata/fans-v2/s7-steady.toml`; a `SIL_FAN_DIR` of your own never leaks in.

```bash
make lock-check       # the Python dependencies must match the product HIL lock (tests/uv.lock vs LOCK_REF)
make test-contract    # builds sil, runs lock-check, then pytest (needs docker, the pinned image and uv)
```

`make test-contract` depends on `make lock-check`, so dependencies are never
installed before the hash comparison with `../wifi-fancontroller/hil/uv.lock`
(override with `LOCK_REF=`). The tests use the reserved instances `ct-main` and
`ct-second`; do not use these names yourself. Their state lives in
`~/.cache/sil-contract/state` (override with `SIL_CONTRACT_STATE`). A warm run
takes about half a minute.

The Go side has its own suites: `make check` (format, vet, unit tests, the
sim-bus C++ codec test) and `make e2e` (full runs against the pinned image),
plus `make test-cpp-image` (the codec test with the image's compiler) and
`make mod-verify`. The page is tested with headless Chrome (`make test-ui`,
needs `google-chrome` or `SIL_CHROME`; the e2e acceptance of the page, `TestWebAcceptance`,
runs in `make e2e`).

## Fan library

`sil fans` lists the plant models in `fans/*.toml`: `arctic-p12-pro-pst-ln`
(default, the ARCTIC P12 Pro PST LN fitted from bench recordings; see
`analyze/calibration/arctic-p12-pro-pst-ln/ROUNDS.md`) and `noctua-nf-a12x25-pwm`. `sil up --fan ID` plugs one into all four
ports, `sil set portN.fan=ID` changes a single port at runtime. `SIL_FAN_DIR`
points at a directory of your own fan files instead of the embedded library.

**Schema 2.** The shipped fans are schema 2 files (`schema = 2`) with the tables
`[stop]`, `[start]`, `[dynamics]`, `[curve.up]`, an optional `[curve.down]`, an
optional `[tach]` and `[datasheet]`, an optional `[measured]`, `[sources]` and
`[provenance]`; `fans/noctua-nf-a12x25-pwm.toml` is a commented example and
`fans/arctic-p12-pro-pst-ln.toml` a fitted one. `[dynamics]` may add `tau2_s`, a
second lag in series for a running fan (absent: one lag).

```toml
schema = 2
name = "My fan"
[sources]
vendor_page = "https://example.com/my-fan"      # plain text; sil never fetches it
[stop]
duty = 0.05                                     # below this duty a spinning fan stops (0 = never stops)
[start]
duty = 0.10                                     # a stopped fan needs at least this duty ...
delay_s = 0.4                                   # ... for this long before it spins
[dynamics]
tau_up_s = 1.0
tau_down_s = 2.5
coast_tau_s = 6.0                               # unpowered coast-down after a stop
[curve.up]
duty = [0.05, 0.50, 1.00]
rpm = [200, 900, 1800]
[tach]
ppr = 2
noise_rpm = 20.0
[provenance]
"stop.duty" = "datasheet:vendor_page"
"start.duty" = "assumed"
# ... one entry for every value above
```

- All keys of the tables you use are required, `coast_tau_s` included; there are
  no defaults. Curves are strictly increasing in duty and non-decreasing in rpm,
  2 to 64 points. `stop.duty = 0` with a curve point at duty 0 means the fan
  never stops.
- Every value has a provenance entry `kind` or `kind:source_id` under
  `[provenance]`. The kinds are `assumed`, `datasheet`, `measured` and
  `unobservable`. A curve table counts as one value. Sources are named ids in
  `[sources]` with plain text; `sil` never fetches them.
- What counts as `datasheet`: a value a vendor page states; a value derived
  arithmetically from such figures, with the derivation in a comment (the
  Arctic's 1.2 W is 0.1 A x 12 V); or a value from an official vendor datasheet
  PDF wherever it is hosted, with its URL in `[sources]`. Anything else is
  `assumed` until measured.
- `[measured]` identifies a measurement record: `date`, `board`, `esphome` and
  `recording_sha256` take no provenance entry; `measured.tolerance` is a value
  and needs one.
- `[tach]` makes the fan report pulses, not an ideal rpm: `ppr` pulses per
  revolution, and `noise_rpm`, the standard deviation in rpm of the noise in one
  1 s tach reading (the shipped fans use 20, two thirds of the 30 rpm step). The
  noise goes on the tach only; status `rpm` stays the noise-free shaft speed.
  Without `[tach]` the fan has an ideal tach.
- `[datasheet]` (`airflow_m3h`, `power_w`, `ref_rpm`) gives the airflow and power
  at `ref_rpm`; the simulator scales them with the fan laws (airflow with rpm,
  power with rpm cubed).
- Loading is strict: an unknown key is rejected with `file:line:col`, a missing
  key is named, a violated rule names its value.
- Flat schema 1 files (the v0.1.0 format) still load and behave exactly as
  before. `testdata/fans-v0.1.0` holds the v0.1.0 files byte for byte; the exact
  tests pin them through `SIL_FAN_DIR`.
- Which shipped values are assumed: everything except a few vendor figures. The
  start duty and delay, the time constants, the curves (the up curve's end points come
  from the vendor page or datasheet, so `curve.up` is `assumed:<source>`), the
  down curve, the tach `ppr` and `noise_rpm` are `assumed`; only the Arctic's
  stop duty and the `[datasheet]` airflow, power and reference rpm of both fans
  carry `datasheet`. The Noctua file stays assumed until v0.3. Phase 8 measures
  the Arctic against hardware; until then do not rely on absolute numbers.

**What the tools show.** `sil fans` prints JSON (per fan: `schema`, the
provenance counts, the per-value provenance map) and, on stderr, a summary per
fan; `--verbose` lists every value with its provenance and source. In
`sil status` every port carries:

| Field | Meaning |
|-------|---------|
| `rpm` | the shaft speed, noise free |
| `tach_rpm` | the 1 s gate reading of the tach: for a fan with `[tach]` the pulse count of the last second times 30 (at ppr 2), which is what the firmware's tach path reads; for an ideal tach the 1 s mean of the shaft. `null` only in a port's first second after sim start, sim restart or a fan swap |
| `airflow_m3h`, `power_w` | the fan laws on `rpm` from the fan's `[datasheet]`; `null` when the fan has no datasheet, never 0 |

`sil watch` has the event kinds `tach` and `load` (airflow and power) next to
`duty`, `rpm`, `state` and `fan`, and history samples carry `tach`. The page
shows the tach trace and the TACH RPM, AIRFLOW and POWER readouts, with `—` when
one of those has no value. `sil up --seed N` sets the seed of the tach noise
(default: a fixed seed, so runs repeat); `sil status` shows it as `sim.seed`.

## Fault injection

A simulated fan can break the ways real fans break. Faults act on the plant
model only, so the real firmware sees them through its own tach path and its own
fan logic, exactly as it would see a sick fan. Nothing in the firmware changes.

```
sil fault set PORT KIND [key=value ...]    switch a fault on (or change its parameters)
sil fault clear [PORT [KIND]]              switch one fault, a port's faults or every fault off
sil fault list                             the catalog of kinds and the active faults of every port
```

`PORT` is 1 to 4. An omitted parameter takes its default; `sil fault set --help`
lists every kind with its parameters. The same operations are in the HTTP API on
the web listener (LAN rows, like `sil set`): `GET /api/v1/faults` (the catalog
and the active faults per port), `POST /api/v1/faults/set` (body `{"port": 1,
"kind": "degraded", "params": {"max_rpm": 0.5}}`) and `POST /api/v1/faults/clear`
(body `{"port": 1, "kind": "stuck"}`; `port` and `kind` are optional, an empty
body clears everything). `set` and `clear` answer one entry per port, with the
port's resulting `faults` (kind and complete params, in activation order) and
`changed`, what this call did (`kind` and `action` `set`, `update`, `clear` or
`replaced`; `[]` when nothing changed). Refused input exits 1 with a registered
code: `unknown_fault`, `unknown_key`, `value_out_of_range`, `invalid_argument`
(bad port) or `fault_history_full`.

| Kind | Group | Parameters (default, min..max) | Effect |
|------|-------|--------------------------------|--------|
| `stuck` | mech | none | The rotor is blocked: rpm drops to 0 at once at any duty and stays there; airflow is 0 and power is the datasheet `power_w` (the locked rotor), `null` without a datasheet. |
| `frozen` | mech | none | The shaft holds the rpm it had when the fault was set and ignores the duty; the tach keeps measuring that rpm. |
| `no_start` | mech | none | A standing fan never starts; it takes effect from the next standstill, a running fan keeps running. |
| `late_start` | mech | `start_duty` (0.15, 0..0.9), `delay_s` (3, 0..30) | The fan's start duty is raised by `start_duty` and its start delay by `delay_s` seconds; it takes effect from the next standstill. |
| `degraded` | mech | `max_rpm` (0.7, 0.1..1), `tau` (2, 1..10) | A worn fan: the curve rpm are scaled by `max_rpm` and the time constants multiplied by `tau`; airflow and power follow the lower rpm. |
| `tach_dead` | tach | none | The tach wire is dead: the firmware reads 0 rpm while the shaft keeps spinning; status `rpm`, `airflow_m3h` and `power_w` are untouched. |
| `wrong_ppr` | tach | `ppr` (4, 1..16, whole) | The tach path counts `ppr` pulses per revolution instead of the fan's own, so the firmware reading scales by `ppr` / the fan's ppr (twice the speed at `ppr=4` on a 2 ppr fan). |
| `intermittent` | tach | `loss` (0.3, 0.01..0.95) | A bad connector: each tach pulse is lost with probability `loss`, so the reading drops to about `1 - loss` of the shaft speed. On a fan without a pulse tach (an ideal tach) the readings jitter downward per 1 s gate instead. Both are reproducible under the run seed (`sil up --seed`). |
| `unplugged` | plug | none | The fan is unplugged: rpm, airflow and power are 0 and the tach reads 0. Clearing it is a replug: the fan starts again from rest at the current duty, with its other faults still applied. |

Rules:

- **One fault per group.** A port can have at most one `mech`, one `tach` and one
  `plug` fault at a time; faults of different groups combine (a degraded fan with
  a dead tach). Setting a second fault of a group replaces the first (`changed`
  shows the old one as `replaced`).
- **Update in place.** Setting a kind that is already active with other
  parameters changes its parameters (`update`) without clearing it. Parameters
  you omit go back to their defaults. Setting the same thing again changes nothing.
- **Clearing what is not active succeeds** and changes nothing, so a teardown
  script can always run `sil fault clear`.
- **Values are exact.** Parameters apply as written, without rounding; a value
  outside its range is refused and nothing is applied.

Lifecycle (nothing stale is ever left behind):

| Event | Faults |
|-------|--------|
| `sil fw restart` | kept; the reconnecting firmware sees the faulted value at once |
| `sil sim restart`, `sil down` | cleared, each with a `fault` event with reason `engine_stopped`; the next `sil up` starts healthy |
| `sil set portN.fan=ID` | that port's faults are cleared with reason `fan_swap`, before the `fan` event; a replug of the same fan counts too |

Observing faults: `sil status` carries `faults` on every port (`[]` when
healthy), and every change is a `fault` event in `sil watch` (`--kind fault`):
`{"k": "fault", "t": ..., "seq": ..., "port": 1, "id": "stuck", "group": "mech",
"action": "set", "v": {}}` where `v` is the fault's params, `action` is `set`,
`update` or `clear`, and a clear the system made carries `reason` `replaced`,
`fan_swap` or `engine_stopped` (a clear you asked for has none). `sil history`
and `GET /api/v1/history` also carry `faults` (the fault events inside the
window), `faults_at_start` (the faults active when the window starts, as their
last set or update event) and `faults_from` (the window start in microseconds of
sim time; it is always the window start). Fault events are kept for 300 s of sim
time, the longest window the API serves, and older ones are folded into the state
a window starts from, so both lists are exact for every window. As a safety
valve, a `set` or `update` is refused with `fault_history_full` (nothing applied)
while 32768 fault events of the last 300 s are kept; clears always work, and the
refusal ends as sim time passes.

On the page every port panel has a bank of fault keys, one bezel group per fault
group (MECH, TACH, PLUG) and one key per kind, built from `GET /api/v1/faults`.
Pressing an unlit key sets the fault with its default parameters; the key lights
when the simulator reports it. Pressing a lit key opens its side menu with the
parameters (with their ranges), APPLY PARAMS and CLEAR FAULT. Each port's scope
marks when a fault was active: a translucent wash and a lane per group while it
is, and a flag at every set, update and clear. The marks come from the same
events and history as the CLI, so they are the same after a reload; a fault that
was active across `sil sim restart` shows an interval closed at its
`engine_stopped` clear, before the restart gap. The page uses the same rows as
the CLI and keeps no fault logic of its own.

## Analysing a fan offline (sil fan-analyze)

`sil fan-analyze` turns a measurement of a fan into a fan file and judges a fan
file against a measurement, with no running simulator and no firmware. The
chain exists to prove the acceptance mechanism on synthetic fans before any bench
time is spent: the same verbs take a recording from a real board, which `run`
measures. Every verb prints one JSON result on stdout and its progress on stderr,
like the other `sil` commands.

```
sil fan-analyze run --device <board-ip>:6053 --out REC.ndjson [--port 1] [--plan default|holdout|FILE] [--base FAN.toml] [--key-file KEYFILE]
sil fan-analyze simulate FAN.toml --seed N --out REC.ndjson [--plan default|holdout|FILE] [--sample-ms 100]
sil fan-analyze fit REC.ndjson --out FIT.toml [--base FAN.toml] [--tau2] [--force-library]
sil fan-analyze verify FIT.toml REC.ndjson [--tolerance FILE]
sil fan-analyze report FIT.toml --fit REC.ndjson [--holdout REC.ndjson] [--base FAN.toml] [--tolerance FILE] --out report.html
```

A worked example on the synthetic plain P12 (`testdata/fans-synthetic`, the
library default until the P12 Pro): measure it with the default plan, fit
that recording, measure it again with the hold-out plan and another seed, judge
the fitted file on the hold-out recording and write the report.

```sh
sil fan-analyze simulate testdata/fans-synthetic/arctic-p12-pwm-pst.toml --seed 21 --out rec.ndjson
sil fan-analyze fit rec.ndjson --base testdata/fans-synthetic/arctic-p12-pwm-pst.toml --out fit.toml
sil fan-analyze simulate testdata/fans-synthetic/arctic-p12-pwm-pst.toml --seed 122 --plan holdout --out holdout.ndjson
sil fan-analyze verify fit.toml holdout.ndjson
sil fan-analyze report fit.toml --fit rec.ndjson --holdout holdout.ndjson --base testdata/fans-synthetic/arctic-p12-pwm-pst.toml --out report.html
```

**run** measures a fan on a real board that runs the measuring firmware
(`analyze/firmware`, Phase 7) and writes the same recording `simulate` writes. It
dials the board over the encrypted native API with the key from `--key-file` or
`SIL_BENCH_KEY` (`--key` works but shows the key in the process list), holds every
port at 100 % and refuses a fan that does not read right there (the preflight,
against `--base`), drives the plan on the board's own clock, and writes `--out`
only for a complete recording that passes the gap rule; anything else is kept as
`OUT.invalid` and never read as a measurement. Ctrl-C and every error leave all
fans at 100 %. The flags, the preflight and gap rules, the bench rules (one fan,
no other API client) and an opt-in end-to-end check against a simulated board
(`make e2e-meter-recovery`) are in [analyze/README.md](analyze/README.md),
section "Measuring a fan". A recording of a real fan fits and verifies like a
simulated one, but the built-in tolerance is provisional: a failing verdict on a
real fan is a finding, not a bug, and a fitted file is never promoted into
`fans/` by the tool.

**simulate** measures a fan file on a simulated board (the same plant, tach and
noise as `sil up`) and writes a recording. The seed fixes the tach noise: the same
fan, seed and plan write the same bytes. `--plan default` (1245 s, for fitting)
and `--plan holdout` (1135 s, other duties, other steps, for verify) are built
in; `--plan FILE` reads a plan of your own, a TOML file with a `name` and a list
of `[[segment]]` tables with `role`, `duty`, `dwell_s` and, for `repeat`
segments, `group`. `--sample-ms` is the sample period (a multiple of 10 from 10
to 10000, default 100).

**The recording** is versioned NDJSON (`rec_schema` 1): a `hdr` line (board,
port, sample period, seed, the plan), one `cmd` line per plan segment and one `s`
line per sample, each with its device time `t_us` in microseconds, a sequence
number `seq` and the cumulative tach pulse count `n`. A recording is read the same
way whether a simulator or a board wrote it. A file that breaks
the format is `recording_invalid`; a `cmd` line whose
duty differs from its plan segment's by more than 0.005 is `recording_invalid`
too (the file would be judged against a plan it did not run). The format version
only changes together with a reader for the old one.

**fit** reads a default-plan recording and writes a schema 2 fan file: the two
curves (with the low ends filled from the ramps), the start and stop duty, the
start delay, the three time constants and the tach noise, each marked `measured`
in `[provenance]` with the recording's sha256 in `[measured]`. What a recording
cannot tell is never invented: `--base FAN.toml` copies the tach `ppr` and the
datasheet values with their provenance, and a value the
recording does not pin down (a start delay on a fan that never stops, a stop duty
the plan never crosses, a coast constant it never lets coast) is written as the
base value, marked `unobservable`, and listed with its reason in the result and
on stderr. Without `--base` the file has no `[datasheet]` and assumes `ppr` 2.
`fit` refuses to write into `fans/` or the active `SIL_FAN_DIR`
(`library_write_refused`, unless `--force-library`): a fitted file enters the
library only by a reviewed change after its report, never by the tool.
`simulate`, `fit` and `report` also refuse an `--out` that is one of their own
inputs (`input_write_refused`, exit 1, even with `--force-library`; the same file
through a symlink, a hard link or another spelling of the path counts): a
recording, fan, plan, base or tolerance file is never overwritten, and the
refusal comes before anything is read or written.

**verify** replays the recording's own duty commands through the plant of the
fan file (no noise) and compares the replay with the measured tach counts over
the same windows. The verdict lists one metric per test, each with its value,
limit and pass flag; every metric's limit is `max(floor, k x repeatability)`
where the repeatability is the pass-to-pass spread of the recording's own
three-pass repeat block, so a noisier recording or fan is judged on its own noise:

| Family | What it scores |
|--------|----------------|
| `steady_up_DUTY`, `steady_down_DUTY` | the 5 s tail rate of every sweep dwell: every sweep point is scored. A point within 0.03 of the fan file's own start duty (sweep up) or stop duty (sweep down) is marked `near_threshold` and has a relaxed limit, because one ramp step of threshold error moves the fan between running and stopped there |
| `steady_bias_up`, `steady_bias_down` | the mean signed relative error per direction over the points that are not near a threshold |
| `t90_step_*` | the 90 % rise or fall time of every step of at least 500 rpm |
| `start_latency` | how far the time from the start command to the first 3 pulses of a start from rest differs between recording and replay; its limit is `floor_s` alone (the repeat block holds no start from rest, so `start_latency.k` must be 0) |
| `start_duty`, `stop_duty` | the start and stop duty detected on the ramps, the fan file against the recording, compared directly: the limit is two ramp steps (0.02), the fit resolves them to one step and the detection can add one more |
| `start_duty_rms`, `stop_duty_rms`, `rms_windowed` | the windowed rms error over the up ramp, over the down ramp and over the whole trace |

A metric that cannot be computed (a never-stops fan has no start duty to detect)
is listed in `skipped` with its reason, never left out silently. A recording with
no segment `verify` can score at all (nothing to compare) is `recording_invalid`
(exit 2), not a passing empty verdict. `verify` exits 0
when everything passes and 1 with code `tolerance_exceeded` otherwise; either way
the verdict is on stdout. `holdout` in the verdict is `false` when the fan file
was fitted from the very recording being judged: such a check is in-sample and
proves little. The built-in tolerance is provisional (`"provisional": true`),
calibrated on synthetic fans at 20 seeds, not on real ones; Phase 8 freezes a
file before the hold-out run on a real fan. `--tolerance FILE` judges against a
pre-registered tolerance file (TOML, `schema = 1`, every key required; the
verdict names the file and its sha256). A tolerance file must set
`start_latency.k = 0`: that metric's limit is its floor alone.

**report** writes one `report.html`: the inputs with their sha256, the measured
trace against the model for sweep up, sweep down, steps and start/stop with a
residual strip under each, the parameter table with provenance, the base-versus-fitted
table, the list of unobservable values with reasons, any warning (for instance
a `ppr` that looks wrong) and the verdict. The page needs no network, loads no
script or font from elsewhere and holds no host name, path or date, so two runs
on the same inputs write the same bytes. `report` exits 0 whatever the verdict;
without `--holdout` the report says there is no verdict.

Exit codes:

| Exit | Meaning | Codes |
|------|---------|-------|
| 0 | done, the verdict (if any) passed | |
| 1 | the verdict failed, or the input is something you can fix | `tolerance_exceeded`, `invalid_argument`, `fan_toml_invalid`, `plan_invalid`, `tolerance_invalid`, `library_write_refused`, `input_write_refused` |
| 2 | a file could not be read or written | `recording_invalid`, `recording_unreadable`, `output_write_failed` |

## Home Assistant

The firmware of every instance is a normal ESPHome device with the native API
(encrypted, a stable per-instance key). You can add a running instance to your
own Home Assistant, on this machine or on any machine of the LAN.

1. `bin/sil up ha-a`. The JSON result and `sil status ha-a` carry an `api`
   object: `lan_host` (the IPv4 address of the interface that holds the default
   route, `null` when this host has none), `port` and `key`. `sil up` also
   prints the same hint on stderr.
2. In Home Assistant: Settings -> Devices & Services -> Add Integration ->
   ESPHome. Enter `host` = `lan_host`, `port` = `api.port`, and the encryption
   key `api.key` when asked. There is no mDNS on the host platform, so the
   device is not discovered automatically. When `lan_host` is `null` read the
   address of this machine yourself.
3. The device `SiL ha-a` appears with 13 entities: Fan 1..4, Fan 1..4 Speed,
   Temperature, Humidity and Button USR1..USR3. The status LEDs are internal to
   the firmware and show up in `sil status` (`leds`), not in Home Assistant.

What stays the same: the MAC address, device name, API key and API port of an
instance are stored under `$XDG_STATE_HOME/sil/<name>` (default
`~/.local/state/sil/<name>`). `sil down ha-a && sil up ha-a` therefore keeps the
same Home Assistant device, with no duplicate; Home Assistant reconnects by
itself. A second instance (`sil up ha-b`) has its own identity and shows up as a
separate device.

Remove a device: delete it on its Home Assistant device page (Delete). To start
over with a fresh identity, run `sil down NAME`, delete
`$XDG_STATE_HOME/sil/NAME` and delete the device in Home Assistant first, then
`sil up NAME` again.

**Security note.** The firmware's native API listens on `0.0.0.0:<port>`, so it
is reachable from the LAN. Every connection needs the instance key (Noise
encryption is mandatory and checked at build time), and `sil status` is only
served over a private (`0600`) Unix socket. On shared networks and on CI runners
firewall the API port anyway.

## License

GPL-3.0, same as the WiFi Fan Controller.
