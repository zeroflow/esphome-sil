package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/meterfake"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/apiclient/apitest"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const (
	// fakeName and fakeMAC are what the fake measuring device calls itself; none of them may reach a
	// recording, a result or a message (D-02).
	fakeName = "bench-labcar-e41c7a"
	fakeMAC  = "DE:AD:BE:EF:12:34"
)

// benchKey is a 32-byte board key for the tests.
func benchKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(0xA0 + i)
	}
	return k
}

// writeBenchKey writes the base64 key line to a file in dir and returns its path.
func writeBenchKey(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "bench.key")
	if err := os.WriteFile(p, []byte(base64.StdEncoding.EncodeToString(benchKey())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// arcticParams loads the Arctic P12 fan file.
func arcticParams(t *testing.T) model.Params {
	t.Helper()
	p, _, err := fanlib.LoadFile(arcticFan)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// newFakeMeter starts a fake measuring device for the Arctic fan with the tracer seed.
func newFakeMeter(t *testing.T, o meterfake.Options) *meterfake.Device {
	t.Helper()
	if o.Name == "" {
		o.Name = fakeName
	}
	if o.MAC == "" {
		o.MAC = fakeMAC
	}
	return meterfake.New(t, arcticParams(t), 21, benchKey(), o)
}

// noLeak fails the test when any of texts holds the address, the host, the MAC or the name of the fake
// device, or the key.
func noLeak(t *testing.T, dev *meterfake.Device, texts ...string) {
	t.Helper()
	host, _, _ := net.SplitHostPort(dev.Addr())
	secrets := []string{dev.Addr(), host + ":", fakeMAC, strings.ToLower(fakeMAC), fakeName,
		base64.StdEncoding.EncodeToString(benchKey())}
	for _, text := range texts {
		for _, s := range secrets {
			if strings.Contains(text, s) {
				t.Errorf("output holds %q: %.300s", s, text)
			}
		}
	}
}

// preflightSpan is more than the device time the preflight takes on the fake Arctic fan (a settle of about 6 s
// and a window of 3 s at the defaults): faults placed after it fall inside the plan.
const preflightSpan = 12 * time.Second

// tuneRun sets the stale timeout of the meter and the abort budget of the run for one test; both are real
// time in these tests, so short values keep a silent board from costing seconds.
func tuneRun(t *testing.T, stale, abort time.Duration) {
	t.Helper()
	oldM, oldA := runMeterOptions, runAbortBudget
	runMeterOptions, runAbortBudget = measure.MeterOptions{StaleTimeout: stale}, abort
	t.Cleanup(func() { runMeterOptions, runAbortBudget = oldM, oldA })
}

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// TestFanAnalyzeRunTracer is the first real path of Phase 7 (D-09): run measures the holdout plan on the
// fake measuring device through the native API client, the Meter session and the NativeBoard behind the
// Board seam, and the recording it writes is read back by recording.ReadFile and judged by verify.
func TestFanAnalyzeRunTracer(t *testing.T) {
	dir := t.TempDir()
	dev := newFakeMeter(t, meterfake.Options{})
	key := writeBenchKey(t, dir)
	out := filepath.Join(dir, "rec.ndjson")

	r := run(t, "fan-analyze", "run", "--device", dev.Addr(), "--port", "1", "--plan", "holdout", "--key-file", key, "--out", out)
	if r.exit != 0 {
		t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
	}
	o := r.object(t)
	for k, want := range map[string]any{
		"out": out, "plan": "holdout", "segments": float64(97), "samples": float64(22700), "holes": float64(0),
		"duration_s": float64(1135), "sample_ms": float64(50), "batch": float64(10), "port": float64(1),
		"board": "wifi-fancontroller-rev4.0b", "esphome": "2026.10.1", "fw": "fake-0.1",
	} {
		if o[k] != want {
			t.Errorf("%s = %v, want %v", k, o[k], want)
		}
	}
	if s, _ := o["recording_sha256"].(string); len(s) != 64 {
		t.Errorf("recording_sha256 = %q", s)
	}
	if !strings.Contains(r.stderr, "run: wrote "+out) {
		t.Errorf("stderr %q has no summary line", r.stderr)
	}

	rec, err := recording.ReadFile(out)
	if err != nil {
		t.Fatalf("the recording does not read back: %v", err)
	}
	h := rec.Header
	if h.Board != "wifi-fancontroller-rev4.0b" || h.Port != 1 || h.SampleMS != 50 || h.Seed != nil || h.ESPHome != "2026.10.1" {
		t.Errorf("header = %+v", h)
	}
	if !isoDate.MatchString(h.Date) {
		t.Errorf("header date %q is not a day", h.Date)
	}
	if len(rec.Cmds) != 97 || len(rec.Samples) != 22700 || rec.Gaps != 0 {
		t.Errorf("%d cmds, %d samples, %d gaps", len(rec.Cmds), len(rec.Samples), rec.Gaps)
	}

	v := run(t, "fan-analyze", "verify", arcticFan, out)
	if v.exit != 0 && v.exit != 1 {
		t.Fatalf("verify exit %d: %s %s", v.exit, v.stdout, v.stderr)
	}

	noLeak(t, dev, r.stdout, r.stderr, string(readFile(t, out)), v.stdout, v.stderr)
}

// writePlan writes a plan file: the first and the last segment are rests, the others steps at 0.5 duty. dwells
// are the dwell_s values in order.
func writePlan(t *testing.T, dir, name string, dwells ...float64) string {
	t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, "name = %q\n", "t-"+name)
	for i, d := range dwells {
		role, duty := "step", 0.5
		if i == 0 || i == len(dwells)-1 {
			role, duty = "rest", 0.0
		}
		fmt.Fprintf(&b, "\n[[segment]]\nrole = %q\nduty = %g\ndwell_s = %g\n", role, duty, d)
	}
	p := filepath.Join(dir, name+".toml")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// sixSegments is a plan file of six segments and 12 s.
func sixSegments(t *testing.T, dir string) string {
	return writePlan(t, dir, "six", 2, 2, 2, 3, 2, 1)
}

// countingListener is an address that counts the connections made to it; it never answers.
func countingListener(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var n atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			c.Close()
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String(), &n
}

// noSecrets fails the test when a text holds one of secrets.
func noSecrets(t *testing.T, secrets []string, texts ...string) {
	t.Helper()
	for _, text := range texts {
		for _, s := range secrets {
			if s != "" && strings.Contains(text, s) {
				t.Errorf("output holds %q: %.300s", s, text)
			}
		}
	}
}

func addrSecrets(addr string) []string {
	host, _, _ := net.SplitHostPort(addr)
	return []string{addr, host + ":", fakeMAC, fakeName, base64.StdEncoding.EncodeToString(benchKey())}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// TestFanAnalyzeRunRefuses: every bad input is refused before the board is touched, with its code, and
// nothing is written.
func TestFanAnalyzeRunRefuses(t *testing.T) {
	dir := t.TempDir()
	key := writeBenchKey(t, dir)
	plan := writePlan(t, dir, "p", 1, 2, 1)
	t.Setenv("SIL_BENCH_KEY", "")
	short := filepath.Join(dir, "short.key")
	if err := os.WriteFile(short, []byte(base64.StdEncoding.EncodeToString(make([]byte, 31))+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		args   []string
		code   string
		detail string
	}{
		{"port 0", []string{"--port", "0", "--key-file", key}, "invalid_argument", "port"},
		{"port 5", []string{"--port", "5", "--key-file", key}, "invalid_argument", "port"},
		{"board id with a capital", []string{"--board-id", "Wifi-rev4.0b", "--key-file", key}, "invalid_argument", "board_id"},
		{"board id without a revision", []string{"--board-id", "wifi-fancontroller", "--key-file", key}, "invalid_argument", "board_id"},
		{"no key at all", nil, "invalid_argument", ""},
		{"key of 31 bytes", []string{"--key-file", short}, "invalid_argument", "key_file"},
		{"key file missing", []string{"--key-file", filepath.Join(dir, "absent.key")}, "invalid_argument", "key_file"},
		{"sample period 15", []string{"--sample-ms", "15", "--key-file", key}, "plan_invalid", "flag"},
		{"sample period 1500", []string{"--sample-ms", "1500", "--key-file", key}, "invalid_argument", "sample_ms"},
		{"batch 11", []string{"--batch", "11", "--key-file", key}, "invalid_argument", "batch"},
		{"2000 ms of samples exceeded", []string{"--sample-ms", "300", "--batch", "7", "--key-file", key}, "invalid_argument", "batch"},
		{"out is the plan file", []string{"--plan", plan, "--key-file", key, "--out", plan}, "input_write_refused", "input"},
		{"out is the key file", []string{"--key-file", key, "--out", key}, "input_write_refused", "input"},
	} {
		t.Run(c.name, func(t *testing.T) {
			addr, accepted := countingListener(t)
			out := filepath.Join(dir, "refused.ndjson")
			args := []string{"fan-analyze", "run", "--device", addr}
			args = append(args, c.args...)
			if !slicesContain(c.args, "--out") {
				args = append(args, "--out", out)
			}
			before := map[string][]byte{plan: readFile(t, plan), key: readFile(t, key)}
			r := run(t, args...)
			if r.exit != 1 || r.errCode(t) != c.code {
				t.Fatalf("exit %d code %q, want 1 %q: %s", r.exit, r.errCode(t), c.code, r.stdout)
			}
			if c.detail != "" {
				if _, ok := r.detail(t)[c.detail]; !ok {
					t.Errorf("detail %v has no %q", r.detail(t), c.detail)
				}
			}
			if n := accepted.Load(); n != 0 {
				t.Errorf("the board saw %d connections", n)
			}
			if fileExists(out) {
				t.Error("a file was written")
			}
			for p, want := range before {
				if !bytes.Equal(readFile(t, p), want) {
					t.Errorf("%s was changed", p)
				}
			}
			noSecrets(t, addrSecrets(addr), r.stdout, r.stderr)
		})
	}
}

func slicesContain(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}

// TestFanAnalyzeRunKeySources: --key-file wins over SIL_BENCH_KEY, which wins over --key; --key warns.
func TestFanAnalyzeRunKeySources(t *testing.T) {
	dir := t.TempDir()
	plan := writePlan(t, dir, "k", 1, 1.5, 1)
	good := base64.StdEncoding.EncodeToString(benchKey())
	wrong := base64.StdEncoding.EncodeToString(make([]byte, 32))
	keyFile := writeBenchKey(t, dir)
	for _, c := range []struct {
		name string
		env  string
		args []string
		warn bool
	}{
		{"--key", "", []string{"--key", good}, true},
		{"environment", good, nil, false},
		{"key file beats environment and --key", wrong, []string{"--key-file", keyFile, "--key", wrong}, true},
		{"environment beats --key", good, []string{"--key", wrong}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("SIL_BENCH_KEY", c.env)
			dev := newFakeMeter(t, meterfake.Options{})
			out := filepath.Join(dir, "ks.ndjson")
			args := append([]string{"fan-analyze", "run", "--device", dev.Addr(), "--plan", plan, "--out", out}, c.args...)
			r := run(t, args...)
			if r.exit != 0 {
				t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
			}
			if warned := strings.Contains(r.stderr, "process list"); warned != c.warn {
				t.Errorf("warning = %v, want %v: %s", warned, c.warn, r.stderr)
			}
			noLeak(t, dev, r.stdout, r.stderr, string(readFile(t, out)))
		})
	}
}

// TestFanAnalyzeRunRefusesShortDwell: a segment the one-segment lookahead cannot follow is refused before
// the dial; the bound is inclusive, the first and the last segment are exempt, and it follows the batch.
func TestFanAnalyzeRunRefusesShortDwell(t *testing.T) {
	dir := t.TempDir()
	key := writeBenchKey(t, dir)
	t.Setenv("SIL_BENCH_KEY", "")
	refuse := func(t *testing.T, plan string, extra ...string) result {
		addr, accepted := countingListener(t)
		out := filepath.Join(dir, "sd.ndjson")
		args := append([]string{"fan-analyze", "run", "--device", addr, "--plan", plan, "--key-file", key, "--out", out}, extra...)
		r := run(t, args...)
		if r.exit != 1 || r.errCode(t) != "plan_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if accepted.Load() != 0 || fileExists(out) {
			t.Error("the board was dialled or a file written")
		}
		return r
	}
	t.Run("1.45 s in the middle", func(t *testing.T) {
		plan := writePlan(t, dir, "short145", 1, 1.45, 1)
		r := refuse(t, plan, "--sample-ms", "100", "--batch", "5")
		d := r.detail(t)
		if d["segment"] != float64(2) || d["file"] != plan {
			t.Errorf("detail = %v", d)
		}
		msg := r.object(t)["error"].(map[string]any)["message"].(string)
		for _, want := range []string{"1.45 s", "1.5 s", "--sample-ms 100", "--batch 5"} {
			if !strings.Contains(msg, want) {
				t.Errorf("message %q lacks %q", msg, want)
			}
		}
	})
	t.Run("1.5 s in the middle runs", func(t *testing.T) {
		dev := newFakeMeter(t, meterfake.Options{})
		r := run(t, "fan-analyze", "run", "--device", dev.Addr(), "--plan", writePlan(t, dir, "ok15", 1, 1.5, 1), "--key-file", key, "--out", filepath.Join(dir, "ok15.ndjson"))
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
	})
	t.Run("short ends around a long middle run", func(t *testing.T) {
		dev := newFakeMeter(t, meterfake.Options{})
		r := run(t, "fan-analyze", "run", "--device", dev.Addr(), "--plan", writePlan(t, dir, "ends", 0.5, 6, 0.5), "--key-file", key, "--out", filepath.Join(dir, "ends.ndjson"))
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
	})
	t.Run("the bound follows the batch", func(t *testing.T) {
		r := refuse(t, writePlan(t, dir, "b10", 1, 1.5, 1), "--sample-ms", "100", "--batch", "10")
		msg := r.object(t)["error"].(map[string]any)["message"].(string)
		if !strings.Contains(msg, "2 s") || !strings.Contains(msg, "--batch 10") {
			t.Errorf("message %q", msg)
		}
	})
}

// TestFanAnalyzeRunBoardFailures: every way the board cannot carry a measurement ends with its code and
// exit class, nothing at --out and nothing of the board in the output.
func TestFanAnalyzeRunBoardFailures(t *testing.T) {
	dir := t.TempDir()
	key := writeBenchKey(t, dir)
	plan := sixSegments(t, dir)
	t.Setenv("SIL_BENCH_KEY", "")
	check := func(t *testing.T, addr string, exit int, code string, extra ...string) result {
		t.Helper()
		out := filepath.Join(t.TempDir(), "bf.ndjson")
		args := append([]string{"fan-analyze", "run", "--device", addr, "--plan", plan, "--key-file", key, "--out", out}, extra...)
		r := run(t, args...)
		if r.exit != exit || r.errCode(t) != code {
			t.Fatalf("exit %d code %q, want %d %q: %s", r.exit, r.errCode(t), exit, code, r.stdout)
		}
		if fileExists(out) {
			t.Error("a file was written")
		}
		noSecrets(t, addrSecrets(addr), r.stdout, r.stderr)
		return r
	}
	t.Run("closed port", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		ln.Close()
		check(t, addr, 2, "board_unreachable")
	})
	t.Run("plaintext board", func(t *testing.T) {
		srv := apitest.NewServer(t, benchKey(), apitest.ServerOptions{Name: fakeName, MAC: fakeMAC, Plaintext: true})
		check(t, srv.Addr(), 2, "plaintext_api")
	})
	t.Run("wrong key", func(t *testing.T) {
		wrong := make([]byte, 32)
		dev := meterfake.New(t, arcticParams(t), 21, wrong, meterfake.Options{Name: fakeName, MAC: fakeMAC})
		check(t, dev.Addr(), 2, "handshake_rejected")
	})
	t.Run("missing entity", func(t *testing.T) {
		dev := newFakeMeter(t, meterfake.Options{OmitEntity: "Meter Events"})
		check(t, dev.Addr(), 1, "board_firmware_mismatch")
	})
	t.Run("device ends the plan early", func(t *testing.T) {
		dev := newFakeMeter(t, meterfake.Options{EndEarlyAt: 3})
		r := check(t, dev.Addr(), 1, "measurement_invalid")
		if r.detail(t)["segment"] != float64(3) {
			t.Errorf("detail = %v", r.detail(t))
		}
	})
	t.Run("device restarts", func(t *testing.T) {
		dev := newFakeMeter(t, meterfake.Options{RebootAt: preflightSpan + 5*time.Second})
		check(t, dev.Addr(), 2, "board_unreachable")
	})
	t.Run("interrupted", func(t *testing.T) {
		tuneRun(t, 0, 300*time.Millisecond)
		dev := newFakeMeter(t, meterfake.Options{Silent: true, SilentAfter: preflightSpan + 5*time.Second})
		out := filepath.Join(t.TempDir(), "int.ndjson")
		var so, se bytes.Buffer
		done := make(chan int, 1)
		go func() {
			done <- Execute([]string{"fan-analyze", "run", "--device", dev.Addr(), "--plan", plan, "--key-file", key, "--out", out}, &so, &se)
		}()
		real := clock.NewReal()
		ctx, cancel := clock.WithTimeout(context.Background(), real, 30*time.Second)
		defer cancel()
		select {
		case <-dev.Silenced(): // Execute has installed its signal handler: it is dialling and measuring
		case <-ctx.Done():
			t.Fatal("the board never went silent")
		}
		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		var exit int
		select {
		case exit = <-done:
		case <-ctx.Done():
			t.Fatal("run did not end after SIGINT")
		}
		r := result{so.String(), se.String(), exit}
		if exit != 1 || r.errCode(t) != "measurement_invalid" || r.detail(t)["reason"] != "interrupted" {
			t.Fatalf("exit %d: %s", exit, r.stdout)
		}
		if _, ok := r.detail(t)["segment"]; !ok {
			t.Errorf("detail %v names no segment", r.detail(t))
		}
		if fileExists(out) {
			t.Error("a file was written")
		}
		idleAfterDisconnect(t, dev)
		noSecrets(t, addrSecrets(dev.Addr()), r.stdout, r.stderr)
	})
}

// countKind counts the lines of an NDJSON recording of kind k.
func countKind(data []byte, k string) int {
	return bytes.Count(data, []byte(`"k":"`+k+`"`))
}

// leftAtFullSpeed checks the command log of the fake: the last command of the run client was an X that
// arrived while the client was connected, and the fans were all at 100 % at the moment the client went away.
// The disconnect fail-safe then idles the board at 0 %.
func leftAtFullSpeed(t *testing.T, dev *meterfake.Device) {
	t.Helper()
	// The fake logs the disconnect and then runs its fail-safe, both after the run has returned: wait for the
	// 0 % first, so the disconnect entry is in the log when it is read.
	idleAfterDisconnect(t, dev)
	log := dev.CommandLog()
	if len(log) < 2 {
		t.Fatalf("command log %v is too short", log)
	}
	gone := log[len(log)-1]
	if gone.Connected || gone.Text != "" {
		t.Fatalf("the last log entry is %+v, want the disconnect", gone)
	}
	if gone.Duties != [4]float64{1, 1, 1, 1} {
		t.Errorf("duties %v when the client went away, want all 1.0", gone.Duties)
	}
	x := log[len(log)-2]
	if x.Text != "X" || !x.Connected {
		t.Errorf("the command before the disconnect is %+v, want X while connected", x)
	}
}

// idleAfterDisconnect waits up to 3 s for the fake's disconnect fail-safe to set every port to 0 %.
func idleAfterDisconnect(t *testing.T, dev *meterfake.Device) {
	t.Helper()
	real := clock.NewReal()
	ctx, cancel := clock.WithTimeout(context.Background(), real, 3*time.Second)
	defer cancel()
	for dev.Duties() != [4]float64{} {
		if real.Sleep(ctx, 5*time.Millisecond) != nil {
			t.Fatalf("duties %v after the client was gone, want all 0", dev.Duties())
		}
	}
}

// sigint sends SIGINT to the test process; Execute's signal context is the only handler then.
func sigint(t *testing.T) {
	t.Helper()
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
}

// TestFanAnalyzeRunAbort: a run that ends before its plan did (an interrupt, a board error, a board that
// does not acknowledge the stop) commands 100 % on all ports before it disconnects (D-18), keeps what it
// recorded in <out>.invalid and writes nothing at --out.
func TestFanAnalyzeRunAbort(t *testing.T) {
	key := writeBenchKey(t, t.TempDir())
	t.Setenv("SIL_BENCH_KEY", "")

	t.Run("interrupted", func(t *testing.T) {
		tuneRun(t, 0, 0)
		dir := t.TempDir()
		dev := newFakeMeter(t, meterfake.Options{})
		out := filepath.Join(dir, "int.ndjson")
		var so, se bytes.Buffer
		done := make(chan int, 1)
		go func() {
			done <- Execute([]string{"fan-analyze", "run", "--device", dev.Addr(), "--plan", "holdout", "--key-file", key, "--out", out}, &so, &se)
		}()
		real := clock.NewReal()
		ctx, cancel := clock.WithTimeout(context.Background(), real, 60*time.Second)
		defer cancel()
		for { // the host has queued segment 11: it is inside segment 10
			queued := false
			for _, c := range dev.Commands() {
				queued = queued || strings.HasPrefix(c, "Q,11,")
			}
			if queued {
				break
			}
			if real.Sleep(ctx, 2*time.Millisecond) != nil {
				t.Fatal("the plan never reached segment 11")
			}
		}
		sigint(t)
		var exit int
		select {
		case exit = <-done:
		case <-ctx.Done():
			t.Fatal("run did not end after SIGINT")
		}
		r := result{so.String(), se.String(), exit}
		if exit != 1 || r.errCode(t) != "measurement_invalid" {
			t.Fatalf("exit %d code %q: %s", exit, r.errCode(t), r.stdout)
		}
		d := r.detail(t)
		seg, _ := d["segment"].(float64)
		if d["reason"] != "interrupted" || seg < 9 || seg > 12 || d["invalid_out"] != out+".invalid" {
			t.Errorf("detail = %v", d)
		}
		if fileExists(out) {
			t.Error("--out was written")
		}
		data := readFile(t, out+".invalid")
		if n := countKind(data, "cmd"); n < 9 || n > 12 || countKind(data, "hdr") != 1 || countKind(data, "s") == 0 {
			t.Errorf(".invalid has %d cmd lines, %d samples", countKind(data, "cmd"), countKind(data, "s"))
		}
		leftAtFullSpeed(t, dev)
		noLeak(t, dev, r.stdout, r.stderr, string(data))
	})

	t.Run("board error", func(t *testing.T) {
		tuneRun(t, 0, 0)
		dir := t.TempDir()
		dev := newFakeMeter(t, meterfake.Options{EndEarlyAt: 3})
		out := filepath.Join(dir, "be.ndjson")
		r := run(t, "fan-analyze", "run", "--device", dev.Addr(), "--plan", sixSegments(t, dir), "--key-file", key, "--out", out)
		if r.exit != 1 || r.errCode(t) != "measurement_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		d := r.detail(t)
		if d["segment"] != float64(3) || d["invalid_out"] != out+".invalid" {
			t.Errorf("detail = %v", d)
		}
		if fileExists(out) {
			t.Error("--out was written")
		}
		data := readFile(t, out+".invalid")
		if n := countKind(data, "cmd"); n != 3 {
			t.Errorf(".invalid has %d cmd lines, want the 3 segments that were complete", n)
		}
		if strings.Contains(r.stderr, "did not acknowledge") {
			t.Errorf("stderr %q reports a missing acknowledgement", r.stderr)
		}
		leftAtFullSpeed(t, dev)
		noLeak(t, dev, r.stdout, r.stderr, string(data))
	})

	t.Run("unacknowledged", func(t *testing.T) {
		tuneRun(t, 0, 300*time.Millisecond)
		dir := t.TempDir()
		dev := newFakeMeter(t, meterfake.Options{EndEarlyAt: 3, NoAbortAck: true})
		out := filepath.Join(dir, "ua.ndjson")
		r := run(t, "fan-analyze", "run", "--device", dev.Addr(), "--plan", sixSegments(t, dir), "--key-file", key, "--out", out)
		if r.exit != 1 || r.errCode(t) != "measurement_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if !strings.Contains(r.stderr, "did not acknowledge 100 %") || !strings.Contains(r.stderr, "disconnect fail-safe") {
			t.Errorf("stderr %q does not say the board's own fail-safe applies", r.stderr)
		}
		if fileExists(out) {
			t.Error("--out was written")
		}
		leftAtFullSpeed(t, dev)
		noLeak(t, dev, r.stdout, r.stderr)
	})
}

// gapPlan is a plan of 24 s: a rest of 2 s, five steps of 4 s at one duty, a rest of 2 s. Its only duty
// changes are at 2 s and at 22 s; at 50 ms that is 480 samples.
func gapPlan(t *testing.T, dir string) string {
	return writePlan(t, dir, "gap", 2, 4, 4, 4, 4, 4, 2)
}

// drops lists n publish numbers from first, step apart.
func drops(first, step, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = first + i*step
	}
	return out
}

// violationRules lists the rules in the violations of a measurement_invalid detail.
func violationRules(t *testing.T, r result) []string {
	t.Helper()
	list, _ := r.detail(t)["violations"].([]any)
	var out []string
	for _, v := range list {
		out = append(out, v.(map[string]any)["rule"].(string))
	}
	return out
}

// TestFanAnalyzeRunGaps: a recording with too many holes, a hole next to a duty step, or counts on another
// port is refused as measurement_invalid with the violations listed, kept as <out>.invalid and never written
// to --out; a few holes stay holes in the written recording (D-15).
func TestFanAnalyzeRunGaps(t *testing.T) {
	key := writeBenchKey(t, t.TempDir())
	t.Setenv("SIL_BENCH_KEY", "")
	tuneRun(t, 0, 0)
	runGap := func(t *testing.T, o meterfake.Options, extra ...string) (result, string, *meterfake.Device) {
		dir := t.TempDir()
		dev := newFakeMeter(t, o)
		out := filepath.Join(dir, "gap.ndjson")
		args := append([]string{"fan-analyze", "run", "--device", dev.Addr(), "--plan", gapPlan(t, dir), "--sample-ms", "50", "--batch", "2",
			"--key-file", key, "--out", out}, extra...)
		return run(t, args...), out, dev
	}
	refused := func(t *testing.T, r result, out string, dev *meterfake.Device, rules ...string) {
		t.Helper()
		if r.exit != 1 || r.errCode(t) != "measurement_invalid" {
			t.Fatalf("exit %d code %q: %s %s", r.exit, r.errCode(t), r.stdout, r.stderr)
		}
		if got := strings.Join(violationRules(t, r), ","); got != strings.Join(rules, ",") {
			t.Errorf("violation rules = [%s], want [%s]: %s", got, strings.Join(rules, ","), r.stdout)
		}
		if fileExists(out) {
			t.Error("--out was written")
		}
		if r.detail(t)["invalid_out"] != out+".invalid" {
			t.Errorf("detail = %v", r.detail(t))
		}
		inv, err := recording.ReadFile(out + ".invalid")
		if err != nil || len(inv.Cmds) != 7 {
			t.Errorf(".invalid does not read back as the complete recording: %v", err)
		}
		leftAtFullSpeed(t, dev)
		noLeak(t, dev, r.stdout, r.stderr, string(readFile(t, out+".invalid")))
	}

	t.Run("3 percent loss", func(t *testing.T) {
		r, out, dev := runGap(t, meterfake.Options{DropPublishes: drops(60, 20, 8)}) // 8 x 2 of 480 samples
		refused(t, r, out, dev, "fraction")
		inv, _ := recording.ReadFile(out + ".invalid")
		if inv.Gaps != 16 {
			t.Errorf(".invalid has %d gaps, want 16", inv.Gaps)
		}
	})
	t.Run("the limit is a flag", func(t *testing.T) {
		r, out, _ := runGap(t, meterfake.Options{DropPublishes: drops(60, 20, 8)}, "--gap-max-fraction", "0.05")
		if r.exit != 0 || !fileExists(out) {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
	})
	t.Run("1 percent loss keeps its holes", func(t *testing.T) {
		r, out, dev := runGap(t, meterfake.Options{DropPublishes: []int{100, 150}})
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		rec, err := recording.ReadFile(out)
		if err != nil || rec.Gaps != 4 || len(rec.Samples) != 476 {
			t.Fatalf("the written recording has %d gaps, %d samples (%v), want the 4 missing samples left out", rec.Gaps, len(rec.Samples), err)
		}
		g := r.object(t)["gaps"].(map[string]any)
		if g["holes"] != float64(2) || g["missing"] != float64(4) || g["longest_s"] != 0.1 {
			t.Errorf("gaps = %v", g)
		}
		if f := g["fraction"].(float64); f < 0.008 || f > 0.0085 {
			t.Errorf("fraction = %g", f)
		}
		if fileExists(out + ".invalid") {
			t.Error("a good run left an .invalid file")
		}
		noLeak(t, dev, r.stdout, r.stderr, string(readFile(t, out)))
	})
	t.Run("a hole after a duty step", func(t *testing.T) {
		r, out, dev := runGap(t, meterfake.Options{DropPublishes: []int{21}}) // samples at 2.05 s and 2.10 s, the step is at 2 s
		// the hole lies in the 2 s after the step to segment 1 and, the first rest being only 2 s long, at the end
		// of the window of segment 0, which is entered from EntryDuty (1.0): two transient violations (07-14).
		refused(t, r, out, dev, "transient", "transient")
		list := r.detail(t)["violations"].([]any)
		var segs []float64
		for _, v := range list {
			segs = append(segs, v.(map[string]any)["segment"].(float64))
		}
		if len(segs) != 2 || segs[0] != 0 || segs[1] != 1 {
			t.Errorf("violation segments = %v, want [0 1]: %v", segs, list)
		}
	})
	t.Run("counts on another port", func(t *testing.T) {
		// port 3 starts counting after the preflight, which would refuse the run before the plan
		r, out, dev := runGap(t, meterfake.Options{OtherPortPulsesPerS: [4]float64{0, 0, 25, 0}, OtherPortFrom: preflightSpan + time.Second})
		refused(t, r, out, dev, "other_port")
		if msg := r.object(t)["error"].(map[string]any)["message"].(string); !strings.Contains(msg, "port 3") {
			t.Errorf("message %q does not name port 3", msg)
		}
	})
	t.Run("flags are checked", func(t *testing.T) {
		for _, a := range [][]string{{"--gap-max-fraction", "1"}, {"--gap-max-fraction", "-0.1"}, {"--gap-max-hole", "-1s"}, {"--gap-transient-step", "1.5"}} {
			addr, accepted := countingListener(t)
			r := run(t, append([]string{"fan-analyze", "run", "--device", addr, "--key-file", key, "--out", filepath.Join(t.TempDir(), "x")}, a...)...)
			if r.exit != 1 || r.errCode(t) != "invalid_argument" || accepted.Load() != 0 {
				t.Errorf("%v: exit %d code %q, %d connections", a, r.exit, r.errCode(t), accepted.Load())
			}
		}
	})
}

// TestFanAnalyzeRunCrossCheck: the result reports, for each top segment, the stock readings of the chosen
// port against the device count rate; a board without a stock channel on the port reports null with the reason
// (D-16).
func TestFanAnalyzeRunCrossCheck(t *testing.T) {
	key := writeBenchKey(t, t.TempDir())
	t.Setenv("SIL_BENCH_KEY", "")
	tuneRun(t, 0, 0)
	t.Run("holdout on port 1", func(t *testing.T) {
		dev := newFakeMeter(t, meterfake.Options{})
		r := run(t, "fan-analyze", "run", "--device", dev.Addr(), "--plan", "holdout", "--key-file", key, "--out", filepath.Join(t.TempDir(), "cc.ndjson"))
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		list, ok := o["cross_check"].([]any)
		tops := 0
		for _, s := range measure.HoldoutPlan().Segments {
			if s.Role == recording.RoleTop {
				tops++
			}
		}
		if !ok || len(list) != tops || tops == 0 {
			t.Fatalf("cross_check = %v, want %d entries", o["cross_check"], tops)
		}
		for _, e := range list {
			m := e.(map[string]any)
			d, ok := m["diff_pct"].(float64)
			if !ok || d < -3 || d > 3 || m["stock_rpm"] == nil || m["count_rpm"] == nil || m["readings"].(float64) < 3 {
				t.Errorf("entry %v: the stock reading and the count rate should agree within 3 %%", m)
			}
		}
		if o["cross_check_reason"] != nil {
			t.Errorf("cross_check_reason = %v", o["cross_check_reason"])
		}
	})
	t.Run("no stock sensor on the port", func(t *testing.T) {
		dev := newFakeMeter(t, meterfake.Options{Port: 2, StockPorts: []int{1}})
		dir := t.TempDir()
		r := run(t, "fan-analyze", "run", "--device", dev.Addr(), "--port", "2", "--plan", sixSegments(t, dir), "--key-file", key, "--out", filepath.Join(dir, "cc2.ndjson"))
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		if v, present := o["cross_check"]; !present || v != nil || o["cross_check_reason"] != "no_stock_channel" {
			t.Errorf("cross_check = %v (present %v), reason %v", v, present, o["cross_check_reason"])
		}
	})
}

// TestFanAnalyzeRunDeadLink (07-07 finding): a board that stops talking without closing the connection (a cut
// cable, a power loss) ends the run as board_unreachable (reason stale, exit 2) after the stale timeout instead
// of hanging; the partial recording is kept as <out>.invalid, --out is not written, and the run still tries to
// command 100 % and says when the board does not answer.
func TestFanAnalyzeRunDeadLink(t *testing.T) {
	key := writeBenchKey(t, t.TempDir())
	t.Setenv("SIL_BENCH_KEY", "")
	tuneRun(t, 400*time.Millisecond, 250*time.Millisecond)
	dir := t.TempDir()
	dev := newFakeMeter(t, meterfake.Options{Silent: true, SilentAfter: preflightSpan + 5*time.Second})
	out := filepath.Join(dir, "dead.ndjson")
	r := run(t, "fan-analyze", "run", "--device", dev.Addr(), "--plan", sixSegments(t, dir), "--key-file", key, "--out", out)
	if r.exit != 2 || r.errCode(t) != "board_unreachable" {
		t.Fatalf("exit %d code %q, want 2 board_unreachable: %s", r.exit, r.errCode(t), r.stdout)
	}
	d := r.detail(t)
	if d["reason"] != "stale" || d["invalid_out"] != out+".invalid" {
		t.Errorf("detail = %v", d)
	}
	if fileExists(out) {
		t.Error("--out was written")
	}
	if n := countKind(readFile(t, out+".invalid"), "cmd"); n < 1 || n > 3 {
		t.Errorf(".invalid has %d cmd lines, want the segments complete before the board went silent", n)
	}
	if !strings.Contains(r.stderr, "did not acknowledge 100 %") {
		t.Errorf("stderr %q does not say the stop was not acknowledged", r.stderr)
	}
	// The connection is closed by the run, and the fake then runs its own fail-safe.
	idleAfterDisconnect(t, dev)
	noLeak(t, dev, r.stdout, r.stderr, string(readFile(t, out+".invalid")))
}

// TestFanAnalyzeRunPreflight: run refuses to start unless the chosen port shows a plausible fan and the other
// ports are quiet (D-19, SC5). A refusal is measurement_invalid with the readings, writes neither --out nor
// .invalid, and leaves the board at 100 % after an X.
func TestFanAnalyzeRunPreflight(t *testing.T) {
	key := writeBenchKey(t, t.TempDir())
	t.Setenv("SIL_BENCH_KEY", "")
	tuneRun(t, 0, 0)
	const fan2 = "../../testdata/fans-v2/analyze-fan2.toml" // 2900 rpm: the Arctic fake is far outside its band

	t.Run("the base fan on port 1 passes and the result reports the reading", func(t *testing.T) {
		dir := t.TempDir()
		dev := newFakeMeter(t, meterfake.Options{})
		r := run(t, "fan-analyze", "run", "--device", dev.Addr(), "--plan", sixSegments(t, dir), "--base", arcticFan, "--key-file", key, "--out", filepath.Join(dir, "p.ndjson"))
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		pf := r.object(t)["preflight"].(map[string]any)
		band := pf["band"].([]any)
		rpm := pf["rpm"].(float64)
		if pf["port"] != float64(1) || band[0].(float64) != 0.7*1800 || band[1].(float64) != 1.3*1800 || rpm < 1500 || rpm > 2100 || pf["settled"] != true {
			t.Errorf("preflight = %v", pf)
		}
		if o := pf["others"].(map[string]any); len(o) != 3 || o["2"] != float64(0) || o["3"] != float64(0) || o["4"] != float64(0) {
			t.Errorf("others = %v", o)
		}
		leftAtFullSpeed(t, dev)
	})

	refused := func(t *testing.T, args []string, dev *meterfake.Device, out string) result {
		t.Helper()
		dir := t.TempDir()
		a := append([]string{"fan-analyze", "run", "--device", dev.Addr(), "--plan", sixSegments(t, dir), "--key-file", key, "--out", out}, args...)
		r := run(t, a...)
		if r.exit != 1 || r.errCode(t) != "measurement_invalid" {
			t.Fatalf("exit %d code %q: %s %s", r.exit, r.errCode(t), r.stdout, r.stderr)
		}
		if fileExists(out) || fileExists(out+".invalid") {
			t.Error("a refused preflight wrote a file")
		}
		for _, c := range dev.Commands() {
			if strings.HasPrefix(c, "Q,0,") {
				t.Errorf("the plan was queued after a refused preflight: %v", dev.Commands())
			}
		}
		leftAtFullSpeed(t, dev)
		noLeak(t, dev, r.stdout, r.stderr)
		return r
	}

	t.Run("an empty port", func(t *testing.T) {
		dev := newFakeMeter(t, meterfake.Options{}) // the fan is on port 1
		out := filepath.Join(t.TempDir(), "empty.ndjson")
		r := refused(t, []string{"--port", "2"}, dev, out)
		pf := r.detail(t)["preflight"].(map[string]any)
		if pf["port"] != float64(2) || pf["rpm"] != float64(0) || pf["reason"] != "band" {
			t.Errorf("preflight = %v", pf)
		}
		if o := pf["others"].(map[string]any); o["1"].(float64) == 0 {
			t.Errorf("others = %v: the fan on port 1 counted", o)
		}
		if msg := r.object(t)["error"].(map[string]any)["message"].(string); !strings.Contains(msg, "port 2 reads 0 rpm") || !strings.Contains(msg, "port 1 counted") {
			t.Errorf("message %q", msg)
		}
	})
	t.Run("a fan outside the base fan's band", func(t *testing.T) {
		dev := newFakeMeter(t, meterfake.Options{})
		r := refused(t, []string{"--base", fan2}, dev, filepath.Join(t.TempDir(), "band.ndjson"))
		pf := r.detail(t)["preflight"].(map[string]any)
		if rpm := pf["rpm"].(float64); rpm < 1500 || rpm > 2100 || pf["reason"] != "band" || pf["band"].([]any)[0].(float64) != 0.7*2900 {
			t.Errorf("preflight = %v", pf)
		}
	})
	t.Run("another port that counts", func(t *testing.T) {
		dev := newFakeMeter(t, meterfake.Options{OtherPortPulsesPerS: [4]float64{0, 30, 0, 0}})
		r := refused(t, nil, dev, filepath.Join(t.TempDir(), "other.ndjson"))
		pf := r.detail(t)["preflight"].(map[string]any)
		if pf["reason"] != "others" || pf["others"].(map[string]any)["2"].(float64) < 30 {
			t.Errorf("preflight = %v", pf)
		}
		if msg := r.object(t)["error"].(map[string]any)["message"].(string); !strings.Contains(msg, "port 2 counted") {
			t.Errorf("message %q", msg)
		}
	})
	t.Run("a speed that does not settle in the bound", func(t *testing.T) {
		dev := newFakeMeter(t, meterfake.Options{})
		r := refused(t, []string{"--preflight-settle-max", "3s"}, dev, filepath.Join(t.TempDir(), "settle.ndjson"))
		pf := r.detail(t)["preflight"].(map[string]any)
		if pf["reason"] != "settle" || len(pf["readings"].([]any)) != 3 || pf["settled"] != false {
			t.Errorf("preflight = %v", pf)
		}
	})
	t.Run("the band flags move the band", func(t *testing.T) {
		dir := t.TempDir()
		dev := newFakeMeter(t, meterfake.Options{})
		args := []string{"--preflight-min-rpm", "2500", "--preflight-max-rpm", "3000"}
		refused(t, args, dev, filepath.Join(dir, "flags.ndjson"))
		dev = newFakeMeter(t, meterfake.Options{})
		r := run(t, "fan-analyze", "run", "--device", dev.Addr(), "--plan", sixSegments(t, dir), "--preflight-min-rpm", "1000", "--key-file", key, "--out", filepath.Join(dir, "ok.ndjson"))
		if r.exit != 0 {
			t.Errorf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
	})

	t.Run("inputs and flags are checked before the board is touched", func(t *testing.T) {
		dir := t.TempDir()
		bad := filepath.Join(dir, "bad.toml")
		if err := os.WriteFile(bad, []byte(strings.Replace(string(readFile(t, arcticFan)), "\n[sources]", "\nbogus = 1\n\n[sources]", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		base := filepath.Join(dir, "base.toml")
		if err := os.WriteFile(base, readFile(t, arcticFan), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			name string
			args []string
			out  string
			exit int
			code string
		}{
			{"out is the base", []string{"--base", base}, base, 1, "input_write_refused"},
			{"base unreadable", []string{"--base", filepath.Join(dir, "absent.toml")}, "", 1, "invalid_argument"},
			{"base rejected by the loader", []string{"--base", bad}, "", 1, "fan_toml_invalid"},
			{"tolerance 0", []string{"--preflight-tolerance", "0"}, "", 1, "invalid_argument"},
			{"tolerance 1", []string{"--preflight-tolerance", "1"}, "", 1, "invalid_argument"},
			{"min above max", []string{"--preflight-min-rpm", "900", "--preflight-max-rpm", "800"}, "", 1, "invalid_argument"},
			{"window 500 ms", []string{"--preflight-window", "500ms"}, "", 1, "invalid_argument"},
			{"settle 1 s", []string{"--preflight-settle", "1s"}, "", 1, "invalid_argument"},
			{"settle above its bound", []string{"--preflight-settle", "10s", "--preflight-settle-max", "5s"}, "", 1, "invalid_argument"},
		} {
			t.Run(c.name, func(t *testing.T) {
				addr, accepted := countingListener(t)
				out := c.out
				if out == "" {
					out = filepath.Join(dir, "x.ndjson")
				}
				before := readFile(t, base)
				r := run(t, append([]string{"fan-analyze", "run", "--device", addr, "--key-file", key, "--out", out}, c.args...)...)
				if r.exit != c.exit || r.errCode(t) != c.code {
					t.Fatalf("exit %d code %q, want %d %q: %s", r.exit, r.errCode(t), c.exit, c.code, r.stdout)
				}
				if accepted.Load() != 0 || !bytes.Equal(readFile(t, base), before) {
					t.Errorf("the board saw %d connections, or the base changed", accepted.Load())
				}
			})
		}
	})
}
