#!/usr/bin/env bash
# Build the measuring firmware (meter-c6.yaml) through the pinned ESPHome image (plan 07-04, MEAS-04).
#
#   analyze/firmware/build.sh            build; copies firmware.factory.bin and firmware.ota.bin to
#                                        analyze/firmware/build/
#   analyze/firmware/build.sh --config   print ESPHome's merged, validated configuration of meter-c6.yaml
#                                        (always with secrets.example.yaml, network none)
#   analyze/firmware/build.sh --offline-check
#                                        recompile with --network none after a change of the staged YAML
#                                        (MEAS-04 proof). Refuses, naming the missing toolchain cache,
#                                        when the cache is absent and never fetches. Writes nothing to
#                                        analyze/firmware/build/ (the flashing output stays as it is).
#
# Environment:
#   ANALYZE_SECRETS=example   build with secrets.example.yaml (CI, the S3 check); without it a missing
#                             analyze/firmware/secrets.yaml is an error
#   ANALYZE_DRY_RUN=1         print the docker argv and exit 0 without running docker
#   SIL_ANALYZE_CACHE         toolchain and build cache (default ${XDG_CACHE_HOME:-$HOME/.cache}/sil/analyze-firmware)
#
# Network: the first build with an empty cache fetches the ESP-IDF toolchain once (about 3 GB, about 6 min;
# the documented locality exception). Every later build runs with --network none. A cache that exists
# but is incomplete (an interrupted first build) is never retried online: delete the cache directory.
#
# The repository is only read. Sources are staged into <cache>/src, the only place a build writes besides
# <cache>/cache, <cache>/build and analyze/firmware/build/. Secrets are staged for the build and removed
# on exit; nothing here prints secrets or the docker environment.
set -euo pipefail

# Same string as fwbuild.Image (internal/fwbuild/fwbuild.go): tag and digest. Never pulled here.
IMAGE="ghcr.io/esphome/esphome:2026.10.1@sha256:eab8cd6b4f51077c3883af4cedc058280ddc34a94f3b2ffee23e9d2cd5f1db64"
CONFIG_FILE="meter-c6.yaml"

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cache="${SIL_ANALYZE_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/sil/analyze-firmware}"
out="$here/build"

mode=build
case "${1:-}" in
  "") ;;
  --config) mode=config ;;
  --offline-check) mode=offline ;;
  *)
    echo "usage: build.sh [--config | --offline-check]" >&2
    exit 2
    ;;
esac

# The offline check proves a rebuild without network, so it needs the toolchain from an earlier build and
# never fetches one.
if [ "$mode" = offline ] && [ ! -d "$cache/cache/idf/frameworks" ]; then
  echo "build.sh: --offline-check needs the cached toolchain, and $cache/cache/idf/frameworks is missing." >&2
  echo "  Run \`make analyze-firmware\` once with network (the one-time toolchain fetch); this check never fetches." >&2
  exit 1
fi

# Which secrets file feeds the build. --config never sees real secrets, whatever ANALYZE_SECRETS says.
secrets_src=""
if [ "$mode" = config ] || [ "${ANALYZE_SECRETS:-}" = example ]; then
  secrets_src="$here/secrets.example.yaml"
elif [ -f "$here/secrets.yaml" ]; then
  secrets_src="$here/secrets.yaml"
else
  echo "build.sh: analyze/firmware/secrets.yaml is missing." >&2
  echo "  Copy analyze/firmware/secrets.example.yaml to analyze/firmware/secrets.yaml and fill it in," >&2
  echo "  or set ANALYZE_SECRETS=example to build with the placeholders." >&2
  exit 1
fi

# Network only while the toolchain is not cached. config and the offline check are always offline.
if [ "$mode" = config ] || [ "$mode" = offline ] || [ -d "$cache/cache/idf/frameworks" ]; then
  network=none
else
  network=bridge
fi

esphome_cmd=(compile "$CONFIG_FILE")
if [ "$mode" = config ]; then
  esphome_cmd=(config "$CONFIG_FILE")
fi

# The docker argv for a network choice. Secrets are never part of it.
make_argv() {
  docker_argv=(
    docker run --rm --pull=never
    --network "$1"
    --user "$(id -u):$(id -g)"
    -e HOME=/cache/home
    -e ESPHOME_DATA_DIR=/build/data
    -e ESPHOME_NOGITIGNORE=1
    -v "$cache/src:/config:ro"
    -w /config
    -v "$cache/build:/build"
    -v "$cache/cache:/cache"
    "$IMAGE"
    "${esphome_cmd[@]}"
  )
}
make_argv "$network"

if [ "${ANALYZE_DRY_RUN:-}" = 1 ]; then
  printf '%s ' "${docker_argv[@]}"
  printf '\n'
  exit 0
fi

mkdir -p "$cache/cache" "$cache/build" "$cache/src"

# Two concurrent builds serialise here; the second waits and then builds offline.
exec 9>"$cache/.lock"
flock 9

# The network decision is taken again under the lock: the build we waited for may have filled the cache.
if [ "$mode" != config ] && [ -d "$cache/cache/idf/frameworks" ]; then
  network=none
  make_argv none
fi

# Stage the sources. The staged secrets file exists only for the duration of the run.
trap 'rm -f "$cache/src/secrets.yaml"' EXIT
rm -rf "$cache/src/components"
rm -f "$cache/src/"*.yaml
cp "$here/meter-common.yaml" "$here/meter-c6.yaml" "$cache/src/"
cp -r "$here/components" "$cache/src/components"
find "$cache/src/components" -name __pycache__ -prune -exec rm -rf {} +
install -m 600 "$secrets_src" "$cache/src/secrets.yaml"

# A changed device comment in the staged copy only (never the repository file) changes the generated
# configuration, so the offline check really recompiles. A YAML comment line would not: ESPHome hashes the
# parsed configuration and, measured, relinks in 2 s without compiling anything.
if [ "$mode" = offline ]; then
  printf 'esphome:\n  comment: "offline-check %s"\n' "$(date +%s)" >> "$cache/src/meter-c6.yaml"
fi

if [ "$network" = bridge ]; then
  echo "build.sh: one-time toolchain fetch: the ESP-IDF toolchain is not cached yet, so this build needs" >&2
  echo "  network (about 3 GB, about 6 min). Later builds run with --network none." >&2
  echo "  Cache: $cache" >&2
fi

if [ "$mode" = config ]; then
  "${docker_argv[@]}"
  exit 0
fi

if [ "$mode" = offline ]; then
  "${docker_argv[@]}"
  exit 0
fi

stamp="$cache/.build-stamp"
: > "$stamp"
"${docker_argv[@]}"

mkdir -p "$out"
for name in firmware.factory.bin firmware.ota.bin; do
  src="$(find "$cache/build" -name "$name" -newer "$stamp" -printf '%T@ %p\n' | sort -n | tail -n 1 | cut -d' ' -f2-)"
  if [ -z "$src" ]; then
    echo "build.sh: the build produced no $name" >&2
    exit 1
  fi
  cp "$src" "$out/$name"
  printf '%s  %s bytes  sha256 %s\n' "$out/$name" "$(stat -c %s "$out/$name")" "$(sha256sum "$out/$name" | cut -d' ' -f1)"
done
