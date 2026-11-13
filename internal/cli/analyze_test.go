package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/apperr"
)

const (
	arcticFan   = "../../fans/arctic-p12-pwm-pst.toml"
	idealFanV1  = "../../testdata/fans-v0.1.0/arctic-p12-pwm-pst.toml"
	tracerSeed  = "21"
	otherSeed   = "22"
	tracerLines = 12153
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
			"out": a, "plan": "default", "segments": float64(102), "samples": float64(12050),
			"duration_s": float64(1205), "seed": float64(21), "sample_ms": float64(100), "port": float64(1),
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
		if kinds["hdr"] != 1 || kinds["cmd"] != 102 || kinds["s"] != 12050 {
			t.Errorf("line kinds = %v, want 1 hdr, 102 cmd, 12050 s", kinds)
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
		if withR != 1205 {
			t.Errorf("%d sample lines carry r, want 1205 (every whole second from the first gate on)", withR)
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

	t.Run("fan-analyze --help prints to stderr only", func(t *testing.T) {
		var so, se bytes.Buffer
		if exit := Execute([]string{"fan-analyze", "--help"}, &so, &se); exit != 0 {
			t.Fatalf("exit %d", exit)
		}
		if so.Len() != 0 {
			t.Errorf("stdout %q, want empty", so.String())
		}
		if !strings.Contains(se.String(), "simulate") {
			t.Errorf("stderr %q does not list simulate", se.String())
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
