package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestFanAnalyzeRecordingRefused drives the reader's refusals through verify: a recording that breaks an
// ordering rule is recording_invalid at its line (exit 2), a path that cannot be read is
// recording_unreadable (exit 2).
func TestFanAnalyzeRecordingRefused(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.ndjson")
	if r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--out", good); r.exit != 0 {
		t.Fatalf("simulate: exit %d: %s", r.exit, r.stdout)
	}
	lines := strings.Split(string(readFile(t, good)), "\n")

	t.Run("n smaller than the previous line is recording_invalid at that line", func(t *testing.T) {
		// Lines 8 and 9 are samples of the opening rest (n 0); a count of 5 on line 8 makes line 9 decrease.
		if !strings.Contains(lines[7], `"n":0`) || !strings.Contains(lines[8], `"n":0`) {
			t.Fatalf("lines 8 and 9 are not samples at n 0: %q %q", lines[7], lines[8])
		}
		bad := filepath.Join(dir, "n.ndjson")
		edited := append([]string(nil), lines...)
		edited[7] = strings.Replace(edited[7], `"n":0`, `"n":5`, 1)
		if err := os.WriteFile(bad, []byte(strings.Join(edited, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", arcticFan, bad)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if d := r.detail(t); d["line"] != float64(9) || d["file"] != bad {
			t.Errorf("detail = %v, want line 9 of %s", d, bad)
		}
		if !strings.Contains(r.stderr, bad+":9:") {
			t.Errorf("stderr %q lacks %s:9:", r.stderr, bad)
		}
	})

	t.Run("a first line without k is recording_invalid at line 1", func(t *testing.T) {
		bad := filepath.Join(dir, "nok.ndjson")
		edited := append([]string(nil), lines...)
		edited[0] = "{}"
		if err := os.WriteFile(bad, []byte(strings.Join(edited, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", arcticFan, bad)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if d := r.detail(t); d["line"] != float64(1) || d["file"] != bad {
			t.Errorf("detail = %v, want line 1 of %s", d, bad)
		}
		if !strings.Contains(r.stderr, bad+":1:") {
			t.Errorf("stderr %q lacks %s:1:", r.stderr, bad)
		}
	})

	// kindless runs one command against a recording whose first line is first and asserts the refusal:
	// exit 2, one JSON object, recording_invalid at line 1 of bad, a <bad>:1: stderr line, no panic text
	// and no --out file.
	kindless := func(t *testing.T, bad, out string, args ...string) {
		t.Helper()
		r := run(t, args...)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if d := r.detail(t); d["line"] != float64(1) || d["file"] != bad {
			t.Errorf("detail = %v, want line 1 of %s", d, bad)
		}
		if !strings.Contains(r.stderr, bad+":1:") {
			t.Errorf("stderr %q lacks %s:1:", r.stderr, bad)
		}
		for _, s := range []string{r.stdout, r.stderr} {
			if strings.Contains(s, "panic:") || strings.Contains(s, "goroutine ") {
				t.Errorf("panic text in output: %q", s)
			}
		}
		if out != "" {
			if _, err := os.Stat(out); err == nil {
				t.Errorf("%s was written", out)
			}
		}
	}
	badWith := func(t *testing.T, name, first string) string {
		t.Helper()
		bad := filepath.Join(dir, name)
		edited := append([]string(nil), lines...)
		edited[0] = first
		if err := os.WriteFile(bad, []byte(strings.Join(edited, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		return bad
	}

	for i, first := range []string{`{}`, `null`, `{"rec_schema":1}`} {
		t.Run("verify refuses a first line "+first, func(t *testing.T) {
			bad := badWith(t, "nok"+strconv.Itoa(i)+".ndjson", first)
			kindless(t, bad, "", "fan-analyze", "verify", arcticFan, bad)
		})
	}

	t.Run("fit refuses a first line without k and writes nothing", func(t *testing.T) {
		bad := badWith(t, "nok-fit.ndjson", "{}")
		out := filepath.Join(dir, "nok-fit.toml")
		kindless(t, bad, out, "fan-analyze", "fit", bad, "--out", out)
	})

	t.Run("report refuses a first line without k as --fit and writes nothing", func(t *testing.T) {
		bad := badWith(t, "nok-rfit.ndjson", "{}")
		out := filepath.Join(dir, "nok-rfit.html")
		kindless(t, bad, out, "fan-analyze", "report", arcticFan, "--fit", bad, "--out", out)
	})

	t.Run("report refuses a first line without k as --holdout and writes nothing", func(t *testing.T) {
		bad := badWith(t, "nok-rho.ndjson", "{}")
		valid := filepath.Join(dir, "valid-fit.ndjson")
		writeRecording(t, valid, miniPlan())
		out := filepath.Join(dir, "nok-rho.html")
		kindless(t, bad, out, "fan-analyze", "report", arcticFan, "--fit", valid, "--holdout", bad, "--out", out)
	})

	t.Run("a cmd duty off its plan is recording_invalid at that line", func(t *testing.T) {
		// Line 2 is the first cmd (seg 0, duty 0 of the opening rest); a duty of 0.5 disagrees with the plan.
		if !strings.Contains(lines[1], `"k":"cmd"`) || !strings.Contains(lines[1], `"duty":0}`) {
			t.Fatalf("line 2 is not the first cmd at duty 0: %q", lines[1])
		}
		bad := filepath.Join(dir, "duty.ndjson")
		edited := append([]string(nil), lines...)
		edited[1] = strings.Replace(edited[1], `"duty":0}`, `"duty":0.5}`, 1)
		if err := os.WriteFile(bad, []byte(strings.Join(edited, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", arcticFan, bad)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if d := r.detail(t); d["line"] != float64(2) || d["file"] != bad {
			t.Errorf("detail = %v, want line 2 of %s", d, bad)
		}
		if !strings.Contains(r.stderr, bad+":2:") {
			t.Errorf("stderr %q lacks %s:2:", r.stderr, bad)
		}
	})

	t.Run("a truncated recording is recording_invalid at its last line", func(t *testing.T) {
		bad := filepath.Join(dir, "cut.ndjson")
		if err := os.WriteFile(bad, []byte(strings.Join(lines[:200], "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", arcticFan, bad)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" || r.detail(t)["line"] != float64(200) {
			t.Fatalf("exit %d code %q detail %v: %s", r.exit, r.errCode(t), r.detail(t), r.stdout)
		}
	})

	t.Run("a directory is recording_unreadable", func(t *testing.T) {
		r := run(t, "fan-analyze", "verify", arcticFan, dir)
		if r.exit != 2 || r.errCode(t) != "recording_unreadable" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
	})
}

// planFile is a valid plan file; line 14 is the third [[segment]] header.
const planFile = `name = "cli"

[[segment]]
role = "rest"
duty = 0.0
dwell_s = 1.0

[[segment]]
role = "top"
duty = 1.0
dwell_s = 2.0
group = "pass1"

[[segment]]
role = "rest"
duty = 0.0
dwell_s = 1.5
`

// TestFanAnalyzePlanAndPeriod covers the plan and period options through the CLI: the holdout plan and a
// plan file record at any supported period, the header carries the period, verify reads it back from the
// file, and every timing violation is a located plan_invalid (exit 1) with no --out file written.
func TestFanAnalyzePlanAndPeriod(t *testing.T) {
	dir := t.TempDir()

	for i, ms := range []string{"50", "100", "200"} {
		seed := []string{"21", "22", "23"}[i]
		t.Run("holdout at "+ms+" ms verifies the true fan", func(t *testing.T) {
			out := filepath.Join(dir, "h"+ms+".ndjson")
			r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", seed, "--plan", "holdout", "--sample-ms", ms, "--out", out)
			if r.exit != 0 {
				t.Fatalf("simulate: exit %d: %s %s", r.exit, r.stdout, r.stderr)
			}
			o := r.object(t)
			if o["plan"] != "holdout" || o["segments"] != float64(97) || o["duration_s"] != float64(1135) || o["sample_ms"] != mustFloat(t, ms) {
				t.Errorf("result = %v", o)
			}
			if first := strings.SplitN(string(readFile(t, out)), "\n", 2)[0]; !strings.Contains(first, `"sample_ms":`+ms+`,`) {
				t.Errorf("header %.120s lacks sample_ms %s", first, ms)
			}
			v := run(t, "fan-analyze", "verify", arcticFan, out)
			if v.exit != 0 || v.object(t)["pass"] != true {
				t.Fatalf("verify: exit %d: %s %s", v.exit, v.stdout, v.stderr)
			}
		})
	}

	t.Run("a plan file records and reads back without the file", func(t *testing.T) {
		plan := filepath.Join(dir, "ok.toml")
		if err := os.WriteFile(plan, []byte(planFile), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "file.ndjson")
		r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--plan", plan, "--out", out)
		if r.exit != 0 || r.object(t)["plan"] != "cli" || r.object(t)["segments"] != float64(3) {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		if err := os.Remove(plan); err != nil {
			t.Fatal(err)
		}
		// The recording carries its plan: verify needs no plan file (the 4.5 s plan is too short for a
		// verdict on the true fan, but the reader must accept it and verify must answer).
		v := run(t, "fan-analyze", "verify", arcticFan, out)
		if code := v.errCode(t); code == "recording_invalid" || code == "recording_unreadable" {
			t.Fatalf("verify refused the recording: %s", v.stdout)
		}
	})

	refused := func(t *testing.T, name string, wantExit int, args ...string) result {
		t.Helper()
		out := filepath.Join(dir, strings.ReplaceAll(name, " ", "_")+".ndjson")
		r := run(t, append(append([]string{"fan-analyze", "simulate", arcticFan, "--seed", tracerSeed}, args...), "--out", out)...)
		if r.exit != wantExit || r.errCode(t) != "plan_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if _, err := os.Stat(out); err == nil {
			t.Error("an --out file was written")
		}
		return r
	}

	t.Run("a sample period that is not a multiple of 10 ms is plan_invalid with the flag", func(t *testing.T) {
		for _, ms := range []string{"15", "9", "10010", "0"} {
			r := refused(t, "ms"+ms, 1, "--sample-ms", ms)
			if r.detail(t)["flag"] != "sample-ms" {
				t.Errorf("--sample-ms %s: detail = %v", ms, r.detail(t))
			}
		}
	})

	t.Run("a period longer than a dwell names the segment", func(t *testing.T) {
		r := refused(t, "long", 1, "--sample-ms", "10000")
		if d := r.detail(t); d["segment"] != float64(2) || d["flag"] != nil {
			t.Errorf("detail = %v, want segment 2", d)
		}
	})

	t.Run("a plan file with a dwell that is not a multiple of 10 ms is located", func(t *testing.T) {
		plan := filepath.Join(dir, "bad.toml")
		src := strings.Replace(planFile, "dwell_s = 1.5", "dwell_s = 0.015", 1)
		if err := os.WriteFile(plan, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		r := refused(t, "badfile", 1, "--plan", plan)
		d := r.detail(t)
		if d["file"] != plan || d["line"] != float64(14) || d["segment"] != float64(3) {
			t.Errorf("detail = %v, want file %s line 14 segment 3", d, plan)
		}
		if !strings.Contains(r.stderr, plan+":14:") {
			t.Errorf("stderr %q lacks %s:14:", r.stderr, plan)
		}
	})

	t.Run("a plan file with an unknown key carries line and column", func(t *testing.T) {
		plan := filepath.Join(dir, "key.toml")
		if err := os.WriteFile(plan, []byte(strings.Replace(planFile, "duty = 1.0\n", "duty = 1.0\nbogus = 1\n", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		r := refused(t, "keyfile", 1, "--plan", plan)
		if d := r.detail(t); d["file"] != plan || d["line"] != float64(11) || d["col"] != float64(1) {
			t.Errorf("detail = %v", d)
		}
	})

	t.Run("a plan file that does not exist is plan_invalid", func(t *testing.T) {
		r := refused(t, "nofile", 1, "--plan", filepath.Join(dir, "none.toml"))
		if r.detail(t)["file"] == nil {
			t.Errorf("detail = %v, want the file", r.detail(t))
		}
	})
}

func mustFloat(t *testing.T, s string) float64 {
	t.Helper()
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
