package measure

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// The parts of plan cal-rich (p12-pro-model, design.md decision 1): 1 rest, the 61-segment threshold ramp
// (29 ramp_up, 31 ramp_down, a rest), 59 + 59 staircase levels, 41 jumps, the random part, 7 repeat-block
// segments.
const (
	richRamp   = 61
	richStair  = 59
	richJumps  = 41
	richRepeat = 7
)

var regenRE = regexp.MustCompile(`(?m)^# Regenerate: go run gen-plan-rich\.go -seed (\d+) -commit ([0-9a-f]+)$`)

// TestCalibrationRichPlans pins the spec fan-calibration "Rich calibration plan" scenarios on plan-rich-c1.toml
// and plan-rich-c2.toml: the structure in order (rest, the threshold ramp of cal-default, 59 sweep_up levels then 59 sweep_down levels of at least
// 20 s on the 1 %/2 % grid, the jump set, the random part, the repeat block), the limits (7200 s, 2000
// segments, the bench lookahead at 50 ms x 5), identical non-random parts and differing random parts, and that
// re-running the generator with the seed and commit of the header gives the same bytes.
func TestCalibrationRichPlans(t *testing.T) {
	plans := map[string]recording.Plan{}
	for _, f := range []string{"plan-rich-c1.toml", "plan-rich-c2.toml"} {
		p, err := LoadPlanFile(filepath.Join(calDir, f), 50*time.Millisecond)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		plans[f] = p
		segs := p.Segments
		if p.Name != "cal-rich" {
			t.Errorf("%s: name %q, want cal-rich", f, p.Name)
		}
		if err := recording.ValidatePlan(p, 50); err != nil {
			t.Errorf("%s: %v", f, err)
		}
		if err := CheckLookahead(p, 50, 5); err != nil {
			t.Errorf("%s: %v", f, err)
		}
		total := 0.0
		for _, s := range segs {
			total += s.DwellS
		}
		if total > 7200 || len(segs) > 2000 {
			t.Errorf("%s: %g s, %d segments; want at most 7200 s and 2000", f, total, len(segs))
		}
		if segs[0].Role != recording.RoleRest || segs[0].Duty != 0 {
			t.Errorf("%s: first segment %+v, want a rest at 0", f, segs[0])
		}
		var levels []float64
		for p := 2; p <= 20; p++ {
			levels = append(levels, float64(p)/100)
		}
		for p := 22; p <= 100; p += 2 {
			levels = append(levels, float64(p)/100)
		}
		ramp := segs[1 : 1+richRamp]
		for i, s := range ramp {
			var want recording.Segment
			switch {
			case i < 29:
				want = recording.Segment{Role: recording.RoleRampUp, Duty: float64(i+2) / 100, DwellS: 6}
			case i < 60:
				want = recording.Segment{Role: recording.RoleRampDown, Duty: float64(30-(i-29)) / 100, DwellS: 6}
			default:
				want = recording.Segment{Role: recording.RoleRest, Duty: 0, DwellS: 20}
			}
			if s != want {
				t.Errorf("%s: ramp segment %d = %+v, want %+v", f, i+1, s, want)
			}
		}
		st := 1 + richRamp
		for i := 0; i < richStair; i++ {
			up, down := segs[st+i], segs[st+richStair+i]
			if up.Role != recording.RoleSweepUp || up.Duty != levels[i] || up.DwellS < 20 {
				t.Errorf("%s: staircase up %d = %+v, want sweep_up %g >= 20 s", f, i+1, up, levels[i])
			}
			if want := levels[richStair-1-i]; down.Role != recording.RoleSweepDown || down.Duty != want || down.DwellS < 20 {
				t.Errorf("%s: staircase down %d = %+v, want sweep_down %g >= 20 s", f, i+1, down, want)
			}
		}
		jumps := segs[st+2*richStair : st+2*richStair+richJumps]
		for _, s := range jumps {
			if !slices.Contains([]string{recording.RoleStep, recording.RoleStart, recording.RoleStop, recording.RoleRest}, s.Role) || s.DwellS != 30 {
				t.Errorf("%s: jump segment %+v, want step, start, stop or rest of 30 s", f, s)
			}
		}
		rnd := segs[st+2*richStair+richJumps : len(segs)-richRepeat]
		rndS := 0.0
		for _, s := range rnd {
			rndS += s.DwellS
			if s.Role != recording.RoleStep || s.DwellS < 2 || s.DwellS > 30 {
				t.Errorf("%s: random segment %+v, want a step of 2..30 s", f, s)
			}
		}
		if rndS < 1800 || rndS > 1830 {
			t.Errorf("%s: random part lasts %g s, want about 1800", f, rndS)
		}
		tail := segs[len(segs)-richRepeat:]
		groups := map[string]int{}
		for _, s := range tail[1:] {
			if s.Role == recording.RoleRepeat {
				groups[s.Group]++
			}
		}
		if tail[0].Role != recording.RoleLead || len(groups) != 3 || groups["pass1"] != 2 || groups["pass2"] != 2 || groups["pass3"] != 2 {
			t.Errorf("%s: repeat block %+v, want a lead and three passes of two", f, tail)
		}
	}

	c1, c2 := plans["plan-rich-c1.toml"].Segments, plans["plan-rich-c2.toml"].Segments
	fixed := 1 + richRamp + 2*richStair + richJumps
	if !reflect.DeepEqual(c1[:fixed], c2[:fixed]) || !reflect.DeepEqual(c1[len(c1)-richRepeat:], c2[len(c2)-richRepeat:]) {
		t.Error("the staircase, jump or repeat parts of c1 and c2 differ")
	}
	if reflect.DeepEqual(c1[fixed:len(c1)-richRepeat], c2[fixed:len(c2)-richRepeat]) {
		t.Error("the random parts of c1 and c2 are identical")
	}

	if testing.Short() {
		return
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go tool to re-run the generator")
	}
	for _, f := range []string{"plan-rich-c1.toml", "plan-rich-c2.toml"} {
		want, err := os.ReadFile(filepath.Join(calDir, f))
		if err != nil {
			t.Fatal(err)
		}
		m := regenRE.FindSubmatch(want)
		if m == nil {
			t.Fatalf("%s: no regenerate line in the header", f)
		}
		cmd := exec.Command(goBin, "run", "gen-plan-rich.go", "-seed", string(m[1]), "-commit", string(m[2]))
		cmd.Dir = calDir
		got, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: re-running the generator: %v", f, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: the generator with seed %s writes different bytes", f, m[1])
		}
	}
}
