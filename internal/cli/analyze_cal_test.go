package cli

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// The Phase 8 campaign of the ARCTIC P12 Pro PST LN (08-01): the inputs, the three recordings of plan
// cal-default and the fit of r1. r1 is the fit input (PD-06); r2 and r3 are the repeatability pass (PD-05).
const (
	calDir      = "../../analyze/calibration/arctic-p12-pro-pst-ln"
	calBase     = calDir + "/base.toml"
	calPlan     = calDir + "/plan-default.toml"
	calFitR1    = calDir + "/fit-r1.toml"
	calRecR1    = realDir + "/arctic-p12-pro-cal-default-r1.ndjson"
	calRecR2    = realDir + "/arctic-p12-pro-cal-default-r2.ndjson"
	calRecR3    = realDir + "/arctic-p12-pro-cal-default-r3.ndjson"
	calDutyStep = 1.0 / 2047 // the 11-bit ledc duty the board applies
)

// TestCalibrationRecordings pins the three campaign recordings: each is a recording of plan cal-default as
// plan-default.toml defines it, every applied duty is within one 11-bit step of the plan duty, and the repeat
// block has three passes, so verify takes its repeatability from the repeat block.
func TestCalibrationRecordings(t *testing.T) {
	plan, err := measure.LoadPlanFile(calPlan, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("plan-default.toml: %v", err)
	}
	for _, c := range []struct{ name, path string }{{"r1", calRecR1}, {"r2", calRecR2}, {"r3", calRecR3}} {
		t.Run(c.name, func(t *testing.T) {
			rec, err := recording.ReadFile(c.path)
			if err != nil {
				t.Fatalf("recording %s: %v", c.name, err)
			}
			if rec.Header.Plan.Name != "cal-default" {
				t.Errorf("plan name = %q, want cal-default", rec.Header.Plan.Name)
			}
			segs := rec.Header.Plan.Segments
			if len(segs) != len(plan.Segments) {
				t.Fatalf("%d segments, plan-default.toml has %d", len(segs), len(plan.Segments))
			}
			for i, s := range segs {
				if s != plan.Segments[i] {
					t.Errorf("segment %d = %+v, plan-default.toml has %+v", i+1, s, plan.Segments[i])
				}
			}
			for _, cmd := range rec.Cmds {
				if cmd.Seg < 0 || cmd.Seg >= len(plan.Segments) {
					t.Fatalf("cmd of segment %d outside the plan", cmd.Seg)
				}
				if d := math.Abs(cmd.Duty - plan.Segments[cmd.Seg].Duty); d > calDutyStep+1e-9 {
					t.Errorf("segment %d applied duty %v differs from the plan duty %v by %v", cmd.Seg+1, cmd.Duty,
						plan.Segments[cmd.Seg].Duty, d)
				}
			}
			groups := map[string]bool{}
			for _, s := range segs {
				if s.Role == recording.RoleRepeat {
					groups[s.Group] = true
				}
			}
			if len(groups) != 3 {
				t.Errorf("the repeat block has %d passes, want 3", len(groups))
			}

			v := run(t, "fan-analyze", "verify", calFitR1, c.path)
			if v.exit != 0 && v.exit != 1 {
				t.Fatalf("verify: exit %d: %.300s %.300s", v.exit, v.stdout, v.stderr)
			}
			rep, _ := v.object(t)["repeatability"].(map[string]any)
			if rep["source"] != "repeat_block" {
				t.Errorf("repeatability source = %v, want repeat_block", rep["source"])
			}
			if rep["pairs"] != float64(3) {
				t.Errorf("repeatability pairs = %v, want 3", rep["pairs"])
			}
		})
	}
}

// TestCalibrationFitR1 pins PD-06 and the PD-02 kind chain as the maintainer amended it on 2026-12-07 (08-FINDINGS.md,
// decision register): fitting the committed r1 with the committed base gives the committed fit-r1.toml. The base
// declares stop.duty and start.duty `unobservable` (stand-ins from the ramp bracket). The fit keeps its own kind: on
// r1 it pins stop.duty (`measured`, 0.08) and finds start.duty one-sided (`unobservable`, the base's 0.085). Neither
// is `assumed`, and the fit never copies the base's kind for them.
func TestCalibrationFitR1(t *testing.T) {
	again := filepath.Join(t.TempDir(), "fit.toml")
	r := run(t, "fan-analyze", "fit", calRecR1, "--base", calBase, "--out", again)
	if r.exit != 0 {
		t.Fatalf("fit: exit %d: %.300s %.300s", r.exit, r.stdout, r.stderr)
	}
	got, gotBytes, err := fanlib.LoadFile(again)
	if err != nil {
		t.Fatalf("the re-fit does not load: %v", err)
	}
	want, wantBytes, err := fanlib.LoadFile(calFitR1)
	if err != nil {
		t.Fatalf("fit-r1.toml does not load: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the re-fit of r1 differs from fit-r1.toml:\n got %+v\nwant %+v", got, want)
	}
	if !reflect.DeepEqual(got.Provenance, want.Provenance) {
		t.Errorf("the re-fit's provenance differs from fit-r1.toml:\n got %+v\nwant %+v", got.Provenance, want.Provenance)
	}
	// the fit is deterministic to the byte on the same recording and base (checked once on 2026-12-07).
	if !bytes.Equal(gotBytes, wantBytes) {
		t.Errorf("the re-fit of r1 is not byte-identical to fit-r1.toml")
	}

	base, _, err := fanlib.LoadFile(calBase)
	if err != nil {
		t.Fatalf("base.toml does not load: %v", err)
	}
	for _, path := range []string{"stop.duty", "start.duty"} {
		if k := provKind(base, path); k != model.KindUnobservable {
			t.Errorf("base.toml: %s has kind %q, want %q (PD-02)", path, k, model.KindUnobservable)
		}
	}
	// PD-02 as amended: the fit's own kind is kept, stop.duty `measured`, start.duty `unobservable`.
	wantKind := map[string]string{"stop.duty": model.KindMeasured, "start.duty": model.KindUnobservable}
	for name, p := range map[string]model.Params{"the re-fit": got, "fit-r1.toml": want} {
		for path, kind := range wantKind {
			if k := provKind(p, path); k != kind {
				t.Errorf("%s: %s has kind %q, want %q (PD-02 as amended 2026-12-07)", name, path, k, kind)
			}
		}
	}
	if want.Measured == nil {
		t.Fatal("fit-r1.toml has no [measured] table")
	}
	data, err := os.ReadFile(calRecR1)
	if err != nil {
		t.Fatal(err)
	}
	if want.Measured.RecordingSHA256 != sha(data) {
		t.Errorf("fit-r1.toml names recording %s, the committed r1 is %s", want.Measured.RecordingSHA256, sha(data))
	}
}

// provKind returns the provenance kind of path in p, or "" when there is no entry.
func provKind(p model.Params, path string) string {
	for _, e := range p.Provenance {
		if e.Path == path {
			return e.Kind
		}
	}
	return ""
}
