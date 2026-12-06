export PATH := $(HOME)/.local/bin:$(PATH)
GO ?= go

RUN ?= .
PKG ?= ./...
E2E_RUN ?= .
UI_RUN ?= .

.PHONY: build test test-pkg vet fmt-check check mod-verify e2e test-ui test-cpp test-cpp-image lock-check test-contract analyze-firmware analyze-firmware-offline-check e2e-meter-recovery

build:
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/sil ./cmd/sil

test:
	$(GO) test -race -count=1 -timeout 20m ./...

test-pkg:
	$(GO) test -race -count=1 -timeout 20m -run '$(RUN)' $(PKG)

vet:
	$(GO) vet ./...
	$(GO) vet -tags sil_e2e ./e2e/
	$(GO) vet -tags sil_ui ./uitest/

# Fails when gofmt would change any Go file (prototype/ is the frozen spike).
fmt-check:
	@out=$$(find . \( -path ./.git -o -path ./prototype -o -path ./.planning -o -path ./.gsd \) -prune -o -name '*.go' -print | xargs -r gofmt -l); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

# test-cpp (host g++) is part of check. test-cpp-image runs the same tests with the gcc of the pinned
# ESPHome image; it needs docker and the image present, so it is run next to check, not inside it.
check: fmt-check vet test test-cpp

CXX ?= g++
CPP_TEST_FLAGS ?= -std=c++20 -Wall -Wextra -Werror -O1
CPP_IMAGE ?= ghcr.io/esphome/esphome:2026.10.1@sha256:eab8cd6b4f51077c3883af4cedc058280ddc34a94f3b2ffee23e9d2cd5f1db64

# Header-only sim-bus codec against protocol/vectors/frames.tsv (the same file the Go test reads), and the
# shipped hub (components/sim_bus/sim_bus.cpp, compiled by path) against stub ESPHome headers: its 64 KiB TX
# cap, reconnect backoff and replay. Then the measuring firmware's header-only core
# (analyze/firmware/components/fan_meter/meter_core.h) against analyze/firmware/vectors/meter_lines.tsv, the
# file internal/analyze/meterline reads. Last the sim_bus count sensor (components/sim_bus/sim_sensor.cpp, compiled
# by path) against the same stubs: the integrator behind the host twin's pulse counts. Host g++ only, no Docker.
test-cpp:
	@set -e; d=$$(mktemp -d); trap 'rm -rf "$$d"' EXIT; \
	$(CXX) $(CPP_TEST_FLAGS) -Icomponents/sim_bus -o "$$d/test_protocol" tests/cpp/test_protocol.cpp; \
	"$$d/test_protocol" protocol/vectors/frames.tsv; \
	$(CXX) $(CPP_TEST_FLAGS) -Itests/cpp/stubs -Icomponents/sim_bus -o "$$d/test_txcap" tests/cpp/test_txcap.cpp components/sim_bus/sim_bus.cpp; \
	"$$d/test_txcap"; \
	$(CXX) $(CPP_TEST_FLAGS) -Ianalyze/firmware/components/fan_meter -o "$$d/test_meter_core" tests/cpp/test_meter_core.cpp; \
	"$$d/test_meter_core" analyze/firmware/vectors/meter_lines.tsv; \
	$(CXX) $(CPP_TEST_FLAGS) -Itests/cpp/stubs -Icomponents/sim_bus -o "$$d/test_sim_count" tests/cpp/test_sim_count.cpp components/sim_bus/sim_sensor.cpp; \
	"$$d/test_sim_count"

test-cpp-image:
	@docker run --rm --pull=never --user "$$(id -u):$$(id -g)" -v "$(CURDIR):$(CURDIR):ro" -w "$(CURDIR)" \
		--entrypoint sh $(CPP_IMAGE) -c \
		'g++ --version | head -n 1 && g++ $(CPP_TEST_FLAGS) -Icomponents/sim_bus -o /tmp/test_protocol tests/cpp/test_protocol.cpp && /tmp/test_protocol protocol/vectors/frames.tsv && g++ $(CPP_TEST_FLAGS) -Itests/cpp/stubs -Icomponents/sim_bus -o /tmp/test_txcap tests/cpp/test_txcap.cpp components/sim_bus/sim_bus.cpp && /tmp/test_txcap && g++ $(CPP_TEST_FLAGS) -Ianalyze/firmware/components/fan_meter -o /tmp/test_meter_core tests/cpp/test_meter_core.cpp && /tmp/test_meter_core analyze/firmware/vectors/meter_lines.tsv && g++ $(CPP_TEST_FLAGS) -Itests/cpp/stubs -Icomponents/sim_bus -o /tmp/test_sim_count tests/cpp/test_sim_count.cpp components/sim_bus/sim_sensor.cpp && /tmp/test_sim_count'

mod-verify:
	$(GO) mod verify

e2e:
	$(GO) test -tags sil_e2e -count=1 -timeout 30m -v -run '$(E2E_RUN)' ./e2e/

# The host-firmware leg of the ANLZ-07 recovery (plan 07-12): a synthetic Arctic measured through the measuring
# firmware on the host platform by the real `sil fan-analyze run` (the default plan once, about 20 min of real
# time, plus the build), fitted and judged with fit.CheckRecovery. Opt-in: it is not part of `check` or `e2e`
# (without SIL_E2E_LONG the test skips). The Phase 6 bands are never changed to make it pass. A miss the maintainer
# carries is listed in knownRecoveryMisses and logged as known; any other miss fails the test.
e2e-meter-recovery:
	SIL_E2E_LONG=1 $(GO) test -tags sil_e2e -count=1 -timeout 60m -v -run '^TestMeterRecovery$$' ./e2e/

# Browser tests of the page (headless Chrome, offline) against a fake bench behind the real web handler.
# Needs Chrome (google-chrome on PATH, or SIL_CHROME); not part of `check`, like e2e.
test-ui:
	$(GO) test -tags sil_ui -count=1 -timeout 10m -v -run '$(UI_RUN)' ./uitest/

# The Python test dependencies are reviewed through the product repo's lock: every package of
# tests/uv.lock must exist in LOCK_REF with the same version and the identical sdist/wheel sha256 set.
# Run it before the first `uv sync` installs anything. Read-only on LOCK_REF.
LOCK_REF ?= ../wifi-fancontroller/hil/uv.lock

lock-check:
	@python3 -I tests/tools/lockdiff.py tests/uv.lock $(LOCK_REF)

# Contract test (TEST-01) and aioesphomeapi smoke test (TEST-02) against real Rev 3.3 bench instances.
# Needs docker with the pinned ESPHome image and uv; not part of `check` (no Python in check).
test-contract: build lock-check
	@cd tests && SIL_BIN=$(CURDIR)/bin/sil uv run --locked pytest

# Measuring firmware for the Rev 4.0 board (analyze/firmware/meter-c6.yaml) through the pinned ESPHome image.
# Build only: flashing is manual (analyze/README.md). The first build with an empty cache fetches the ESP-IDF
# toolchain once (about 3 GB); every later build runs with --network none. Needs analyze/firmware/secrets.yaml,
# or ANALYZE_SECRETS=example for the placeholders. Not part of check, examples/ or sil up.
ANALYZE_SECRETS ?=

analyze-firmware:
	@ANALYZE_SECRETS=$(ANALYZE_SECRETS) analyze/firmware/build.sh

# MEAS-04 proof: recompile the measuring firmware with --network none after a change of the staged YAML.
# Refuses (exit 1, naming the cache) while the toolchain cache from one `make analyze-firmware` is absent;
# never fetches. Writes nothing to analyze/firmware/build/. Not part of check, examples/ or sil up.
analyze-firmware-offline-check:
	@ANALYZE_SECRETS=$(ANALYZE_SECRETS) analyze/firmware/build.sh --offline-check
