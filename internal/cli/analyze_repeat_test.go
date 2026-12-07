package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
)

const (
	repeatFan  = "../../testdata/fans-v2/analyze-fan2.toml"
	repeatPlan = "../analyze/report/testdata/report-short-plan.toml"
)

// simulateRepeats writes one recording of the short plan per seed (seeds 21 and up only, D-30) into dir and
// returns their paths.
func simulateRepeats(t *testing.T, dir string, seeds ...int) []string {
	t.Helper()
	var out []string
	for _, s := range seeds {
		p := filepath.Join(dir, "r"+strconv.Itoa(s)+".ndjson")
		if r := run(t, "fan-analyze", "simulate", repeatFan, "--seed", strconv.Itoa(s), "--plan", repeatPlan, "--out", p); r.exit != 0 {
			t.Fatalf("simulate seed %d: exit %d: %s %s", s, r.exit, r.stdout, r.stderr)
		}
		out = append(out, p)
	}
	return out
}

// TestRepeatEndToEnd: three simulated recordings of one plan go through `repeat`, which writes a tolerance
// file that LoadTolerance reads and `verify --tolerance` accepts.
func TestRepeatEndToEnd(t *testing.T) {
	dir := t.TempDir()
	recs := simulateRepeats(t, dir, 21, 22, 23)
	tolPath := filepath.Join(dir, "tol.toml")

	args := append([]string{"fan-analyze", "repeat", repeatFan}, recs...)
	r := run(t, append(args, "--out", tolPath)...)
	if r.exit != 0 {
		t.Fatalf("repeat: exit %d: %s %s", r.exit, r.stdout, r.stderr)
	}
	o := r.object(t)
	for _, k := range []string{"tolerance", "rule", "derivation"} {
		if _, ok := o[k]; !ok {
			t.Errorf("the result has no %q: %s", k, r.stdout)
		}
	}
	d, _ := o["derivation"].(map[string]any)
	if pairs, _ := d["pairs"].([]any); len(pairs) != 6 {
		t.Errorf("derivation.pairs has %d entries, want 6 (every ordered pair of three recordings)", len(pairs))
	}

	tol, err := compare.LoadTolerance(tolPath)
	if err != nil {
		t.Fatalf("the written file does not load: %v", err)
	}
	if tol.Provisional {
		t.Error("the derived tolerance is provisional")
	}
	// The resolutions of PD-05: a floor is never below one measurement step of its quantity.
	for _, c := range []struct {
		name       string
		got, floor float64
	}{
		{"steady.floor_rpm", tol.Steady.FloorRPM, 6},
		{"steady.near_floor_rpm", tol.Steady.NearFloorRPM, 6},
		{"rms.floor_rpm", tol.RMS.FloorRPM, 30},
		{"duty_rms.floor_rpm", tol.DutyRMS.FloorRPM, 30},
		{"t90.floor_s", tol.T90.FloorS, 0.5},
		{"start_latency.floor_s", tol.StartLatency.FloorS, 0.05},
		{"duty.floor", tol.Duty.Floor, 0.01},
		{"steady_bias.floor_rel", tol.SteadyBias.FloorRel, 0.005},
	} {
		if c.got < c.floor {
			t.Errorf("%s = %g, below its resolution %g", c.name, c.got, c.floor)
		}
	}

	v := run(t, "fan-analyze", "verify", repeatFan, recs[0], "--tolerance", tolPath)
	if v.exit != 0 && v.exit != 1 {
		t.Fatalf("verify: exit %d: %s %s", v.exit, v.stdout, v.stderr)
	}
	vt, _ := v.object(t)["tolerance"].(map[string]any)
	if vt["provisional"] != false || vt["sha256"] != sha(readFile(t, tolPath)) {
		t.Errorf("verify names tolerance %v, want provisional false and the sha256 of the file", vt)
	}
}

// TestRepeatRefusals: a bad invocation is refused with its code and writes no file.
func TestRepeatRefusals(t *testing.T) {
	dir := t.TempDir()
	recs := simulateRepeats(t, dir, 21, 22)
	lib := t.TempDir()
	t.Setenv("SIL_FAN_DIR", lib)

	noFile := func(t *testing.T, path string) {
		t.Helper()
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s was written", path)
		}
	}

	t.Run("one recording is invalid_argument", func(t *testing.T) {
		out := filepath.Join(dir, "one.toml")
		r := run(t, "fan-analyze", "repeat", repeatFan, recs[0], "--out", out)
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Errorf("exit %d code %q, want 1 invalid_argument: %s", r.exit, r.errCode(t), r.stdout)
		}
		noFile(t, out)
	})

	t.Run("--out equal to an input is input_write_refused", func(t *testing.T) {
		before := readFile(t, recs[1])
		r := run(t, "fan-analyze", "repeat", repeatFan, recs[0], recs[1], "--out", recs[1])
		if r.exit != 1 || r.errCode(t) != "input_write_refused" {
			t.Errorf("exit %d code %q, want 1 input_write_refused: %s", r.exit, r.errCode(t), r.stdout)
		}
		if string(readFile(t, recs[1])) != string(before) {
			t.Error("the input recording changed")
		}
	})

	t.Run("--out inside the fan library is library_write_refused", func(t *testing.T) {
		out := filepath.Join(lib, "tol.toml")
		r := run(t, "fan-analyze", "repeat", repeatFan, recs[0], recs[1], "--out", out)
		if r.exit != 1 || r.errCode(t) != "library_write_refused" {
			t.Errorf("exit %d code %q, want 1 library_write_refused: %s", r.exit, r.errCode(t), r.stdout)
		}
		noFile(t, out)
	})
}
