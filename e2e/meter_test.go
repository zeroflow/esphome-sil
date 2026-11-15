//go:build sil_e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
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

// meterInst is a running host twin and what its tests need to talk to it.
type meterInst struct {
	env  *Env
	name string
	port int
	key  string // base64, as `sil status` prints it
	raw  []byte // the 32 decoded bytes
}

// meterUp brings up meter-host.yaml as instance name, with ports 2 to 4 unplugged like the single-fan
// bench (Phase 5 FAULT-05), so the other-ports rule of the run preflight sees 0.
func meterUp(t *testing.T, name string) *meterInst {
	t.Helper()
	env := newEnv(t)
	up := env.Up(t, name, "--config", filepath.Join(repoRoot(t), "analyze", "firmware", "meter-host.yaml"))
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

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	meter, err := measure.DialMeter(ctx, in.addr(), in.raw, sysClock, measure.MeterOptions{})
	if err != nil {
		t.Fatalf("DialMeter: %v", err)
	}
	board, err := measure.NewNativeBoard(ctx, meter, measure.NativeOptions{
		Port: 1, Board: meterHostBoardID, Date: time.Now().UTC().Format(time.DateOnly), SampleMS: 50, Batch: 10,
	})
	if err != nil {
		_ = meter.Close()
		t.Fatalf("NewNativeBoard: %v", err)
	}
	defer board.Close()

	var buf bytes.Buffer
	sum, err := measure.Run(ctx, board, plan, "sil-e2e", &buf)
	if err != nil {
		t.Fatalf("measure.Run: %v", err)
	}
	if err := board.Abort("test end"); err != nil {
		t.Errorf("abort: %v", err)
	}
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
	out, code, stderr := in.env.Sil(t, "fan-analyze", "verify", filepath.Join(repoRoot(t), "fans", "arctic-p12-pwm-pst.toml"), recPath)
	if code != 0 && code != 1 {
		t.Fatalf("verify exit %d: %v\n%s", code, out, stderr)
	}
	t.Logf("verify exit %d", code)
}
