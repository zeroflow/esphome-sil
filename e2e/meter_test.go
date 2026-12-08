//go:build sil_e2e

package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/apiclient"
	"github.com/zeroflow/esphome-sil/internal/apiclient/apiproto"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/control"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// The host twin of the measuring firmware (plan 07-10): analyze/firmware/meter-host.yaml run by `sil up`.
// These tests dial it with the same Go code the bench uses (measure.DialMeter, NewNativeBoard, Run), on
// 127.0.0.1 and the instance's API port.

// meterHostBoardID is the board id of the host twin's recordings: it matches the header rule of the run
// command and cannot be mistaken for real hardware.
const meterHostBoardID = "sil-host-meter-rev0.0"

// meterShortPlan is the plan of the contract tests, 45 s of real time on the host: a rest, full duty, a sweep
// point, a step and a closing rest. Every dwell is above measure.MinDwell of 50 ms x 10.
const meterShortPlan = `name = "meter-short"

[[segment]]
role = "rest"
duty = 0.0
dwell_s = 5.0

[[segment]]
role = "top"
duty = 1.0
dwell_s = 10.0

[[segment]]
role = "sweep_down"
duty = 0.5
dwell_s = 10.0

[[segment]]
role = "step"
duty = 0.3
dwell_s = 10.0

[[segment]]
role = "rest"
duty = 0.0
dwell_s = 10.0
`

// meterDay is the UTC day of a run, YYYY-MM-DD, the date of the recording header (read from the injected
// clock like the run command does).
func meterDay() string { return sysClock.Deadline(0).UTC().Format(time.DateOnly) }

// meterInst is a running host twin and what its tests need to talk to it.
type meterInst struct {
	env  *Env
	name string
	port int
	key  string // base64, as `sil status` prints it
	raw  []byte // the 32 decoded bytes
}

// meterFanID is the fan every measuring-firmware test judges against: the synthetic Arctic (testdata/fans-synthetic,
// PD-01), the schema 2 plain P12 kept outside the library so the shipped default can change without moving it.
const meterFanID = "arctic-p12-pwm-pst"

// meterFanDir is the library directory of every measuring-firmware instance: the synthetic Arctic's own.
func meterFanDir(t *testing.T) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "testdata", "fans-synthetic")
}

// meterFanFile is the truth side of every measuring-firmware test: the synthetic Arctic (testdata/fans-synthetic).
// The instance must run this fan (meterFanMismatch), TestMeterRecovery fits against it and judges against it.
func meterFanFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(meterFanDir(t), meterFanID+".toml")
}

// meterFanMismatch returns one sentence per difference between the fan that instance name runs on port and
// the fan file fanFile, and an empty list when the instance runs that file's fan.
//
// It guards against the loop of 07-12 to 07-15: newEnv pins every instance to testdata/fans-v0.1.0 (the
// schema 1 flat fan the exact-rpm tests need), so a measuring-firmware instance without an override ran the
// v0.1.0 fan while the test judged against the schema 2 file. The fan id is the same in both files, so the id
// alone proves nothing; the schema does: the pin gives schema 1, the synthetic copy schema 2.
//
// It reads the instance's own JSON: `ports[].fan` of `sil status`, and `fans[].id`, `schema` and the rest of
// the entry of `sil fans -i` (the library of the instance's own supervisor, so its SIL_FAN_DIR decides). The
// whole entry is compared with control.NewFanInfo of fanFile, the builder `sil fans` itself uses, as decoded
// JSON. Limit: `sil fans` exposes no hash and no model numbers (taus, curves, delay, noise); that the numbers
// are those of the file follows from SIL_FAN_DIR naming the directory of that very file (meterUp).
func meterFanMismatch(t *testing.T, env *Env, name string, port int, fanFile string) []string {
	t.Helper()
	id := strings.TrimSuffix(filepath.Base(fanFile), filepath.Ext(fanFile))
	var reasons []string

	st := env.Status(t, name)
	ports := jgetSlice(st, "ports")
	if port < 1 || port > len(ports) {
		return append(reasons, fmt.Sprintf("sil status lists %d ports, no port %d", len(ports), port))
	}
	if got := jget(ports[port-1], "port"); got != float64(port) {
		reasons = append(reasons, fmt.Sprintf("ports[%d] of sil status is port %v, want %d", port-1, got, port))
	}
	if got := jget(ports[port-1], "fan"); got != id {
		reasons = append(reasons, fmt.Sprintf("port %d runs fan %v, want %q", port, got, id))
	}

	out, code, stderr := env.Sil(t, "fans", "-i", name)
	if code != 0 {
		t.Fatalf("sil fans -i %s: exit %d: %v\n%s", name, code, out, stderr)
	}
	var entry any
	for _, f := range jgetSlice(out, "fans") {
		if jget(f, "id") == id {
			entry = f
			break
		}
	}
	if entry == nil {
		return append(reasons, fmt.Sprintf("the library of the instance has no fan %q", id))
	}
	if got := jget(entry, "schema"); got != 2.0 {
		reasons = append(reasons, fmt.Sprintf("fan %q of the instance is schema %v, want 2", id, got))
	}

	params, _, err := fanlib.LoadFile(fanFile)
	if err != nil {
		t.Fatalf("load %s: %v", fanFile, err)
	}
	raw, err := json.Marshal(control.NewFanInfo(id, params))
	if err != nil {
		t.Fatalf("marshal the truth entry: %v", err)
	}
	var want any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("decode the truth entry: %v", err)
	}
	if !reflect.DeepEqual(entry, want) {
		got, _ := json.Marshal(entry)
		reasons = append(reasons, fmt.Sprintf("the sil fans entry of the instance differs from %s: got %s, want %s", filepath.Base(fanFile), got, raw))
	}
	return reasons
}

// meterUp brings up meter-host.yaml as instance name, with ports 2 to 4 unplugged like the single-fan
// bench (Phase 5 FAULT-05), so the other-ports rule of the run preflight sees 0. extra are more flags of
// `sil up` (the recovery test passes --seed).
//
// newEnv pins every instance to testdata/fans-v0.1.0 for the exact-rpm tests; the measuring-firmware tests
// compare against the synthetic Arctic (testdata/fans-synthetic, PD-01), so meterUp overrides the pin with that
// directory, names the fan with --fan (no dependence on fanlib.DefaultFan) and checks the instance with
// meterFanMismatch.
func meterUp(t *testing.T, name string, extra ...string) *meterInst {
	t.Helper()
	env := newEnv(t)
	env.Extra = append(env.Extra, "SIL_FAN_DIR="+meterFanDir(t))
	up := env.Up(t, name, append([]string{"--config", filepath.Join(repoRoot(t), "analyze", "firmware", "meter-host.yaml"), "--fan", meterFanID}, extra...)...)
	if reasons := meterFanMismatch(t, env, name, 1, meterFanFile(t)); len(reasons) > 0 {
		t.Fatalf("the instance does not run the fan the test judges against: %s", strings.Join(reasons, "; "))
	}
	seed := "absent"
	if v, ok := seedOf(env.Status(t, name)); ok {
		seed = fmt.Sprint(v)
	}
	t.Logf("truth side: port 1 runs %s, schema 2, sil fans entry equals testdata/fans-synthetic/%s.toml; sim.seed %s", meterFanID, meterFanID, seed)
	api, _ := up["api"].(map[string]any)
	port, _ := api["port"].(float64)
	key, _ := api["key"].(string)
	if port == 0 || key == "" {
		t.Fatalf("incomplete api object: %v", up)
	}
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != 32 {
		t.Fatalf("the instance key is not 32 base64 bytes: %v", err)
	}
	in := &meterInst{env: env, name: name, port: int(port), key: key, raw: raw}
	for p := 2; p <= 4; p++ {
		out, code, stderr := env.Sil(t, "fault", "set", fmt.Sprint(p), "unplugged", "-i", name)
		if code != 0 {
			t.Fatalf("sil fault set %d unplugged: exit %d: %v\n%s", p, code, out, stderr)
		}
	}
	return in
}

// addr is the instance's native API address on this machine.
func (in *meterInst) addr() string { return net.JoinHostPort("127.0.0.1", fmt.Sprint(in.port)) }

// writePlan writes the short plan into dir and returns its path.
func meterWritePlan(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "meter-short.toml")
	if err := os.WriteFile(path, []byte(meterShortPlan), 0o600); err != nil {
		t.Fatalf("write plan: %v", err)
	}
	return path
}

// TestMeterHostRun is the tracer of plan 07-10: the measuring firmware runs on the host under `sil up`, the
// Go NativeBoard records a short plan from it through measure.Run, and `verify` reads the recording.
func TestMeterHostRun(t *testing.T) {
	in := meterUp(t, "e2e-meter-run")

	planPath := meterWritePlan(t, t.TempDir())
	plan, err := measure.LoadPlanFile(planPath, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("load plan: %v", err)
	}

	ctx, cancel := clock.WithTimeout(context.Background(), sysClock, 4*time.Minute)
	defer cancel()
	meter, err := measure.DialMeter(ctx, in.addr(), in.raw, sysClock, measure.MeterOptions{})
	if err != nil {
		t.Fatalf("DialMeter: %v", err)
	}
	board, err := measure.NewNativeBoard(ctx, meter, measure.NativeOptions{
		Port: 1, Board: meterHostBoardID, Date: meterDay(), SampleMS: 50, Batch: 10,
	})
	if err != nil {
		_ = meter.Close()
		t.Fatalf("NewNativeBoard: %v", err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = board.Close()
		}
	}()

	// The preflight, as `fan-analyze run` does it: a 100 % hold that ends with X. The host's stop holds
	// 100 % (change meter-idle-zero), so every port is still at full duty before segment 0. Had X set 0, the
	// sim would show it well within the second waited here.
	pf, err := measure.Preflight(ctx, board, measure.PreflightOptions{Port: 1, MinRPM: 300, MaxRPM: 5000})
	if err != nil {
		t.Fatalf("measure.Preflight: %v", err)
	}
	if !pf.Pass {
		t.Fatalf("preflight refused the host twin's port 1: %+v", pf)
	}
	if err := sysClock.Sleep(ctx, time.Second); err != nil {
		t.Fatalf("sleep: %v", err)
	}
	st := in.env.Status(t, in.name)
	for i := 0; i < 4; i++ {
		if d := meterDuty(st, i); math.Abs(d-1) > 1e-3 {
			t.Errorf("after the preflight's X port %d is at %.3f, want 1 (X holds 100 %%)", i+1, d)
		}
	}

	var buf bytes.Buffer
	sum, err := measure.Run(ctx, board, plan, "sil-e2e", &buf)
	if err != nil {
		t.Fatalf("measure.Run: %v", err)
	}
	if err := board.Abort("test end"); err != nil {
		t.Errorf("abort: %v", err)
	}
	// The client goes away: the disconnect fail-safe idles every port at 0 % within 3 s.
	closed = true
	_ = board.Close()
	meterWaitAllAt(t, in, 0, 3*time.Second)
	t.Logf("recorded %d segments, %d samples, %s of plan", sum.Segments, sum.Samples, sum.Duration)

	rec, err := recording.Read(bytes.NewReader(buf.Bytes()), "meter-run")
	if err != nil {
		t.Fatalf("recording.Read: %v", err)
	}
	h := rec.Header
	if h.Board != meterHostBoardID || h.Port != 1 || h.SampleMS != 50 {
		t.Errorf("header board %q port %d sample_ms %d, want %q, 1, 50", h.Board, h.Port, h.SampleMS, meterHostBoardID)
	}
	if len(rec.Cmds) != len(plan.Segments) {
		t.Errorf("%d cmd lines, want %d", len(rec.Cmds), len(plan.Segments))
	}
	if rec.Gaps != 0 {
		t.Errorf("the host twin lost %d samples, want 0", rec.Gaps)
	}
	if want := int(sum.Duration/(50*time.Millisecond)) * 9 / 10; len(rec.Samples) < want {
		t.Errorf("%d samples for %s of plan, want at least %d", len(rec.Samples), sum.Duration, want)
	}

	// The counts must carry the fan: at full duty the simulated Arctic turns at about 1800 rpm. The rate is
	// read from the last 4 s of the full-duty segment (segment 1), by the samples' own device stamps.
	from, to := rec.Cmds[2].T-4_000_000, rec.Cmds[2].T
	var first, last *recording.Sample
	for i := range rec.Samples {
		s := &rec.Samples[i]
		if s.T >= from && s.T < to {
			if first == nil {
				first = s
			}
			last = s
		}
	}
	if first == nil || last == nil || last.T <= first.T {
		t.Fatalf("no samples in the last 4 s of the full-duty segment")
	}
	rpm := float64(last.N-first.N) / (float64(last.T-first.T) / 1e6) * 60 / 2
	t.Logf("full-duty segment: %d pulses over %.2f s, %.0f rpm", last.N-first.N, float64(last.T-first.T)/1e6, rpm)
	if rpm < 1200 || rpm > 2300 {
		t.Errorf("full-duty rpm %.0f from the counts, want 1200..2300", rpm)
	}

	// verify reads the recording: exit 0 (within tolerance) or 1 (tolerance exceeded), never 2.
	recPath := filepath.Join(t.TempDir(), "host.ndjson")
	if err := os.WriteFile(recPath, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write recording: %v", err)
	}
	out, code, stderr := in.env.Sil(t, "fan-analyze", "verify", meterFanFile(t), recPath)
	if code != 0 && code != 1 {
		t.Fatalf("verify exit %d: %v\n%s", code, out, stderr)
	}
	t.Logf("verify exit %d", code)
}

// meterStockPorts are the ports that carry a 'Stock Fan N Speed' sensor in the board build: the stock_ports
// line of the pin golden of plan 07-13 (xcheck:one-port1 reads 1). The host twin offers the same entities.
func meterStockPorts(t *testing.T) []int {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "analyze", "firmware", "pins-rev4.0b.golden"))
	if err != nil {
		t.Fatalf("read the pin golden: %v", err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		v, ok := strings.CutPrefix(line, "stock_ports=")
		if !ok {
			continue
		}
		var ports []int
		for _, c := range strings.TrimSpace(v) {
			if c < '1' || c > '4' {
				t.Fatalf("stock_ports=%q holds a character that is not a port", v)
			}
			ports = append(ports, int(c-'0'))
		}
		if len(ports) == 0 {
			t.Fatalf("stock_ports is empty")
		}
		return ports
	}
	t.Fatalf("the pin golden has no stock_ports line")
	return nil
}

// meterDuty is ports[i].duty of a status object.
func meterDuty(st map[string]any, i int) float64 {
	f, _ := jget(st, "ports", i, "duty").(float64)
	return f
}

// TestMeterContract pins the Go client's contract with the measuring firmware on the host build (MEAS-05):
// the entities by name (and no others), the ESPHome version, the keepalive and a command after a long idle,
// and the info text.
func TestMeterContract(t *testing.T) {
	in := meterUp(t, "e2e-meter-contract")
	ctx, cancel := clock.WithTimeout(context.Background(), sysClock, 8*time.Minute)
	defer cancel()

	conn, err := apiclient.Dial(ctx, in.addr(), in.raw, sysClock, apiclient.Options{ClientInfo: "e2e-contract", StateBuffer: 16384})
	if err != nil {
		t.Fatalf("apiclient.Dial: %v", err)
	}
	defer conn.Close()

	// The entity surface: the four meter entities and the stock sensors of the board's cross-check layout,
	// nothing else (the count sensors are internal).
	type ent struct{ kind, name string }
	want := []ent{
		{apiproto.KindText, meterline.EntityCommand},
		{apiproto.KindTextSensor, meterline.EntitySamples},
		{apiproto.KindTextSensor, meterline.EntityEvents},
		{apiproto.KindTextSensor, meterline.EntityInfo},
	}
	for _, p := range meterStockPorts(t) {
		want = append(want, ent{apiproto.KindSensor, meterline.EntityStock(p)})
	}
	ents, err := conn.Entities(ctx)
	if err != nil {
		t.Fatalf("Entities: %v", err)
	}
	var got []ent
	for _, e := range ents {
		got = append(got, ent{e.Kind, e.Name})
	}
	less := func(a, b ent) int { return strings.Compare(a.kind+"/"+a.name, b.kind+"/"+b.name) }
	slices.SortFunc(got, less)
	slices.SortFunc(want, less)
	if !slices.Equal(got, want) {
		t.Errorf("entities %v, want exactly %v", got, want)
	}
	found, err := conn.Need(ctx, []apiclient.Want{
		{Kind: apiproto.KindText, Name: meterline.EntityCommand},
		{Kind: apiproto.KindTextSensor, Name: meterline.EntityInfo},
	})
	if err != nil {
		t.Fatalf("Need: %v", err)
	}
	cmdKey, infoKey := found[meterline.EntityCommand].Key, found[meterline.EntityInfo].Key

	dev, err := conn.DeviceInfo(ctx)
	if err != nil {
		t.Fatalf("DeviceInfo: %v", err)
	}
	if dev.ESPHomeVersion != "2026.10.1" {
		t.Errorf("esphome_version %q, want 2026.10.1", dev.ESPHomeVersion)
	}

	// Idle for longer than the board's 60 s keepalive and its 150 s limit for an unanswered ping
	// (api_connection.cpp: KEEPALIVE_TIMEOUT_MS x 2.5): a client that does not answer the ping at 60 s is
	// dropped before the end of this wait, so 160 s is what makes "the ping was answered" observable.
	// The client sends nothing meanwhile and is not subscribed, so no state traffic keeps the link busy.
	idle := 160 * time.Second
	timer := sysClock.NewTimer(idle)
	select {
	case <-conn.Done():
		timer.Stop()
		t.Fatalf("the connection ended during the %s idle: %v", idle, conn.Err())
	case <-timer.C():
	}
	if err := conn.Err(); err != nil {
		t.Fatalf("Err after the idle: %v", err)
	}

	// The connection still commands: subscribe, ask for the info text, parse it, then change the sample
	// period (only accepted while idle) and see the answer carry it.
	states, err := conn.SubscribeStates(ctx)
	if err != nil {
		t.Fatalf("SubscribeStates after the idle: %v", err)
	}
	nextInfo := func(what string, accept func(meterline.Info) bool) meterline.Info {
		t.Helper()
		tctx, tcancel := clock.WithTimeout(ctx, sysClock, 10*time.Second)
		defer tcancel()
		for {
			select {
			case st := <-states:
				if st.Key != infoKey || st.Missing {
					continue
				}
				info, err := meterline.ParseInfo(st.Text)
				if err != nil {
					t.Fatalf("%s: the info text %q does not parse: %v", what, st.Text, err)
				}
				if accept(info) {
					return info
				}
			case <-conn.Done():
				t.Fatalf("%s: the connection ended: %v", what, conn.Err())
			case <-tctx.Done():
				t.Fatalf("%s: no matching info text within 10 s", what)
			}
		}
	}
	if err := conn.TextCommand(ctx, cmdKey, meterline.FormatI()); err != nil {
		t.Fatalf("I after the idle: %v", err)
	}
	info := nextInfo("I", func(meterline.Info) bool { return true })
	if info.Proto != 1 || info.Ports != 4 || info.MaxDuty != 2047 {
		t.Errorf("info proto %d ports %d max_duty %d, want 1, 4, 2047", info.Proto, info.Ports, info.MaxDuty)
	}
	if !strings.HasPrefix(info.FW, "host-2026.10.1") {
		t.Errorf("info fw %q, want the host twin's host-2026.10.1", info.FW)
	}
	c, err := meterline.FormatC(50, 10)
	if err != nil {
		t.Fatalf("FormatC: %v", err)
	}
	if err := conn.TextCommand(ctx, cmdKey, c); err != nil {
		t.Fatalf("C after the idle: %v", err)
	}
	info = nextInfo("C", func(i meterline.Info) bool { return i.SampleMS == 50 })
	if info.Batch != 10 {
		t.Errorf("info after C,50,10 has batch %d, want 10", info.Batch)
	}
}

// meterWaitAllAt waits up to timeout for all four ports of the instance to show duty d.
func meterWaitAllAt(t *testing.T, in *meterInst, d float64, timeout time.Duration) {
	t.Helper()
	from := sysClock.Now()
	in.env.WaitStatus(t, in.name, timeout, func(st map[string]any) bool {
		for i := 0; i < 4; i++ {
			if math.Abs(meterDuty(st, i)-d) > 1e-3 {
				return false
			}
		}
		return true
	})
	t.Logf("all four ports at %.0f %% %s after the client went away", d*100, sysClock.Now()-from)
}

// TestMeterHostFailsafe: a `sil fan-analyze run` killed with SIGKILL in the middle of a plan leaves all four
// ports at 0 % within 3 s, by the firmware's own disconnect fail-safe (the killed client cannot send X).
func TestMeterHostFailsafe(t *testing.T) {
	in := meterUp(t, "e2e-meter-failsafe")
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "meter.key")
	if err := os.WriteFile(keyFile, []byte(in.key+"\n"), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	cmd := exec.Command(silBin, "fan-analyze", "run",
		"--device", in.addr(), "--port", "1", "--plan", "holdout", "--board-id", meterHostBoardID,
		"--key-file", keyFile, "--out", filepath.Join(dir, "failsafe.ndjson"))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start run: %v", err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-exited
	})

	// The board idles at 0 % before run connects (meter-idle-zero), so first wait for the preflight's 100 % on
	// port 1. Then the plan starts with a rest at 0: the duty of port 1 dropping is the start of the plan. The
	// other three ports stay at 100 % the whole time.
	in.env.WaitStatus(t, in.name, 3*time.Minute, func(st map[string]any) bool {
		select {
		case <-exited:
			t.Fatalf("run ended before the preflight:\nstdout: %s\nstderr: %s", stdout.String(), stderr.String())
		default:
		}
		return meterDuty(st, 0) > 0.99
	})
	in.env.WaitStatus(t, in.name, 3*time.Minute, func(st map[string]any) bool {
		select {
		case <-exited:
			t.Fatalf("run ended before the plan started:\nstdout: %s\nstderr: %s", stdout.String(), stderr.String())
		default:
		}
		return meterDuty(st, 0) < 0.5
	})
	ctx, cancel := clock.WithTimeout(context.Background(), sysClock, 30*time.Second)
	defer cancel()
	if err := sysClock.Sleep(ctx, 10*time.Second); err != nil {
		t.Fatalf("sleep: %v", err)
	}
	st := in.env.Status(t, in.name)
	if d := meterDuty(st, 0); d > 0.5 {
		t.Fatalf("10 s into the plan port 1 is at %.3f, want the rest segment's 0", d)
	}
	// Ports 2..4 are at 100 % while a segment runs, so their drop to 0 is what shows the fail-safe.
	for i := 1; i < 4; i++ {
		if d := meterDuty(st, i); math.Abs(d-1) > 1e-3 {
			t.Fatalf("10 s into the plan port %d is at %.3f, want 1", i+1, d)
		}
	}
	select {
	case <-exited:
		t.Fatalf("run ended before it was killed:\nstdout: %s\nstderr: %s", stdout.String(), stderr.String())
	default:
	}
	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatalf("kill run: %v", err)
	}
	meterWaitAllAt(t, in, 0, 3*time.Second)
}

// TestMeterStrayConnection (T-07-30): an unauthenticated stray connection that sends garbage and closes does
// not change a duty and does not trip the fail-safe while the measuring client is connected.
func TestMeterStrayConnection(t *testing.T) {
	in := meterUp(t, "e2e-meter-stray")
	ctx, cancel := clock.WithTimeout(context.Background(), sysClock, 3*time.Minute)
	defer cancel()
	meter, err := measure.DialMeter(ctx, in.addr(), in.raw, sysClock, measure.MeterOptions{})
	if err != nil {
		t.Fatalf("DialMeter: %v", err)
	}
	board, err := measure.NewNativeBoard(ctx, meter, measure.NativeOptions{
		Port: 1, Board: meterHostBoardID, Date: meterDay(), SampleMS: 50, Batch: 10,
	})
	if err != nil {
		_ = meter.Close()
		t.Fatalf("NewNativeBoard: %v", err)
	}
	defer board.Close()

	// The board holds port 1 at 0.3 for 20 s (one segment, no lookahead). A fail-safe event in that time makes
	// Segment fail, so a nil error is also "the client saw no fs event".
	done := make(chan error, 1)
	go func() {
		_, _, err := board.Segment(ctx, measure.SegmentSpec{Index: 0, Duty: 0.3, Dwell: 20 * time.Second}, nil)
		done <- err
	}()
	holding := func(st map[string]any) bool {
		return math.Abs(meterDuty(st, 0)-0.3) < 2e-3 && math.Abs(meterDuty(st, 1)-1) < 1e-3 &&
			math.Abs(meterDuty(st, 2)-1) < 1e-3 && math.Abs(meterDuty(st, 3)-1) < 1e-3
	}
	in.env.WaitStatus(t, in.name, 10*time.Second, holding)

	garbage := make([]byte, 16)
	if _, err := rand.Read(garbage); err != nil {
		t.Fatalf("random bytes: %v", err)
	}
	for _, payload := range [][]byte{garbage, nil} {
		dctx, dcancel := clock.WithTimeout(ctx, sysClock, 3*time.Second)
		c, err := (&net.Dialer{}).DialContext(dctx, "tcp", in.addr())
		dcancel()
		if err != nil {
			t.Fatalf("stray dial: %v", err)
		}
		if payload != nil {
			if _, err := c.Write(payload); err != nil {
				t.Fatalf("stray write: %v", err)
			}
		}
		_ = c.Close()
	}

	// For 5 s afterwards the duty stays where the measuring client put it.
	until := sysClock.Now() + 5*time.Second
	for sysClock.Now() < until {
		if st := in.env.Status(t, in.name); !holding(st) {
			t.Fatalf("after the stray connections the duties are %v %v %v %v, want 0.3 1 1 1",
				meterDuty(st, 0), meterDuty(st, 1), meterDuty(st, 2), meterDuty(st, 3))
		}
		if err := sysClock.Sleep(ctx, 250*time.Millisecond); err != nil {
			t.Fatalf("sleep: %v", err)
		}
	}
	select {
	case err := <-done:
		t.Fatalf("the segment ended while the strays were being watched: %v", err)
	default:
	}
	if err := <-done; err != nil {
		t.Fatalf("the held segment failed (a fail-safe event?): %v", err)
	}
	if err := board.Abort("test end"); err != nil {
		t.Errorf("abort: %v", err)
	}
}

// TestMeterFanGuard proves the guard of meterUp on a real instance: a meter-host instance brought up on the
// plain newEnv, with newEnv's pin to testdata/fans-v0.1.0 in place and no override, runs the schema 1 flat
// fan, and meterFanMismatch must refuse it by its schema (07-16).
func TestMeterFanGuard(t *testing.T) {
	const name = "e2e-meter-guard"
	env := newEnv(t)
	env.Up(t, name, "--config", filepath.Join(repoRoot(t), "analyze", "firmware", "meter-host.yaml"))
	reasons := meterFanMismatch(t, env, name, 1, meterFanFile(t))
	if len(reasons) == 0 {
		t.Fatalf("the guard accepted an instance on the v0.1.0 pin: it must refuse it")
	}
	if !slices.ContainsFunc(reasons, func(r string) bool { return strings.Contains(r, "schema 1, want 2") }) {
		t.Fatalf("the guard refused the pinned instance, but not for its schema: %q", reasons)
	}
	t.Logf("guard refuses the v0.1.0 pin: %s", strings.Join(reasons, "; "))
}
