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
// a miss is a finding for the maintainer (RESEARCH A9), the bands are not widened here. The three misses of the
// first recorded run (07-12) came from the instance running the v0.1.0 flat fan through newEnv's pin (07-15);
// meterUp overrides the pin and checks the instance's fan (07-16). A miss the maintainer carries is listed in
// knownRecoveryMisses and reported as known; any other miss, or a known one getting worse, fails the test.
//
// It records the default plan once at real time (about 20 min of plan) and fits (seconds), so it is opt-in:
// SIL_E2E_LONG=1, or `make e2e-meter-recovery`. It is not part of `make check` or the default `make e2e`.
func TestMeterRecovery(t *testing.T) {
	if os.Getenv(meterRecoveryLong) != "1" {
		t.Skip("opt-in long test (about 25 min): run `make e2e-meter-recovery`")
	}
	in := meterUp(t, "e2e-meter-recovery", "--seed", fmt.Sprint(meterRecoverySeed))
	if seed, ok := seedOf(in.env.Status(t, in.name)); !ok || seed != meterRecoverySeed {
		t.Fatalf("the instance runs sim.seed %v (present %v), want %d", seed, ok, meterRecoverySeed)
	}

	dir := t.TempDir()
	keyFile := filepath.Join(dir, "meter.key")
	if err := os.WriteFile(keyFile, []byte(in.key+"\n"), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	basePath := meterFanFile(t)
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

	// The table: every judged value with its truth, fitted value and band. The judgement is the full
	// fit.CheckRecovery (through RecoveryRows, which it is built on); the known misses below only change how a
	// miss is reported, never the bands.
	rows := fit.RecoveryRows(truth, res.Params, res)
	for _, r := range rows {
		mark := "ok  "
		if r.Missed {
			mark = "MISS"
		}
		t.Logf("%s %-24s truth %-10.4g fitted %-10.4g band %-8.4g %s", mark, r.Path, r.Truth, r.Fitted, r.Band, r.Why)
	}
	known, unexpected, cleared := classifyRecovery(rows, knownRecoveryMisses)
	for _, l := range known {
		t.Logf("known (gap item): %s", l)
	}
	for _, l := range cleared {
		t.Logf("CLEARED: %s is back within its band: remove it from knownRecoveryMisses", l)
	}
	for _, l := range unexpected {
		t.Errorf("recovery miss: %s", l)
	}
}

// knownMiss is a host-leg band miss the maintainer carries as a known item: the value the recorded run fitted.
// The band stays the Phase 6 band.
type knownMiss struct {
	Path   string
	Fitted float64 // what the recorded run (Arctic, seed 21, 1231 s) fitted
}

// knownRecoveryMisses are the host-leg misses the maintainer carries (decision of 2026-12-05, `Decision (07-16):
// carry`, 07-FINDINGS.md "Maintainer decision on the measured host leg (07-16)"; recorded by 07-18).
//
// The three misses of the first recorded run (07-12: coast_tau_s 2.53, start.delay_s 0.104, tach.noise_rpm 0) came
// from the instance running the v0.1.0 flat fan, because newEnv pins every e2e instance to testdata/fans-v0.1.0
// while the test judged against the schema 2 Arctic (07-15). meterUp now overrides the pin and checks the
// instance (07-16), and the one measured run after that fix fitted all three within their bands. The count-path
// hypothesis of 07-12 was rejected. What that run still missed is carried here, one entry per missed row of its
// "Recovery rows" table, with the value it fitted. The band stays the Phase 6 band; remove an entry when the
// owner's item closes (the log line `CLEARED` signals it).
//
//   - stop.duty (truth 0.05, fitted 0.05, band 0.01): the row's provenance is `unobservable`, the value is the
//     base's 0.05 (which is the truth here), and the test wants `measured`. Cause as recorded in 07-FINDINGS.md
//     "### stop.duty": the whole-recording gap between stop duty 0.06 and 0.0699 is 15.5 noise variances against
//     FlatDelta 20. That the entry from the settled 100 % hold, which the fit's replay does not reproduce (it starts
//     at rest), is behind it is the offline twin's reading (07-15, gap 17.5) and was not isolated by the run.
//     Owner: Phase 7.1, the replay-entry half of F-01 (parked 07-17-PLAN.md is the starting point). Decided 2026-12-05.
//
// Judged paths that are not measured although their row is inside its band, which this list cannot express: none.
// The Outcome line of 07-16 lists stop.duty only; the nine judged paths were read from the refit of that run, and
// fit.ProvenanceRows of the parked 07-17 would assert it per path.
//
// The host leg was not run again for this list (07-18): TestMeterRecoveryKnownMisses "carried list of 07-18"
// replays the measured rows of 07-16 through classifyRecovery against it.
var knownRecoveryMisses = []knownMiss{
	{Path: "stop.duty", Fitted: 0.05},
}

// classifyRecovery sorts the missed rows of a recovery table. known: the misses the list carries at no worse than
// the recorded error plus the row's band. unexpected: every other miss, and a known one that has got worse (its
// error exceeds the recorded error plus its band). cleared: a known path whose row is within its band now.
func classifyRecovery(rows []fit.Row, known []knownMiss) (knownLines, unexpected, cleared []string) {
	byPath := make(map[string]knownMiss, len(known))
	for _, k := range known {
		byPath[k.Path] = k
	}
	for _, r := range rows {
		k, isKnown := byPath[r.Path]
		if !r.Missed {
			if isKnown {
				cleared = append(cleared, r.Path)
			}
			continue
		}
		line := fmt.Sprintf("%s: truth %g, fitted %g, band %g: %s", r.Path, r.Truth, r.Fitted, r.Band, r.Why)
		if !isKnown {
			unexpected = append(unexpected, line)
			continue
		}
		recorded := math.Abs(k.Fitted - r.Truth)
		if math.Abs(r.Fitted-r.Truth) > recorded+r.Band {
			unexpected = append(unexpected, fmt.Sprintf("%s (known miss got worse: recorded fitted %g, error %g, allowed up to %g)",
				line, k.Fitted, recorded, recorded+r.Band))
			continue
		}
		knownLines = append(knownLines, line)
	}
	return knownLines, unexpected, cleared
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
