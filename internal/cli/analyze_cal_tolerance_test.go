package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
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
