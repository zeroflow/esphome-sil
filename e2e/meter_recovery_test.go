//go:build sil_e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/fit"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// meterRecoverySeed is the noise seed of the host leg: the first seed of the recovery tests of package fit (D-30).
const meterRecoverySeed = 21

// meterRecoveryLong is the environment switch of the opt-in long test. `make e2e-meter-recovery` sets it.
const meterRecoveryLong = "SIL_E2E_LONG"

// TestMeterRecovery is the host-firmware leg of ANLZ-07 (SC6): a synthetic Arctic (the shipped fan, seed 21),
// measured through the measuring firmware on the ESPHome host platform (meter-host.yaml under `sil up`, ports
// 2 to 4 unplugged) by the real `sil fan-analyze run` with its preflight and gap rule on, is fitted with the
// shipped Arctic as its base and must come back within the Phase 6 recovery bands. The judgement is
// fit.CheckRecovery, the function the fake-board legs of package fit use, so both legs judge with identical
// bands. It is a regression check that runs alongside the real recordings and never gates a fit of one (D-34);
// a miss is a finding for the maintainer (RESEARCH A9), the bands are not widened here.
//
// It records the default plan once at real time (about 20 min of plan) and fits (seconds), so it is opt-in:
// SIL_E2E_LONG=1, or `make e2e-meter-recovery`. It is not part of `make check` or the default `make e2e`.
func TestMeterRecovery(t *testing.T) {
	if os.Getenv(meterRecoveryLong) != "1" {
		t.Skip("opt-in long test (about 25 min): run `make e2e-meter-recovery`")
	}
	in := meterUp(t, "e2e-meter-recovery", "--seed", fmt.Sprint(meterRecoverySeed))

	dir := t.TempDir()
	keyFile := filepath.Join(dir, "meter.key")
	if err := os.WriteFile(keyFile, []byte(in.key+"\n"), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	basePath := filepath.Join(repoRoot(t), "fans", "arctic-p12-pwm-pst.toml")
	truth, _, err := fanlib.LoadFile(basePath)
	if err != nil {
		t.Fatalf("load the shipped Arctic: %v", err)
	}
	recPath := filepath.Join(dir, "rec.ndjson")

	// The real run command with the S2 defaults (50 ms x 10), the preflight against the base, the gap rule.
	cmd := exec.Command(silBin, "fan-analyze", "run",
		"--device", in.addr(), "--key-file", keyFile, "--port", "1", "--plan", "default",
		"--base", basePath, "--board-id", meterHostBoardID, "--out", recPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start run: %v", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	reaped := false
	t.Cleanup(func() {
		if !reaped {
			_ = cmd.Process.Kill()
			<-exited
		}
	})
	runStart := sysClock.Now()
	limit := sysClock.NewTimer(45 * time.Minute)
	defer limit.Stop()
	select {
	case err := <-exited:
		reaped = true
		if err != nil {
			t.Fatalf("fan-analyze run: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
		}
	case <-limit.C():
		t.Fatalf("fan-analyze run did not finish in 45 min:\nstderr: %s", stderr.String())
	}
	t.Logf("run took %s", sysClock.Now()-runStart)

	var result map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("run result is not JSON: %v\n%s", err, stdout.String())
	}
	for _, k := range []string{"segments", "samples", "holes", "duration_s", "gaps", "preflight", "fw"} {
		t.Logf("run result %s: %v", k, result[k])
	}

	f, err := os.Open(recPath)
	if err != nil {
		t.Fatalf("the run wrote no recording at --out: %v", err)
	}
	rec, err := recording.Read(f, recPath)
	_ = f.Close()
	if err != nil {
		t.Fatalf("recording.Read: %v", err)
	}
	logSpacing(t, rec)
	// SIL_E2E_KEEP_DIR keeps a copy of the recording, so a band miss can be looked at without another 25 minutes.
	if keep := os.Getenv("SIL_E2E_KEEP_DIR"); keep != "" {
		data, err := os.ReadFile(recPath)
		if err != nil {
			t.Fatalf("read the recording back: %v", err)
		}
		dst := filepath.Join(keep, "meter-recovery-seed21.ndjson")
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			t.Fatalf("keep the recording: %v", err)
		}
		t.Logf("recording kept at %s", dst)
	}

	start := sysClock.Now()
	res, err := fit.Run(rec, fit.Options{Base: &truth})
	if err != nil {
		t.Fatalf("fit.Run: %v", err)
	}
	t.Logf("fit took %s, %d evaluations, objective %.0f, %d warnings", sysClock.Now()-start, res.Evaluations, res.Objective, len(res.Warnings))

	// The table: every judged value with its truth, fitted value and band.
	for _, r := range fit.RecoveryRows(truth, res.Params, res) {
		mark := "ok  "
		if r.Missed {
			mark = "MISS"
		}
		t.Logf("%s %-24s truth %-10.4g fitted %-10.4g band %-8.4g %s", mark, r.Path, r.Truth, r.Fitted, r.Band, r.Why)
	}
	for _, m := range fit.CheckRecovery(truth, res.Params, res) {
		t.Errorf("recovery miss: %s: truth %g, fitted %g, band %g: %s", m.Path, m.Truth, m.Fitted, m.Band, m.Why)
	}
}

// logSpacing logs the hole and arrival-jitter numbers of a recording that a band miss would be read with: the
// samples' own device stamps against the nominal period, and the holes of the sequence (RESEARCH A9).
func logSpacing(t *testing.T, rec *recording.Recording) {
	t.Helper()
	period := float64(rec.Header.SampleMS) * 1000
	var dev []float64
	for i := 1; i < len(rec.Samples); i++ {
		dev = append(dev, math.Abs(float64(rec.Samples[i].T-rec.Samples[i-1].T)-period))
	}
	if len(dev) == 0 {
		t.Logf("the recording has fewer than two samples")
		return
	}
	slices.Sort(dev)
	q := func(p float64) float64 { return dev[int(p*float64(len(dev)-1))] }
	t.Logf("recording: %d samples, %d holes, spacing |dt - %.0f us|: p50 %.0f us, p99 %.0f us, max %.0f us",
		len(rec.Samples), rec.Gaps, period, q(0.5), q(0.99), dev[len(dev)-1])
	var b strings.Builder
	for i, c := range rec.Cmds {
		if i > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "%.4f", c.Duty)
		if i >= 5 {
			b.WriteString(" ...")
			break
		}
	}
	t.Logf("first applied duties: %s", b.String())
}
