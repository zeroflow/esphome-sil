package measure

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

const ms100 = 100 * time.Millisecond

// total returns the plan's duration in seconds.
func total(p recording.Plan) float64 {
	var s float64
	for _, g := range p.Segments {
		s += g.DwellS
	}
	return s
}

func groups(p recording.Plan) map[string]int {
	out := map[string]int{}
	for _, g := range p.Segments {
		if g.Group != "" {
			out[g.Group]++
		}
	}
	return out
}

func sweepDuties(p recording.Plan) map[float64]bool {
	out := map[float64]bool{}
	for _, g := range p.Segments {
		if g.Role == recording.RoleSweepDown || g.Role == recording.RoleSweepUp {
			out[g.Duty] = true
		}
	}
	return out
}

func TestPlanBuiltins(t *testing.T) {
	d, h := DefaultPlan(), HoldoutPlan()
	for _, c := range []struct {
		p    recording.Plan
		name string
		segs int
		secs float64
	}{{d, "default", 102, 1205}, {h, "holdout", 97, 1135}} {
		if c.p.Name != c.name || len(c.p.Segments) != c.segs || total(c.p) != c.secs {
			t.Errorf("%s: %d segments, %g s; want %d, %g", c.p.Name, len(c.p.Segments), total(c.p), c.segs, c.secs)
		}
		g := groups(c.p)
		if len(g) != 3 || g["pass1"] != 2 || g["pass2"] != 2 || g["pass3"] != 2 {
			t.Errorf("%s: repeat groups %v, want pass1..pass3 with two segments each (D-32)", c.name, g)
		}
		if err := recording.ValidatePlan(c.p, 100); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	dd := sweepDuties(d)
	for duty := range sweepDuties(h) {
		if dd[duty] {
			t.Errorf("holdout sweep duty %g is also a default sweep duty", duty)
		}
	}
	// The unseen step mix is not the default's.
	var hs []float64
	for _, g := range h.Segments {
		if g.Role == recording.RoleStep {
			hs = append(hs, g.Duty)
		}
	}
	if len(hs) != 10 || hs[0] != 0.45 || hs[9] != 0.30 {
		t.Errorf("holdout step sequence = %v", hs)
	}
}

const planOK = `name = "t"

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

// Lines of planOK: 3, 8 and 14 are the [[segment]] headers; 15..17 the third segment's keys.

func writePlan(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plan.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPlanFile(t *testing.T) {
	t.Run("a valid file loads", func(t *testing.T) {
		p, err := LoadPlanFile(writePlan(t, planOK), ms100)
		if err != nil {
			t.Fatal(err)
		}
		if p.Name != "t" || len(p.Segments) != 3 || p.Segments[1] != (recording.Segment{Role: "top", Duty: 1, DwellS: 2, Group: "pass1"}) {
			t.Errorf("plan = %+v", p)
		}
	})
	edit := func(old, new string) string {
		if !strings.Contains(planOK, old) {
			t.Fatalf("planOK lacks %q", old)
		}
		return strings.Replace(planOK, old, new, 1)
	}
	cases := []struct {
		name    string
		content string
		line    int
		col     int // 0 when not asserted
		segment int
		want    string
	}{
		{"unknown key", edit("duty = 1.0\n", "duty = 1.0\nbogus = 1\n"), 11, 1, 0, "bogus"},
		{"unknown top-level key", "extra = 1\n" + planOK, 1, 1, 0, "extra"},
		{"duty above 1", edit("duty = 0.0\ndwell_s = 1.5", "duty = 1.5\ndwell_s = 1.5"), 14, 0, 3, "duty"},
		{"nan dwell_s", edit("dwell_s = 1.5", "dwell_s = nan"), 14, 0, 3, "dwell_s"},
		{"inf dwell_s", edit("dwell_s = 1.5", "dwell_s = inf"), 14, 0, 3, "dwell_s"},
		{"dwell_s 0.015 is not a tick multiple", edit("dwell_s = 1.5", "dwell_s = 0.015"), 14, 0, 3, "multiple of 10 ms"},
		{"dwell_s 0.09 is shorter than the period", edit("dwell_s = 1.5", "dwell_s = 0.09"), 14, 0, 3, "shorter than the sample period"},
		{"dwell_s above 600", edit("dwell_s = 1.5", "dwell_s = 600.5"), 14, 0, 3, "600"},
		{"dwell_s zero", edit("dwell_s = 1.5", "dwell_s = 0.0"), 14, 0, 3, "dwell_s"},
		{"unknown role", edit(`role = "top"`, `role = "nap"`), 8, 0, 2, "role"},
		{"missing role", edit("role = \"top\"\n", ""), 8, 0, 2, `"role"`},
		{"missing duty", edit("duty = 1.0\n", ""), 8, 0, 2, `"duty"`},
		{"missing dwell_s", edit("dwell_s = 1.5\n", ""), 14, 0, 3, `"dwell_s"`},
		{"bad group", edit(`group = "pass1"`, `group = "Pass 1"`), 8, 0, 2, "group"},
		{"duty is a string", edit("duty = 1.0", `duty = "x"`), 10, 8, 0, "TOML string"},
		{"missing name", strings.Replace(planOK, "name = \"t\"\n", "", 1), 1, 0, 0, `"name"`},
		{"no segments", "name = \"t\"\n", 0, 0, 0, "no segments"},
		{"not TOML", "name = \n", 1, 0, 0, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := writePlan(t, c.content)
			_, err := LoadPlanFile(path, ms100)
			var pe *PlanError
			if !errors.As(err, &pe) {
				t.Fatalf("err = %v, want a *PlanError", err)
			}
			if pe.File != path || pe.Line != c.line || pe.Segment != c.segment || !strings.Contains(pe.Msg, c.want) {
				t.Errorf("PlanError = %+v, want file %s line %d segment %d msg containing %q", pe, path, c.line, c.segment, c.want)
			}
			if c.col > 0 && pe.Col != c.col {
				t.Errorf("col = %d, want %d", pe.Col, c.col)
			}
			if c.line > 0 && !strings.HasPrefix(pe.Error(), path+":") {
				t.Errorf("Error() = %q, want the file:line prefix", pe.Error())
			}
		})
	}

	t.Run("0.02 s loads where 0.015 s is refused", func(t *testing.T) {
		if _, err := LoadPlanFile(writePlan(t, edit("dwell_s = 1.5", "dwell_s = 0.02")), 10*time.Millisecond); err != nil {
			t.Errorf("0.02 s at 10 ms: %v", err)
		}
		if _, err := LoadPlanFile(writePlan(t, edit("dwell_s = 1.5", "dwell_s = 0.015")), 10*time.Millisecond); err == nil {
			t.Error("0.015 s is accepted")
		}
	})
	t.Run("the file is judged against the period", func(t *testing.T) {
		if _, err := LoadPlanFile(writePlan(t, planOK), 2*time.Second); err == nil {
			t.Error("a 1 s dwell is accepted at a 2 s period")
		}
	})
	t.Run("size cap and file kind", func(t *testing.T) {
		pad := strings.Repeat("# pad\n", (64<<10)/6+1)
		var pe *PlanError
		if _, err := LoadPlanFile(writePlan(t, planOK+pad), ms100); !errors.As(err, &pe) || !strings.Contains(pe.Msg, "64 KiB") {
			t.Errorf("oversize file: %v", err)
		}
		if _, err := LoadPlanFile(t.TempDir(), ms100); !errors.As(err, &pe) || !strings.Contains(pe.Msg, "regular file") {
			t.Errorf("directory: %v", err)
		}
		missing := filepath.Join(t.TempDir(), "none.toml")
		if _, err := LoadPlanFile(missing, ms100); !errors.As(err, &pe) || pe.File != missing {
			t.Errorf("missing file: %v", err)
		}
	})
}

func TestPlanResolve(t *testing.T) {
	for _, c := range []struct {
		arg, name string
		segs      int
	}{{"", "default", 102}, {"default", "default", 102}, {"holdout", "holdout", 97}} {
		p, err := ResolvePlan(c.arg, ms100)
		if err != nil || p.Name != c.name || len(p.Segments) != c.segs {
			t.Errorf("ResolvePlan(%q) = %s, %d segments, %v", c.arg, p.Name, len(p.Segments), err)
		}
	}
	path := writePlan(t, planOK)
	if p, err := ResolvePlan(path, ms100); err != nil || p.Name != "t" {
		t.Errorf("ResolvePlan(file) = %v, %v", p.Name, err)
	}
	var pe *PlanError
	if _, err := ResolvePlan("nope", ms100); !errors.As(err, &pe) || !strings.Contains(pe.Msg, `unknown plan "nope" (built in: default, holdout; or a path to a plan .toml)`) {
		t.Errorf("unknown name: %v", err)
	}
	if _, err := ResolvePlan("missing.toml", ms100); !errors.As(err, &pe) || pe.File != "missing.toml" {
		t.Errorf("missing .toml: %v", err)
	}
	if _, err := ResolvePlan("./nope", ms100); !errors.As(err, &pe) || pe.File == "" {
		t.Errorf("a path separator means a file: %v", err)
	}
	for _, ms := range []int{9, 11, 15, 9990 + 20} {
		if _, err := ResolvePlan("default", time.Duration(ms)*time.Millisecond); !errors.As(err, &pe) || pe.Flag != "sample-ms" {
			t.Errorf("default at %d ms: %v, want Flag sample-ms", ms, err)
		}
	}
	if _, err := ResolvePlan("default", 10500*time.Microsecond); !errors.As(err, &pe) || pe.Flag != "sample-ms" {
		t.Errorf("a period that is not whole ms: %v", err)
	}
	for _, name := range []string{"default", "holdout"} {
		if _, err := ResolvePlan(name, 10*time.Second); !errors.As(err, &pe) || pe.Segment != 2 || pe.Flag != "" {
			t.Errorf("%s at 10 s: %+v, want segment 2 (the first 6 s dwell is shorter than the period)", name, pe)
		}
	}
	for _, name := range []string{"default", "holdout"} {
		for _, ms := range []int{10, 20, 50, 100, 200, 5000} {
			if _, err := ResolvePlan(name, time.Duration(ms)*time.Millisecond); err != nil {
				t.Errorf("%s at %d ms: %v", name, ms, err)
			}
		}
	}
}

func TestPlanIsPlanFile(t *testing.T) {
	for arg, want := range map[string]bool{
		"": false, "default": false, "holdout": false, "plan.toml": true, "dir/plan": true, "./p": true, "nope": false,
	} {
		if got := IsPlanFile(arg); got != want {
			t.Errorf("IsPlanFile(%q) = %v, want %v", arg, got, want)
		}
	}
	// ResolvePlan decides by the same predicate: a name that is not a file is not loaded as one.
	if _, err := ResolvePlan("nope", ms100); err == nil || !strings.Contains(err.Error(), "unknown plan") {
		t.Errorf("ResolvePlan(nope) = %v", err)
	}
}

func TestPlanMinDwell(t *testing.T) {
	for _, c := range []struct {
		ms, batch int
		want      time.Duration
	}{{100, 5, 1500 * time.Millisecond}, {100, 10, 2 * time.Second}, {200, 10, 3 * time.Second}, {10, 1, 1010 * time.Millisecond}} {
		if got := MinDwell(c.ms, c.batch); got != c.want {
			t.Errorf("MinDwell(%d, %d) = %s, want %s", c.ms, c.batch, got, c.want)
		}
	}
}

func lookaheadPlan(dwells ...float64) recording.Plan {
	p := recording.Plan{Name: "look"}
	for _, d := range dwells {
		p.Segments = append(p.Segments, recording.Segment{Role: recording.RoleStep, Duty: 0.5, DwellS: d})
	}
	return p
}

func TestPlanLookahead(t *testing.T) {
	t.Run("the first and the last segment are exempt, the bound is inclusive", func(t *testing.T) {
		for _, p := range []recording.Plan{
			lookaheadPlan(0.5, 1.5, 0.5), lookaheadPlan(0.5, 6, 0.5), lookaheadPlan(0.5), lookaheadPlan(0.5, 0.5),
			lookaheadPlan(1, 1.5, 1.5, 1),
		} {
			if err := CheckLookahead(p, 100, 5); err != nil {
				t.Errorf("%v: %v", p.Segments, err)
			}
		}
	})
	t.Run("the first middle segment below the bound is refused with its 1-based number", func(t *testing.T) {
		err := CheckLookahead(lookaheadPlan(1, 1.45, 1), 100, 5)
		var pe *PlanError
		if !errors.As(err, &pe) || pe.Segment != 2 {
			t.Fatalf("got %v, want a PlanError for segment 2", err)
		}
		for _, want := range []string{"1.45 s", "1.5 s", "--sample-ms 100", "--batch 5"} {
			if !strings.Contains(pe.Msg, want) {
				t.Errorf("message %q lacks %q", pe.Msg, want)
			}
		}
		err = CheckLookahead(lookaheadPlan(1, 2, 1.49, 1.2, 1), 100, 5)
		if !errors.As(err, &pe) || pe.Segment != 3 {
			t.Fatalf("got %v, want the first short segment, 3", err)
		}
	})
	t.Run("the bound follows the batch", func(t *testing.T) {
		err := CheckLookahead(lookaheadPlan(1, 1.5, 1), 100, 10)
		var pe *PlanError
		if !errors.As(err, &pe) || !strings.Contains(pe.Msg, "2 s") {
			t.Fatalf("got %v, want a refusal naming the 2 s minimum", err)
		}
	})
	t.Run("the built-in plans pass at the largest configuration the core accepts", func(t *testing.T) {
		for _, p := range []recording.Plan{DefaultPlan(), HoldoutPlan()} {
			if err := CheckLookahead(p, 200, 10); err != nil {
				t.Errorf("%s: %v", p.Name, err)
			}
		}
	})
}
