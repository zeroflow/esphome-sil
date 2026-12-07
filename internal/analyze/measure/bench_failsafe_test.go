package measure

// Bench-gated fail-safe spike S4 (plan 07-07, MEAS-01, MEAS-02, D-18): on the real measuring board, with
// no host attached, every fan goes to 0 % when the client goes away (killed, silent) and on boot, the host's
// stop X (abort) holds every fan at 100 %, the firmware writes no flash, and a stray connection can neither
// hold the board nor trip it. The levels follow change meter-idle-zero (2026-12-07); before it every
// fail-safe went to 100 %.
// The tests skip cleanly when SIL_BENCH_DEVICE is unset (D-04). The device address and the key come from
// the environment only (see analyze/README.md, "Bench environment file"); nothing here names them.
//
//	set -a; . "${XDG_CONFIG_HOME:-$HOME/.config}/sil/bench.env"; set +a
//	SIL_BENCH_OUT=<scratch dir with S0.json> go test -count=1 -timeout 30m -v -run '^TestBenchFailsafeDisconnect$' ./internal/analyze/measure/
//
// The client that gets killed or stopped is a child process: the test binary re-runs itself as
// TestBenchHelperClient (env SIL_BENCH_HELPER=hold:<port>:<duty>:<dwell_ms>). It prints one line per sample
// batch (`last_t=<t_us> n1=<count> seg=<seg>`), the parent reads them through a pipe. Every child is killed
// (SIGKILL, also when stopped) and reaped in t.Cleanup. "Back at 100 %" (after X) means: the port 1 rpm over
// the trailing 0.5 s of device time is at least 90 % of the S0 reading (a 1 s window is recorded as well).
// Every limit is inclusive. A missed limit fails its test after the JSON result was written, with its
// route id (07-07 planning notes), and changes nothing in the firmware, the limits or the tests.
//
// Criterion (maintainer decision after the first S4b run, recorded in 07-SPIKES.md as a deviation): the
// limits of S4(a), (b) and (c) are judged on the board's applied output level k, which every record
// carries (what the firmware wrote to the ledc output): k must be at 0 within 3 s (b), at max within 2 s
// (c) of the fail-safe, and at 0 in every record from the first one after a boot (a) and after the silent
// link's fail-safe (d). The ACFAN00350A needs about 10 s to reach 90 % of its 100 % speed whatever the board
// does, so after X the fan's own time to 90 % is measured and recorded as a property of this fan, not
// judged. What is still asserted of the fan is that its speed moves steadily the commanded way: after (c)
// no 1 s window fully after the fail-safe reads more than riseTol rpm below the best such window before it
// (it rises), after (b) none reads more than riseTol rpm above the lowest such window before it (it slows).

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
	"github.com/zeroflow/esphome-sil/internal/apiclient"
	"github.com/zeroflow/esphome-sil/internal/clock"
)

const (
	helperEnv = "SIL_BENCH_HELPER"

	// Limits of S4 (inclusive).
	failsafeDisconnectLimit = 3 * time.Second   // S4(b): kill -9, fs=disconnect to k at 0
	failsafeAbortLimit      = 2 * time.Second   // S4(c): X, fs=abort to k at max
	failsafeSilentLimit     = 155 * time.Second // S4(d): last client record to fs=disconnect

	failsafeFrac = 0.9 // back at 100 % means at least this share of the S0 reading
	slowFrac     = 0.5 // a held 0.2 must pull the fan below this share first

	// postWindow is how long the records are followed after a fail-safe: the limits are 2 s and 3 s, the rest
	// is informational (how long the fan itself takes to reach 90 % after X, or to slow down after (b)).
	postWindow = 20 * time.Second

	recoverWin  = 500 * time.Millisecond
	recoverWin1 = time.Second
	slowWin     = 2 * time.Second

	// riseWin and riseTol: the steady-rise check (and its mirror, the steady fall). One tach pulse is 30 rpm in a 1 s window and the
	// runs showed a drop of one pulse between neighbouring windows at most, so a drop of up to 60 rpm
	// (two pulses, 3 % of the S0 reading) below the best earlier window is counted as tach noise.
	riseWin = time.Second
	riseTol = 60.0
)

// ---- pure helpers (unit tested without a board) ----

// samp is one sample record reduced to port 1: device time (us), cumulative count, segment.
type samp struct {
	T   int64
	N   int64
	Seg int
	K   uint32 // the applied level the board reports (0 after boot or disconnect, max after X)
}

func sampsOf(recs []benchRec, p int) []samp {
	out := make([]samp, len(recs))
	for i, r := range recs {
		out[i] = samp{T: r.T, N: r.N[p], Seg: r.Seg, K: r.K}
	}
	return out
}

// cumAtS is the cumulative count at device time t, interpolated linearly between the two samples around t.
func cumAtS(s []samp, t int64) float64 {
	i := sort.Search(len(s), func(i int) bool { return s[i].T >= t })
	switch {
	case i == len(s):
		return float64(s[len(s)-1].N)
	case s[i].T == t || i == 0:
		return float64(s[i].N)
	}
	a, c := s[i-1], s[i]
	f := float64(t-a.T) / float64(c.T-a.T)
	return float64(a.N) + f*float64(c.N-a.N)
}

// rpmS is the mean rpm over [t0, t1] device us at 2 pulses per revolution.
func rpmS(s []samp, t0, t1 int64) float64 {
	return (cumAtS(s, t1) - cumAtS(s, t0)) / (float64(t1-t0) / 1e6) * 60 / 2
}

// trailingRPM is the rpm over the last win us of s; ok is false when s does not cover win.
func trailingRPM(s []samp, win int64) (float64, bool) {
	if len(s) < 2 {
		return 0, false
	}
	end := s[len(s)-1].T
	if s[0].T > end-win {
		return 0, false
	}
	return rpmS(s, end-win, end), true
}

// recoveryDelay is the first sample time T >= tFS whose trailing window [T-win, T] (fully inside s) reads
// at least frac*ref rpm, minus tFS, in us. ok is false when no such sample exists.
func recoveryDelay(s []samp, tFS int64, ref, frac float64, win int64) (delay int64, ok bool) {
	if len(s) < 2 {
		return 0, false
	}
	for _, r := range s {
		if r.T < tFS || r.T-win < s[0].T {
			continue
		}
		if rpmS(s, r.T-win, r.T) >= frac*ref {
			return r.T - tFS, true
		}
	}
	return 0, false
}

// riseDrop is the largest drop, in rpm, of a 1 s window (ending at a record T with T-win >= tFS and
// T <= until) below the highest such window before it. n is the number of windows. A fan that rises steadily
// after a fail-safe has a drop within the tach noise.
func riseDrop(s []samp, tFS, until, win int64) (drop float64, n int) {
	best := 0.0
	for _, r := range s {
		if r.T-win < tFS || r.T > until || r.T-win < s[0].T {
			continue
		}
		v := rpmS(s, r.T-win, r.T)
		if n == 0 || v > best {
			best = v
		}
		if best-v > drop {
			drop = best - v
		}
		n++
	}
	return drop, n
}

// fallRise is the mirror of riseDrop: the largest rise, in rpm, of a 1 s window above the lowest such window
// before it. A fan that slows steadily after a fail-safe to 0 % has a rise within the tach noise.
func fallRise(s []samp, tFS, until, win int64) (rise float64, n int) {
	low := 0.0
	for _, r := range s {
		if r.T-win < tFS || r.T > until || r.T-win < s[0].T {
			continue
		}
		v := rpmS(s, r.T-win, r.T)
		if n == 0 || v < low {
			low = v
		}
		if v-low > rise {
			rise = v - low
		}
		n++
	}
	return rise, n
}

// allAtLevel reports whether every record at or after t carries the applied level k, and how many there are.
func allAtLevel(s []samp, t int64, k uint32) (ok bool, n int) {
	ok = true
	for _, r := range s {
		if r.T < t {
			continue
		}
		n++
		if r.K != k {
			ok = false
		}
	}
	return ok && n > 0, n
}

// parseHelperLine reads `last_t=<t_us> n1=<count> seg=<seg>` of the helper child.
func parseHelperLine(line string) (samp, bool) {
	var s samp
	n, err := fmt.Sscanf(strings.TrimSpace(line), "last_t=%d n1=%d seg=%d", &s.T, &s.N, &s.Seg)
	return s, err == nil && n == 3
}

var syncRE = regexp.MustCompile(`Writing (\d+) items: (\d+) cached, (\d+) written, (\d+) failed`)

// syncLine is the numbers of an ESP32Preferences::sync log line.
type syncLine struct {
	Items, Cached, Written, Failed int
}

func parseSync(msg string) (syncLine, bool) {
	m := syncRE.FindStringSubmatch(msg)
	if m == nil {
		return syncLine{}, false
	}
	var v [4]int
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return syncLine{v[0], v[1], v[2], v[3]}, true
}

func usOf(d time.Duration) int64 { return int64(d / time.Microsecond) }

var postWindowUS = usOf(postWindow)

// ---- unit tests of the helpers (no board needed) ----

func TestFailsafeHelpers(t *testing.T) {
	// 100 ms samples; 2 pulses per step is 600 rpm, 7 pulses per step is 2100 rpm.
	mk := func(steps []int64) []samp {
		s := []samp{{T: 0, N: 0}}
		var n int64
		for i, c := range steps {
			n += c
			s = append(s, samp{T: int64(i+1) * 100_000, N: n})
		}
		return s
	}
	const ref = 2100.0
	t.Run("recovers within the window length", func(t *testing.T) {
		steps := append(repeat(2, 20), repeat(7, 20)...) // fan switches at T = 2.0 s
		d, ok := recoveryDelay(mk(steps), 2_000_000, ref, 0.9, 500_000)
		if !ok || d != 500_000 {
			t.Fatalf("delay %d ok %v, want 500000 true", d, ok)
		}
	})
	t.Run("a ramp recovers later", func(t *testing.T) {
		steps := append(append(repeat(2, 20), 3, 4, 5, 6), repeat(7, 20)...)
		d, ok := recoveryDelay(mk(steps), 2_000_000, ref, 0.9, 500_000)
		// 0.9 * 2100 rpm = 63 pulses/s = 31.5 per 0.5 s; the first window of >= 32 pulses is 5+6+7+7+7, ending 0.7 s after the switch
		if !ok || d != 700_000 {
			t.Fatalf("delay %d ok %v, want 700000 true", d, ok)
		}
	})
	t.Run("never recovers", func(t *testing.T) {
		if _, ok := recoveryDelay(mk(repeat(2, 40)), 2_000_000, ref, 0.9, 500_000); ok {
			t.Fatal("a fan that stays at 600 rpm recovered")
		}
	})
	t.Run("a window the samples do not cover is not measured", func(t *testing.T) {
		s := []samp{{T: 2_000_000, N: 100}, {T: 2_100_000, N: 107}, {T: 2_200_000, N: 114}}
		if _, ok := recoveryDelay(s, 2_000_000, ref, 0.9, 500_000); ok {
			t.Fatal("measured a 0.5 s window from 0.2 s of samples")
		}
	})
	t.Run("trailing rpm", func(t *testing.T) {
		r, ok := trailingRPM(mk(repeat(7, 30)), 2_000_000)
		if !ok || r < 2099.9 || r > 2100.1 {
			t.Fatalf("trailing rpm %v ok %v, want 2100", r, ok)
		}
		if _, ok := trailingRPM(mk(repeat(7, 5)), 2_000_000); ok {
			t.Fatal("2 s window reported from 0.5 s of samples")
		}
	})
	t.Run("rise drop", func(t *testing.T) {
		// 100 ms samples: 2 pulses a step (600 rpm), then rising by one pulse every 5 steps.
		var steps []int64
		for p := int64(2); p < 8; p++ {
			steps = append(steps, repeat(p, 5)...)
		}
		s := mk(append(repeat(2, 10), steps...))
		if d, n := riseDrop(s, 1_000_000, 4_000_000, 1_000_000); n == 0 || d > riseTol {
			t.Fatalf("a steady rise reads a drop of %.0f rpm over %d windows", d, n)
		}
		// A fan that falls back by 5 pulses in 1 s (150 rpm) after having risen is not steady.
		fall := mk(append(repeat(7, 15), repeat(2, 15)...))
		if d, n := riseDrop(fall, 500_000, 3_000_000, 1_000_000); n == 0 || d <= riseTol {
			t.Fatalf("a falling fan reads a drop of %.0f rpm over %d windows, want over %.0f", d, n, riseTol)
		}
		// Windows partly before the fail-safe do not count.
		if _, n := riseDrop(s, 1_000_000, 1_500_000, 1_000_000); n != 0 {
			t.Fatalf("%d windows fit in 0.5 s", n)
		}
	})
	t.Run("fall rise", func(t *testing.T) {
		// 100 ms samples: 7 pulses a step (2100 rpm), then falling by one pulse every 5 steps to a stop.
		var steps []int64
		for p := int64(7); p >= 0; p-- {
			steps = append(steps, repeat(p, 5)...)
		}
		s := mk(append(repeat(7, 10), steps...))
		if d, n := fallRise(s, 1_000_000, 5_000_000, 1_000_000); n == 0 || d > riseTol {
			t.Fatalf("a steady fall reads a rise of %.0f rpm over %d windows", d, n)
		}
		// A fan that speeds up by 5 pulses in 1 s (150 rpm) after having slowed is not falling steadily.
		up := mk(append(repeat(2, 15), repeat(7, 15)...))
		if d, n := fallRise(up, 500_000, 3_000_000, 1_000_000); n == 0 || d <= riseTol {
			t.Fatalf("a rising fan reads a rise of %.0f rpm over %d windows, want over %.0f", d, n, riseTol)
		}
		if _, n := fallRise(s, 1_000_000, 1_500_000, 1_000_000); n != 0 {
			t.Fatalf("%d windows fit in 0.5 s", n)
		}
	})
	t.Run("applied level", func(t *testing.T) {
		s := []samp{{T: 100, K: 409}, {T: 200, K: 0}, {T: 300, K: 0}}
		if ok, n := allAtLevel(s, 200, 0); !ok || n != 2 {
			t.Fatalf("ok %v n %d", ok, n)
		}
		if ok, _ := allAtLevel(s, 100, 0); ok {
			t.Fatal("a record at k=409 counted as 0")
		}
		if ok, n := allAtLevel(s, 400, 0); ok || n != 0 {
			t.Fatalf("no record is not at 0: ok %v n %d", ok, n)
		}
		if d := appliedLevelDelay(s, 150, 0); d != 0.05 {
			t.Fatalf("delay %v ms, want 0.05", d)
		}
		m := []samp{{T: 100, K: 409}, {T: 200, K: 2047}}
		if ok, n := allAtLevel(m, 200, 2047); !ok || n != 1 {
			t.Fatalf("max: ok %v n %d", ok, n)
		}
		if d := appliedLevelDelay(m, 100, 2047); d != 0.1 {
			t.Fatalf("max delay %v ms, want 0.1", d)
		}
	})
	t.Run("helper line", func(t *testing.T) {
		s, ok := parseHelperLine("last_t=123456 n1=789 seg=0\n")
		if !ok || s.T != 123456 || s.N != 789 || s.Seg != 0 {
			t.Fatalf("got %+v ok %v", s, ok)
		}
		for _, bad := range []string{"", "ready", "last_t=1 n1=2", "PASS"} {
			if _, ok := parseHelperLine(bad); ok {
				t.Fatalf("%q parsed as a helper line", bad)
			}
		}
	})
	t.Run("sync line", func(t *testing.T) {
		got, ok := parseSync("\x1b[0;36m[D][esp32.preferences:150]: Writing 3 items: 3 cached, 0 written, 0 failed\x1b[0m")
		if !ok || got != (syncLine{3, 3, 0, 0}) {
			t.Fatalf("got %+v ok %v", got, ok)
		}
		got, ok = parseSync("[D][esp32.preferences:150]: Writing 2 items: 2 cached, 1 written, 1 failed")
		if !ok || got.Written != 1 || got.Failed != 1 {
			t.Fatalf("got %+v ok %v", got, ok)
		}
		if _, ok := parseSync("[D][wifi:1]: Writing config"); ok {
			t.Fatal("an unrelated line parsed as a sync line")
		}
	})
}

func repeat(v int64, n int) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

// ---- bench plumbing ----

// requireBench skips the test unless the bench environment is loaded.
func requireBench(t *testing.T) {
	t.Helper()
	if os.Getenv(benchDeviceEnv) == "" {
		t.Skip("SIL_BENCH_DEVICE is not set; bench-gated")
	}
}

// benchCreds reads the address, the key and the host part of the bench environment.
func benchCreds(t *testing.T) (addr string, key []byte, host string) {
	t.Helper()
	requireBench(t)
	addr = os.Getenv(benchDeviceEnv)
	keyText := strings.TrimSpace(os.Getenv(benchKeyEnv))
	if keyText == "" {
		t.Fatalf("%s is set but %s is not", benchDeviceEnv, benchKeyEnv)
	}
	key, err := base64.StdEncoding.DecodeString(keyText)
	if err != nil || len(key) != 32 {
		t.Fatalf("%s is not the base64 of 32 bytes", benchKeyEnv)
	}
	host, _, err = net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("%s is not HOST:PORT", benchDeviceEnv)
	}
	return addr, key, host
}

// s0Reference is the S0 reading of port 1 at 100 %: SIL_BENCH_OUT/S0.json when it exists, else measured
// here with a short session of its own (closed before the caller continues, so it cannot keep the board
// connected).
func s0Reference(t *testing.T) float64 {
	t.Helper()
	if dir := os.Getenv(benchOutEnv); dir != "" {
		if data, err := os.ReadFile(filepath.Join(dir, "S0.json")); err == nil {
			var s0 struct {
				RPM float64 `json:"port1_rpm"`
			}
			if json.Unmarshal(data, &s0) == nil && s0.RPM > 0 {
				t.Logf("S0 reference %.1f rpm (S0.json)", s0.RPM)
				return s0.RPM
			}
		}
	}
	b := benchMeter(t)
	b.idle()
	g := b.hold(0, 1, 1, 30000)
	t0, t1 := g.T+10_000_000, g.T+25_000_000
	b.waitDevice(t1+500_000, 60*time.Second)
	rpm := rpmOf(b.allRecs(), 0, t0, t1)
	b.shutdown()
	t.Logf("S0 reference %.1f rpm (measured here, no S0.json)", rpm)
	if rpm <= 0 {
		t.Fatalf("no S0 reference: port 1 counted nothing at 100 %%")
	}
	return rpm
}

func (b *bench) samps() []samp { return sampsOf(b.allRecs(), 0) }

// freshInfo asks the board to republish its info text (the fail-safe itself does not, only boot, I and C do)
// and returns it. The text read at dial time is the one published last, which may be hours old.
func (b *bench) freshInfo() meterline.Info {
	b.t.Helper()
	b.send(meterline.FormatI())
	b.settle(800 * time.Millisecond)
	return b.m.Info()
}

// waitSlow waits until the trailing 2 s of port 1 read below half of the S0 reference.
func (b *bench) waitSlow(ref float64) {
	b.t.Helper()
	b.poll(120*time.Second, "port 1 below 50 % of the S0 reading", func() bool {
		r, ok := trailingRPM(b.samps(), usOf(slowWin))
		return ok && r < slowFrac*ref
	})
}

// recoveries returns the 0.5 s and the 1 s recovery delay after tFS (ms; -1 when not found).
func recoveries(s []samp, tFS int64, ref float64) (half, one float64) {
	half, one = -1, -1
	if d, ok := recoveryDelay(s, tFS, ref, failsafeFrac, usOf(recoverWin)); ok {
		half = float64(d) / 1000
	}
	if d, ok := recoveryDelay(s, tFS, ref, failsafeFrac, usOf(recoverWin1)); ok {
		one = float64(d) / 1000
	}
	return half, one
}

// appliedLevelDelay is the time after tFS (ms) of the first record that reports the applied level k (what
// the board itself says it wrote to the ledc output); -1 when none does.
func appliedLevelDelay(s []samp, tFS int64, k uint32) float64 {
	for _, r := range s {
		if r.T >= tFS && r.K == k {
			return float64(r.T-tFS) / 1000
		}
	}
	return -1
}

// trace is the raw count record around the fail-safe at tFS, for the JSON result: milliseconds relative to
// tFS, the cumulative count, and the rpm over the 0.5 s ending there.
func trace(s []samp, tFS int64) []map[string]any {
	var out []map[string]any
	for _, r := range s {
		if r.T < tFS-1_000_000 || r.T > tFS+postWindowUS {
			continue
		}
		row := map[string]any{"dt_ms": float64(r.T-tFS) / 1000, "n": r.N, "k": r.K}
		if r.T-usOf(recoverWin) >= s[0].T {
			row["rpm_500ms"] = rpmS(s, r.T-usOf(recoverWin), r.T)
		}
		out = append(out, row)
	}
	return out
}

// sleepUntil waits until the clock reads at.
func sleepUntil(ctx context.Context, clk clock.Clock, at time.Duration) {
	if d := at - clk.Now(); d > 0 {
		_ = clk.Sleep(ctx, d)
	}
}

// helperProc is a child process running TestBenchHelperClient.
type helperProc struct {
	t        *testing.T
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	readDone chan struct{}
	once     sync.Once

	mu    sync.Mutex
	samps []samp
	ready bool
	tail  []string
}

// startHelper starts the child; it is killed and reaped when the test ends, whatever happens.
func startHelper(t *testing.T, spec string) *helperProc {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestBenchHelperClient$", "-test.count=1", "-test.timeout=40m")
	cmd.Env = append(os.Environ(), helperEnv+"="+spec)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("helper stdout: %v", err)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("helper stdin: %v", err)
	}
	h := &helperProc{t: t, cmd: cmd, stdin: in, readDone: make(chan struct{})}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	t.Cleanup(h.kill)
	go func() {
		defer close(h.readDone)
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			line := sc.Text()
			h.mu.Lock()
			if s, ok := parseHelperLine(line); ok {
				h.samps = append(h.samps, s)
			} else if line == "ready" {
				h.ready = true
			} else {
				h.tail = append(h.tail, line)
				if len(h.tail) > 8 {
					h.tail = h.tail[1:]
				}
			}
			h.mu.Unlock()
		}
	}()
	return h
}

// kill is SIGKILL (also for a stopped child) and the reap; calling it twice is harmless.
func (h *helperProc) kill() {
	h.once.Do(func() {
		_ = h.stdin.Close()
		_ = h.cmd.Process.Kill()
		<-h.readDone
		_ = h.cmd.Wait()
	})
}

// stop is SIGSTOP: the socket stays open, nothing more is sent, no FIN, no ping answer.
func (h *helperProc) stop() {
	if err := h.cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		h.t.Fatalf("SIGSTOP: %v", err)
	}
}

func (h *helperProc) snapshot() []samp {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]samp(nil), h.samps...)
}

func (h *helperProc) tailText() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.tail, " | ")
}

// waitFor polls cond every 100 ms of host time; a child that exited ends the wait with its output.
func (h *helperProc) waitFor(clk clock.Clock, timeout time.Duration, what string, cond func() bool) {
	h.t.Helper()
	deadline := clk.Now() + timeout
	for !cond() {
		select {
		case <-h.readDone:
			h.t.Fatalf("helper ended while waiting for %s: %s", what, h.tailText())
		default:
		}
		if clk.Now() > deadline {
			h.t.Fatalf("timeout after %s waiting for %s (helper said: %s)", timeout, what, h.tailText())
		}
		_ = clk.Sleep(context.Background(), 100*time.Millisecond)
	}
}

func (h *helperProc) waitReady(clk clock.Clock) {
	h.t.Helper()
	h.waitFor(clk, 30*time.Second, "the helper to hold its segment", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.ready
	})
}

// waitSlow waits until the child's own trailing 2 s read below half of ref.
func (h *helperProc) waitSlow(clk clock.Clock, ref float64) {
	h.t.Helper()
	h.waitFor(clk, 120*time.Second, "port 1 below 50 % of the S0 reading (helper view)", func() bool {
		r, ok := trailingRPM(h.snapshot(), usOf(slowWin))
		return ok && r < slowFrac*ref
	})
}

// TestBenchHelperClient is the child of the fail-safe tests: it dials the board, aborts whatever was
// running, holds one port at one duty and prints what it receives. It skips unless SIL_BENCH_HELPER is set.
func TestBenchHelperClient(t *testing.T) {
	spec := os.Getenv(helperEnv)
	if spec == "" {
		t.Skip("SIL_BENCH_HELPER is not set; this is the child process of the fail-safe bench tests")
	}
	parts := strings.Split(spec, ":")
	if len(parts) != 4 || parts[0] != "hold" {
		t.Fatalf("%s must be hold:<port>:<duty>:<dwell_ms>", helperEnv)
	}
	port, err1 := strconv.Atoi(parts[1])
	duty, err2 := strconv.ParseFloat(parts[2], 64)
	dwell, err3 := strconv.Atoi(parts[3])
	if err1 != nil || err2 != nil || err3 != nil {
		t.Fatalf("%s: bad number in %q", helperEnv, spec)
	}
	addr, key, host := benchCreds(t)
	// The parent holds our stdin open; when it goes away (even killed) the child goes with it.
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(3)
	}()
	clk := clock.NewReal()
	ctx, cancel := clock.WithTimeout(context.Background(), clk, 35*time.Minute)
	defer cancel()
	red := func(err error) string { return RedactDevice(err.Error(), addr, host) }
	dctx, dcancel := clock.WithTimeout(ctx, clk, 20*time.Second)
	m, err := DialMeter(dctx, addr, key, clk, MeterOptions{ClientInfo: "sil-bench-helper"})
	dcancel()
	if err != nil {
		t.Fatalf("dial <device>: %s", red(err))
	}
	send := func(line string) {
		sctx, scancel := clock.WithTimeout(ctx, clk, 5*time.Second)
		defer scancel()
		if err := m.Send(sctx, line); err != nil {
			t.Fatalf("send: %s", red(err))
		}
	}
	q, err := meterline.FormatQ(0, port, duty, dwell)
	if err != nil {
		t.Fatalf("FormatQ: %v", err)
	}
	send(meterline.FormatX())
	send(q)
	fmt.Println("ready")
	for {
		it, err := m.Next(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			t.Fatalf("next: %s", red(err))
		}
		if it.Kind == ItemSamples && len(it.Records) > 0 {
			r := it.Records[len(it.Records)-1]
			fmt.Printf("last_t=%d n1=%d seg=%d\n", r.T, r.N[0], r.Seg)
		}
	}
}

// ---- S4(b): client killed ----

// TestBenchFailsafeDisconnect: a child client holds port 1 at 0.2; once the fan has slowed it is killed
// with SIGKILL. The board alone must idle the fan: info text fs=disconnect, the applied level k at 0 within
// 3 s of device time after the fail-safe, and the fan's speed falling steadily from there (route
// R-S4-FAILSAFE otherwise). The fan's speed at the end of the post window is recorded, not judged.
func TestBenchFailsafeDisconnect(t *testing.T) {
	requireBench(t)
	ref := s0Reference(t)
	clk := clock.NewReal()
	h := startHelper(t, "hold:1:0.2:600000")
	h.waitReady(clk)
	h.waitSlow(clk, ref)
	childRPM, _ := trailingRPM(h.snapshot(), usOf(slowWin))
	last := h.snapshot()[len(h.snapshot())-1]
	h.kill() // SIGKILL: the kernel closes the socket
	_ = clk.Sleep(context.Background(), 150*time.Millisecond)

	// The parent connects only now, so its own connection cannot keep the board "connected".
	b := benchMeter(t)
	in := b.freshInfo()
	tFS := in.FST
	b.waitDevice(tFS+postWindowUS, 60*time.Second)
	s := b.samps()
	kMS := appliedLevelDelay(s, tFS, 0)
	rise, nWin := fallRise(s, tFS, tFS+postWindowUS, usOf(riseWin))
	endRPM, _ := trailingRPM(s, usOf(riseWin))
	res := map[string]any{
		"spike": "S4b", "applied_level_at_0_ms": kMS, "ref_rpm": ref, "child_rpm_before_kill": childRPM,
		"fs_reason": in.FSReason, "fs_t_us": tFS, "last_client_t_us": last.T,
		"last_record_to_fs_ms": float64(tFS-last.T) / 1000, "rpm_end_window_1s": endRPM,
		"limit_ms": ms(failsafeDisconnectLimit), "fall_max_rise_rpm": rise, "fall_windows": nWin,
		"rise_tolerance_rpm": riseTol, "first_record_after_dial_t_us": s[0].T, "trace": trace(s, tFS),
	}
	pass := in.FSReason == "disconnect" && kMS >= 0 && kMS <= ms(failsafeDisconnectLimit) && nWin > 0 && rise <= riseTol
	res["verdict"] = map[bool]string{true: "pass", false: "fail"}[pass]
	writeBenchJSON(t, "S4b", res)
	t.Logf("S4b: fs=%s@%d, last client record at %d (%.0f ms before), applied level at 0 after %.0f ms (limit %.0f ms); fan (recorded, not judged): %.0f rpm before the kill, %.0f rpm over the last 1 s; largest rise of a 1 s window above the lowest earlier one %.0f rpm over %d windows (tolerance %.0f)",
		in.FSReason, tFS, last.T, float64(tFS-last.T)/1000, kMS, ms(failsafeDisconnectLimit), childRPM, endRPM, rise, nWin, riseTol)
	if in.FSReason != "disconnect" {
		t.Errorf("route R-S4-FAILSAFE: after kill -9 the info text says fs=%s, want disconnect", in.FSReason)
	}
	if kMS < 0 || kMS > ms(failsafeDisconnectLimit) {
		if s[0].T > tFS {
			t.Errorf("not measurable: the first record after the dial is %.1f s after the fail-safe (rerun)", float64(s[0].T-tFS)/1e6)
		} else {
			t.Errorf("route R-S4-FAILSAFE: the applied level reached 0 %.0f ms after fs=disconnect (-1: never), limit %.0f ms", kMS, ms(failsafeDisconnectLimit))
		}
	}
	if nWin == 0 {
		t.Errorf("not measurable: no 1 s window of records after the fail-safe")
	} else if rise > riseTol {
		t.Errorf("route R-S4-FAILSAFE: the fan's speed rose by %.0f rpm after the fail-safe to 0 %% (tolerance %.0f)", rise, riseTol)
	}
}

// ---- S4(c): graceful abort ----

// TestBenchFailsafeAbort: a client holds port 1 at 0.2 and sends X. fs=abort, the applied level k at max
// within 2 s of device time after the fail-safe, the fan's speed rising steadily (route R-S4-FAILSAFE
// otherwise). The fan's own time to 90 % of the S0 reading is recorded, not judged.
func TestBenchFailsafeAbort(t *testing.T) {
	requireBench(t)
	ref := s0Reference(t)
	b := benchMeter(t)
	b.idle()
	b.hold(0, 1, 0.2, 600000)
	b.waitSlow(ref)
	slowRPM, _ := trailingRPM(b.samps(), usOf(slowWin))
	from := b.evMark()
	b.send(meterline.FormatX())
	ev, _ := b.waitEvent(from, 5*time.Second, "the fail-safe event of X", func(e meterline.Event) bool { return e.Kind == "fs" })
	b.waitDevice(ev.T+postWindowUS, 60*time.Second)
	s := b.samps()
	half, one := recoveries(s, ev.T, ref)
	kMS := appliedLevelDelay(s, ev.T, b.m.Info().MaxDuty)
	drop, nWin := riseDrop(s, ev.T, ev.T+postWindowUS, usOf(riseWin))
	res := map[string]any{
		"spike": "S4c", "ref_rpm": ref, "rpm_before_x": slowRPM, "fs_reason": ev.Reason, "fs_t_us": ev.T,
		"applied_level_at_max_ms": kMS, "fan_90pct_ms_window_500ms": half, "fan_90pct_ms_window_1s": one,
		"limit_ms": ms(failsafeAbortLimit), "rise_max_drop_rpm": drop, "rise_windows": nWin, "rise_tolerance_rpm": riseTol,
		"trace": trace(s, ev.T),
	}
	pass := ev.Reason == "abort" && kMS >= 0 && kMS <= ms(failsafeAbortLimit) && nWin > 0 && drop <= riseTol
	res["verdict"] = map[bool]string{true: "pass", false: "fail"}[pass]
	writeBenchJSON(t, "S4c", res)
	t.Logf("S4c: fs=%s@%d, port 1 at %.0f rpm before X, applied level at max after %.0f ms (limit %.0f ms); fan (recorded, not judged): >= %.0f %% of %.1f rpm after %.0f ms (500 ms window) / %.0f ms (1 s window); largest drop of a 1 s window %.0f rpm over %d windows (tolerance %.0f)",
		ev.Reason, ev.T, slowRPM, kMS, ms(failsafeAbortLimit), failsafeFrac*100, ref, half, one, drop, nWin, riseTol)
	if ev.Reason != "abort" {
		t.Errorf("route R-S4-FAILSAFE: X produced fs=%s, want abort", ev.Reason)
	}
	if kMS < 0 || kMS > ms(failsafeAbortLimit) {
		t.Errorf("route R-S4-FAILSAFE: the applied level reached max %.0f ms after fs=abort (-1: never), limit %.0f ms", kMS, ms(failsafeAbortLimit))
	}
	if nWin == 0 {
		t.Errorf("not measurable: no 1 s window of records after the fail-safe")
	} else if drop > riseTol {
		t.Errorf("route R-S4-FAILSAFE: the fan's speed fell by %.0f rpm after the fail-safe (tolerance %.0f)", drop, riseTol)
	}
}

// ---- S4(d): silently dead link ----

// TestBenchFailsafeSilent: a child holds port 1 at 0.2 and is stopped with SIGSTOP (the socket stays open,
// no FIN, no ping answer: what a cut cable looks like to the board). The parent stays away for 200 s, then
// connects and reads the info text: fs=disconnect, within 155 s of the child's last record (recorded;
// route R-S4-SILENT when missed, which is the keepalive path D-18 accepted), and the applied level k at 0 in
// every record after the dial.
func TestBenchFailsafeSilent(t *testing.T) {
	requireBench(t)
	ref := s0Reference(t)
	clk := clock.NewReal()
	h := startHelper(t, "hold:1:0.2:600000")
	h.waitReady(clk)
	h.waitSlow(clk, ref)
	last := h.snapshot()[len(h.snapshot())-1]
	h.stop()
	stoppedAt := clk.Now()
	t.Logf("child stopped; the parent stays away for 200 s")
	sleepUntil(context.Background(), clk, stoppedAt+200*time.Second)

	b := benchMeter(t)
	in := b.freshInfo()
	latency := time.Duration(in.FST-last.T) * time.Microsecond
	b.waitDevice(in.FST+postWindowUS, 60*time.Second)
	b.settle(2500 * time.Millisecond) // a couple of seconds of records at the dial, for the fan reading
	nowRPM, nowOK := trailingRPM(b.samps(), usOf(slowWin))
	kAll, kN := allAtLevel(b.samps(), 0, 0)
	res := map[string]any{
		"spike": "S4d", "ref_rpm": ref, "fs_reason": in.FSReason, "fs_t_us": in.FST, "last_client_t_us": last.T,
		"last_record_to_fs_s": latency.Seconds(), "limit_s": failsafeSilentLimit.Seconds(),
		"dial_after_stop_s": (clk.Now() - stoppedAt).Seconds(), "rpm_after_dial": nowRPM, "rpm_after_dial_ok": nowOK,
		"applied_level_at_0_in_every_record_after_dial": kAll, "records_after_dial": kN,
		"trace": trace(b.samps(), in.FST),
	}
	pass := in.FSReason == "disconnect" && latency <= failsafeSilentLimit && latency >= 0 && kAll
	res["verdict"] = map[bool]string{true: "pass", false: "fail"}[pass]
	writeBenchJSON(t, "S4d", res)
	t.Logf("S4d: fs=%s@%d, %.1f s after the child's last record (limit %.0f s); applied level at 0 in all %d records after the dial: %v; port 1 %.0f rpm after the dial (recorded)",
		in.FSReason, in.FST, latency.Seconds(), failsafeSilentLimit.Seconds(), kN, kAll, nowRPM)
	if in.FSReason != "disconnect" {
		t.Errorf("route R-S4-SILENT: 200 s after the child stopped the info text says fs=%s, want disconnect (latency over 200 s)", in.FSReason)
	} else if latency > failsafeSilentLimit {
		t.Errorf("route R-S4-SILENT: fs=disconnect came %.1f s after the last client record, limit %.0f s", latency.Seconds(), failsafeSilentLimit.Seconds())
	}
	if !kAll {
		t.Errorf("route R-S4-FAILSAFE: fs=disconnect but the applied level is not 0 in every record after the dial (%d records)", kN)
	}
}

// ---- stray connection ----

// TestBenchStrayConnection: raw TCP connections to the API port that send garbage (or nothing) and close,
// while the measuring client holds port 1 at 0.3. No duty changes, no fail-safe fires (RESEARCH Pitfall 5:
// on_client_disconnected runs for strays too and is guarded by state_subscription_only).
func TestBenchStrayConnection(t *testing.T) {
	requireBench(t)
	addr, _, _ := benchCreds(t)
	b := benchMeter(t)
	b.idle()
	g := b.hold(0, 1, 0.3, 120000)
	wantK := meterline.Quantise(0.3, 2047)
	b.settle(2 * time.Second)
	b.send(meterline.FormatI())
	b.settle(600 * time.Millisecond)
	before := b.m.Info()
	evFrom, recFrom := b.evMark(), b.recMark()

	garbage := make([]byte, 16)
	if _, err := rand.Read(garbage); err != nil {
		t.Fatalf("random bytes: %v", err)
	}
	payloads := [][]byte{garbage, nil, garbage}
	for i, p := range payloads {
		dctx, cancel := clock.WithTimeout(b.ctx, b.clk, 5*time.Second)
		c, err := (&net.Dialer{}).DialContext(dctx, "tcp", addr)
		cancel()
		if err != nil {
			t.Fatalf("stray %d: dial <device>: %s", i, b.redact(err))
		}
		if len(p) > 0 {
			_ = c.SetWriteDeadline(b.clk.Deadline(2 * time.Second))
			if _, err := c.Write(p); err != nil {
				t.Logf("stray %d: write: %v", i, err)
			}
			// Let the board answer or drop the connection before closing it ourselves.
			_ = c.SetReadDeadline(b.clk.Deadline(1500 * time.Millisecond))
			_, _ = c.Read(make([]byte, 64))
		} else {
			_ = b.clk.Sleep(b.ctx, 500*time.Millisecond)
		}
		_ = c.Close()
		b.settle(3 * time.Second)
	}
	b.send(meterline.FormatI())
	b.settle(600 * time.Millisecond)
	after := b.m.Info()

	recs, evs := b.allRecs()[recFrom:], b.allEvs()[evFrom:]
	changed, fsEvents, errEvents := 0, 0, 0
	for _, r := range recs {
		if r.Seg != 0 || r.K != wantK {
			changed++
		}
	}
	for _, e := range evs {
		switch e.Kind {
		case "fs":
			fsEvents++
		case "err":
			errEvents++
		}
	}
	span := float64(0)
	if len(recs) > 1 {
		span = float64(recs[len(recs)-1].T-recs[0].T) / 1e6
	}
	res := map[string]any{
		"spike": "S4-stray", "strays": len(payloads), "records_after": len(recs), "span_s": span, "want_k": wantK, "go_k": g.K,
		"records_off_duty": changed, "fs_events": fsEvents, "err_events": errEvents,
		"info_fs_before": before.FSReason, "info_fs_t_before": before.FST, "info_fs_after": after.FSReason, "info_fs_t_after": after.FST,
	}
	pass := changed == 0 && fsEvents == 0 && errEvents == 0 && len(recs) > 0 && span >= 8 &&
		before.FSReason == after.FSReason && before.FST == after.FST
	res["verdict"] = map[bool]string{true: "pass", false: "fail"}[pass]
	writeBenchJSON(t, "S4stray", res)
	t.Logf("S4 stray: %d strays; %d records over %.1f s, %d off the held duty (k=%d), %d fs events, %d err events; info fs %s@%d -> %s@%d",
		len(payloads), len(recs), span, changed, wantK, fsEvents, errEvents, before.FSReason, before.FST, after.FSReason, after.FST)
	if changed != 0 || fsEvents != 0 || before.FSReason != after.FSReason || before.FST != after.FST {
		t.Errorf("route R-S4-FAILSAFE: a stray connection changed a duty (%d records off k=%d) or tripped the fail-safe (%d fs events, info %s@%d -> %s@%d)",
			changed, wantK, fsEvents, before.FSReason, before.FST, after.FSReason, after.FST)
	}
	if errEvents != 0 {
		t.Errorf("%d err events during the strays", errEvents)
	}
	if len(recs) == 0 || span < 8 {
		t.Errorf("the measuring client saw %d records over %.1f s during the strays, want a continuous stream", len(recs), span)
	}
}

// ---- flash audit ----

// TestBenchFlashAudit: over 3 minutes the DEBUG log is read by an auditor that subscribes to logs only (so
// it does not keep the board "connected"), while a measuring client runs a 0.3 segment, a second client is
// killed, a client sends X and the measuring client leaves. No `Writing N items: C cached, W written, F
// failed` line may show W above 0 (route R-S4-FLASH). Only those lines are recorded, never the stream.
func TestBenchFlashAudit(t *testing.T) {
	requireBench(t)
	addr, key, host := benchCreds(t)
	clk := clock.NewReal()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dctx, dcancel := clock.WithTimeout(ctx, clk, 20*time.Second)
	aud, err := apiclient.Dial(dctx, addr, key, clk, apiclient.Options{ClientInfo: "sil-bench-audit", StateBuffer: 4096})
	if err != nil {
		dcancel()
		t.Fatalf("dial <device>: %s", RedactDevice(err.Error(), addr, host))
	}
	t.Cleanup(func() { _ = aud.Close() })
	logs, err := aud.SubscribeLogs(dctx, 5) // 5 is DEBUG
	dcancel()
	if err != nil {
		t.Fatalf("subscribe logs: %s", RedactDevice(err.Error(), addr, host))
	}
	t0 := clk.Now()
	var mu sync.Mutex
	type seen struct {
		At time.Duration
		syncLine
	}
	var syncs []seen
	total, prefLines := 0, 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		for l := range logs {
			mu.Lock()
			total++
			if strings.Contains(l.Message, "preferences") {
				prefLines++
			}
			if sl, ok := parseSync(l.Message); ok {
				syncs = append(syncs, seen{clk.Now() - t0, sl})
			}
			mu.Unlock()
		}
	}()

	// The measuring client: a 0.3 segment of 30 s.
	b := benchMeter(t)
	b.idle()
	b.hold(0, 1, 0.3, 30000)
	sleepUntil(ctx, clk, t0+35*time.Second)
	b.checkPump()

	// A second client holds 0.2 and is killed at 60 s; the measuring client stays, so no fail-safe may fire.
	h := startHelper(t, "hold:1:0.2:600000")
	h.waitReady(clk)
	sleepUntil(ctx, clk, t0+60*time.Second)
	evBefore := b.evMark()
	h.kill()
	sleepUntil(ctx, clk, t0+75*time.Second)
	b.checkPump()
	killFS := 0
	for _, e := range b.allEvs()[evBefore:] {
		if e.Kind == "fs" {
			killFS++
		}
	}
	// A client sends X at 75 s, the measuring client leaves (X, then a clean close) at 90 s.
	b.send(meterline.FormatX())
	sleepUntil(ctx, clk, t0+90*time.Second)
	b.shutdown()

	// Only the auditor is left until 180 s.
	sleepUntil(ctx, clk, t0+180*time.Second)

	// The auditor must not have kept the board "connected": a fresh client reads fs=disconnect from the
	// measuring client's leaving.
	fin := benchMeter(t)
	finInfo := fin.freshInfo()
	fin.shutdown()
	_ = aud.Close()
	<-done

	mu.Lock()
	allSyncs := append([]seen(nil), syncs...)
	nTotal, nPref := total, prefLines
	mu.Unlock()
	written := 0
	type row struct {
		AtS                            float64 `json:"at_s"`
		Items, Cached, Written, Failed int
	}
	var rows []row
	for _, s := range allSyncs {
		written += s.Written
		rows = append(rows, row{s.At.Seconds(), s.Items, s.Cached, s.Written, s.Failed})
	}
	res := map[string]any{
		"spike": "S4-flash", "window_s": 180, "log_lines": nTotal, "preferences_lines": nPref, "dropped_logs": aud.DroppedLogs(),
		"sync_lines": rows, "written_total": written, "fs_events_while_second_client_killed": killFS,
		"final_info_fs": finInfo.FSReason,
	}
	pass := written == 0 && killFS == 0 && finInfo.FSReason == "disconnect"
	res["verdict"] = map[bool]string{true: "pass", false: "fail"}[pass]
	writeBenchJSON(t, "S4flash", res)
	t.Logf("S4 flash audit: 180 s, %d log lines (%d with 'preferences'), %d sync lines, written total %d, %d dropped; fs events when the second client was killed: %d; info after the measuring client left: fs=%s",
		nTotal, nPref, len(allSyncs), written, aud.DroppedLogs(), killFS, finInfo.FSReason)
	for _, r := range rows {
		t.Logf("  sync at %.0f s: Writing %d items: %d cached, %d written, %d failed", r.AtS, r.Items, r.Cached, r.Written, r.Failed)
	}
	if written != 0 {
		t.Errorf("route R-S4-FLASH: the audit saw %d written preference items", written)
	}
	if killFS != 0 {
		t.Errorf("route R-S4-FAILSAFE: killing a second client while the measuring client stayed fired %d fail-safe events", killFS)
	}
	if finInfo.FSReason != "disconnect" {
		t.Errorf("route R-S4-FAILSAFE: after the measuring client left, the info text says fs=%s, want disconnect (the logs-only auditor must not hold the board)", finInfo.FSReason)
	}
	if nTotal == 0 {
		t.Errorf("the auditor received no log line at all: the DEBUG subscription is not working, the audit proves nothing")
	}
}

// ---- S4(a): boot ----

// bootLossGap is how long the board may send nothing before the boot test treats the session as lost. The
// board delivers a batch of records every 500 ms (50 ms x 10, the run defaults from S2), so 3 s is six missed
// batch periods: well above one late or retransmitted batch, and under the meter's own 5 s stale timeout, so
// the test notices a dead link first and does not depend on the meter erroring out. A false positive on a
// live board closes the session, the board then fires fs=disconnect instead of fs=boot, and the test fails
// loudly on that, so it cannot pass wrongly.
const bootLossGap = 3 * time.Second

// lastArrival is the host clock time of the newest record or event line from the board, or floor when none
// has arrived since floor.
func (b *bench) lastArrival(floor time.Duration) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	last := floor
	if n := len(b.recs); n > 0 && b.recs[n-1].Recv > last {
		last = b.recs[n-1].Recv
	}
	if n := len(b.evs); n > 0 && b.evs[n-1].Recv > last {
		last = b.evs[n-1].Recv
	}
	return last
}

// TestBenchFailsafeBoot: the measuring client holds port 1 at 0.2 and waits (up to 10 minutes) for the
// maintainer to power-cycle the board. When the connection is gone it redials every 500 ms; the info text
// must say fs=boot with a small, fresh device time, and the applied level k must be 0 in the first record
// the host receives and in every record after it. The fan's speed over the first and the last full second
// and the cumulative count since boot are recorded, not judged (the fan was without power and stays at
// rest at 0 %). The maintainer's observation of the fan is recorded by hand.
//
// DEFERRED BY THE MAINTAINER (permanent, 2026-11-15): the boot fail-safe (S4a) and the second-boot flash
// audit have no hardware evidence, because the maintainer chose not to power-cycle the board ("Not at the
// board. Mark as permanent deferred"). Both attempts so far are void (07-SPIKES.md, S4a). The test stays so a
// later phase or milestone audit can close it. To run it, the maintainer must be at the bench: load
// bench.env as for the other bench tests, start
//
//	go test -count=1 -timeout 20m -v -run '^TestBenchFailsafeBoot$' ./internal/analyze/measure/
//
// wait until the log says HOLDING (the fan audibly slows), then unplug the board's power supply (USB and the
// fan supply) for about 5 seconds and plug it back in within the 10 minute window; then re-run
// TestBenchFlashAudit for the second boot. Without the bench env the test skips like the other bench tests.
// Note that with the env loaded it holds for the full 10 minutes and fails if nobody cycles the power, so do
// not include it in a broad -run TestBench selection.
func TestBenchFailsafeBoot(t *testing.T) {
	requireBench(t)
	ref := s0Reference(t)
	b := benchMeter(t)
	b.idle()
	b.hold(0, 1, 0.2, 600000)
	b.waitSlow(ref)
	slowRPM, _ := trailingRPM(b.samps(), usOf(slowWin))
	t.Logf("HOLDING port 1 at 0.2 (%.0f rpm, S0 reference %.1f); waiting up to 10 minutes for the power cycle", slowRPM, ref)

	// Wait for the session to die. A board that loses power sends neither FIN nor RST, so the client cannot
	// wait for the socket to say so: the session counts as lost when no record or event has arrived for
	// bootLossGap of the bench clock (or when the pump reports an error first, which the meter's own 5 s stale
	// timeout does too). The old session is then closed and the redial loop below takes over.
	holdStart := b.clk.Now()
	deadline := holdStart + 10*time.Minute
	var maxSilence time.Duration
	lossWhy := ""
	for lossWhy == "" {
		b.mu.Lock()
		perr := b.perr
		b.mu.Unlock()
		silence := b.clk.Now() - b.lastArrival(holdStart)
		if silence > maxSilence {
			maxSilence = silence
		}
		switch {
		case perr != nil:
			lossWhy = "session error: " + b.redact(perr)
		case silence > bootLossGap:
			lossWhy = fmt.Sprintf("no record or event for %.1f s (limit %s)", silence.Seconds(), bootLossGap)
		}
		if lossWhy != "" {
			break
		}
		for _, e := range b.allEvs() {
			if e.Kind == "end" {
				t.Fatalf("the held segment ended with the session still delivering data (longest silence %.2f s, limit %s, %d records): the board did not go away in the window",
					maxSilence.Seconds(), bootLossGap, b.recMark())
			}
		}
		if b.clk.Now() > deadline {
			t.Fatalf("the board did not go away within 10 minutes (no power cycle seen; longest silence %.2f s)", maxSilence.Seconds())
		}
		_ = b.clk.Sleep(b.ctx, 200*time.Millisecond)
	}
	lostAt := b.clk.Now()
	lastSeenAt := b.lastArrival(holdStart)
	t.Logf("the session is lost (%s); %.1f s after the host last heard from the board, %.0f s into the hold", lossWhy, (lostAt - lastSeenAt).Seconds(), (lostAt - holdStart).Seconds())
	b.cancel()
	_ = b.m.Close() // a dead link: waits at most the request timeout for the disconnect answer
	b.wg.Wait()
	oldRecs := b.allRecs()
	lastBefore := oldRecs[len(oldRecs)-1]

	// Redial every 500 ms until the board answers.
	addr, key, host := benchCreds(t)
	nb := &bench{t: t, clk: b.clk, addr: addr, host: host}
	nb.ctx, nb.cancel = context.WithCancel(context.Background())
	var lastErr error
	attempts := 0
	redialDeadline := b.clk.Now() + 5*time.Minute
	for {
		attempts++
		dctx, dcancel := clock.WithTimeout(nb.ctx, nb.clk, 8*time.Second)
		m, err := DialMeter(dctx, addr, key, nb.clk, MeterOptions{ClientInfo: "sil-bench-spike"})
		dcancel()
		if err == nil {
			nb.m = m
			break
		}
		lastErr = err
		if nb.clk.Now() > redialDeadline {
			nb.cancel()
			t.Fatalf("the board did not answer within 5 minutes of the power cycle after %d attempts; last: %s", attempts, nb.redact(lastErr))
		}
		_ = nb.clk.Sleep(nb.ctx, 500*time.Millisecond)
	}
	backAt := nb.clk.Now()
	nb.wg.Add(1)
	go nb.pump()
	t.Cleanup(nb.shutdown)

	in := nb.freshInfo()
	nb.waitDevice(in.FST+8_000_000, 60*time.Second)
	recs := nb.allRecs()
	s := sampsOf(recs, 0)
	t0 := s[0].T
	// The fan side, recorded only: the first and the last full second of records the host receives.
	firstSecondRPM := -1.0
	if s[len(s)-1].T >= t0+1_000_000 {
		firstSecondRPM = rpmS(s, t0, t0+1_000_000)
	}
	lastSecondRPM, _ := trailingRPM(s, usOf(riseWin))
	kAll, kN := allAtLevel(s, 0, 0)
	errs := 0
	for _, e := range nb.allEvs() {
		if e.Kind == "err" {
			errs++
		}
	}
	res := map[string]any{
		"spike": "S4a", "ref_rpm": ref, "rpm_before": slowRPM,
		"fs_reason": in.FSReason, "fs_t_us": in.FST, "last_record_t_before_us": lastBefore.T,
		"first_record_t_us": t0, "first_record_n1": s[0].N, "boot_to_first_record_s": float64(t0) / 1e6,
		"first_full_second_rpm": firstSecondRPM, "last_full_second_rpm": lastSecondRPM,
		"count_at_first_record": s[0].N, "records": len(recs), "err_events": errs,
		"applied_level_at_0_in_every_record": kAll, "applied_level_records": kN, "first_record_k": s[0].K,
		"redial_attempts": attempts, "lost_to_back_s": (backAt - lostAt).Seconds(),
		"loss_detected_by": lossWhy, "longest_silence_before_loss_s": (lostAt - lastSeenAt).Seconds(),
	}
	pass := in.FSReason == "boot" && in.FST > 0 && in.FST <= 10_000_000 && in.FST < lastBefore.T &&
		kAll && s[0].K == 0 && errs == 0
	res["verdict"] = map[bool]string{true: "pass", false: "fail"}[pass]
	writeBenchJSON(t, "S4a", res)
	t.Logf("S4a: fs=%s@%d us (previous time base ended at %d), first record at %.1f s after boot with k=%d, applied level at 0 in all %d records: %v; fan (recorded, not judged): first full second %.1f rpm, last full second %.1f rpm (S0 %.1f), count at first record %d; %d redial attempts, %.0f s from loss to answer",
		in.FSReason, in.FST, lastBefore.T, float64(t0)/1e6, s[0].K, kN, kAll, firstSecondRPM, lastSecondRPM, ref, s[0].N, attempts, (backAt - lostAt).Seconds())
	if in.FSReason != "boot" || in.FST <= 0 || in.FST > 10_000_000 || in.FST >= lastBefore.T {
		t.Errorf("route R-S4-FAILSAFE: after the power cycle the info text says fs=%s@%d (want boot, 0 < t <= 10 s and under the previous time base %d)", in.FSReason, in.FST, lastBefore.T)
	}
	if !kAll || s[0].K != 0 {
		t.Errorf("route R-S4-FAILSAFE: the applied level is not 0 in every record after the boot (first record k=%d, %d records)", s[0].K, kN)
	}
	if errs != 0 {
		t.Errorf("%d err events after the boot", errs)
	}
}
