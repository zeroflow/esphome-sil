package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// writeRecording records plan on a simulated Arctic (seed 21, 100 ms samples) in process and writes the
// file. The CLI tests of fit use a short plan so a fit costs well under a second.
func writeRecording(t *testing.T, path string, plan recording.Plan) {
	t.Helper()
	p, _, err := fanlib.LoadFile(arcticFan)
	if err != nil {
		t.Fatal(err)
	}
	board, err := measure.NewFakeBoard(p, 1, 21, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := measure.Run(context.Background(), board, plan, "cli test", &buf); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// miniPlan has the four roles fit needs and lasts 99 s (its 16 s top dwell is long enough to read the noise from).
func miniPlan() recording.Plan {
	var s []recording.Segment
	add := func(role string, duty, dwell float64) {
		s = append(s, recording.Segment{Role: role, Duty: duty, DwellS: dwell})
	}
	add(recording.RoleRest, 0, 3)
	for _, d := range []float64{0.08, 0.10, 0.12} {
		add(recording.RoleRampUp, d, 4)
	}
	add(recording.RoleTop, 1.0, 16)
	add(recording.RoleSweepDown, 0.6, 8)
	add(recording.RoleSweepDown, 0.3, 8)
	add(recording.RoleRest, 0, 10)
	add(recording.RoleSweepUp, 0.3, 8)
	add(recording.RoleSweepUp, 0.6, 8)
	for _, d := range []float64{0.12, 0.10, 0.08, 0.06, 0.04} {
		add(recording.RoleRampDown, d, 4)
	}
	add(recording.RoleRest, 0, 6)
	return recording.Plan{Name: "mini", Segments: s}
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func strList(t *testing.T, v any) []string {
	t.Helper()
	l, ok := v.([]any)
	if !ok || l == nil {
		t.Fatalf("%v is not a JSON list", v)
	}
	out := make([]string, len(l))
	for i, x := range l {
		out[i], _ = x.(string)
	}
	return out
}

// TestFanAnalyzeFit drives simulate, fit and verify through the CLI. Seeds 21 and up (D-30).
func TestFanAnalyzeFit(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.ndjson")
	if r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--out", a); r.exit != 0 {
		t.Fatalf("simulate: exit %d: %s %s", r.exit, r.stdout, r.stderr)
	}
	mini := filepath.Join(dir, "mini.ndjson")
	writeRecording(t, mini, miniPlan())

	t.Run("fit with a base, then verify the fitted file", func(t *testing.T) {
		t.Parallel()
		out := filepath.Join(t.TempDir(), "fit.toml")
		r := run(t, "fan-analyze", "fit", a, "--base", arcticFan, "--out", out)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		written := readFile(t, out)
		if o["out"] != out || o["fan_sha256"] != sha(written) || o["recording_sha256"] != sha(readFile(t, a)) ||
			o["force_library"] != false || o["base"] != arcticFan {
			t.Errorf("result %v", o)
		}
		if m := strList(t, o["measured"]); len(m) != 9 {
			t.Errorf("measured %v, want 9 paths", m)
		}
		wantCopied := []string{"tach.ppr", "datasheet.airflow_m3h", "datasheet.power_w", "datasheet.ref_rpm"}
		if c := strList(t, o["copied"]); !slices.Equal(c, wantCopied) {
			t.Errorf("copied %v, want %v", c, wantCopied)
		}
		if u, w := o["unobservable"].([]any), o["warnings"].([]any); u == nil || len(u) != 0 || w == nil || len(w) != 0 {
			t.Errorf("unobservable %v warnings %v, want empty lists", o["unobservable"], o["warnings"])
		}
		if v := o["values"].([]any); len(v) != 14 {
			t.Errorf("%d values, want 14", len(v))
		}
		if !strings.Contains(r.stderr, "fit: wrote "+out) {
			t.Errorf("stderr %q has no summary line", r.stderr)
		}
		if _, _, err := fanlib.LoadFile(out); err != nil {
			t.Fatalf("the written file does not load: %v", err)
		}
		if v := run(t, "fan-analyze", "verify", out, a); v.exit != 0 {
			t.Errorf("verify of the fitted file: exit %d: %s %s", v.exit, v.stdout, v.stderr)
		}
	})

	t.Run("fit without a base writes no datasheet (D-27)", func(t *testing.T) {
		t.Parallel()
		out := filepath.Join(t.TempDir(), "fit.toml")
		r := run(t, "fan-analyze", "fit", mini, "--out", out)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		if o["base"] != nil {
			t.Errorf("base = %v, want null", o["base"])
		}
		var paths []string
		for _, u := range o["unobservable"].([]any) {
			f := u.(map[string]any)
			if f["reason"] == "" || f["reason"] == nil {
				t.Errorf("%v has no reason", f)
			}
			paths = append(paths, f["path"].(string))
		}
		// The 99 s mini plan is too short to pin every value down, so fit (D-10) also lists the values it flags
		// flat; what D-27 asks is that ppr and the datasheet values are there, last, in registry order.
		want := []string{"tach.ppr", "datasheet.airflow_m3h", "datasheet.power_w", "datasheet.ref_rpm"}
		if len(paths) < len(want) || !slices.Equal(paths[len(paths)-len(want):], want) {
			t.Errorf("unobservable %v, want it to end with %v", paths, want)
		}
		if c := strList(t, o["copied"]); len(c) != 0 {
			t.Errorf("copied %v, want none", c)
		}
		if b := readFile(t, out); strings.Contains(string(b), "[datasheet]") {
			t.Errorf("the file has a [datasheet] table:\n%s", b)
		}
		if _, _, err := fanlib.LoadFile(out); err != nil {
			t.Errorf("the written file does not load: %v", err)
		}
	})

	t.Run("--out is required", func(t *testing.T) {
		r := run(t, "fan-analyze", "fit", a)
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Errorf("exit %d code %q, want 1 invalid_argument: %s", r.exit, r.errCode(t), r.stdout)
		}
	})

	t.Run("a corrupt recording is recording_invalid, exit 2", func(t *testing.T) {
		lines := strings.Split(string(readFile(t, mini)), "\n")
		lines[5] = "this is not json"
		bad := filepath.Join(t.TempDir(), "bad.ndjson")
		if err := os.WriteFile(bad, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(t.TempDir(), "fit.toml")
		r := run(t, "fan-analyze", "fit", bad, "--out", out)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" {
			t.Errorf("exit %d code %q, want 2 recording_invalid: %s", r.exit, r.errCode(t), r.stdout)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("a file was written for a corrupt recording")
		}
	})

	t.Run("a base with an unknown key is fan_toml_invalid, exit 1", func(t *testing.T) {
		src := strings.Replace(string(readFile(t, arcticFan)), "\n[sources]", "\nbogus = 1\n\n[sources]", 1)
		base := filepath.Join(t.TempDir(), "base.toml")
		if err := os.WriteFile(base, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(t.TempDir(), "fit.toml")
		r := run(t, "fan-analyze", "fit", mini, "--base", base, "--out", out)
		if r.exit != 1 || r.errCode(t) != "fan_toml_invalid" {
			t.Errorf("exit %d code %q, want 1 fan_toml_invalid: %s", r.exit, r.errCode(t), r.stdout)
		}
	})

	t.Run("a recording without sweeps is invalid_argument, exit 1", func(t *testing.T) {
		plan := recording.Plan{Name: "no-sweeps", Segments: []recording.Segment{
			{Role: recording.RoleRest, Duty: 0, DwellS: 2},
			{Role: recording.RoleStep, Duty: 0.5, DwellS: 6},
			{Role: recording.RoleRest, Duty: 0, DwellS: 2},
		}}
		rec := filepath.Join(t.TempDir(), "no-sweeps.ndjson")
		writeRecording(t, rec, plan)
		out := filepath.Join(t.TempDir(), "fit.toml")
		r := run(t, "fan-analyze", "fit", rec, "--out", out)
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Errorf("exit %d code %q, want 1 invalid_argument: %s", r.exit, r.errCode(t), r.stdout)
		}
		if !strings.Contains(r.stdout, "sweep_up") {
			t.Errorf("the error does not name the missing roles: %s", r.stdout)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("a file was written for an unfittable recording")
		}
	})

	t.Run("help names --force-library on stderr only", func(t *testing.T) {
		var so, se bytes.Buffer
		if exit := Execute([]string{"fan-analyze", "fit", "--help"}, &so, &se); exit != 0 || so.Len() != 0 || !strings.Contains(se.String(), "--force-library") {
			t.Errorf("exit %d, stdout %q, stderr %q", exit, so.String(), se.String())
		}
	})
}

// TestLibraryGuard: a fitted file is never written into the fan library by accident (D-09, T-06-10).
func TestLibraryGuard(t *testing.T) {
	lib := t.TempDir()
	t.Setenv("SIL_FAN_DIR", lib)
	other := t.TempDir()
	checkoutFans, err := filepath.Abs("../../fans")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(lib, filepath.Join(other, "to-lib")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(checkoutFans, filepath.Join(other, "to-fans")); err != nil {
		t.Fatal(err)
	}

	refused := []struct{ name, out string }{
		{"the checkout's fans directory", "../../fans/fitted.toml"},
		{"a child of SIL_FAN_DIR", filepath.Join(lib, "x.toml")},
		{"SIL_FAN_DIR itself", lib},
		{"a subdirectory that does not exist yet", filepath.Join(lib, "new", "deeper", "x.toml")},
		{"a symlink into SIL_FAN_DIR", filepath.Join(other, "to-lib", "x.toml")},
		{"a symlink into the checkout's fans", filepath.Join(other, "to-fans", "fitted.toml")},
		{"a path that leaves and re-enters the library", filepath.Join(other, "..", filepath.Base(other), "to-lib", "y.toml")},
	}
	for _, c := range refused {
		t.Run("refuses "+c.name, func(t *testing.T) {
			err := checkLibraryPath(c.out)
			if err == nil {
				t.Fatalf("checkLibraryPath(%q) accepted it", c.out)
			}
			if !strings.Contains(err.Error(), "library_write_refused") && !strings.Contains(err.Error(), "refusing") {
				t.Errorf("error %v", err)
			}
		})
	}
	for _, c := range []struct{ name, out string }{
		{"an unrelated directory", filepath.Join(t.TempDir(), "fit.toml")},
		{"a sibling whose name starts like the library", lib + "-sibling/fit.toml"},
		{"a file next to the symlinks", filepath.Join(other, "fit.toml")},
	} {
		t.Run("allows "+c.name, func(t *testing.T) {
			if err := checkLibraryPath(c.out); err != nil {
				t.Errorf("checkLibraryPath(%q): %v", c.out, err)
			}
		})
	}

	rec := filepath.Join(t.TempDir(), "mini.ndjson")
	writeRecording(t, rec, miniPlan())

	t.Run("the CLI refuses with library_write_refused and writes nothing", func(t *testing.T) {
		for _, out := range []string{"../../fans/fitted.toml", filepath.Join(lib, "x.toml"), filepath.Join(lib, "no", "such", "x.toml")} {
			r := run(t, "fan-analyze", "fit", rec, "--out", out)
			if r.exit != 1 || r.errCode(t) != "library_write_refused" {
				t.Errorf("--out %s: exit %d code %q, want 1 library_write_refused: %s", out, r.exit, r.errCode(t), r.stdout)
			}
			if d := r.detail(t); d["out"] != out || d["library"] == nil {
				t.Errorf("detail %v", d)
			}
			if _, err := os.Stat(out); err == nil {
				t.Errorf("%s was written", out)
			}
		}
		if _, err := os.Stat(filepath.Join(lib, "no")); err == nil {
			t.Errorf("a directory was created inside the library")
		}
	})

	t.Run("--force-library writes inside SIL_FAN_DIR and reports it", func(t *testing.T) {
		out := filepath.Join(lib, "forced.toml")
		r := run(t, "fan-analyze", "fit", rec, "--out", out, "--force-library")
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		if r.object(t)["force_library"] != true {
			t.Errorf("force_library is not true: %s", r.stdout)
		}
		if _, _, err := fanlib.LoadFile(out); err != nil {
			t.Errorf("the forced file does not load: %v", err)
		}
	})

	t.Run("the unforced fit goes through outside the library", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "fit.toml")
		r := run(t, "fan-analyze", "fit", rec, "--out", out)
		if r.exit != 0 || r.object(t)["force_library"] != false {
			t.Errorf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
	})
}

const noctuaFan = "../../testdata/fans-v2/analyze-noctua.toml"

// TestFanAnalyzeFitHoldFan: the fit of a fan that never stops says so through the CLI. The JSON result lists
// the start and coast values as unobservable with reasons, the identifiability array has one
// {path, delta_lo, delta_hi, flat} object per tested value, and the written file's [provenance] agrees.
func TestFanAnalyzeFitHoldFan(t *testing.T) {
	dir := t.TempDir()
	rec := filepath.Join(dir, "noctua.ndjson")
	if r := run(t, "fan-analyze", "simulate", noctuaFan, "--seed", tracerSeed, "--out", rec); r.exit != 0 {
		t.Fatalf("simulate: exit %d: %s %s", r.exit, r.stdout, r.stderr)
	}
	out := filepath.Join(dir, "fit.toml")
	r := run(t, "fan-analyze", "fit", rec, "--base", noctuaFan, "--out", out)
	if r.exit != 0 {
		t.Fatalf("fit: exit %d: %s %s", r.exit, r.stdout, r.stderr)
	}
	o := r.object(t)

	reasons := map[string]string{}
	for _, u := range o["unobservable"].([]any) {
		f := u.(map[string]any)
		reasons[f["path"].(string)], _ = f["reason"].(string)
	}
	for _, path := range []string{"start.duty", "start.delay_s", "dynamics.coast_tau_s"} {
		if reasons[path] == "" {
			t.Errorf("%s is not unobservable with a reason in %v", path, o["unobservable"])
		}
		if slices.Contains(strList(t, o["measured"]), path) {
			t.Errorf("%s is listed as measured", path)
		}
	}

	ids, ok := o["identifiability"].([]any)
	if !ok || len(ids) == 0 {
		t.Fatalf("identifiability %v, want a non-empty array", o["identifiability"])
	}
	flat := map[string]bool{}
	for _, e := range ids {
		m := e.(map[string]any)
		for _, k := range []string{"path", "delta_lo", "delta_hi", "flat"} {
			if _, ok := m[k]; !ok {
				t.Errorf("identifiability entry %v has no %q", m, k)
			}
		}
		flat[m["path"].(string)], _ = m["flat"].(bool)
	}
	if !flat["dynamics.coast_tau_s"] {
		t.Errorf("identifiability does not mark coast_tau flat: %v", ids)
	}
	if !strings.Contains(r.stderr, "dynamics.coast_tau_s") {
		t.Errorf("stderr does not list the unobservable path with its reason:\n%s", r.stderr)
	}

	file := string(readFile(t, out))
	for _, path := range []string{"start.duty", "start.delay_s", "dynamics.coast_tau_s"} {
		if !strings.Contains(file, `"`+path+`" = "unobservable"`) {
			t.Errorf("[provenance] of the written file has no unobservable %s:\n%s", path, file)
		}
	}
	if _, _, err := fanlib.LoadFile(out); err != nil {
		t.Errorf("the written file does not load: %v", err)
	}
}
