# analyze: the measuring firmware and the bench

This directory holds the firmware that turns one Rev 4.0 board (ESP32-C6, B-sample) into a fan
measuring instrument, and the notes to build, flash and run it. The firmware drives four fan ports
through the stock `ledc` outputs, counts the four tach inputs with four PCNT units, stamps every
sample with the device clock and sends everything over the ESPHome native API (Noise only). Every
port goes to 0 % on boot, whenever the host disconnects and when a plan runs out; the host's stop command
`X` holds 100 %. The host side is `sil fan-analyze run`.

```
analyze/firmware/
  components/fan_meter/   the instrument (ESPHome external component) and its portable core
  meter-common.yaml       platform-neutral part: API settings, disconnect fail-safe, entities
  meter-c6.yaml           the board build: pins, ledc, stock cross-check, the fan_meter block
  meter-host.yaml         the host twin for `sil up --config` (07-10): sim_bus instead of pins
  secrets.example.yaml    the four secret keys with placeholder values
  build.sh                the build, through the pinned ESPHome image
  build/                  output firmware (ignored by git)
```

## What was decided for this firmware

- **Pin table** (choice `pins:rev40a-b-sample`, D-06 amendment in `07-CONTEXT.md`): the B-sample
  file `hardware-rev-4.0a.yaml` of the product repo, not the C-sample file `hardware-rev-4.0-base.yaml`.
  `ledc` at 25 kHz on GPIO1/0/7/6 for fans 1..4, not inverted; tach on GPIO18/14/20/19. No silkscreen
  revision was given; spike S0 proves the table on the board.
- **Stock cross-check** (choice `xcheck:one-port1`): one stock `pulse_counter` channel, `Stock Fan 1 Speed`,
  on port 1's tach pin (GPIO interrupt counting, no PCNT unit). A run on ports 2..4 has no cross-check
  until `meter-c6.yaml` gets more stock channels and the board is reflashed.
- **Ramps** (D-13 amendment): the firmware knows step-to-X and hold only. A ramp is walked by the host as
  1 % stairs, each stair a device-timed step. There is no ramp command on the device.

## Build

```sh
make analyze-firmware                 # needs analyze/firmware/secrets.yaml (see Secrets)
ANALYZE_SECRETS=example make analyze-firmware   # placeholders instead, for a build check
```

The build runs the pinned ESPHome image (`ghcr.io/esphome/esphome:2026.10.1`, by tag and digest, never
pulled by the script) and writes `analyze/firmware/build/firmware.factory.bin` (first flash over USB)
and `analyze/firmware/build/firmware.ota.bin` (OTA). It prints their sizes and sha256.

**One-time fetch.** The first build with an empty cache downloads the ESP-IDF toolchain through
ESPHome's own downloader. This is the one documented exception to the "no network" rule of this
project: it needs network, about 3.2 GB of cache (2.9 GB toolchain, 0.3 GB build tree) and about 6 minutes
(365 s measured). The script says so before it
starts. Every later build runs with `--network none`; a vendor outage cannot stop a rebuild
(a rebuild after a YAML change took 5 s). The firmware is about 0.95 MB (factory image) of the 1.8 MB
application partition, 48 % flash and 32 % RAM.

**Cache.** `${SIL_ANALYZE_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/sil/analyze-firmware}` holds the toolchain
(`cache/`), the build trees (`build/`) and the staged sources (`src/`). The build only reads this
repository: sources are copied into `src/`, and the only repository path written is
`analyze/firmware/build/`. Two builds at the same time wait for each other on a lock in the cache
directory; the second then builds offline.

**Recovery.** If the first build was interrupted, the cache exists but is incomplete and the next
build, which is offline, fails. Delete the cache directory named above and build again (that is the
one-time fetch again). The script never goes online by itself once the toolchain directory exists.

`make analyze-firmware-offline-check` rebuilds with `--network none` after a change of the staged YAML (the
MEAS-04 proof; it refuses, naming the missing cache, when no toolchain is cached, and never fetches).

`analyze/firmware/build.sh --config` prints ESPHome's merged and validated configuration of
`meter-c6.yaml` (always with the example secrets, always offline).

Flashing is manual and is never a make target (D-03); the build is not part of `make check`,
`examples/` or `sil up`.

## Secrets

```sh
cp analyze/firmware/secrets.example.yaml analyze/firmware/secrets.yaml   # gitignored
openssl rand -base64 32                                                  # one api_key per board
```

Fill `wifi_ssid`, `wifi_password`, `api_key` (the Noise key, `<base64 key>`) and `ota_password` in
`secrets.yaml`. Each board gets its own key. Never commit a real SSID, password, key, OTA password or
board address; the example file holds placeholders only.

## First flash over USB

Connect the board with USB-C. Either open `https://web.esphome.io` in a browser and choose
`analyze/firmware/build/firmware.factory.bin`, or flash with esptool from the pinned image:

```sh
docker run --rm --pull=never --device <serial-port> --group-add "$(stat -c %g <serial-port>)" \
  -v "$PWD/analyze/firmware/build:/fw:ro" --entrypoint esptool \
  ghcr.io/esphome/esphome:2026.10.1@sha256:eab8cd6b4f51077c3883af4cedc058280ddc34a94f3b2ffee23e9d2cd5f1db64 \
  --chip esp32c6 --port <serial-port> write-flash 0x0 /fw/firmware.factory.bin
```

`<serial-port>` is the board's serial device, for example `/dev/ttyACM0`. A board that already runs
an ESPHome firmware without an OTA password can also take the first flash over OTA (below); USB stays
the fallback.

## OTA afterwards

`firmware.ota.bin` goes to the board over the network with `esphome upload` from the same pinned
image. It reads `meter-c6.yaml` and your `secrets.yaml` for the OTA password, so run it from the
firmware directory:

```sh
docker run --rm --pull=never --user "$(id -u):$(id -g)" \
  -e HOME=/cache/home -e ESPHOME_DATA_DIR=/build/data -e ESPHOME_NOGITIGNORE=1 \
  -v "$PWD/analyze/firmware:/config:ro" -w /config \
  -v "${SIL_ANALYZE_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/sil/analyze-firmware}/build:/build" \
  -v "${SIL_ANALYZE_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/sil/analyze-firmware}/cache:/cache" \
  ghcr.io/esphome/esphome:2026.10.1@sha256:eab8cd6b4f51077c3883af4cedc058280ddc34a94f3b2ffee23e9d2cd5f1db64 \
  upload meter-c6.yaml --device <board-ip> --file /config/build/firmware.ota.bin
```

Example address form: `192.0.2.10`. The OTA port is 3232, the native API port 6053.

## Bench environment file

The board's address and key never go into a command line default or a committed file. Put them in
`${XDG_CONFIG_HOME:-$HOME/.config}/sil/bench.env`, outside the repository, mode 0600:

```sh
mkdir -p "${XDG_CONFIG_HOME:-$HOME/.config}/sil"
install -m 600 /dev/null "${XDG_CONFIG_HOME:-$HOME/.config}/sil/bench.env"
```

```sh
SIL_BENCH_DEVICE=<board-ip>:6053
SIL_BENCH_KEY=<base64 key>
```

`SIL_BENCH_DEVICE` is the board's `HOST:PORT` (D-04) and `SIL_BENCH_KEY` is the `api_key` of that board
from its `secrets.yaml`. Bench-gated tests skip when `SIL_BENCH_DEVICE` is unset.

## Bench rules

- One fan, on port 1, unless a run says otherwise.
- No Home Assistant and no other native API client may be attached to the board while measuring. The
  disconnect fail-safe fires only when no client with a state subscription is left; a second client
  keeps the board from failing safe when the measuring host crashes.
- The board cools nothing: 0 % is its idle state, so an unattended bench is quiet (D-18; full speed
  until `meter-idle-zero`, 2026-12-07). Neither level is thermal protection. There is no
  heartbeat or lease watchdog. A host that dies without closing the connection is noticed by the API
  keepalive, up to about 3.5 minutes later.
- The firmware writes nothing to flash by configuration (no `fan:` platform, no restored values, no
  fast connect, no provisioning). The key comes from `secrets.yaml` only.

## Measuring a fan

`sil fan-analyze run` drives a measurement plan on a board that runs the measuring firmware and writes the
recording that `fit`, `verify` and `report` read. Everything below uses placeholders; the real address and key of a
board never go into a file of the repository (see "Bench environment file").

**Preconditions.**

- The board runs the measuring firmware (`meter-c6.yaml`, built and flashed as described above) and is on the
  network you run `sil` from.
- One fan is connected, on port 1 unless you pass `--port`. The other ports are empty: the preflight reads their
  tach and refuses a run when one counts pulses.
- No other native API client is attached (no Home Assistant, no second `run`; see "Bench rules").
- The fan file you pass as `--base` is the fan you think you are measuring. The preflight compares the reading at
  100 % with its max rpm; a wrong file makes it refuse a good fan, or accept a wrong one inside 30 %.

**The command.**

```sh
set -a; . "${XDG_CONFIG_HOME:-$HOME/.config}/sil/bench.env"; set +a      # SIL_BENCH_DEVICE, SIL_BENCH_KEY
sil fan-analyze run --device <board-ip>:6053 --port 1 --plan default \
    --base fans/<fan>.toml --out rec.ndjson
```

| Flag | Meaning |
|------|---------|
| `--device HOST:PORT` | the board's native API address, usually `<board-ip>:6053` (required) |
| `--port N` | the fan port to measure, 1 to 4 (default 1) |
| `--plan default\|holdout\|FILE` | the built-in fitting plan (1245 s), the built-in hold-out plan (1135 s) or a plan `.toml` of your own (default `default`) |
| `--sample-ms N` | the sample period in ms of device time, a multiple of 10 from 10 to 1000 (default 50) |
| `--batch N` | sample records the board publishes at once, 1 to 10, at most 2000 ms of samples per publish (default 10) |
| `--board-id ID` | the board id of the recording header: lower-case letters, digits, dots and dashes ending in `-revN.N` (default `wifi-fancontroller-rev4.0b`) |
| `--key-file PATH` | the board's API key, one base64 line, a regular file of at most 1 KiB (preferred) |
| `--key KEY` | the same key on the command line; it shows in the process list, so `run` warns on stderr |
| `--out FILE` | the recording to write (required); written only for a complete recording that passes the gap rule |
| `--base FAN.toml` | the fan file the preflight compares the port with; an input, so `--out` may not be this file |
| `--preflight-tolerance F` | with `--base`: the allowed distance of the reading at 100 % from the base's max rpm (default 0.30) |
| `--preflight-min-rpm N`, `--preflight-max-rpm N` | without `--base`: the plausible band at 100 % (default 300 to 5000) |
| `--preflight-window D` | the reading that is judged once the speed has settled (default 3s) |
| `--preflight-settle D` | the least time at 100 % before the speed may count as settled (default 2s) |
| `--preflight-settle-max D` | how long to wait for the speed to settle before refusing (default 30s) |
| `--gap-max-fraction F` | gap rule: the largest share of missing samples (default 0.02) |
| `--gap-max-hole D` | gap rule: the longest single hole (default 1s) |
| `--gap-transient-step F` | gap rule: a hole within 2 s after a duty change of at least this much is refused (default 0.05) |

**Key handling.** The key is read from `--key-file`, else from `SIL_BENCH_KEY`, else from `--key`. Keep it in a
file of mode 0600 (`<base64 key>` on one line) or in the bench environment file; no error message, result or
recording contains it, and the address is scrubbed from error text. A key that is not the base64 of 32 bytes is
`invalid_argument`.

**What happens.** `run` dials the board over the encrypted native API and checks that it speaks the measuring
firmware, holds every port at 100 % and reads the chosen port (the preflight), runs the plan segment by segment on
the board's own clock, and reads the finished recording back through the gap rule. The next section lists the rules
exactly. The plan takes its length in real time: about 20 minutes for `default` or `holdout`, plus the preflight (2
to 30 s) and the dial. The `ARCTIC P12 Pro PST LN` of the first session needs about 16 s to reach full speed from a
stop, which the preflight waits for.

**A refusal never leaves a half measurement behind.** `run` writes `--out` only for a recording that is complete and
passes the gap rule. A run that fails after the first segment keeps what it recorded as `<out>.invalid`, a recording
of the same format for inspection, and the error names it (`invalid_out`); a refused preflight writes nothing.
`<out>.invalid` is never read as a measurement by any verb of the chain.

**Aborting.** Ctrl-C (SIGINT), SIGTERM, SIGHUP and every error after the board is configured end the same way:
`run` sends `X` (100 % on all four ports), waits up to 2 s for the board to acknowledge, and disconnects; the
board's disconnect fail-safe then idles every fan at 0 %. If the board does not acknowledge, `run` says so on
stderr, and the disconnect fail-safe applies once no other client with a state subscription is left. A host that
is killed (SIGKILL) or loses power is covered by that fail-safe alone.

**Result.** On success `run` prints one JSON object on stdout and exits 0:

| Field | Meaning |
|-------|---------|
| `out`, `recording_sha256` | the recording written and its sha256 |
| `plan`, `segments`, `samples`, `duration_s` | the plan name, its segment count, the samples recorded and the plan time |
| `holes` | samples the board's sequence numbers show as missing (holes stay holes in the recording) |
| `sample_ms`, `batch`, `port` | what the run used |
| `board`, `esphome`, `fw` | the board id of the header, the ESPHome version and the firmware id the board reports |
| `preflight` | the port, the rpm read, the band, what the other ports counted, and how long the speed took to settle |
| `gaps` | the holes, the missing samples, their fraction and the longest hole in seconds |
| `cross_check`, `cross_check_reason` | on a port with a stock tach channel, the rpm from the counts against the stock reading for each settled segment; `no_stock_channel` on the other ports |

Failures print the registered code and detail as JSON like the other verbs: exit 1 for what you can fix
(`invalid_argument`, `plan_invalid`, `input_write_refused`, `measurement_invalid`, `board_firmware_mismatch`),
exit 2 for the link (`board_unreachable`, `plaintext_api`, `handshake_rejected`) and for `internal`.

**Then analyse the recording** with the offline verbs, on the machine you like (no board needed):

```sh
sil fan-analyze fit rec.ndjson --base fans/<fan>.toml --out fit.toml
sil fan-analyze run --device <board-ip>:6053 --port 1 --plan holdout --base fans/<fan>.toml --out holdout.ndjson
sil fan-analyze verify fit.toml holdout.ndjson
sil fan-analyze report fit.toml --fit rec.ndjson --holdout holdout.ndjson --base fans/<fan>.toml --out report.html
```

The built-in tolerance is provisional and was calibrated on synthetic fans: a failing verdict on a real fan is a
finding to read in the report, not a bug of the tool, and a fitted file is not promoted into `fans/` by this
chain (see the top-level README).

**Without a board: the host leg (opt-in).** The synthetic regression of the whole path runs the same `run` command
against the host twin below. `make e2e-meter-recovery` brings up `meter-host.yaml` with a simulated Arctic (seed
21), records the `default` plan once through the real `run` (about 20 minutes of real time, 25 with the build),
fits it with the shipped Arctic as the base and judges the fit with `fit.CheckRecovery`, the same bands the
fake-board recovery tests of `internal/analyze/fit` use (Phase 6, never relaxed for this leg). It is not part of
`make check` or `make e2e`, and it never gates a fit of a real recording.

Known state (2026-12-06, Phase 07.1): `fit`, `verify` and `report` replay a recording that is entered from the
preflight's 100 % hold (segment 0 starts with the fan turning faster than at its tail) from that hold, through one
rule, `measure.ReplayEntry`; a recording that starts from rest is replayed as before (byte-identical verdicts). The
offline twin of this leg runs in every `make check` and judges `fit.RecoveryRows` and `fit.ProvenanceRows` against its
allowlist, which is empty: all nine judged paths are written measured. The host leg was measured on that code
(07.1-02: 32 of 32 rows within band, `stop.duty` measured at 0.06, truth verdict on the kept recording exit 0), and
once more on the final code after the default plan's first rest became 60 s (07.1-04): `Outcome (07.1-04): residual:
tach.noise_rpm`, 31 of 32 rows, nine provenance rows measured. The one carried item is `tach.noise_rpm` (truth 20,
fitted 26.7, band 6, kind `more than 30 % from the truth`), listed in `knownRecoveryMisses` by the maintainer's decision
(owner Phase 8; the run history is 25.9, 24.5, 26.7, the offline twin fits 19.8); the truth verdict on that recording
also fails `t90_step5_0.9_0.5` (2.9) and `t90_step8_0.6_0.3` (2.7) against 2.5, which go to Phase 8 with the tolerance
pre-registration (F-09). No band, tolerance or seed was changed for any of this. A carried miss is matched by path and
kind: the test logs it as "known (gap item)" and fails on any other miss, on another kind of miss on the same path, on
a known one on the other side of the truth or further out than its recorded value plus `fit.KnownMissSlack` (a tenth)
of its band, and on a non-finite value, and `fit.ClassifyRecovery` rejects an entry without its kind; the Noctua seed-21
`tau_up` carry of the fit tests uses the same classifier (quick 261206-wny); `CLEARED` in its log still means a known miss is back
within its band and its entry can be removed. On the committed real recordings `start.duty` and `stop.duty` stay
`unobservable` (the F-02 residual, accepted as a known limit): the fan's start and stop duty differ by about 1 %, below
the 0.03 probe step of `fit.Identify`, so the data brackets them (stop in (0.070, 0.080], start in (0.080, 0.090]) but
the fit cannot separate them. `start_duty` is scored on a recording whose first rest lets the fan stop: the committed
rest60 recording, the host twin and the host leg of 07.1-04 pass it (0.01 or 0 against 0.02), while the 20 s first
rest of the older real recordings holds no start from rest. Keep the recording with
`SIL_E2E_KEEP_DIR=<dir> make e2e-meter-recovery` to look at a miss without another 25 minutes.

### Pre-registered tolerance (sil fan-analyze repeat)

The built-in tolerance is provisional. A tolerance for a real fan is derived from the fan's own repeatability by a
rule that is stated before any hold-out is recorded, and written to a file that `verify` and `report` take with
`--tolerance`. `repeat` applies the rule (PD-04, PD-05; the constants are `compare.CalibrationRule`) and nothing else:

```sh
sil fan-analyze repeat fit.toml r1.ndjson r2.ndjson r3.ndjson --out tolerance.toml
sil fan-analyze verify fit.toml holdout.ndjson --tolerance tolerance.toml
sil fan-analyze report fit.toml --fit r1.ndjson --holdout holdout.ndjson --tolerance tolerance.toml --out report.html
```

The recordings must be repeated runs of one plan on one fan (two or more; three are the pre-registered number).
Their plans must match segment by segment: the same role and group, a duty within one 11-bit step and a dwell within
one sample period; otherwise `repeat` refuses with `invalid_argument` and names the first segment that differs. The
fan file supplies the tach (a fan without `[tach]` is `invalid_argument`) and the thresholds that classify the sweep
points as near-threshold or not.

**What it does.** Every ordered pair (reference, other) of the recordings goes through `compare.Between`: the verify
scorer with the reference's counts as the measurement and the other recording's counts, re-timed onto the
reference's segments, as the replay. The value of every metric is then how far two runs of the same fan lie apart,
in the unit and on the windows a model is judged in. Per metric family:

- floor = max(resolution, 2 x the largest value of the family over all pairs), rounded up (rpm to 1, s to 0.01,
  fraction to 0.001);
- k = 2 x the largest value / repeatability of the family (over metrics that have a repeatability), rounded up to 0.5;
  k is 0 for `start_latency`, `duty` and `steady_bias`, which have no repeatability;
- relative floors (`steady.floor_rel`, `steady.near_floor_rel`, `t90.floor_rel`) are 0; `steady_bias.floor_rel` is the
  floor of a relative quantity.

| Family (tolerance keys) | Resolution | Floor | k |
|-------------------------|-----------|-------|---|
| `steady` (`steady.floor_rpm`, `steady.k`) | 6 rpm (one count in the 5 s tail at 2 PPR) | max(6, 2 x max) rpm | derived |
| near-threshold steady (`steady.near_floor_rpm`, `steady.near_k`) | 6 rpm | max(6, 2 x max) rpm | derived |
| `steady_bias` (`steady_bias.floor_rel`) | 0.005 | max(0.005, 2 x max) | 0 |
| `t90` (`t90.floor_s`, `t90.k`) | 0.5 s (the window stride) | max(0.5, 2 x max) s | derived |
| `start_latency` (`start_latency.floor_s`) | 0.05 s (one sample period) | max(0.05, 2 x max) s | 0 |
| `duty` (`duty.floor`) | 0.01 (one ramp step) | max(0.01, 2 x max) | 0 |
| `duty_rms` (`duty_rms.floor_rpm`, `duty_rms.k`) | 30 rpm (one count in a 1 s window) | max(30, 2 x max) rpm | derived |
| `rms` (`rms.floor_rpm`, `rms.k`) | 30 rpm | max(30, 2 x max) rpm | derived |

A family with no metric in any pair (for example `t90` when no step is large enough) gets its resolution as the floor
and k 0; `repeat` lists it on stderr and in `derivation.empty_families`.

**The minimum t90 step.** `t90.min_step_rpm` = 10 x ceil(30 x r_rms / 10), where r_rms is the largest repeat-block
repeatability (the `rms` class of the verdict's `repeatability`) of the recordings, so the last 10 % of a scored step
is at least 3 noise standard deviations. A step the replay moves by less than it is not scored but listed in the
verdict's `skipped` with `the replay moves N rpm, under t90.min_step_rpm M` (as since 07-14), so no step disappears
silently. `steady.threshold_margin` is 0.03, the probe step of `fit.Identify`. The file has `provisional = false`.

**Output.** `repeat` writes the schema 1 tolerance file (`compare.LoadTolerance` reads it back) with the rule, the
result per family and the sha256 of the fan file and of every recording as `#` comment lines at the top, and prints
`{tolerance, rule, derivation}` on stdout; `derivation.pairs` holds every pair's metric values. It writes only after
everything has succeeded, and refuses `--out` equal to the fan or a recording (`input_write_refused`) and `--out`
inside a fan library (`library_write_refused`).

**When.** Commit the file before the hold-out is recorded (F-09): a tolerance that was set after the verdict is not a
pre-registration. Pin the committed file with a test that re-derives it from the committed recordings, so the file cannot
drift from its rule unnoticed.

## What `sil fan-analyze run` checks before and after a plan (07-09)

This section states the rules the command enforces.

- **Preflight (D-19).** After it connects and before the first plan segment, `run` holds every port at 100 % and
  reads the chosen port. The reading must lie within `--preflight-tolerance` (default 0.30) of the `--base` fan's
  max rpm, or between `--preflight-min-rpm` and `--preflight-max-rpm` (300..5000) without `--base`, and every
  other port must count 0 pulses. Otherwise `run` refuses with `measurement_invalid`, prints the readings (port,
  rpm, band, the other ports' counts) in the error detail, and writes nothing.
- **Settle rule.** A stopped fan does not reach full speed at once: the ARCTIC P12 Pro PST LN needs about 16 s from
  a stop (1 s readings of 760, 930, 1110 ... 2000 rpm), so a fixed 2 s settle would judge it far below its band.
  The preflight therefore polls: from `--preflight-settle` (default 2 s, the least time at 100 %) it reads the
  port in 1 s windows until two consecutive windows agree (within 24.8 rpm or 2 %), at most
  `--preflight-settle-max` (default 30 s), then judges the next `--preflight-window` (default 3 s). A fan that is
  already at speed is read after about 2 s; one that does not settle inside the bound is refused with its
  readings. A port with no fan reads 0 and 0, which agree, so it is refused after the minimum settle and does
  not wait for the bound.
- **After the preflight** the board is held at 100 % by `X`, so the plan's first rest is entered from full speed.
- **Gap rule (D-15).** The finished recording is read back and refused as `measurement_invalid` when more than
  `--gap-max-fraction` (default 2 %) of the expected samples are missing, one hole is longer than
  `--gap-max-hole` (default 1 s), a hole lies within 2 s after a plan duty change of at least
  `--gap-transient-step` (default 0.05), a port other than the chosen one counted, or the board restarted.
  Holes below the limits stay holes in the recording; they are never filled.
- **`<out>.invalid`.** A run that does not produce a valid, complete recording never writes `--out`. What was
  recorded goes to `<out>.invalid` (a recording of the same format, for inspection) and the error names it as
  `invalid_out`. A refused preflight writes nothing: there is no recording yet.
- **Abort.** On every exit after the board is configured (finished, refused, failed, SIGINT, SIGTERM, SIGHUP) the
  command sends X (100 % on all ports), waits up to 2 s for the board's `fs abort` event, then disconnects, and the
  board idles at 0 %. If the board does not acknowledge, the command says so on stderr and the board's disconnect
  fail-safe applies once no other state-subscribed client is left (see the bench rules above).
- **Dead link.** A board that stops talking without closing the connection (a cut cable, a power loss) ends the run
  as `board_unreachable` (reason `stale`, exit 2) after 5 s without a sample or event line; the partial recording
  is kept as `<out>.invalid`.

## The host twin (07-10)

`meter-host.yaml` runs the same measuring firmware on the ESPHome `host:` platform behind the sim-bus, so the
Go measuring path has a board without hardware (the MEAS-05 contract test, the ANLZ-07 host leg):

```sh
sil up meter --config analyze/firmware/meter-host.yaml
sil fault set 2 unplugged -i meter     # ports 2..4 empty, like the single-fan bench
sil fault set 3 unplugged -i meter
sil fault set 4 unplugged -i meter
sil status meter                       # api.port and api.key for `sil fan-analyze run --device 127.0.0.1:PORT`
```

Same entities, same core (`meter_core.h`), same line grammar and the same 11-bit duty quantisation as the board.
Only the backend differs (`backend_sim.cpp`): the duty goes out on the `portN.duty` channels, the cumulative pulses
are the integral of the `portN.rpm` channels (sim_bus `mode: count`, `ppr` 2), and device time is `CLOCK_MONOTONIC`.
The host has no timer task, so the sampler and the segment switch run from the main loop (`loop_interval: 5ms`);
the sample grid jitters by up to a few milliseconds and the C6 timing numbers of the spikes do not apply to it.
The info text says `fw=host-<esphome version>`. The recording header of a run against it should carry a board id
that cannot be taken for hardware (the tests use `sil-host-meter-rev0.0`). The API port is open on all interfaces
like every `sil` instance: keep it behind a firewall.
