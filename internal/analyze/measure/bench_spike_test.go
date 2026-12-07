package measure

// Bench-gated spike tests (plan 07-06, MEAS-01): they run against the real measuring board and skip
// cleanly when SIL_BENCH_DEVICE is unset (D-04). The device address and the key come from the
// environment only (see analyze/README.md, "Bench environment file"); nothing here names them, and
// every log line and result file says "<device>".
//
//	set -a; . "${XDG_CONFIG_HOME:-$HOME/.config}/sil/bench.env"; set +a
//	SIL_BENCH_OUT=<scratch dir> go test -count=1 -timeout 30m -v -run '^TestBenchSpikeS1$' ./internal/analyze/measure/
//
// Every pass criterion is inclusive at its limit. A spike that misses a criterion fails its test after
// its JSON result was written, so the raw numbers of a fail verdict are always on disk.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
	"github.com/zeroflow/esphome-sil/internal/apiclient"
	"github.com/zeroflow/esphome-sil/internal/clock"
)

const (
	benchDeviceEnv = "SIL_BENCH_DEVICE"
	benchKeyEnv    = "SIL_BENCH_KEY"
	benchOutEnv    = "SIL_BENCH_OUT"
	// benchS2SecondsEnv shortens the S2 phases for a dry run of the test itself; the spike runs the default.
	benchS2SecondsEnv = "SIL_BENCH_S2_SECONDS"
)

type benchRec struct {
	meterline.Record
	Recv time.Duration // host clock when the S line arrived
}

type benchEv struct {
	meterline.Event
	Recv time.Duration
}

type benchStock struct {
	Port int
	RPM  float64
	Recv time.Duration
}

// bench is one dialled session with the board plus everything the board sent, with host arrival times.
type bench struct {
	t      *testing.T
	clk    *clock.Real
	addr   string
	host   string
	ctx    context.Context
	cancel context.CancelFunc
	m      *Meter
	wg     sync.WaitGroup

	mu    sync.Mutex
	recs  []benchRec
	evs   []benchEv
	stock []benchStock
	perr  error

	loads    []*apiclient.Conn
	loadWG   sync.WaitGroup
	pingStop context.CancelFunc
	pingWG   sync.WaitGroup
}

// benchMeter dials the board of the environment, or skips the test when SIL_BENCH_DEVICE is unset. The
// cleanup closes the load clients, sends X, then disconnects, so the board is left idle at 0 % (its
// disconnect fail-safe).
func benchMeter(t *testing.T) *bench {
	t.Helper()
	addr := os.Getenv(benchDeviceEnv)
	if addr == "" {
		t.Skip("SIL_BENCH_DEVICE is not set; bench-gated")
	}
	keyText := strings.TrimSpace(os.Getenv(benchKeyEnv))
	if keyText == "" {
		t.Fatalf("%s is set but %s is not", benchDeviceEnv, benchKeyEnv)
	}
	key, err := base64.StdEncoding.DecodeString(keyText)
	if err != nil || len(key) != 32 {
		t.Fatalf("%s is not the base64 of 32 bytes", benchKeyEnv)
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("%s is not HOST:PORT", benchDeviceEnv)
	}
	b := &bench{t: t, clk: clock.NewReal(), addr: addr, host: host}
	b.ctx, b.cancel = context.WithCancel(context.Background())
	dctx, dcancel := clock.WithTimeout(b.ctx, b.clk, 20*time.Second)
	m, err := DialMeter(dctx, addr, key, b.clk, MeterOptions{ClientInfo: "sil-bench-spike"})
	dcancel()
	if err != nil {
		b.cancel()
		t.Fatalf("dial <device>: %s", b.redact(err))
	}
	b.m = m
	b.wg.Add(1)
	go b.pump()
	t.Cleanup(b.shutdown)
	return b
}

func (b *bench) redact(err error) string { return RedactDevice(err.Error(), b.addr, b.host) }

func (b *bench) pump() {
	defer b.wg.Done()
	for {
		it, err := b.m.Next(b.ctx)
		now := b.clk.Now()
		b.mu.Lock()
		if err != nil {
			if b.ctx.Err() == nil && b.perr == nil {
				b.perr = err
			}
			b.mu.Unlock()
			return
		}
		switch it.Kind {
		case ItemSamples:
			for _, r := range it.Records {
				b.recs = append(b.recs, benchRec{r, now})
			}
		case ItemEvent:
			b.evs = append(b.evs, benchEv{it.Event, now})
		case ItemStock:
			b.stock = append(b.stock, benchStock{it.Port, float64(it.RPM), now})
		}
		b.mu.Unlock()
	}
}

// shutdown: the load clients first (no state subscriber but the Meter's may stay), then X, then disconnect.
func (b *bench) shutdown() {
	b.stopLoad()
	cctx, cancel := clock.WithTimeout(context.Background(), b.clk, 5*time.Second)
	_ = b.m.Send(cctx, meterline.FormatX())
	cancel()
	b.cancel()
	_ = b.m.Close()
	b.wg.Wait()
}

func (b *bench) checkPump() {
	b.t.Helper()
	b.mu.Lock()
	err := b.perr
	b.mu.Unlock()
	if err != nil {
		b.t.Fatalf("meter session failed: %s", b.redact(err))
	}
}

func (b *bench) send(line string) {
	b.t.Helper()
	cctx, cancel := clock.WithTimeout(b.ctx, b.clk, 5*time.Second)
	defer cancel()
	if err := b.m.Send(cctx, line); err != nil {
		b.t.Fatalf("send %q: %s", strings.SplitN(line, ",", 2)[0], b.redact(err))
	}
}

func (b *bench) sendQ(seg, port int, duty float64, dwellMS int) {
	b.t.Helper()
	line, err := meterline.FormatQ(seg, port, duty, dwellMS)
	if err != nil {
		b.t.Fatalf("FormatQ: %v", err)
	}
	b.send(line)
}

func (b *bench) evMark() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.evs)
}

func (b *bench) recMark() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.recs)
}

func (b *bench) allRecs() []benchRec {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]benchRec(nil), b.recs...)
}

func (b *bench) allEvs() []benchEv {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]benchEv(nil), b.evs...)
}

func (b *bench) stockFrom(host0, host1 time.Duration, port int) []float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []float64
	for _, s := range b.stock {
		if s.Port == port && s.Recv >= host0 && s.Recv <= host1 {
			out = append(out, s.RPM)
		}
	}
	return out
}

func (b *bench) stockPorts() map[int]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := map[int]int{}
	for _, s := range b.stock {
		m[s.Port]++
	}
	return m
}

// poll waits until cond holds, polling every 2 ms of host time; it fails the test on a dead session.
func (b *bench) poll(timeout time.Duration, what string, cond func() bool) {
	b.t.Helper()
	deadline := b.clk.Now() + timeout
	for !cond() {
		b.checkPump()
		if b.clk.Now() > deadline {
			b.t.Fatalf("timeout after %s waiting for %s", timeout, what)
		}
		_ = b.clk.Sleep(b.ctx, 2*time.Millisecond)
	}
}

// waitEvent returns the first event at index >= from that satisfies pred. A refused command (an err
// event) fails the test unless pred wants it.
func (b *bench) waitEvent(from int, timeout time.Duration, what string, pred func(meterline.Event) bool) (benchEv, int) {
	b.t.Helper()
	var got benchEv
	var refused *benchEv
	idx := from
	b.poll(timeout, what, func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		for ; idx < len(b.evs); idx++ {
			e := b.evs[idx]
			if pred(e.Event) {
				got = e
				return true
			}
			if e.Kind == "err" {
				refused = &e
				return true
			}
		}
		return false
	})
	if refused != nil {
		b.t.Fatalf("the board refused a command while waiting for %s: err %s", what, refused.Code)
	}
	return got, idx
}

// idle sends X and waits for its fail-safe event: the board is idle, every port at 100 %, queue empty.
func (b *bench) idle() {
	b.t.Helper()
	from := b.evMark()
	b.send(meterline.FormatX())
	b.waitEvent(from, 5*time.Second, "the fail-safe event of X", func(e meterline.Event) bool { return e.Kind == "fs" })
}

// hold queues one segment on an idle board and returns its go event.
func (b *bench) hold(seg, port int, duty float64, dwellMS int) benchEv {
	b.t.Helper()
	from := b.evMark()
	b.sendQ(seg, port, duty, dwellMS)
	ev, _ := b.waitEvent(from, 5*time.Second, fmt.Sprintf("go of segment %d", seg),
		func(e meterline.Event) bool { return e.Kind == "go" && e.Seg == seg })
	return ev
}

// waitDevice waits until a record stamped at or after device time tUS has arrived.
func (b *bench) waitDevice(tUS int64, timeout time.Duration) {
	b.t.Helper()
	b.poll(timeout, "a record at the end of the window", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		n := len(b.recs)
		return n > 0 && b.recs[n-1].T >= tUS
	})
}

// settle waits d of host time, failing early on a dead session.
func (b *bench) settle(d time.Duration) {
	b.t.Helper()
	end := b.clk.Now() + d
	for b.clk.Now() < end {
		b.checkPump()
		step := min(500*time.Millisecond, end-b.clk.Now())
		_ = b.clk.Sleep(b.ctx, step)
	}
	b.checkPump()
}

// drops asks the board to republish its info text and returns the sample-ring drop counter.
func (b *bench) drops() uint32 {
	b.t.Helper()
	b.send(meterline.FormatI())
	b.settle(600 * time.Millisecond)
	return b.m.Info().Drops
}

// startLoad starts the S1 load: three extra clients subscribed to the states, draining them, plus a
// ping flood when the system ping may run. It returns what was applied.
func (b *bench) startLoad() string {
	b.t.Helper()
	key, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv(benchKeyEnv)))
	for i := 0; i < 3; i++ {
		dctx, cancel := clock.WithTimeout(b.ctx, b.clk, 15*time.Second)
		c, err := apiclient.Dial(dctx, b.addr, key, b.clk, apiclient.Options{ClientInfo: fmt.Sprintf("sil-bench-load-%d", i)})
		if err != nil {
			cancel()
			b.t.Fatalf("load client %d: %s", i, b.redact(err))
		}
		ch, err := c.SubscribeStates(dctx)
		cancel()
		if err != nil {
			_ = c.Close()
			b.t.Fatalf("load client %d subscribe: %s", i, b.redact(err))
		}
		b.loads = append(b.loads, c)
		b.loadWG.Add(1)
		go func() {
			defer b.loadWG.Done()
			for range ch {
			}
		}()
	}
	applied := "3 extra subscribed clients"
	if path, err := exec.LookPath("ping"); err == nil {
		pctx, pcancel := clock.WithTimeout(b.ctx, b.clk, 2*time.Second)
		probe := exec.CommandContext(pctx, path, "-c", "1", "-W", "1", b.host)
		perr := probe.Run()
		pcancel()
		if perr == nil {
			fctx, fcancel := context.WithCancel(b.ctx)
			b.pingStop = fcancel
			flood := exec.CommandContext(fctx, path, "-i", "0.2", "-s", "1400", b.host)
			if err := flood.Start(); err == nil {
				b.pingWG.Add(1)
				go func() { defer b.pingWG.Done(); _ = flood.Wait() }()
				applied += " + ping -i 0.2 -s 1400"
			} else {
				fcancel()
				b.pingStop = nil
			}
		}
	}
	if !strings.Contains(applied, "ping") {
		applied += "; ping not applied (not permitted for this user)"
	}
	return applied
}

func (b *bench) stopLoad() {
	if b.pingStop != nil {
		b.pingStop()
		b.pingWG.Wait()
		b.pingStop = nil
	}
	for _, c := range b.loads {
		_ = c.Close()
	}
	b.loadWG.Wait()
	b.loads = nil
}

// logInfo logs what the S* rows need to say about the environment.
func (b *bench) logInfo() map[string]any {
	in := b.m.Info()
	dev := b.m.DeviceInfo()
	env := map[string]any{
		"proto": in.Proto, "fw": in.FW, "sample_ms": in.SampleMS, "batch": in.Batch, "ports": in.Ports,
		"max_duty": in.MaxDuty, "esphome_version": dev.ESPHomeVersion, "compiled": dev.CompilationTime, "model": dev.Model,
	}
	b.t.Logf("board <device>: %v", env)
	return env
}

// writeBenchJSON writes the raw numbers of a spike to SIL_BENCH_OUT/<name>.json (a scratch directory
// outside the repository) and logs where; without SIL_BENCH_OUT it only logs the JSON.
func writeBenchJSON(t *testing.T, name string, v any) {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatalf("marshal %s: %v", name, err)
	}
	dir := os.Getenv(benchOutEnv)
	if dir == "" {
		t.Logf("%s result (set %s to keep it):\n%s", name, benchOutEnv, data)
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", benchOutEnv, err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), append(data, '\n'), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	t.Logf("wrote %s.json", name)
}

// ---- statistics ----

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

// sd is the sample standard deviation.
func sd(xs []float64) float64 {
	if len(xs) < 2 {
		return 0
	}
	m := mean(xs)
	s := 0.0
	for _, x := range xs {
		s += (x - m) * (x - m)
	}
	return math.Sqrt(s / float64(len(xs)-1))
}

// pct is the nearest-rank percentile (p in 0..100) of xs.
func pct(xs []float64, p float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	i := int(math.Ceil(p/100*float64(len(s)))) - 1
	return s[max(0, min(i, len(s)-1))]
}

func maxOf(xs []float64) float64 {
	m := math.Inf(-1)
	for _, x := range xs {
		m = math.Max(m, x)
	}
	return m
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// cumAt is the cumulative count of port p (0..3) at device time t (us), interpolated linearly between the
// two records around t.
func cumAt(recs []benchRec, p int, t int64) float64 {
	i := sort.Search(len(recs), func(i int) bool { return recs[i].T >= t })
	switch {
	case i == len(recs):
		return float64(recs[len(recs)-1].N[p])
	case recs[i].T == t || i == 0:
		return float64(recs[i].N[p])
	}
	a, c := recs[i-1], recs[i]
	f := float64(t-a.T) / float64(c.T-a.T)
	return float64(a.N[p]) + f*float64(c.N[p]-a.N[p])
}

// rpmOf is the mean rpm of port p over [t0, t1] device us at 2 pulses per revolution.
func rpmOf(recs []benchRec, p int, t0, t1 int64) float64 {
	return (cumAt(recs, p, t1) - cumAt(recs, p, t0)) / (float64(t1-t0) / 1e6) * 60 / 2
}

// hostAt is the arrival time of the first record stamped at or after device time t.
func hostAt(recs []benchRec, t int64) time.Duration {
	i := sort.Search(len(recs), func(i int) bool { return recs[i].T >= t })
	if i == len(recs) {
		i--
	}
	return recs[i].Recv
}

// monotonicViolations counts records that step backwards in seq, device time or any count.
func monotonicViolations(recs []benchRec) int {
	n := 0
	for i := 1; i < len(recs); i++ {
		a, c := recs[i-1], recs[i]
		bad := c.Seq <= a.Seq || c.T <= a.T
		for p := 0; p < 4; p++ {
			bad = bad || c.N[p] < a.N[p]
		}
		if bad {
			n++
		}
	}
	return n
}

// ---- S0 ----

// TestBenchSpikeS0: pin table and tach convention (RESEARCH Q9 S0). Port 1 at 100 % for 30 s after 10 s
// of settling: counts rise only on port 1, and port 1 reads 1800 rpm +/- 15 % at 2 pulses per revolution.
func TestBenchSpikeS0(t *testing.T) {
	b := benchMeter(t)
	env := b.logInfo()
	b.idle()
	from := b.evMark()
	go0 := b.hold(0, 1, 1, 45000)
	t0, t1 := go0.T+10_000_000, go0.T+40_000_000
	b.waitDevice(t1+500_000, 60*time.Second)
	b.idle()
	all := b.allRecs()
	var delta [4]float64
	for p := 0; p < 4; p++ {
		delta[p] = cumAt(all, p, t1) - cumAt(all, p, t0)
	}
	rpm := rpmOf(all, 0, t0, t1)
	stock := b.stockFrom(hostAt(all, t0), hostAt(all, t1), 1)
	stockMean := mean(stock)
	errs := 0
	for _, e := range b.allEvs()[from:] {
		if e.Kind == "err" {
			errs++
		}
	}
	const lo, hi = 1530.0, 2070.0
	res := map[string]any{
		"spike": "S0", "env": env, "window_s": 30, "settle_s": 10,
		"count_delta_ports": delta, "port1_rpm": rpm, "stock1_mean_rpm": stockMean, "stock1_readings": len(stock),
		"rpm_limit_lo": lo, "rpm_limit_hi": hi, "err_events": errs,
		"monotonic_violations": monotonicViolations(all),
	}
	port1ok := rpm >= lo && rpm <= hi
	others := delta[1] == 0 && delta[2] == 0 && delta[3] == 0
	res["verdict"] = map[bool]string{true: "pass", false: "fail"}[port1ok && others && stockMean >= lo && stockMean <= hi]
	writeBenchJSON(t, "S0", res)
	t.Logf("S0: counts delta per port %v over 30 s, port 1 %.1f rpm (limits %.0f..%.0f), stock %.1f rpm over %d readings",
		delta, rpm, lo, hi, stockMean, len(stock))
	if !others {
		t.Errorf("route R-S0-PINS: counts on a port other than 1: deltas %v", delta)
	}
	if delta[0] == 0 {
		t.Errorf("route R-S0-PINS: no counts on port 1 at 100 %%")
	} else if !port1ok {
		t.Errorf("route R-S0-PPR: port 1 reads %.1f rpm at ppr 2, outside %.0f..%.0f", rpm, lo, hi)
	}
	if len(stock) == 0 {
		t.Errorf("route R-S1-XCHECK: the stock channel of port 1 delivered no reading")
	} else if stockMean < lo || stockMean > hi {
		t.Errorf("stock reading of port 1 %.1f rpm outside %.0f..%.0f", stockMean, lo, hi)
	}
	if errs != 0 {
		t.Errorf("%d err events", errs)
	}
}

// ---- S5 ----

// TestBenchSpikeS5: ledc depth, frequency and applied duty (RESEARCH Q9 S5).
func TestBenchSpikeS5(t *testing.T) {
	b := benchMeter(t)
	env := b.logInfo()
	type row struct {
		Duty        float64 `json:"duty"`
		GoK         uint32  `json:"go_k"`
		GoMax       uint32  `json:"go_max"`
		WantK       uint32  `json:"want_k"`
		RecK        int64   `json:"first_record_k"`
		DutyReg     uint32  `json:"ledc_duty_reg"`
		FreqHz      uint32  `json:"ledc_freq_hz"`
		FreqChecked bool    `json:"freq_checked"`
		Pass        bool    `json:"pass"`
	}
	var rows []row
	fail := false
	for i, d := range []float64{0, 0.01, 0.35, 0.5, 0.999, 1} {
		b.idle()
		goEv := b.hold(i, 1, d, 3000)
		from := b.evMark()
		b.send(mustD(t, 1))
		led, _ := b.waitEvent(from, 5*time.Second, "ledc event", func(e meterline.Event) bool { return e.Kind == "ledc" })
		want := meterline.Quantise(d, 2047)
		b.poll(5*time.Second, "a record of the segment", func() bool {
			for _, r := range b.allRecs() {
				if r.Seg == i {
					return true
				}
			}
			return false
		})
		recK := int64(-1)
		for _, r := range b.allRecs() {
			if r.Seg == i {
				recK = int64(r.K)
				break
			}
		}
		r := row{Duty: d, GoK: goEv.K, GoMax: goEv.Max, WantK: want, RecK: recK, DutyReg: led.DutyReg, FreqHz: led.FreqHz,
			FreqChecked: d >= 0.01 && d <= 0.999}
		r.Pass = goEv.K == want && goEv.Max == 2047 && recK == int64(want) && (!r.FreqChecked || (led.FreqHz >= 24750 && led.FreqHz <= 25250))
		fail = fail || !r.Pass
		rows = append(rows, r)
		t.Logf("S5 d=%v: go k=%d (want %d) max=%d, first record k=%d, ledc duty_reg=%d freq=%d Hz, pass=%v",
			d, goEv.K, want, goEv.Max, recK, led.DutyReg, led.FreqHz, r.Pass)
	}
	b.idle()
	writeBenchJSON(t, "S5", map[string]any{"spike": "S5", "env": env, "rows": rows, "verdict": map[bool]string{true: "fail", false: "pass"}[fail]})
	if fail {
		t.Errorf("route R-S5-LEDC: at least one row misses Quantise(d, 2047), max 2047 or 24750..25250 Hz")
	}
}

func mustD(t *testing.T, port int) string {
	t.Helper()
	s, err := meterline.FormatD(port)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// ---- S6 ----

// offsetEstimate is min over the records and events of (host arrival - device time): the clock offset plus
// the least one-way delay of the board's lines.
func offsetEstimate(recs []benchRec, evs []benchEv) time.Duration {
	best := time.Duration(math.MaxInt64)
	for _, r := range recs {
		best = min(best, r.Recv-time.Duration(r.T)*time.Microsecond)
	}
	for _, e := range evs {
		best = min(best, e.Recv-time.Duration(e.T)*time.Microsecond)
	}
	return best
}

// TestBenchSpikeS6: command latency and switch jitter (RESEARCH Q9 S6).
func TestBenchSpikeS6(t *testing.T) {
	b := benchMeter(t)
	env := b.logInfo()

	// (a) 20 idle commands: host send to the go event, and the device effect time mapped to host time.
	type send struct {
		sentAt time.Duration
		goEv   benchEv
	}
	var sends []send
	for i := 0; i < 20; i++ {
		b.idle()
		b.settle(300 * time.Millisecond)
		from := b.evMark()
		sentAt := b.clk.Now()
		b.sendQ(i, 1, 0.5, 2000)
		ev, _ := b.waitEvent(from, 5*time.Second, "go", func(e meterline.Event) bool { return e.Kind == "go" && e.Seg == i })
		sends = append(sends, send{sentAt, ev})
	}
	b.idle()
	off := offsetEstimate(b.allRecs(), b.allEvs())
	var rtt, eff []float64
	for _, s := range sends {
		rtt = append(rtt, ms(s.goEv.Recv-s.sentAt))
		effHost := time.Duration(s.goEv.T)*time.Microsecond + off
		eff = append(eff, ms(effHost-s.sentAt))
	}

	// (b) 100 segments of 1 s at alternating 0.4/0.6; Q(i+1) goes out when go(i) arrives.
	b.idle()
	b.settle(300 * time.Millisecond)
	const n = 100
	from := b.evMark()
	b.sendQ(0, 1, 0.4, 1000)
	idx := from
	gos := make([]benchEv, n)
	for i := 0; i < n; i++ {
		ev, next := b.waitEvent(idx, 5*time.Second, fmt.Sprintf("go of segment %d", i),
			func(e meterline.Event) bool { return e.Kind == "go" && e.Seg == i })
		gos[i], idx = ev, next+1
		if i+1 < n {
			duty := 0.4
			if (i+1)%2 == 1 {
				duty = 0.6
			}
			b.sendQ(i+1, 1, duty, 1000)
		}
	}
	b.waitEvent(idx, 5*time.Second, "the end event", func(e meterline.Event) bool { return e.Kind == "end" })
	var spacing []float64
	minSp, maxSp := math.Inf(1), math.Inf(-1)
	outOfBand := 0
	for i := 1; i < n; i++ {
		d := float64(gos[i].T - gos[i-1].T)
		spacing = append(spacing, d)
		minSp, maxSp = math.Min(minSp, d), math.Max(maxSp, d)
		if d < 999000 || d > 1001000 {
			outOfBand++
		}
	}
	errs := 0
	for _, e := range b.allEvs() {
		if e.Kind == "err" {
			errs++
		}
	}
	b.idle()
	res := map[string]any{
		"spike": "S6", "env": env,
		"commands": len(sends), "send_to_go_arrival_ms_p50": pct(rtt, 50), "send_to_go_arrival_ms_p99": pct(rtt, 99), "send_to_go_arrival_ms_max": maxOf(rtt),
		"host_to_effect_ms_p50": pct(eff, 50), "host_to_effect_ms_p99": pct(eff, 99), "host_to_effect_ms_max": maxOf(eff),
		"offset_note":    "host_to_effect = (go t_us + min(host arrival - t_us)) - host send time: it contains the least device-to-host delay",
		"chain_segments": n, "chain_spacing_us_min": minSp, "chain_spacing_us_max": maxSp,
		"chain_spacing_us_mean": mean(spacing), "chain_spacing_us_sd": sd(spacing), "chain_out_of_band": outOfBand,
		"limit_lo_us": 999000, "limit_hi_us": 1001000, "err_events": errs,
	}
	res["verdict"] = map[bool]string{true: "pass", false: "fail"}[outOfBand == 0 && errs == 0]
	writeBenchJSON(t, "S6", res)
	t.Logf("S6: send to go arrival p50 %.1f p99 %.1f ms, host to effect p50 %.1f p99 %.1f ms; 99 switch spacings min %.0f max %.0f us (limits 999000..1001000), %d out of band",
		pct(rtt, 50), pct(rtt, 99), pct(eff, 50), pct(eff, 99), minSp, maxSp, outOfBand)
	if outOfBand != 0 {
		t.Errorf("route R-S6-TIMER: %d of %d switch spacings outside 999000..1001000 us (min %.0f, max %.0f)", outOfBand, n-1, minSp, maxSp)
	}
	if errs != 0 {
		t.Errorf("%d err events", errs)
	}
}

// ---- S1 ----

type s1Hold struct {
	Name     string             `json:"name"`
	Port     int                `json:"port"`
	Duty     float64            `json:"duty"`
	Load     string             `json:"load,omitempty"`
	WindowS  float64            `json:"window_s"`
	Delta    [4]float64         `json:"count_delta"`
	RPM      float64            `json:"port1_pcnt_rpm,omitempty"`
	Stock    float64            `json:"port1_stock_mean_rpm,omitempty"`
	StockN   int                `json:"port1_stock_readings,omitempty"`
	DiffPct  float64            `json:"pcnt_vs_stock_pct,omitempty"`
	Windows  []float64          `json:"window_counts_10s,omitempty"`
	Extra    map[string]float64 `json:"extra,omitempty"`
	Verdicts []string           `json:"fails,omitempty"`
}

// s1Measure holds one segment and analyses [settle, settle+window] of it.
func (b *bench) s1Measure(seg, port int, duty float64, settle, window time.Duration) (s1Hold, []benchRec) {
	b.t.Helper()
	b.idle()
	g := b.hold(seg, port, duty, int((settle+window)/time.Millisecond)+3000)
	t0, t1 := g.T+settle.Microseconds(), g.T+(settle+window).Microseconds()
	b.waitDevice(t1+300_000, settle+window+60*time.Second)
	all := b.allRecs()
	h := s1Hold{Port: port, Duty: duty, WindowS: window.Seconds()}
	for p := 0; p < 4; p++ {
		h.Delta[p] = cumAt(all, p, t1) - cumAt(all, p, t0)
	}
	h.RPM = rpmOf(all, 0, t0, t1)
	stock := b.stockFrom(hostAt(all, t0), hostAt(all, t1), 1)
	h.StockN, h.Stock = len(stock), mean(stock)
	if len(stock) == 0 {
		h.Stock = 0
	}
	if h.Stock > 0 && h.RPM > 0 {
		h.DiffPct = math.Abs(h.RPM-h.Stock) / h.RPM * 100
	}
	for k := 0; k+1 <= int(window.Seconds()/10); k++ {
		a, c := t0+int64(k)*10_000_000, t0+int64(k+1)*10_000_000
		h.Windows = append(h.Windows, cumAt(all, 0, c)-cumAt(all, 0, a))
	}
	return h, all
}

// TestBenchSpikeS1: count fidelity under Wi-Fi load and PWM crosstalk (RESEARCH Q9 S1).
func TestBenchSpikeS1(t *testing.T) {
	b := benchMeter(t)
	env := b.logInfo()
	var holds []s1Hold
	var routes []string
	seg := 0
	fail := func(route, format string, a ...any) {
		msg := fmt.Sprintf(format, a...)
		routes = append(routes, route+": "+msg)
		t.Errorf("route %s: %s", route, msg)
	}

	// Let port 1 reach full speed first.
	b.idle()
	b.settle(15 * time.Second)

	// (a) idle 120 s, (b) the same under load.
	ha, _ := b.s1Measure(seg, 1, 1.0, 0, 120*time.Second)
	seg++
	ha.Name = "a_idle_100"
	holds = append(holds, ha)

	load := b.startLoad()
	t.Logf("S1 load: %s", load)
	b.settle(3 * time.Second)
	hb, _ := b.s1Measure(seg, 1, 1.0, 0, 120*time.Second)
	seg++
	b.stopLoad()
	hb.Name, hb.Load = "b_load_100", load
	holds = append(holds, hb)

	for _, h := range []*s1Hold{&ha, &hb} {
		if len(h.Windows) != 12 {
			t.Fatalf("expected 12 windows of 10 s, got %d", len(h.Windows))
		}
		if h.StockN == 0 {
			fail("R-S1-XCHECK", "%s: the stock channel of port 1 delivered no reading", h.Name)
		} else if h.DiffPct > 1 {
			fail("R-S1-MEAS07", "%s: PCNT %.2f rpm vs stock %.2f rpm differ by %.3f %% (limit 1 %%)", h.Name, h.RPM, h.Stock, h.DiffPct)
		}
		if h.Delta[1] != 0 || h.Delta[2] != 0 || h.Delta[3] != 0 {
			fail("R-S1-FILTER", "%s: counts on ports 2-4 while port 1 runs: %v", h.Name, h.Delta)
		}
	}
	idleMean, idleSD := mean(ha.Windows), sd(ha.Windows)
	tol := math.Max(2, 3*idleSD)
	worst := 0.0
	for _, w := range hb.Windows {
		worst = math.Max(worst, math.Abs(w-idleMean))
	}
	hb.Extra = map[string]float64{"idle_window_mean": idleMean, "idle_window_sd": idleSD, "tolerance_pulses": tol, "worst_deviation_pulses": worst}
	holds[1] = hb
	if worst > tol {
		fail("R-S1-MEAS07", "load windows deviate by up to %.2f pulses from the idle mean %.2f, tolerance max(2, 3 SD=%.2f)=%.2f", worst, idleMean, 3*idleSD, tol)
	}

	// (c) an empty port swept with port 1 running, then port 1 swept with the empty ports watched.
	for _, d := range []float64{0, 0.2, 0.5, 0.8, 1.0} {
		h, _ := b.s1Measure(seg, 2, d, 5*time.Second, 25*time.Second)
		seg++
		h.Name = fmt.Sprintf("c_port2_empty_%v", d)
		holds = append(holds, h)
		if h.Delta[1] != 0 || h.Delta[2] != 0 || h.Delta[3] != 0 {
			fail("R-S1-FILTER", "%s: counts on the empty ports: %v", h.Name, h.Delta)
		}
		if h.Delta[0] <= 0 {
			t.Errorf("%s: port 1 (at 100 %%) did not count", h.Name)
		}
	}
	for _, d := range []float64{0.2, 0.5, 0.8} {
		h, _ := b.s1Measure(seg, 1, d, 5*time.Second, 25*time.Second)
		seg++
		h.Name = fmt.Sprintf("c_port1_%v_watch_2to4", d)
		holds = append(holds, h)
		if h.Delta[1] != 0 || h.Delta[2] != 0 || h.Delta[3] != 0 {
			fail("R-S1-FILTER", "%s: counts on ports 2-4: %v", h.Name, h.Delta)
		}
	}

	// (d) PCNT vs the stock ISR mean at low and mid duty, 60 s each (10 s settling, 50 s window).
	for _, d := range []float64{0.2, 0.5} {
		h, _ := b.s1Measure(seg, 1, d, 10*time.Second, 50*time.Second)
		seg++
		h.Name = fmt.Sprintf("d_port1_%v", d)
		holds = append(holds, h)
		if h.StockN == 0 {
			fail("R-S1-XCHECK", "%s: the stock channel delivered no reading", h.Name)
		} else if h.DiffPct > 1 {
			fail("R-S1-MEAS07", "%s: PCNT %.2f rpm vs stock %.2f rpm differ by %.3f %% (limit 1 %%)", h.Name, h.RPM, h.Stock, h.DiffPct)
		}
	}
	b.idle()
	all := b.allRecs()
	mv := monotonicViolations(all)
	if mv != 0 {
		fail("R-S1-MEAS07", "%d records step backwards in seq, time or a count", mv)
	}
	ports := b.stockPorts()
	res := map[string]any{
		"spike": "S1", "env": env, "holds": holds, "monotonic_violations": mv, "records": len(all),
		"stock_ports_delivering": ports, "load_applied": load, "fails": routes,
		"window_rule": "tolerance = max(2 pulses, 3 x SD of the twelve idle 10 s window counts); SE of one window = SD of the idle windows",
	}
	res["verdict"] = map[bool]string{true: "pass", false: "fail"}[len(routes) == 0]
	writeBenchJSON(t, "S1", res)
	for _, h := range holds {
		t.Logf("S1 %-26s port %d duty %.2f: delta %v, pcnt %.1f rpm, stock %.1f rpm (%d readings, diff %.3f %%)",
			h.Name, h.Port, h.Duty, h.Delta, h.RPM, h.Stock, h.StockN, h.DiffPct)
	}
	t.Logf("S1 idle 10 s windows %v; load windows %v; tolerance %.2f; stock ports delivering %v", ha.Windows, hb.Windows, tol, ports)
}

// ---- S2 ----

type s2Stat struct {
	Records       int     `json:"records"`
	Expected      int     `json:"expected"`
	Holes         int     `json:"missing_records"`
	HoleRuns      int     `json:"hole_runs"`
	HolePct       float64 `json:"holes_pct"`
	LongestHoleS  float64 `json:"longest_hole_s"`
	ArrivalP50Ms  float64 `json:"arrival_p50_ms"`
	ArrivalP99Ms  float64 `json:"arrival_p99_ms"`
	ArrivalMaxMs  float64 `json:"arrival_max_ms"`
	BatchArrP99Ms float64 `json:"batch_last_record_arrival_p99_ms"`
	SpacingP99Ms  float64 `json:"spacing_dev_p99_ms"`
	SpacingMaxMs  float64 `json:"spacing_dev_max_ms"`
	DeviceDrops   uint32  `json:"device_drops_during"`
	WindowS       float64 `json:"window_s"`
	MonotonicViol int     `json:"monotonic_violations"`
}

type s2Pair struct{ MS, Batch int }

// s2Analyse computes the four S2 metrics of one phase; off is the offset estimate of the configuration.
func s2Analyse(recs []benchRec, periodMS int, off time.Duration) s2Stat {
	st := s2Stat{Records: len(recs), MonotonicViol: monotonicViolations(recs)}
	if len(recs) == 0 {
		return st
	}
	first, last := recs[0].Seq, recs[len(recs)-1].Seq
	st.Expected = int(last-first) + 1
	st.Holes = st.Expected - len(recs)
	st.HolePct = float64(st.Holes) / float64(st.Expected) * 100
	longest := 0
	for i := 1; i < len(recs); i++ {
		if gap := int(recs[i].Seq-recs[i-1].Seq) - 1; gap > 0 {
			st.HoleRuns++
			longest = max(longest, gap)
		}
	}
	st.LongestHoleS = float64(longest*periodMS) / 1000
	var arr, batchArr, sp []float64
	for i, r := range recs {
		lat := r.Recv - time.Duration(r.T)*time.Microsecond - off
		arr = append(arr, ms(lat))
		if i+1 == len(recs) || recs[i+1].Recv != r.Recv {
			batchArr = append(batchArr, ms(lat))
		}
		if i > 0 && r.Seq == recs[i-1].Seq+1 {
			sp = append(sp, math.Abs(float64(r.T-recs[i-1].T)-float64(periodMS)*1000)/1000)
		}
	}
	st.ArrivalP50Ms, st.ArrivalP99Ms, st.ArrivalMaxMs = pct(arr, 50), pct(arr, 99), maxOf(arr)
	st.BatchArrP99Ms = pct(batchArr, 99)
	st.SpacingP99Ms, st.SpacingMaxMs = pct(sp, 99), maxOf(sp)
	return st
}

func (s s2Stat) passes(idle bool) bool {
	holes := s.HolePct <= 2
	if idle {
		holes = s.Holes == 0
	}
	return holes && s.ArrivalP99Ms <= 500 && s.SpacingP99Ms <= 1
}

// TestBenchSpikeS2: achievable sample and publish rate (RESEARCH Q9 S2), the seven (sample_ms, batch) pairs the
// core accepts. A pair that misses a criterion is data, not a failure.
func TestBenchSpikeS2(t *testing.T) {
	b := benchMeter(t)
	env := b.logInfo()
	secs := 300
	if v := os.Getenv(benchS2SecondsEnv); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 10 {
			t.Fatalf("%s must be an integer of at least 10", benchS2SecondsEnv)
		}
		secs = n
	}
	pairs := []s2Pair{{50, 4}, {50, 10}, {100, 2}, {100, 5}, {100, 10}, {200, 1}, {200, 5}}
	type cfgRes struct {
		Pair  s2Pair  `json:"pair"`
		Idle  s2Stat  `json:"idle"`
		Load  s2Stat  `json:"load"`
		OffMs float64 `json:"offset_ms"`
		Meets bool    `json:"meets_all_four"`
		Bound float64 `json:"min_dwell_bound_s"`
	}
	var results []cfgRes
	seg := 0
	loadApplied := ""
	finish := func() {
		best := -1
		for i, r := range results {
			if !r.Meets {
				continue
			}
			if best < 0 || r.Pair.Batch > results[best].Pair.Batch ||
				(r.Pair.Batch == results[best].Pair.Batch && r.Pair.MS < results[best].Pair.MS) {
				best = i
			}
		}
		out := map[string]any{"spike": "S2", "env": env, "phase_s": secs, "load_applied": loadApplied, "configs": results,
			"rule": "0 missing records idle, <= 2 % under load, arrival p99 <= 500 ms and spacing deviation p99 <= 1 ms in both; largest batch, ties the smaller sample period"}
		if best >= 0 {
			out["chosen"] = results[best].Pair
			out["verdict"] = "pass"
		} else {
			out["chosen"] = nil
			out["verdict"] = "fail"
		}
		writeBenchJSON(t, "S2", out)
	}
	defer func() {
		if len(results) > 0 {
			finish()
		}
	}()

	phase := func(pair s2Pair, withLoad bool) []benchRec {
		b.idle()
		if withLoad {
			loadApplied = b.startLoad()
			b.settle(3 * time.Second)
		}
		b.settle(5 * time.Second) // fan back at full speed; the window starts after the first second anyway
		g := b.hold(seg, 1, 1.0, (secs+20)*1000)
		t0, t1 := g.T+1_000_000, g.T+int64(secs)*1_000_000
		b.waitDevice(t1+500_000, time.Duration(secs+60)*time.Second)
		if withLoad {
			b.stopLoad()
		}
		var out []benchRec
		for _, r := range b.allRecs() {
			if r.Seg == seg && r.T >= t0 && r.T <= t1 {
				out = append(out, r)
			}
		}
		seg++
		return out
	}

	for _, pair := range pairs {
		b.idle()
		from := b.evMark()
		line, err := meterline.FormatC(pair.MS, pair.Batch)
		if err != nil {
			t.Fatal(err)
		}
		b.send(line)
		b.waitEvent(from, 5*time.Second, "the cfg event", func(e meterline.Event) bool {
			return e.Kind == "cfg" && e.SampleMS == pair.MS && e.Batch == pair.Batch
		})
		d0 := b.drops()
		idleRecs := phase(pair, false)
		d1 := b.drops()
		loadRecs := phase(pair, true)
		d2 := b.drops()
		// One offset estimate per configuration, over both phases.
		all := append(append([]benchRec(nil), idleRecs...), loadRecs...)
		off := offsetEstimate(all, nil)
		r := cfgRes{Pair: pair, OffMs: ms(off), Bound: float64(pair.Batch*pair.MS)/1000 + 1}
		r.Idle = s2Analyse(idleRecs, pair.MS, off)
		r.Load = s2Analyse(loadRecs, pair.MS, off)
		r.Idle.DeviceDrops, r.Load.DeviceDrops = d1-d0, d2-d1
		r.Idle.WindowS, r.Load.WindowS = float64(secs-1), float64(secs-1)
		r.Meets = r.Idle.passes(true) && r.Load.passes(false)
		results = append(results, r)
		writeBenchJSON(t, "S2", map[string]any{"spike": "S2", "partial": true, "configs": results})
		t.Logf("S2 %3d ms x %2d: idle holes %d (%.3f %%, longest %.1f s) arrival p99 %.0f ms spacing p99 %.3f ms drops %d | load holes %d (%.3f %%, longest %.1f s) arrival p99 %.0f ms spacing p99 %.3f ms drops %d | meets=%v",
			pair.MS, pair.Batch, r.Idle.Holes, r.Idle.HolePct, r.Idle.LongestHoleS, r.Idle.ArrivalP99Ms, r.Idle.SpacingP99Ms, r.Idle.DeviceDrops,
			r.Load.Holes, r.Load.HolePct, r.Load.LongestHoleS, r.Load.ArrivalP99Ms, r.Load.SpacingP99Ms, r.Load.DeviceDrops, r.Meets)
	}
	b.idle()
	// Back to the firmware defaults so the board is left as it boots.
	from := b.evMark()
	b.send("C,100,5")
	b.waitEvent(from, 5*time.Second, "the cfg event", func(e meterline.Event) bool { return e.Kind == "cfg" })
}
