package cli

// Bench-gated end-to-end tests of `sil fan-analyze run` on the real measuring board (07-09). They skip
// unless SIL_BENCH_DEVICE is set, so `make test` runs none of them. Load the bench environment and run one:
//
//	set -a; . "${XDG_CONFIG_HOME:-$HOME/.config}/sil/bench.env"; set +a
//	go test -count=1 -timeout 20m -v -run '^TestBenchRun$' ./internal/cli/
//
// The board must run the measuring firmware, be at 100 % with no other client attached, and have the ARCTIC fan
// on port 1 only (ports 2..4 empty). The address and the key are read from the environment and never printed or
// written: every message here is checked for them.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/clock"
)

const (
	benchDeviceEnv    = "SIL_BENCH_DEVICE"
	benchRunHelperEnv = "SIL_BENCH_RUN_HELPER"
)

// benchEnv skips the test unless the bench environment is loaded, and returns the address, the key and the
// host part of the address.
func benchEnv(t *testing.T) (addr string, key []byte, host string) {
	t.Helper()
	addr = os.Getenv(benchDeviceEnv)
	if addr == "" {
		t.Skip("SIL_BENCH_DEVICE is not set; bench-gated")
	}
	text := strings.TrimSpace(os.Getenv(benchKeyEnv))
	if text == "" {
		t.Fatalf("%s is set but %s is not", benchDeviceEnv, benchKeyEnv)
	}
	key, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(key) != 32 {
		t.Fatalf("%s is not the base64 of 32 bytes", benchKeyEnv)
	}
	host, _, err = net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("%s is not HOST:PORT", benchDeviceEnv)
	}
	return addr, key, host
}

// benchSecrets are the strings no output of these tests may hold.
func benchSecrets(addr, host string, key []byte) []string {
	return []string{addr, host + ":", base64.StdEncoding.EncodeToString(key)}
}

// benchObserver is a second client of the board that only reads: it records every event and sample record
// with the order they arrived in, so a test can see what the run client made the board do.
type benchObserver struct {
	m    *measure.Meter
	done chan struct{}

	mu      sync.Mutex
	events  []benchEvent
	records []benchRecord
	infos   []benchInfo // every info text, in order
	info    meterline.Info
	n       int // items seen so far
}

// benchInfo is the fs part of one info text and the number of items seen before it.
type benchInfo struct {
	FSReason string
	After    int
}

type benchEvent struct {
	Kind, Reason string
	T            int64
	Seg          int
	After        int // items seen before it
}

type benchRecord struct {
	T         int64
	Seg       int
	K         uint32
	N1        int64
	After     int
	AfterRecs int
}

func startBenchObserver(t *testing.T, addr string, key []byte) *benchObserver {
	t.Helper()
	clk := clock.NewReal()
	ctx, cancel := clock.WithTimeout(context.Background(), clk, 20*time.Minute)
	t.Cleanup(cancel)
	dctx, dcancel := clock.WithTimeout(ctx, clk, 20*time.Second)
	defer dcancel()
	m, err := measure.DialMeter(dctx, addr, key, clk, measure.MeterOptions{ClientInfo: "sil-bench-observer", StaleTimeout: 30 * time.Second})
	if err != nil {
		t.Fatalf("observer dial: %s", measure.RedactDevice(err.Error(), addr))
	}
	o := &benchObserver{m: m, done: make(chan struct{}), info: m.Info()}
	go func() {
		defer close(o.done)
		for {
			it, err := m.Next(ctx)
			if err != nil {
				return
			}
			o.mu.Lock()
			o.n++
			switch it.Kind {
			case measure.ItemInfo:
				o.info = it.Info
				o.infos = append(o.infos, benchInfo{FSReason: it.Info.FSReason, After: o.n})
			case measure.ItemEvent:
				e := it.Event
				o.events = append(o.events, benchEvent{Kind: e.Kind, Reason: e.Reason, T: e.T, Seg: e.Seg, After: o.n})
			case measure.ItemSamples:
				for _, r := range it.Records {
					o.records = append(o.records, benchRecord{T: r.T, Seg: r.Seg, K: r.K, N1: r.N[0], After: o.n, AfterRecs: len(o.records)})
				}
			}
			o.mu.Unlock()
		}
	}()
	t.Cleanup(func() { m.Close(); cancel(); <-o.done })
	return o
}

// snapshot copies what the observer has seen.
func (o *benchObserver) snapshot() (events []benchEvent, records []benchRecord, info meterline.Info, items int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]benchEvent(nil), o.events...), append([]benchRecord(nil), o.records...), o.info, o.n
}

// infoSince returns the fs reason of the last info text published after the observer had seen items items.
func (o *benchObserver) infoSince(items int) (reason string, ok bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, i := range o.infos {
		if i.After > items {
			reason, ok = i.FSReason, true
		}
	}
	return reason, ok
}

// waitBench polls cond every 100 ms of host time.
func waitBench(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	clk := clock.NewReal()
	deadline := clk.Now() + timeout
	for !cond() {
		if clk.Now() > deadline {
			t.Fatalf("timeout after %s waiting for %s", timeout, what)
		}
		_ = clk.Sleep(context.Background(), 100*time.Millisecond)
	}
}

// TestBenchRunHelper is the child of TestBenchRun: it runs the command line once with the arguments of
// SIL_BENCH_RUN_HELPER (plan file, out file, one per line), prints the result and exits with the code. It
// skips unless that variable is set. The parent sends it SIGINT, which the command's own signal handler turns
// into the abort path.
func TestBenchRunHelper(t *testing.T) {
	spec := os.Getenv(benchRunHelperEnv)
	if spec == "" {
		t.Skip("SIL_BENCH_RUN_HELPER is not set; this is the child process of TestBenchRun")
	}
	parts := strings.Split(spec, "\n")
	if len(parts) != 2 {
		t.Fatalf("%s must be <plan file>\\n<out file>", benchRunHelperEnv)
	}
	addr, _, _ := benchEnv(t)
	code := Execute([]string{"fan-analyze", "run", "--device", addr, "--port", "1", "--base", arcticFan, "--plan", parts[0], "--out", parts[1]},
		os.Stdout, os.Stderr)
	os.Exit(code)
}

// TestBenchRun proves the hardening of `run` on the real board (MEAS-06, SC5): the preflight passes on the
// fan's port and writes a recording, an empty port is refused with nothing written, and a run interrupted by
// SIGINT leaves port 1 at 100 % (the applied level, as the S4 criteria are judged) within 3 s of device time
// after the board's fs abort event.
func TestBenchRun(t *testing.T) {
	addr, key, host := benchEnv(t)
	secrets := benchSecrets(addr, host, key)
	dir := t.TempDir()
	plan := writePlan(t, dir, "bench", 3, 8, 3) // a rest, 8 s at 0.5, a rest

	t.Run("preflight passes on the fan's port and a recording is written", func(t *testing.T) {
		out := filepath.Join(dir, "bench-ok.ndjson")
		r := run(t, "fan-analyze", "run", "--device", addr, "--port", "1", "--plan", plan, "--base", arcticFan, "--out", out)
		noSecrets(t, secrets, r.stdout, r.stderr, string(readFile(t, out)))
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		pf := o["preflight"].(map[string]any)
		band := pf["band"].([]any)
		rpm := pf["rpm"].(float64)
		t.Logf("preflight: port %v, %.0f rpm, band %.0f..%.0f, settled %v after %.0f s, others %v", pf["port"], rpm, band[0], band[1], pf["settled"], pf["settle_s"], pf["others"])
		t.Logf("gaps %v, cross_check %v (%v)", o["gaps"], o["cross_check"], o["cross_check_reason"])
		if rpm < band[0].(float64) || rpm > band[1].(float64) || pf["settled"] != true {
			t.Errorf("preflight = %v", pf)
		}
		rec, err := recording.ReadFile(out)
		if err != nil || len(rec.Cmds) != 3 || rec.Header.Port != 1 {
			t.Errorf("recording: %v, %d cmds", err, len(rec.Cmds))
		}
	})

	t.Run("an empty port is refused by the preflight and nothing is written", func(t *testing.T) {
		out := filepath.Join(dir, "bench-empty.ndjson")
		r := run(t, "fan-analyze", "run", "--device", addr, "--port", "2", "--plan", plan, "--out", out)
		noSecrets(t, secrets, r.stdout, r.stderr)
		if r.exit != 1 || r.errCode(t) != "measurement_invalid" {
			t.Fatalf("exit %d code %q: %s %s", r.exit, r.errCode(t), r.stdout, r.stderr)
		}
		pf := r.detail(t)["preflight"].(map[string]any)
		t.Logf("preflight: port %v, %.0f rpm, reason %v, others %v", pf["port"], pf["rpm"], pf["reason"], pf["others"])
		if pf["port"] != float64(2) || pf["rpm"] != float64(0) {
			t.Errorf("preflight = %v", pf)
		}
		if fileExists(out) || fileExists(out+".invalid") {
			t.Error("a refused preflight wrote a file")
		}
	})

	t.Run("SIGINT aborts to 100 percent", func(t *testing.T) {
		const slowPlan = "bench-int"
		p := writePlan(t, dir, slowPlan, 3, 90, 3)
		out := filepath.Join(dir, "bench-int.ndjson")
		obs := startBenchObserver(t, addr, key)
		maxK := obs.m.Info().MaxDuty
		if maxK == 0 {
			t.Fatal("the observer got no max_duty")
		}

		cmd := exec.Command(os.Args[0], "-test.run=^TestBenchRunHelper$", "-test.count=1", "-test.timeout=10m")
		cmd.Env = append(os.Environ(), benchRunHelperEnv+"="+p+"\n"+out)
		var so, se bytes.Buffer
		cmd.Stdout, cmd.Stderr = &so, &se
		if err := cmd.Start(); err != nil {
			t.Fatalf("start the child: %v", err)
		}
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		t.Cleanup(func() { _ = cmd.Process.Kill() })

		// Segment 1 (0.5 duty, 90 s) is under way and the fan has had 5 s to slow down: interrupt.
		var seg1 int64
		waitBench(t, 120*time.Second, "5 s of plan segment 1 in the observer's view", func() bool {
			select {
			case err := <-exited:
				t.Fatalf("the child ended before the plan was under way (%v): stdout %.600s stderr %.600s", err, so.String(), se.String())
			default:
			}
			select {
			case <-obs.done:
				t.Fatal("the observer's stream ended")
			default:
			}
			_, recs, _, _ := obs.snapshot()
			for _, r := range recs {
				if r.Seg != 1 {
					continue
				}
				if seg1 == 0 {
					seg1 = r.T
				}
				if r.T >= seg1+5_000_000 {
					return true
				}
			}
			return false
		})
		_, _, _, itemsAtSignal := obs.snapshot()
		if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
			t.Fatalf("SIGINT: %v", err)
		}
		var waitErr error
		wctx, wcancel := clock.WithTimeout(context.Background(), clock.NewReal(), 60*time.Second)
		defer wcancel()
		select {
		case waitErr = <-exited:
		case <-wctx.Done():
			t.Fatal("the child did not end after SIGINT")
		}
		code := 0
		if ee, ok := waitErr.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		noSecrets(t, secrets, so.String(), se.String())
		var res struct {
			Error struct {
				Code   string         `json:"code"`
				Detail map[string]any `json:"detail"`
			} `json:"error"`
		}
		if err := json.Unmarshal(so.Bytes(), &res); err != nil {
			t.Fatalf("the child printed no JSON error: %v (%d bytes)", err, so.Len())
		}
		d := res.Error.Detail
		if code != 1 || res.Error.Code != "measurement_invalid" || d["reason"] != "interrupted" || d["segment"] != float64(1) || d["invalid_out"] != out+".invalid" {
			t.Fatalf("child exit %d, error %+v", code, res.Error)
		}
		if fileExists(out) || !fileExists(out+".invalid") {
			t.Errorf("--out exists: %v, .invalid exists: %v", fileExists(out), fileExists(out+".invalid"))
		}

		// The observer saw the board's fs abort after the signal, and the applied level at max within 3 s of it.
		var fs *benchEvent
		waitBench(t, 20*time.Second, "the fs abort event after the signal", func() bool {
			evs, _, _, _ := obs.snapshot()
			for i := range evs {
				if evs[i].Kind == "fs" && evs[i].Reason == "abort" && evs[i].After > itemsAtSignal {
					fs = &evs[i]
					return true
				}
			}
			return false
		})
		waitBench(t, 30*time.Second, "10 s of device time after the fs abort", func() bool {
			_, recs, _, _ := obs.snapshot()
			return len(recs) > 0 && recs[len(recs)-1].T >= fs.T+10_000_000
		})
		_, recs, _, _ := obs.snapshot()
		var before, inWindow, atMax int
		for _, r := range recs {
			switch {
			case r.Seg == 1 && r.T < fs.T && r.K < maxK*9/10:
				before++
			case r.T > fs.T && r.T <= fs.T+3_000_000:
				inWindow++
				if r.K >= maxK*9/10 {
					atMax++
				}
			}
		}
		t.Logf("abort: %d records of segment 1 below 90 %% before it, %d records in the 3 s after fs=abort, %d of them at >= 90 %% of max",
			before, inWindow, atMax)
		if before == 0 {
			t.Error("no record of the plan below 90 % before the abort: the test proves nothing")
		}
		if inWindow == 0 || atMax != inWindow {
			t.Errorf("%d of %d records within 3 s of fs=abort are at >= 90 %% of max", atMax, inWindow)
		}
		// The child is gone and the observer is still attached, so the board did not run its disconnect fail-safe
		// again: asked for its info text, the board still reports the abort.
		_, _, _, itemsNow := obs.snapshot()
		ictx, icancel := clock.WithTimeout(context.Background(), clock.NewReal(), 5*time.Second)
		if err := obs.m.Send(ictx, meterline.FormatI()); err != nil {
			t.Errorf("info request: %s", measure.RedactDevice(err.Error(), addr))
		}
		icancel()
		var reason string
		waitBench(t, 10*time.Second, "the info text", func() bool {
			var ok bool
			reason, ok = obs.infoSince(itemsNow)
			return ok
		})
		t.Logf("the info text after the abort and the child's disconnect says fs=%s", reason)
		if reason != "abort" {
			t.Errorf("the info text says fs=%s, want abort", reason)
		}
		// Informational (S4: the fan itself needs about 10 s to climb): its mean speed in the 1 s before the
		// abort and in the windows 0..3 s and 7..10 s after it.
		rate := func(t0, t1 int64) float64 {
			var a, b *benchRecord
			for i := range recs {
				if a == nil && recs[i].T >= t0 {
					a = &recs[i]
				}
				if recs[i].T <= t1 {
					b = &recs[i]
				}
			}
			if a == nil || b == nil || b.T <= a.T {
				return -1
			}
			return float64(b.N1-a.N1) * 60 / 2 / (float64(b.T-a.T) / 1e6)
		}
		t.Logf("fan speed: %.0f rpm in the second before the abort, %.0f rpm 0..3 s after it, %.0f rpm 7..10 s after it",
			rate(fs.T-1_000_000, fs.T), rate(fs.T, fs.T+3_000_000), rate(fs.T+7_000_000, fs.T+10_000_000))
	})
}
