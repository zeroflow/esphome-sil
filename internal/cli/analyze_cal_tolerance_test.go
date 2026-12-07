package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// The pre-registered tolerance of the ARCTIC P12 Pro PST LN (08-05, PD-05, F-09). It is derived from r1, r2 and r3
// of plan cal-default with fit-r1.toml and committed before the hold-out recording exists.
const calTolerance = calDir + "/tolerance.toml"

// TestCalibrationTolerancePinned re-derives the committed tolerance from the committed fit and the committed
// repeatability recordings through `sil fan-analyze repeat`, and requires the same bytes. Nobody can edit
// tolerance.toml by hand, or re-derive it from other recordings, without this test failing: the file is the rule's
// output on r1..r3 and nothing else (T-08-13).
func TestCalibrationTolerancePinned(t *testing.T) {
	again := filepath.Join(t.TempDir(), "tolerance.toml")
	r := run(t, "fan-analyze", "repeat", calFitR1, calRecR1, calRecR2, calRecR3, "--out", again)
	if r.exit != 0 {
		t.Fatalf("repeat: exit %d: %.300s %.300s", r.exit, r.stdout, r.stderr)
	}
	got, err := os.ReadFile(again)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(calTolerance)
	if err != nil {
		t.Fatalf("tolerance.toml: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the committed tolerance.toml is not the output of `repeat` on fit-r1.toml and r1..r3:\n got sha256 %s\nwant sha256 %s",
			sha(got), sha(want))
	}

	tol, err := compare.LoadTolerance(calTolerance)
	if err != nil {
		t.Fatalf("tolerance.toml does not load: %v", err)
	}
	if tol.Provisional {
		t.Error("tolerance.toml is provisional; the pre-registered tolerance is not")
	}
	if tol.StartLatency.K != 0 || tol.Duty.K != 0 || tol.SteadyBias.K != 0 {
		t.Errorf("k of start_latency, duty and steady_bias = %v, %v, %v; they have no repeatability and must be 0",
			tol.StartLatency.K, tol.Duty.K, tol.SteadyBias.K)
	}
	if tol.SHA256 != sha(want) {
		t.Errorf("LoadTolerance sha256 %s, file bytes %s", tol.SHA256, sha(want))
	}
}

// calRecHoldout is the held-out recording of plan cal-holdout (08-05), recorded after the pre-registration commit and
// never fitted. fit-r1.toml was judged against it once, with tolerance.toml (P-04: the verdict is spent).
const calRecHoldout = realDir + "/arctic-p12-pro-cal-holdout-r1.ndjson"

// calHoldoutFailing, calHoldoutSkip and calHoldoutMetric record the MEASURED outcome of that one verdict, 2026-12-07. They are a
// pin of what was measured, not a target: the hold-out FAILED 17 of 36 metrics, and the test keeps the committed
// files and the committed outcome from drifting apart. Attribution of each name is in 08-FINDINGS.md `## Verdict (08-05)`.
var calHoldoutFailing = []string{
	"rms_windowed", "start_duty_rms", "steady_bias_down", "steady_bias_up",
	"steady_down_0.35", "steady_down_0.45", "steady_down_0.55", "steady_down_0.65", "steady_down_0.75", "steady_down_0.85",
	"steady_up_0.12", "steady_up_0.18", "steady_up_0.35", "steady_up_0.45", "steady_up_0.55", "steady_up_0.75", "steady_up_0.85",
}

const (
	calHoldoutPass   = false
	calHoldoutSkip   = "t90_step10_0.5_0.3"
	calHoldoutMetric = 36
)

// TestCalibrationHoldoutVerdict re-runs the one hold-out verdict in process on the committed files: fit-r1.toml against
// the committed hold-out with the committed tolerance. It is a hold-out verdict (the fit's recording is r1, not this
// one), judged against the registered, non-provisional tolerance, and its outcome equals the one measured and
// recorded in 08-FINDINGS.md.
func TestCalibrationHoldoutVerdict(t *testing.T) {
	data, err := os.ReadFile(calRecHoldout)
	if err != nil {
		t.Fatal(err)
	}
	r1, err := os.ReadFile(calRecR1)
	if err != nil {
		t.Fatal(err)
	}
	if sha(data) == sha(r1) {
		t.Fatal("the hold-out is byte-identical to r1, the fit's recording")
	}
	fit, _, err := fanlib.LoadFile(calFitR1)
	if err != nil {
		t.Fatal(err)
	}
	if fit.Measured == nil || fit.Measured.RecordingSHA256 != sha(r1) {
		t.Fatal("fit-r1.toml does not name r1 as its recording")
	}
	if fit.Measured.RecordingSHA256 == sha(data) {
		t.Fatal("the hold-out is the recording the fit was made from")
	}

	r := run(t, "fan-analyze", "verify", calFitR1, calRecHoldout, "--tolerance", calTolerance)
	if r.exit != 0 && r.exit != 1 {
		t.Fatalf("verify: exit %d: %.300s %.300s", r.exit, r.stdout, r.stderr)
	}
	v := r.object(t)
	if v["holdout"] != true {
		t.Errorf("holdout = %v, want true", v["holdout"])
	}
	if tol, _ := v["tolerance"].(map[string]any); tol["provisional"] != false || tol["sha256"] != sha(mustRead(t, calTolerance)) {
		t.Errorf("the verdict's tolerance is %v, want the committed non-provisional tolerance.toml", tol)
	}
	if v["plan"] != "cal-holdout" || v["recording_sha256"] != sha(data) {
		t.Errorf("verdict of plan %v, recording %v", v["plan"], v["recording_sha256"])
	}
	if v["pass"] != calHoldoutPass {
		t.Errorf("pass = %v, measured %v", v["pass"], calHoldoutPass)
	}
	metrics, _ := v["metrics"].([]any)
	if len(metrics) != calHoldoutMetric {
		t.Errorf("%d metrics, measured %d", len(metrics), calHoldoutMetric)
	}
	var failing []string
	for _, m := range metrics {
		mm, _ := m.(map[string]any)
		if mm["pass"] == false {
			failing = append(failing, mm["name"].(string))
		}
	}
	sort.Strings(failing)
	if !reflect.DeepEqual(failing, calHoldoutFailing) {
		t.Errorf("failing metrics\n got %v\nwant %v (the measured outcome, 08-FINDINGS.md)", failing, calHoldoutFailing)
	}
	skipped, _ := v["skipped"].([]any)
	if len(skipped) != 1 || skipped[0].(map[string]any)["name"] != calHoldoutSkip {
		t.Errorf("skipped = %v, measured exactly [%s]", skipped, calHoldoutSkip)
	}
}

// mustRead returns the bytes of path.
func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
