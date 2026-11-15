package cli

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/analyze/report"
)

// TestFanAnalyzeReport drives simulate and report through the CLI: the verb writes one file, prints its
// sha256 and the verdict, and exits 0 whatever the verdict is (D-18). Seeds 21 and up (D-30).
func TestFanAnalyzeReport(t *testing.T) {
	dir := t.TempDir()
	fit := filepath.Join(dir, "fit.ndjson")
	hold := filepath.Join(dir, "holdout.ndjson")
	if r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--out", fit); r.exit != 0 {
		t.Fatalf("simulate: exit %d: %s %s", r.exit, r.stdout, r.stderr)
	}
	if r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", otherSeed, "--plan", "holdout", "--out", hold); r.exit != 0 {
		t.Fatalf("simulate holdout: exit %d: %s %s", r.exit, r.stdout, r.stderr)
	}

	t.Run("the true fan passes its hold-out and the file is self-contained", func(t *testing.T) {
		out := filepath.Join(dir, "r.html")
		r := run(t, "fan-analyze", "report", arcticFan, "--fit", fit, "--holdout", hold, "--base", arcticFan, "--out", out)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		written := readFile(t, out)
		if o["out"] != out || o["verdict"] != "pass" || o["holdout"] != true || o["report_sha256"] != sha(written) {
			t.Errorf("result = %v, want out, verdict pass, holdout true and the sha256 of the file", o)
		}
		if !strings.Contains(r.stderr, "report: wrote "+out+" (verdict PASS)") {
			t.Errorf("stderr %q", r.stderr)
		}
		s := string(written)
		for _, want := range []string{`id="report-data"`, "holdout.ndjson", "fit.ndjson", sha(readFile(t, arcticFan)), "var uPlot="} {
			if !strings.Contains(s, want) {
				t.Errorf("the report lacks %q", want)
			}
		}
		for _, leak := range []string{dir, "http://", "https://"} {
			if strings.Contains(s, leak) {
				t.Errorf("the report contains %q", leak)
			}
		}
		again := filepath.Join(dir, "again.html")
		if r2 := run(t, "fan-analyze", "report", arcticFan, "--fit", fit, "--holdout", hold, "--base", arcticFan, "--out", again); r2.exit != 0 {
			t.Fatalf("second run: exit %d: %s", r2.exit, r2.stderr)
		}
		if string(readFile(t, again)) != s {
			t.Error("the same inputs wrote different bytes")
		}
	})

	t.Run("without a hold-out recording the verdict is none", func(t *testing.T) {
		out := filepath.Join(dir, "none.html")
		r := run(t, "fan-analyze", "report", arcticFan, "--fit", fit, "--out", out)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		if o["verdict"] != "none" || o["holdout"] != nil {
			t.Errorf("result = %v, want verdict none and holdout null", o)
		}
		if !strings.Contains(r.stderr, "(verdict none)") || !strings.Contains(string(readFile(t, out)), "no verdict") {
			t.Errorf("stderr %q or the file do not say there is no verdict", r.stderr)
		}
	})

	t.Run("a failing verdict still exits 0", func(t *testing.T) {
		src := string(readFile(t, arcticFan))
		mutant := filepath.Join(dir, "tau2.toml")
		if err := os.WriteFile(mutant, []byte(strings.Replace(src, "tau_up_s = 1.0 ", "tau_up_s = 2.0 ", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "fail.html")
		r := run(t, "fan-analyze", "report", mutant, "--fit", fit, "--holdout", hold, "--out", out)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		if o := r.object(t); o["verdict"] != "fail" || o["holdout"] != true {
			t.Errorf("result = %v, want verdict fail", o)
		}
		if !strings.Contains(r.stderr, "(verdict FAIL)") {
			t.Errorf("stderr %q", r.stderr)
		}
	})

	t.Run("a file fitted from the mini plan reports against the hold-out", func(t *testing.T) {
		mini := filepath.Join(dir, "mini.ndjson")
		writeRecording(t, mini, miniPlan())
		fitted := filepath.Join(dir, "fitted.toml")
		if r := run(t, "fan-analyze", "fit", mini, "--base", arcticFan, "--out", fitted); r.exit != 0 {
			t.Fatalf("fit: exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		out := filepath.Join(dir, "fitted.html")
		r := run(t, "fan-analyze", "report", fitted, "--fit", mini, "--holdout", hold, "--base", arcticFan, "--out", out)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		if v := r.object(t)["verdict"]; v != "pass" && v != "fail" {
			t.Errorf("verdict = %v", v)
		}
		if !strings.Contains(string(readFile(t, out)), `id="basefit"`) {
			t.Error("no base-versus-fitted table")
		}
	})

	t.Run("a corrupt hold-out recording is recording_invalid", func(t *testing.T) {
		bad := filepath.Join(dir, "bad.ndjson")
		if err := os.WriteFile(bad, []byte("not json\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "bad.html")
		r := run(t, "fan-analyze", "report", arcticFan, "--fit", fit, "--holdout", bad, "--out", out)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if _, err := os.Stat(out); err == nil {
			t.Error("a report was written for a corrupt recording")
		}
	})

	t.Run("a hold-out recording with no segment verify can score is recording_invalid and names it", func(t *testing.T) {
		mini := filepath.Join(dir, "nothing-fit.ndjson")
		writeRecording(t, mini, miniPlan())
		rest := filepath.Join(dir, "nothing-hold.ndjson")
		writeRecording(t, rest, recording.Plan{Name: "rest", Segments: []recording.Segment{
			{Role: recording.RoleRest, Duty: 0, DwellS: 0.5}}})
		out := filepath.Join(dir, "nothing.html")
		r := run(t, "fan-analyze", "report", arcticFan, "--fit", mini, "--holdout", rest, "--base", arcticFan, "--out", out)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" {
			t.Fatalf("exit %d code %q: %s %s", r.exit, r.errCode(t), r.stdout, r.stderr)
		}
		if d := r.detail(t); d["file"] != rest || d["line"] != float64(0) {
			t.Errorf("detail = %v, want file %s and line 0", d, rest)
		}
		if _, err := os.Stat(out); err == nil {
			t.Error("a report was written for a hold-out with nothing to score")
		}
	})

	t.Run("a bad tolerance file is tolerance_invalid", func(t *testing.T) {
		tol := filepath.Join(dir, "tol.toml")
		if err := os.WriteFile(tol, []byte("schema = 1\nbogus = 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "report", arcticFan, "--fit", fit, "--holdout", hold, "--tolerance", tol, "--out", filepath.Join(dir, "tol.html"))
		if r.exit != 1 || r.errCode(t) != "tolerance_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
	})

	t.Run("a tolerance file is named by its base name and sha256 in the report", func(t *testing.T) {
		tolPath := filepath.Join(dir, "registered.toml")
		if err := os.WriteFile(tolPath, []byte(validTolerance), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "tolreport.html")
		r := run(t, "fan-analyze", "report", arcticFan, "--fit", fit, "--holdout", hold, "--tolerance", tolPath, "--out", out)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		s := string(readFile(t, out))
		if !strings.Contains(s, "registered.toml") || !strings.Contains(s, sha([]byte(validTolerance))) || strings.Contains(s, dir) {
			t.Error("the report does not name the tolerance file by base name and sha256, or leaks its path")
		}
	})

	t.Run("a fan file with an unknown key is fan_toml_invalid", func(t *testing.T) {
		bad := filepath.Join(dir, "bad-fan.toml")
		src := strings.Replace(string(readFile(t, arcticFan)), "\n[sources]", "\nbogus = 1\n\n[sources]", 1)
		if err := os.WriteFile(bad, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "report", bad, "--fit", fit, "--out", filepath.Join(dir, "badfan.html"))
		if r.exit != 1 || r.errCode(t) != "fan_toml_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
	})

	// G-IN-03: a fan without a [tach] table is the caller's input at fault (invalid_argument, detail fan, exit 1);
	// any other render failure is the tool's (internal, exit 2), like verify.
	t.Run("a fan without a tach table is invalid_argument naming the fan", func(t *testing.T) {
		src := string(readFile(t, arcticFan))
		src = regexp.MustCompile(`(?s)\[tach\].*?noise_rpm = 20\.0[^\n]*\n`).ReplaceAllString(src, "")
		src = regexp.MustCompile(`(?m)^"tach\.[a-z_]+" = .*\n`).ReplaceAllString(src, "")
		notach := filepath.Join(dir, "notach.toml")
		if err := os.WriteFile(notach, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "notach.html")
		r := run(t, "fan-analyze", "report", notach, "--fit", fit, "--holdout", hold, "--out", out)
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Fatalf("exit %d code %q, want 1 invalid_argument: %s %s", r.exit, r.errCode(t), r.stdout, r.stderr)
		}
		if d := r.detail(t); d["fan"] != notach {
			t.Errorf("detail = %v, want fan %s", d, notach)
		}
		if _, err := os.Stat(out); err == nil {
			t.Error("a report was written for a fan without a tach table")
		}
	})

	t.Run("a render failure that is not the caller's is internal", func(t *testing.T) {
		old := renderReport
		renderReport = func(report.Input) ([]byte, *compare.Verdict, error) {
			return nil, nil, errors.New("report: template: injected")
		}
		defer func() { renderReport = old }()
		out := filepath.Join(dir, "internal.html")
		r := run(t, "fan-analyze", "report", arcticFan, "--fit", fit, "--out", out)
		if r.exit != 2 || r.errCode(t) != "internal" {
			t.Fatalf("exit %d code %q, want 2 internal: %s %s", r.exit, r.errCode(t), r.stdout, r.stderr)
		}
		if !strings.Contains(r.stdout, "injected") {
			t.Errorf("the message does not carry the cause: %s", r.stdout)
		}
		if _, err := os.Stat(out); err == nil {
			t.Error("a report was written for a failed render")
		}
	})
}
