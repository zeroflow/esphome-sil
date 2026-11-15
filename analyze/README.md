# analyze: the measuring firmware and the bench

This directory holds the firmware that turns one Rev 4.0 board (ESP32-C6, B-sample) into a fan
measuring instrument, and the notes to build, flash and run it. The firmware drives four fan ports
through the stock `ledc` outputs, counts the four tach inputs with four PCNT units, stamps every
sample with the device clock and sends everything over the ESPHome native API (Noise only). Every
port goes to 100 % on boot and whenever the host disconnects. The host side is `sil fan-analyze run`.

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
- The board cools nothing: 100 % is its idle state, not thermal protection (D-18). There is no
  heartbeat or lease watchdog. A host that dies without closing the connection is noticed by the API
  keepalive, up to about 3.5 minutes later.
- The firmware writes nothing to flash by configuration (no `fan:` platform, no restored values, no
  fast connect, no provisioning). The key comes from `secrets.yaml` only.

## What `sil fan-analyze run` checks before and after a plan (07-09)

(The full "Measuring a fan" walk-through follows with the docs plan; this section states the rules the command
enforces.)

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
- **After the preflight** the board is idle at 100 %, so the plan's first rest is entered from full speed.
- **Gap rule (D-15).** The finished recording is read back and refused as `measurement_invalid` when more than
  `--gap-max-fraction` (default 2 %) of the expected samples are missing, one hole is longer than
  `--gap-max-hole` (default 1 s), a hole lies within 2 s after a plan duty change of at least
  `--gap-transient-step` (default 0.05), a port other than the chosen one counted, or the board restarted.
  Holes below the limits stay holes in the recording; they are never filled.
- **`<out>.invalid`.** A run that does not produce a valid, complete recording never writes `--out`. What was
  recorded goes to `<out>.invalid` (a recording of the same format, for inspection) and the error names it as
  `invalid_out`. A refused preflight writes nothing: there is no recording yet.
- **Abort.** On every exit after the board is configured (finished, refused, failed, SIGINT, SIGTERM, SIGHUP) the
  command sends X (100 % on all ports), waits up to 2 s for the board's `fs abort` event, then disconnects. If the
  board does not acknowledge, the command says so on stderr and the board's disconnect fail-safe applies once no other
  state-subscribed client is left (see the bench rules above).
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
