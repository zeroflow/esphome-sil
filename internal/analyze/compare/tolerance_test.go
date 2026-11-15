package compare

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
)

// toleranceText renders a complete tolerance file of the built-in values.
func toleranceText(provisional bool) string {
	d := DefaultTolerance
	return fmt.Sprintf(`schema = 1
provisional = %t

[steady]
floor_rpm = %g
floor_rel = %g
k = %g
threshold_margin = %g
near_floor_rpm = %g
near_floor_rel = %g
near_k = %g

[steady_bias]
floor_rel = %g
k = %g

[t90]
floor_s = %g
floor_rel = %g
k = %g
min_step_rpm = %g

[start_latency]
floor_s = %g
k = %g

[duty]
floor = %g
k = %g

[duty_rms]
floor_rpm = %g
k = %g

[rms]
floor_rpm = %g
k = %g
`, provisional,
		d.Steady.FloorRPM, d.Steady.FloorRel, d.Steady.K, d.Steady.ThresholdMargin, d.Steady.NearFloorRPM, d.Steady.NearFloorRel, d.Steady.NearK,
		d.SteadyBias.FloorRel, d.SteadyBias.K,
		d.T90.FloorS, d.T90.FloorRel, d.T90.K, d.T90.MinStepRPM,
		d.StartLatency.FloorS, d.StartLatency.K,
		d.Duty.Floor, d.Duty.K,
		d.DutyRMS.FloorRPM, d.DutyRMS.K,
		d.RMS.FloorRPM, d.RMS.K)
}

func writeTol(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tol.toml")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadTolerance(t *testing.T) {
	text := toleranceText(false)
	path := writeTol(t, text)
	tol, err := LoadTolerance(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(text))
	if tol.Source != path || tol.SHA256 != hex.EncodeToString(sum[:]) || tol.Provisional {
		t.Errorf("source %q sha256 %q provisional %v", tol.Source, tol.SHA256, tol.Provisional)
	}
	want := DefaultTolerance
	want.Source, want.SHA256, want.Provisional = path, tol.SHA256, false
	if tol != want {
		t.Errorf("values differ from the built-in ones the file was rendered from:\n got %+v\nwant %+v", tol, want)
	}
	if tol, err := LoadTolerance(writeTol(t, toleranceText(true))); err != nil || !tol.Provisional {
		t.Errorf("provisional = true: %+v, %v", tol, err)
	}
	// the rendered file writes whole numbers as integers (floor_rpm = 60): integers are numbers too
	if !strings.Contains(text, "floor_rpm = 60\n") {
		t.Error("the rendered file has no integer value")
	}

	bad := func(label, text, want string) *ToleranceError {
		t.Helper()
		_, err := LoadTolerance(writeTol(t, text))
		var te *ToleranceError
		if !errors.As(err, &te) {
			t.Errorf("%s: err = %v, want a *ToleranceError", label, err)
			return nil
		}
		if !strings.Contains(te.Error(), want) {
			t.Errorf("%s: %q does not mention %q", label, te.Error(), want)
		}
		return te
	}

	// an unknown key carries its line and column
	if te := bad("unknown key", strings.Replace(text, "[rms]\n", "[rms]\nbogus = 1\n", 1), "bogus"); te != nil && (te.Line == 0 || te.Col == 0) {
		t.Errorf("unknown key: line %d col %d, want both set", te.Line, te.Col)
	}
	bad("unknown table", text+"\n[extra]\nx = 1\n", "extra")
	// every key is required: drop each one in turn and see it named
	for _, key := range []string{"steady.floor_rpm", "steady.threshold_margin", "steady.near_floor_rpm", "steady.near_floor_rel",
		"steady.near_k", "steady_bias.k", "t90.min_step_rpm", "start_latency.floor_s", "duty.floor", "duty.k", "duty_rms.k", "rms.k"} {
		table, k, _ := strings.Cut(key, ".")
		bad("missing "+key, dropKey(t, text, table, k), "missing required key "+key)
	}
	bad("missing schema", strings.Replace(text, "schema = 1\n", "", 1), "missing required key schema")
	bad("missing provisional", strings.Replace(text, "provisional = false\n", "", 1), "missing required key provisional")
	bad("missing table", text[:strings.Index(text, "[rms]")], "rms.floor_rpm")
	// start_latency has no repeatability, so its limit is floor_s alone: any k but 0 is refused (WR-03)
	// Every row asserts the start_latency-specific refusal, not only the key's name: the generic range message
	// ("start_latency.k = 101 is outside 0 to 100") names the key too, so a row that asked for the name alone
	// passed without the case in LoadTolerance (G-IN-02).
	for _, k := range []string{"0.001", "3", "100", "101", "-1"} {
		te := bad("start_latency.k = "+k, strings.Replace(text, "[start_latency]\nfloor_s = 0.5\nk = 0\n", "[start_latency]\nfloor_s = 0.5\nk = "+k+"\n", 1), "start_latency.k = "+k+" is not allowed")
		if te != nil && !strings.Contains(te.Error(), "floor_s") {
			t.Errorf("start_latency.k = %s: %q does not point at floor_s", k, te.Error())
		}
	}
	bad("missing start_latency.k", dropKey(t, text, "start_latency", "k"), "missing required key start_latency.k")
	bad("schema 2", strings.Replace(text, "schema = 1", "schema = 2", 1), "schema 2")
	bad("nan", strings.Replace(text, "floor_rpm = 60\n", "floor_rpm = nan\n", 1), "steady.floor_rpm")
	bad("negative floor", strings.Replace(text, "floor_rpm = 60\n", "floor_rpm = -1\n", 1), "steady.floor_rpm")
	bad("k above 100", strings.Replace(text, "near_k = 3\n", "near_k = 101\n", 1), "steady.near_k")
	bad("margin above 0.5", strings.Replace(text, "threshold_margin = 0.03", "threshold_margin = 0.6", 1), "threshold_margin")
	bad("rel floor above 1", strings.Replace(text, "near_floor_rel = 0.1", "near_floor_rel = 1.5", 1), "near_floor_rel")
	bad("wrong type", strings.Replace(text, "provisional = false", `provisional = "no"`, 1), "tol.toml:2:")
	bad("not toml", "schema = = 1", "tol.toml")
	bad("too large", text+"\n#"+strings.Repeat("x", 64<<10), "64 KiB")

	if _, err := LoadTolerance(filepath.Join(t.TempDir(), "absent.toml")); err == nil {
		t.Error("a missing file loads")
	} else if te := (*ToleranceError)(nil); errors.As(err, &te) {
		t.Errorf("a missing file is a *ToleranceError: %v", err)
	}
	if _, err := LoadTolerance(t.TempDir()); err == nil {
		t.Error("a directory loads")
	}
}

// dropKey removes the line `key = ...` of [table] from text.
func dropKey(t *testing.T, text, table, key string) string {
	t.Helper()
	lines := strings.Split(text, "\n")
	in := false
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "["):
			in = l == "["+table+"]"
		case in && strings.HasPrefix(l, key+" ="):
			return strings.Join(append(lines[:i:i], lines[i+1:]...), "\n")
		}
	}
	t.Fatalf("no key %s.%s in the file", table, key)
	return ""
}

// TestStartLatencyFloorOnly: start_latency is judged against floor_s alone. The repeat block holds no start
// from rest, so there is no repeatability of the latency to pool; quoting the t90 class there states a limit
// as k x the noise of another quantity (WR-03).
func TestStartLatencyFloorOnly(t *testing.T) {
	arctic := loadFan(t, arcticFile)
	rec := simulate(t, arctic, measure.HoldoutPlan(), testSeed)

	check := func(label string, tol Tolerance) {
		t.Helper()
		v, err := Verify(rec, arctic, "fan-sha", tol)
		if err != nil {
			t.Fatal(err)
		}
		if v.Repeatability.T90 <= 0 {
			t.Fatalf("%s: t90 repeatability = %g, want above 0 (else the test cannot tell the two quantities apart)", label, v.Repeatability.T90)
		}
		m, ok := find(v, "start_latency")
		if !ok {
			t.Fatalf("%s: no start_latency metric", label)
		}
		if m.Repeatability != 0 || m.K != 0 {
			t.Errorf("%s: repeatability %g k %g, want 0 and 0", label, m.Repeatability, m.K)
		}
		if m.Limit != DefaultTolerance.StartLatency.FloorS {
			t.Errorf("%s: limit %g, want floor_s %g exactly", label, m.Limit, DefaultTolerance.StartLatency.FloorS)
		}
	}
	check("default tolerance", DefaultTolerance)

	k3 := DefaultTolerance
	k3.StartLatency.K = 3
	check("in-code k = 3", k3)
}
