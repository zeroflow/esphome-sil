package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// validTolerance is a complete tolerance file (schema 1, every key) of the values of the built-in tolerance,
// marked not provisional.
const validTolerance = `schema = 1
provisional = false

[steady]
floor_rpm = 60
floor_rel = 0.03
k = 3
threshold_margin = 0.03
near_floor_rpm = 70
near_floor_rel = 0.10
near_k = 3

[steady_bias]
floor_rel = 0.03
k = 0

[t90]
floor_s = 2.5
floor_rel = 0.35
k = 3
min_step_rpm = 500

[start_latency]
floor_s = 0.5
k = 0

[duty]
floor = 0.02
k = 0

[duty_rms]
floor_rpm = 40
k = 0

[rms]
floor_rpm = 32
k = 1.5
`

// TestFanAnalyzeVerify drives the full verdict through the CLI: a hold-out recording (seed 21 and up, D-30),
// a pre-registered tolerance file, a mistaken fan file and the in-sample case.
func TestFanAnalyzeVerify(t *testing.T) {
	dir := t.TempDir()
	hold := filepath.Join(dir, "holdout.ndjson")
	if r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--plan", "holdout", "--out", hold); r.exit != 0 {
		t.Fatalf("simulate: exit %d: %s %s", r.exit, r.stdout, r.stderr)
	}
	tolPath := filepath.Join(dir, "tol.toml")
	if err := os.WriteFile(tolPath, []byte(validTolerance), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("the full metric set passes for the true fan under a tolerance file", func(t *testing.T) {
		r := run(t, "fan-analyze", "verify", arcticFan, hold, "--tolerance", tolPath)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		if o["pass"] != true || o["holdout"] != true || o["plan"] != "holdout" {
			t.Errorf("pass %v holdout %v plan %v", o["pass"], o["holdout"], o["plan"])
		}
		tol := o["tolerance"].(map[string]any)
		if tol["source"] != tolPath || tol["sha256"] != sha([]byte(validTolerance)) || tol["provisional"] != false {
			t.Errorf("tolerance = %v, want source %s, sha256 of the file, provisional false", tol, tolPath)
		}
		names := map[string]map[string]any{}
		for _, x := range o["metrics"].([]any) {
			m := x.(map[string]any)
			names[m["name"].(string)] = m
		}
		for _, n := range []string{"steady_up_0.12", "steady_down_0.12", "steady_bias_up", "start_latency",
			"start_duty", "stop_duty", "start_duty_rms", "stop_duty_rms", "rms_windowed"} {
			if names[n] == nil {
				t.Errorf("no %s metric", n)
			}
		}
		if m := names["start_duty"]; m == nil || m["unit"] != "duty" || m["limit"] != 0.02 {
			t.Errorf("start_duty = %v, want unit duty and limit 0.02", m)
		}
		if m := names["steady_up_0.12"]; m == nil || m["near_threshold"] != true {
			t.Errorf("steady_up_0.12 = %v, want near_threshold true (0.02 above the Arctic's start duty)", m)
		}
		// the only metric left out of the true fan's hold-out verdict is a t90 step the replay moves by less than
		// min_step_rpm, and it is listed with that reason (F-06, 07-14): nothing else is skipped.
		sk, ok := o["skipped"].([]any)
		if !ok {
			t.Fatalf("skipped = %v, want a list", o["skipped"])
		}
		for _, x := range sk {
			m := x.(map[string]any)
			name, _ := m["name"].(string)
			reason, _ := m["reason"].(string)
			if !strings.HasPrefix(name, "t90_step") || !strings.Contains(reason, "min_step_rpm") {
				t.Errorf("skipped %v, want only t90 steps under min_step_rpm", m)
			}
		}
		if rep := o["repeatability"].(map[string]any); rep["source"] != "repeat_block" || rep["pairs"] != float64(3) {
			t.Errorf("repeatability = %v", rep)
		}
		if !strings.Contains(r.stderr, "sha256 "+sha([]byte(validTolerance))) || !strings.Contains(r.stderr, "not provisional") {
			t.Errorf("stderr %q does not name the tolerance file and that it is not provisional", r.stderr)
		}
	})

	t.Run("the builtin tolerance is named as provisional", func(t *testing.T) {
		r := run(t, "fan-analyze", "verify", arcticFan, hold)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		tol := r.object(t)["tolerance"].(map[string]any)
		if tol["source"] != "builtin" || tol["sha256"] != nil || tol["provisional"] != true {
			t.Errorf("tolerance = %v", tol)
		}
		if !strings.Contains(r.stderr, "tolerance builtin, provisional") {
			t.Errorf("stderr %q does not name the builtin tolerance as provisional", r.stderr)
		}
	})

	t.Run("a tolerance file with an unknown key is tolerance_invalid with its line", func(t *testing.T) {
		bad := filepath.Join(dir, "bad-tol.toml")
		if err := os.WriteFile(bad, []byte(strings.Replace(validTolerance, "[rms]\n", "[rms]\nbogus = 1\n", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", arcticFan, hold, "--tolerance", bad)
		if r.exit != 1 || r.errCode(t) != "tolerance_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		d := r.detail(t)
		if d["file"] != bad || d["line"] == nil || d["line"] == float64(0) {
			t.Errorf("detail = %v, want file and line", d)
		}
	})

	t.Run("a missing tolerance key is named", func(t *testing.T) {
		bad := filepath.Join(dir, "short-tol.toml")
		if err := os.WriteFile(bad, []byte(strings.Replace(validTolerance, "floor = 0.02\n", "", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", arcticFan, hold, "--tolerance", bad)
		if r.exit != 1 || r.errCode(t) != "tolerance_invalid" || !strings.Contains(r.stdout, "duty.floor") {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
	})

	t.Run("a tolerance file that does not exist is invalid_argument", func(t *testing.T) {
		r := run(t, "fan-analyze", "verify", arcticFan, hold, "--tolerance", filepath.Join(dir, "absent.toml"))
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
	})

	t.Run("a fan with tau_up doubled fails and names the failing metrics", func(t *testing.T) {
		src := string(readFile(t, arcticFan))
		if !strings.Contains(src, "tau_up_s = 1.0 ") {
			t.Fatal("fixture has no `tau_up_s = 1.0 `")
		}
		mutant := filepath.Join(dir, "tau2.toml")
		if err := os.WriteFile(mutant, []byte(strings.Replace(src, "tau_up_s = 1.0 ", "tau_up_s = 2.0 ", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", mutant, hold)
		if r.exit != 1 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		if o["pass"] != false || o["code"] != "tolerance_exceeded" {
			t.Errorf("verdict = %.200s", r.stdout)
		}
		if !strings.Contains(r.stderr, "verify: FAIL") || !strings.Contains(r.stderr, "sil: tolerance_exceeded:") {
			t.Errorf("stderr %q does not name the failure", r.stderr)
		}
		failing := ""
		for _, x := range o["metrics"].([]any) {
			if m := x.(map[string]any); m["pass"] == false {
				failing = m["name"].(string)
				if !strings.Contains(r.stderr, failing) {
					t.Errorf("stderr does not name the failing metric %s: %q", failing, r.stderr)
				}
			}
		}
		if failing == "" {
			t.Error("no metric fails")
		}
	})

	t.Run("a fan fitted from the recording is an in-sample verdict", func(t *testing.T) {
		mini := filepath.Join(dir, "mini.ndjson")
		writeRecording(t, mini, miniPlan())
		fitted := filepath.Join(dir, "fitted.toml")
		if r := run(t, "fan-analyze", "fit", mini, "--base", arcticFan, "--out", fitted); r.exit != 0 {
			t.Fatalf("fit: exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		r := run(t, "fan-analyze", "verify", fitted, mini)
		o := r.object(t)
		if o["holdout"] != false {
			t.Errorf("holdout = %v, want false for the recording the fan was fitted from", o["holdout"])
		}
		if !strings.Contains(r.stderr, "in-sample") {
			t.Errorf("stderr %q does not say the verdict is in-sample", r.stderr)
		}
		// against a recording it was not fitted from, the same file is a hold-out verdict
		if o := run(t, "fan-analyze", "verify", fitted, hold).object(t); o["holdout"] != true {
			t.Errorf("holdout = %v against another recording, want true", o["holdout"])
		}
	})

	t.Run("a recording with no segment verify can score is recording_invalid", func(t *testing.T) {
		rest := filepath.Join(dir, "rest-only.ndjson")
		writeRecording(t, rest, recording.Plan{Name: "rest", Segments: []recording.Segment{
			{Role: recording.RoleRest, Duty: 0, DwellS: 0.5}}})
		r := run(t, "fan-analyze", "verify", arcticFan, rest)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" {
			t.Fatalf("exit %d code %q: %s %s", r.exit, r.errCode(t), r.stdout, r.stderr)
		}
		d := r.detail(t)
		if d["file"] != rest || d["line"] != float64(0) {
			t.Errorf("detail = %v, want file %s and line 0", d, rest)
		}
		if !strings.Contains(r.stderr, rest) {
			t.Errorf("stderr %q does not name the recording %s", r.stderr, rest)
		}
	})
}
