package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/apperr"
)

const (
	arcticFan   = "../../testdata/fans-synthetic/arctic-p12-pwm-pst.toml"
	idealFanV1  = "../../testdata/fans-v0.1.0/arctic-p12-pwm-pst.toml"
	tracerSeed  = "21"
	otherSeed   = "22"
	tracerLines = 12553
)

// readFile fails the test when the file cannot be read.
func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestFanAnalyzeTracer drives the offline analysis chain end to end through the CLI: simulate writes a
// recording, verify answers on it. Seeds 21 and up only (D-30): 1..20 are the DefaultTolerance tuning set.
func TestFanAnalyzeTracer(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.ndjson")

	t.Run("simulate writes the default plan recording", func(t *testing.T) {
		r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--out", a)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		for k, want := range map[string]any{
			"out": a, "plan": "default", "segments": float64(102), "samples": float64(12450),
			"duration_s": float64(1245), "seed": float64(21), "sample_ms": float64(100), "port": float64(1),
		} {
			if o[k] != want {
				t.Errorf("%s = %v, want %v", k, o[k], want)
			}
		}
		if s, _ := o["recording_sha256"].(string); len(s) != 64 {
			t.Errorf("recording_sha256 = %q", s)
		}
		if !strings.Contains(r.stderr, "simulate: wrote") {
			t.Errorf("stderr %q has no summary line", r.stderr)
		}
	})

	t.Run("the file is versioned NDJSON: header, cmd lines, sample lines", func(t *testing.T) {
		lines := bytes.Split(bytes.TrimSuffix(readFile(t, a), []byte("\n")), []byte("\n"))
		if len(lines) != tracerLines {
			t.Fatalf("%d lines, want %d", len(lines), tracerLines)
		}
		kinds := map[string]int{}
		for i, l := range lines {
			var m map[string]any
			if err := json.Unmarshal(l, &m); err != nil {
				t.Fatalf("line %d: %v", i+1, err)
			}
			k, _ := m["k"].(string)
			kinds[k]++
			// The runner streams: the header, then each segment's cmd line followed by its samples.
			if (i == 0) != (k == "hdr") || (i == 1 && k != "cmd") {
				t.Fatalf("line %d: k = %v", i+1, k)
			}
			if i == 0 {
				if m["rec_schema"] != float64(1) || m["board"] != "fake" || m["date"] != "synthetic" || m["esphome"] != "none" {
					t.Errorf("header = %s", l)
				}
				plan := m["plan"].(map[string]any)
				groups := map[string]bool{}
				for _, sg := range plan["segments"].([]any) {
					if g, _ := sg.(map[string]any)["group"].(string); g != "" {
						groups[g] = true
					}
				}
				if len(groups) != 3 {
					t.Errorf("repeat groups = %v, want pass1..pass3 (D-32)", groups)
				}
			}
		}
		if kinds["hdr"] != 1 || kinds["cmd"] != 102 || kinds["s"] != 12450 {
			t.Errorf("line kinds = %v, want 1 hdr, 102 cmd, 12450 s", kinds)
		}
		// One s line of a whole second after the first gate carries a reading, the 100 ms ones do not.
		var withR int
		for _, l := range lines[1:] {
			var m map[string]any
			_ = json.Unmarshal(l, &m)
			if _, ok := m["r"]; ok {
				withR++
			}
		}
		if withR != 1245 {
			t.Errorf("%d sample lines carry r, want 1245 (every whole second from the first gate on)", withR)
		}
	})

	t.Run("same seed is byte-identical, another seed differs", func(t *testing.T) {
		b := filepath.Join(dir, "b.ndjson")
		c := filepath.Join(dir, "c.ndjson")
		if r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--out", b); r.exit != 0 {
			t.Fatalf("exit %d: %s", r.exit, r.stdout)
		}
		if r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", otherSeed, "--out", c); r.exit != 0 {
			t.Fatalf("exit %d: %s", r.exit, r.stdout)
		}
		if !bytes.Equal(readFile(t, a), readFile(t, b)) {
			t.Error("same fan and seed wrote different bytes")
		}
		if bytes.Equal(readFile(t, a), readFile(t, c)) {
			t.Error("another seed wrote the same bytes")
		}
	})

	t.Run("a seed beyond 2^53-1 is invalid_argument and writes nothing", func(t *testing.T) {
		out := filepath.Join(dir, "seed.ndjson")
		r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", "9007199254740992", "--out", out)
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if _, err := os.Stat(out); err == nil {
			t.Error("a file was written")
		}
	})

	t.Run("an ideal-tach fan is invalid_argument", func(t *testing.T) {
		out := filepath.Join(dir, "ideal.ndjson")
		r := run(t, "fan-analyze", "simulate", idealFanV1, "--seed", tracerSeed, "--out", out)
		if r.exit != 1 || r.errCode(t) != "invalid_argument" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if _, err := os.Stat(out); err == nil {
			t.Error("a file was written")
		}
	})

	t.Run("a fan file with an unknown key is fan_toml_invalid", func(t *testing.T) {
		bad := filepath.Join(dir, "bad.toml")
		src := string(readFile(t, arcticFan))
		if err := os.WriteFile(bad, []byte(strings.Replace(src, "[tach]", "[tach]\nbogus_key = 1", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "bad.ndjson")
		r := run(t, "fan-analyze", "simulate", bad, "--seed", tracerSeed, "--out", out)
		if r.exit != 1 || r.errCode(t) != "fan_toml_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if _, err := os.Stat(out); err == nil {
			t.Error("a file was written")
		}
	})

	t.Run("an unknown plan is plan_invalid and writes nothing", func(t *testing.T) {
		out := filepath.Join(dir, "x.ndjson")
		r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--plan", "nope", "--out", out)
		if r.exit != 1 || r.errCode(t) != "plan_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if _, err := os.Stat(out); err == nil {
			t.Error("a file was written")
		}
	})

	t.Run("the flag defaults are the tracer's values", func(t *testing.T) {
		d := filepath.Join(dir, "d.ndjson")
		if r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--plan", "default", "--sample-ms", "100", "--out", d); r.exit != 0 {
			t.Fatalf("exit %d: %s", r.exit, r.stdout)
		}
		if !bytes.Equal(readFile(t, a), readFile(t, d)) {
			t.Error("explicit --plan default --sample-ms 100 wrote other bytes than the defaults")
		}
	})

	t.Run("an --out that is a directory is output_write_failed", func(t *testing.T) {
		r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--out", dir)
		if r.exit != 2 || r.errCode(t) != "output_write_failed" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if r.detail(t)["out"] != dir {
			t.Errorf("detail = %v, want out %q", r.detail(t), dir)
		}
	})

	t.Run("verify passes the true fan against its own recording", func(t *testing.T) {
		sim := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--out", filepath.Join(dir, "sha.ndjson"))
		r := run(t, "fan-analyze", "verify", arcticFan, a)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		if o["pass"] != true {
			t.Fatalf("pass = %v: %s", o["pass"], r.stdout)
		}
		if o["recording_sha256"] != sim.object(t)["recording_sha256"] {
			t.Errorf("recording_sha256 = %v, want simulate's %v", o["recording_sha256"], sim.object(t)["recording_sha256"])
		}
		var m map[string]any
		for _, x := range o["metrics"].([]any) {
			if x := x.(map[string]any); x["name"] == "rms_windowed" {
				m = x
			}
		}
		if m == nil || m["unit"] != "rpm" || m["pass"] != true {
			t.Fatalf("rms_windowed = %v", m)
		}
		if rep, _ := m["repeatability"].(float64); rep <= 0 {
			t.Errorf("repeatability = %v, want > 0 (pooled over the three pass pairs)", m["repeatability"])
		}
		tol := o["tolerance"].(map[string]any)
		if tol["source"] != "builtin" || tol["sha256"] != nil || tol["provisional"] != true {
			t.Errorf("tolerance = %v, want builtin, null sha256, provisional", tol)
		}
		if w := o["window"].(map[string]any); w["offset_s"] != float64(0) || w["len_s"] != float64(1) || w["stride_s"] != 0.5 {
			t.Errorf("window = %v", w)
		}
		if s, _ := o["fan_sha256"].(string); len(s) != 64 {
			t.Errorf("fan_sha256 = %q", s)
		}
	})

	t.Run("verify of a wrong-ppr fan prints the verdict and exits 1", func(t *testing.T) {
		wrong := filepath.Join(dir, "ppr4.toml")
		src := string(readFile(t, arcticFan))
		if !strings.Contains(src, "ppr = 2 ") {
			t.Fatal("fixture has no `ppr = 2 `")
		}
		if err := os.WriteFile(wrong, []byte(strings.Replace(src, "ppr = 2 ", "ppr = 4 ", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", wrong, a)
		if r.exit != 1 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		o := r.object(t)
		if o["pass"] != false || o["code"] != "tolerance_exceeded" {
			t.Errorf("verdict = %s", r.stdout)
		}
		if _, isErr := o["error"]; isErr {
			t.Error("stdout is an {error} object, want the verdict")
		}
		if !strings.Contains(r.stderr, "sil: tolerance_exceeded:") {
			t.Errorf("stderr %q lacks the tolerance_exceeded line", r.stderr)
		}
	})

	t.Run("a recording with rec_schema 2 is recording_invalid at line 1", func(t *testing.T) {
		bad := filepath.Join(dir, "v2.ndjson")
		src := string(readFile(t, a))
		if err := os.WriteFile(bad, []byte(strings.Replace(src, `"rec_schema":1`, `"rec_schema":2`, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", arcticFan, bad)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if d := r.detail(t); d["line"] != float64(1) || d["file"] != bad {
			t.Errorf("detail = %v", d)
		}
		if !strings.Contains(r.stderr, bad+":1:") {
			t.Errorf("stderr %q lacks %s:1:", r.stderr, bad)
		}
	})

	t.Run("a malformed line is recording_invalid at that line", func(t *testing.T) {
		bad := filepath.Join(dir, "broken.ndjson")
		lines := strings.Split(string(readFile(t, a)), "\n")
		lines[4] = "{not json"
		if err := os.WriteFile(bad, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", arcticFan, bad)
		if r.exit != 2 || r.errCode(t) != "recording_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
		if d := r.detail(t); d["line"] != float64(5) {
			t.Errorf("detail = %v, want line 5", d)
		}
	})

	t.Run("a missing recording is recording_unreadable", func(t *testing.T) {
		r := run(t, "fan-analyze", "verify", arcticFan, filepath.Join(dir, "nope.ndjson"))
		if r.exit != 2 || r.errCode(t) != "recording_unreadable" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
	})

	t.Run("a fan file the loader rejects is fan_toml_invalid for verify too", func(t *testing.T) {
		bad := filepath.Join(dir, "badverify.toml")
		src := string(readFile(t, arcticFan))
		if err := os.WriteFile(bad, []byte(strings.Replace(src, "[tach]", "[tach]\nbogus_key = 1", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		r := run(t, "fan-analyze", "verify", bad, a)
		if r.exit != 1 || r.errCode(t) != "fan_toml_invalid" {
			t.Fatalf("exit %d code %q: %s", r.exit, r.errCode(t), r.stdout)
		}
	})

	t.Run("fan-analyze --help prints to stderr only", func(t *testing.T) {
		var so, se bytes.Buffer
		if exit := Execute([]string{"fan-analyze", "--help"}, &so, &se); exit != 0 {
			t.Fatalf("exit %d", exit)
		}
		if so.Len() != 0 {
			t.Errorf("stdout %q, want empty", so.String())
		}
		for _, verb := range []string{"simulate", "verify"} {
			if !strings.Contains(se.String(), verb) {
				t.Errorf("stderr %q does not list %s", se.String(), verb)
			}
		}
	})
}

// TestPlanErrorDetail pins the PlanError to plan_invalid mapping: each field that is set reaches the
// error detail, none that is unset does, and a wrapped PlanError is still found.
func TestPlanErrorDetail(t *testing.T) {
	detail := func(t *testing.T, err error) map[string]any {
		t.Helper()
		var ae *apperr.Error
		if !errors.As(planError(err), &ae) || ae.Code != "plan_invalid" || ae.Exit != apperr.ExitFailed {
			t.Fatalf("planError(%v) = %v, want plan_invalid exit 1", err, planError(err))
		}
		return ae.Detail
	}
	t.Run("file line segment without flag", func(t *testing.T) {
		d := detail(t, &measure.PlanError{File: "p.toml", Line: 3, Segment: 2, Msg: "m"})
		want := map[string]any{"file": "p.toml", "line": 3, "segment": 2}
		if fmt.Sprint(d) != fmt.Sprint(want) {
			t.Errorf("detail = %v, want %v", d, want)
		}
	})
	t.Run("flag only", func(t *testing.T) {
		d := detail(t, &measure.PlanError{Flag: "sample-ms", Msg: "m"})
		if fmt.Sprint(d) != fmt.Sprint(map[string]any{"flag": "sample-ms"}) {
			t.Errorf("detail = %v, want only flag", d)
		}
	})
	t.Run("wrapped", func(t *testing.T) {
		detail(t, fmt.Errorf("segment 4: %w", &measure.PlanError{Msg: "m"}))
	})
}

// verdictNames returns the metric names of a verify result in their printed order.
func verdictNames(t *testing.T, r result) []string {
	t.Helper()
	var names []string
	for _, x := range r.object(t)["metrics"].([]any) {
		names = append(names, x.(map[string]any)["name"].(string))
	}
	return names
}

// TestFanAnalyzeQuantised is the tracer of the quantised path (D-12, D-13, D-17): simulate --duty-bits 11
// writes what an 11-bit ledc applies, and verify of that recording names its metrics on the plan grid, the
// same names it gives the exact recording. Seed 21 (D-30).
func TestFanAnalyzeQuantised(t *testing.T) {
	dir := t.TempDir()
	q := filepath.Join(dir, "q.ndjson")
	e := filepath.Join(dir, "e.ndjson")

	t.Run("simulate --duty-bits 11 writes k/2047 cmd duties", func(t *testing.T) {
		r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--plan", "holdout", "--duty-bits", "11", "--out", q)
		if r.exit != 0 {
			t.Fatalf("exit %d: %s %s", r.exit, r.stdout, r.stderr)
		}
		if got := r.object(t)["duty_bits"]; got != float64(11) {
			t.Errorf("duty_bits = %v, want 11", got)
		}
		var cmds, inexact int
		for _, l := range bytes.Split(bytes.TrimSuffix(readFile(t, q), []byte("\n")), []byte("\n")) {
			var m struct {
				K    string  `json:"k"`
				Duty float64 `json:"duty"`
			}
			if err := json.Unmarshal(l, &m); err != nil {
				t.Fatal(err)
			}
			if m.K != "cmd" {
				continue
			}
			cmds++
			if k := math.Round(m.Duty * 2047); m.Duty != k/2047 {
				inexact++
			}
		}
		if cmds != 97 || inexact != 0 {
			t.Errorf("%d cmd lines, %d whose duty is not k/2047; want 97 and 0", cmds, inexact)
		}
	})

	t.Run("verify names the same metrics as the exact recording", func(t *testing.T) {
		if r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--plan", "holdout", "--duty-bits", "0", "--out", e); r.exit != 0 {
			t.Fatalf("exit %d: %s", r.exit, r.stdout)
		}
		vq := run(t, "fan-analyze", "verify", arcticFan, q)
		ve := run(t, "fan-analyze", "verify", arcticFan, e)
		for _, v := range []result{vq, ve} {
			if v.exit != 0 && v.exit != 1 {
				t.Fatalf("verify exit %d: %s %s", v.exit, v.stdout, v.stderr)
			}
		}
		nq, ne := verdictNames(t, vq), verdictNames(t, ve)
		if len(ne) == 0 || !slices.Equal(nq, ne) {
			t.Errorf("quantised names %v\nexact names %v", nq, ne)
		}
		if !slices.Contains(nq, "start_latency") {
			t.Errorf("start_latency missing from %v", nq)
		}
	})

	t.Run("a duty-bits outside 0 and 8..16 is invalid_argument and writes nothing", func(t *testing.T) {
		for _, bits := range []string{"7", "17", "-1"} {
			out := filepath.Join(dir, "bits"+bits+".ndjson")
			r := run(t, "fan-analyze", "simulate", arcticFan, "--seed", tracerSeed, "--duty-bits="+bits, "--out", out)
			if r.exit != 1 || r.errCode(t) != "invalid_argument" {
				t.Errorf("--duty-bits %s: exit %d code %q: %s", bits, r.exit, r.errCode(t), r.stdout)
			}
			if _, ok := r.detail(t)["duty_bits"]; !ok {
				t.Errorf("--duty-bits %s: detail %v has no duty_bits", bits, r.detail(t))
			}
			if _, err := os.Stat(out); err == nil {
				t.Errorf("--duty-bits %s: a file was written", bits)
			}
		}
	})
}
