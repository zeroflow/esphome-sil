package measure

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const (
	arcticPath   = "../../../testdata/fans-synthetic/arctic-p12-pwm-pst.toml"
	idealV1Path  = "../../../testdata/fans-v0.1.0/arctic-p12-pwm-pst.toml"
	fixtureSeed  = 21
	otherFixSeed = 22
)

func loadFan(t testing.TB, path string) model.Params {
	t.Helper()
	p, _, err := fanlib.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// scriptBoard is a Board that is not a FakeBoard: it answers canned values and logs every call, so the
// runner can be tested without any concrete board.
type scriptBoard struct {
	calls  []string
	now    time.Duration
	seq    int64
	period time.Duration
	segErr error
}

// Segment answers like a device that applies 0.999 for a duty of 1, to prove Run writes the duty the
// board reports and not the plan's.
func (b *scriptBoard) Segment(_ context.Context, seg SegmentSpec, next *SegmentSpec) (Effect, []recording.Sample, error) {
	after := "last"
	if next != nil {
		after = fmt.Sprintf("next %d", next.Index)
	}
	b.calls = append(b.calls, fmt.Sprintf("seg %d %g %s %s", seg.Index, seg.Duty, seg.Dwell, after))
	if b.segErr != nil {
		return Effect{}, nil, b.segErr
	}
	applied := seg.Duty
	if applied == 1 {
		applied = 0.999
	}
	eff := Effect{T: b.now, Applied: applied}
	b.now += seg.Dwell
	b.seq++
	return eff, []recording.Sample{{Seq: b.seq, T: b.now.Microseconds(), N: b.seq * 10}}, nil
}

func (b *scriptBoard) Info() BoardInfo {
	b.calls = append(b.calls, "info")
	return BoardInfo{Board: "script", Port: 2, SamplePeriod: b.period, Date: "2026-01-01", ESPHome: "x"}
}

func TestRunUsesOnlyTheBoardInterface(t *testing.T) {
	plan := recording.Plan{Name: "p", Segments: []recording.Segment{
		{Role: recording.RoleRest, Duty: 0, DwellS: 0.1},
		{Role: recording.RoleTop, Duty: 1, DwellS: 0.2},
	}}
	t.Run("a scripted board gives exactly the expected lines", func(t *testing.T) {
		b := &scriptBoard{period: ms100}
		var out bytes.Buffer
		sum, err := Run(context.Background(), b, plan, "t", &out)
		if err != nil {
			t.Fatal(err)
		}
		want := `{"k":"hdr","rec_schema":1,"tool":"t","board":"script","port":2,"sample_ms":100,"date":"2026-01-01","esphome":"x","plan":{"name":"p","segments":[{"role":"rest","duty":0,"dwell_s":0.1},{"role":"top","duty":1,"dwell_s":0.2}]}}
{"k":"cmd","seg":0,"t_us":0,"duty":0}
{"k":"s","seq":1,"t_us":100000,"n":10}
{"k":"cmd","seg":1,"t_us":100000,"duty":0.999}
{"k":"s","seq":2,"t_us":300000,"n":20}
`
		if out.String() != want {
			t.Errorf("output:\n%s\nwant:\n%s", out.String(), want)
		}
		if sum.Segments != 2 || sum.Samples != 2 || sum.Duration != 300*time.Millisecond {
			t.Errorf("summary = %+v", sum)
		}
		if got := strings.Join(b.calls, ","); got != "info,seg 0 0 100ms next 1,seg 1 1 200ms last" {
			t.Errorf("calls = %s", got)
		}
		if _, err := recording.Read(&out, "f"); err != nil {
			t.Errorf("the output does not read back: %v", err)
		}
	})
	t.Run("an invalid plan makes no Board call and writes nothing", func(t *testing.T) {
		bad := plan
		bad.Segments = append([]recording.Segment(nil), plan.Segments...)
		bad.Segments[1].DwellS = 0.015
		b := &scriptBoard{period: ms100}
		var out bytes.Buffer
		_, err := Run(context.Background(), b, bad, "t", &out)
		var pe *PlanError
		if !errors.As(err, &pe) || pe.Segment != 2 {
			t.Fatalf("err = %v, want a *PlanError of segment 2", err)
		}
		for _, c := range b.calls {
			if strings.HasPrefix(c, "seg") {
				t.Errorf("Board call %q made for an invalid plan", c)
			}
		}
		if out.Len() != 0 {
			t.Errorf("%d bytes written for an invalid plan", out.Len())
		}
	})
	t.Run("a bad sample period is a flag error and writes nothing", func(t *testing.T) {
		b := &scriptBoard{period: 15 * time.Millisecond}
		var out bytes.Buffer
		_, err := Run(context.Background(), b, plan, "t", &out)
		var pe *PlanError
		if !errors.As(err, &pe) || pe.Flag != "sample-ms" || out.Len() != 0 {
			t.Errorf("err = %v, %d bytes", err, out.Len())
		}
	})
	t.Run("a board error stops the run with the segment", func(t *testing.T) {
		boom := errors.New("boom")
		_, err := Run(context.Background(), &scriptBoard{period: ms100, segErr: boom}, plan, "t", &bytes.Buffer{})
		if !errors.Is(err, boom) || !strings.Contains(err.Error(), "segment 0") {
			t.Errorf("err = %v", err)
		}
	})
}

// TestRunnerNamesNoBoardImplementation pins the D-01 seam: measure.go declares and references no concrete
// board, so a real board of Phase 7 plugs in without touching the runner.
func TestRunnerNamesNoBoardImplementation(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "measure.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && (id.Name == "FakeBoard" || id.Name == "NativeBoard") {
			t.Errorf("measure.go names %s at %v", id.Name, id.Pos())
		}
		return true
	})
}

// TestBoardSeamMethods pins D-13: the Board interface declares exactly Segment and Info, so a FakeBoard and
// the NativeBoard of plan 07-05 implement the same two methods and no second primitive set can grow beside
// them.
func TestBoardSeamMethods(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "measure.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var methods []string
	ast.Inspect(f, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok || ts.Name.Name != "Board" {
			return true
		}
		it, ok := ts.Type.(*ast.InterfaceType)
		if !ok {
			t.Fatalf("Board is a %T, want an interface", ts.Type)
		}
		for _, m := range it.Methods.List {
			for _, name := range m.Names {
				methods = append(methods, name.Name)
			}
			if len(m.Names) == 0 {
				t.Errorf("Board embeds %v; the seam is declared method by method", m.Type)
			}
		}
		return false
	})
	if got := strings.Join(methods, ","); got != "Segment,Info" {
		t.Errorf("Board methods = %q, want exactly Segment,Info", got)
	}
}

// TestFakeBoardSegment pins the fake board's side of the seam and of the quantiser it shares with
// meterline.Quantise (07-01): the same values are pinned there.
func TestFakeBoardSegment(t *testing.T) {
	p := loadFan(t, arcticPath)
	ctx := context.Background()
	t.Run("one second at 100 ms is ten samples after Effect.T", func(t *testing.T) {
		b, err := NewFakeBoard(p, 1, fixtureSeed, ms100)
		if err != nil {
			t.Fatal(err)
		}
		eff, samples, err := b.Segment(ctx, SegmentSpec{Index: 0, Duty: 0.5, Dwell: time.Second}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if eff.T != 0 || eff.Applied != 0.5 || len(samples) != 10 {
			t.Fatalf("effect %+v, %d samples", eff, len(samples))
		}
		for i, s := range samples {
			if want := int64(i+1) * 100_000; s.T != want || s.Seq != int64(i+1) {
				t.Errorf("sample %d = seq %d at %d us, want seq %d at %d", i, s.Seq, s.T, i+1, want)
			}
		}
		next := SegmentSpec{Index: 1, Duty: 0.5, Dwell: time.Second}
		eff, samples, err = b.Segment(ctx, SegmentSpec{Index: 0, Duty: 0.5, Dwell: time.Second}, &next)
		if err != nil || eff.T != time.Second || samples[0].T != 1_100_000 {
			t.Errorf("second segment: effect %+v, err %v, first sample %+v", eff, err, samples[0])
		}
	})
	t.Run("SetDutyBits(11) applies the PWM's duty", func(t *testing.T) {
		b, err := NewFakeBoard(p, 1, fixtureSeed, ms100)
		if err != nil {
			t.Fatal(err)
		}
		if err := b.SetDutyBits(11); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			duty float64
			k    float64
		}{{0.5, 1024}, {0.35, 716}, {0, 0}, {1, 2047}} {
			eff, _, err := b.Segment(ctx, SegmentSpec{Duty: c.duty, Dwell: 100 * time.Millisecond}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if want := c.k / 2047; eff.Applied != want {
				t.Errorf("duty %g: applied %v, want %g/2047", c.duty, eff.Applied, c.k)
			}
		}
	})
	t.Run("only 0 and 8 to 16 bits are accepted", func(t *testing.T) {
		b, _ := NewFakeBoard(p, 1, fixtureSeed, ms100)
		for _, bits := range []int{7, 17, -1, 1, 32} {
			if err := b.SetDutyBits(bits); err == nil {
				t.Errorf("SetDutyBits(%d) is accepted", bits)
			}
		}
		for _, bits := range []int{0, 8, 11, 16} {
			if err := b.SetDutyBits(bits); err != nil {
				t.Errorf("SetDutyBits(%d): %v", bits, err)
			}
		}
	})
}

// record runs plan on a FakeBoard of the fan at path and returns the recording bytes.
func record(t testing.TB, p model.Params, seed uint64, period time.Duration, plan recording.Plan) []byte {
	t.Helper()
	b, err := NewFakeBoard(p, 1, seed, period)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, err := Run(context.Background(), b, plan, "t", &out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func spinPlan() recording.Plan {
	return recording.Plan{Name: "spin", Segments: []recording.Segment{
		{Role: recording.RoleRest, Duty: 0, DwellS: 1},
		{Role: recording.RoleTop, Duty: 1, DwellS: 20},
		{Role: recording.RoleRest, Duty: 0, DwellS: 5},
	}}
}

func TestFakeBoardDeterministic(t *testing.T) {
	p := loadFan(t, arcticPath)
	a := record(t, p, fixtureSeed, ms100, spinPlan())
	b := record(t, p, fixtureSeed, ms100, spinPlan())
	c := record(t, p, otherFixSeed, ms100, spinPlan())
	if !bytes.Equal(a, b) {
		t.Error("same seed and plan wrote different bytes")
	}
	if bytes.Equal(a, c) {
		t.Error("another seed wrote the same bytes")
	}
}

func TestFakeBoardRefuses(t *testing.T) {
	p := loadFan(t, arcticPath)
	if _, err := NewFakeBoard(loadFan(t, idealV1Path), 1, 1, ms100); err == nil || !strings.Contains(err.Error(), "ideal-tach") {
		t.Errorf("ideal tach: %v", err)
	}
	for _, d := range []time.Duration{0, 5 * time.Millisecond, 15 * time.Millisecond, 20 * time.Second, 10500 * time.Microsecond, 10010 * time.Millisecond} {
		_, err := NewFakeBoard(p, 1, 1, d)
		if err == nil {
			t.Errorf("period %s is accepted", d)
		} else if d%time.Millisecond == 0 && !strings.Contains(err.Error(), "multiple of 10 ms (the model tick) between 10 and 10000 ms") {
			t.Errorf("period %s: message %q lacks the ValidateSamplePeriod rule", d, err)
		}
	}
	for _, d := range []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 9990 * time.Millisecond, 10 * time.Second} {
		if _, err := NewFakeBoard(p, 1, 1, d); err != nil {
			t.Errorf("period %s: %v", d, err)
		}
	}
	// Segment's own refusal is the defensive check that no validated plan reaches.
	b, _ := NewFakeBoard(p, 1, 1, ms100)
	for _, d := range []time.Duration{25 * time.Millisecond, -10 * time.Millisecond} {
		if _, _, err := b.Segment(context.Background(), SegmentSpec{Dwell: d}, nil); err == nil {
			t.Errorf("Segment with dwell %s is accepted", d)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := b.Segment(ctx, SegmentSpec{Dwell: time.Second}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("Segment on a cancelled context: %v", err)
	}
}

func TestFakeBoardReadings(t *testing.T) {
	p := loadFan(t, arcticPath)
	rec, err := recording.Read(bytes.NewReader(record(t, p, fixtureSeed, ms100, spinPlan())), "f")
	if err != nil {
		t.Fatal(err)
	}
	var prev int64
	for i, s := range rec.Samples {
		whole := s.T%1_000_000 == 0
		if whole != (s.R != nil) {
			t.Errorf("sample %d at %d us: r present = %v, want %v (only at whole seconds from 1 s on)", i, s.T, s.R != nil, whole)
		}
		if s.N < prev {
			t.Errorf("sample %d: n %d is below %d", i, s.N, prev)
		}
		prev = s.N
	}
	if rec.Samples[0].T != 100_000 || rec.Gaps != 0 {
		t.Errorf("first sample at %d us, %d gaps", rec.Samples[0].T, rec.Gaps)
	}
	if last := rec.Samples[len(rec.Samples)-1]; last.N == 0 {
		t.Error("a fan at full duty counted no pulse")
	}
}

func TestRunRefusesShortDwell(t *testing.T) {
	p := loadFan(t, arcticPath)
	b, err := NewFakeBoard(p, 1, 1, ms100)
	if err != nil {
		t.Fatal(err)
	}
	plan := recording.Plan{Name: "short", Segments: []recording.Segment{{Role: recording.RoleRest, DwellS: 0.09}}}
	var out bytes.Buffer
	_, err = Run(context.Background(), b, plan, "t", &out)
	var pe *PlanError
	if !errors.As(err, &pe) || pe.Segment != 1 || out.Len() != 0 {
		t.Errorf("err = %v, %d bytes written", err, out.Len())
	}
}

// TestValidatedPlansRecord is the TIMING-RULE test: every (dwell, period) pair that plan validation accepts
// records through a FakeBoard and reads back with a sample in every span; every pair it refuses is a
// *PlanError with nothing written.
func TestValidatedPlansRecord(t *testing.T) {
	p := loadFan(t, arcticPath)
	three := func(d float64, other float64) recording.Plan {
		return recording.Plan{Name: "three", Segments: []recording.Segment{
			{Role: recording.RoleRest, Duty: 0, DwellS: other},
			{Role: recording.RoleStep, Duty: 0.5, DwellS: d},
			{Role: recording.RoleRest, Duty: 0, DwellS: other},
		}}
	}
	for _, c := range []struct {
		dwell float64
		ms    int
		ok    bool
	}{
		{0.01, 10, true}, {0.02, 10, true}, {0.10, 100, true}, {0.11, 100, true}, {0.15, 100, true},
		{6.0, 100, true}, {6.01, 100, true}, {10, 10000, true},
		{0.005, 10, false}, {0.015, 10, false}, {0.09, 100, false}, {6.005, 100, false}, {9.99, 10000, false},
	} {
		t.Run(fmt.Sprintf("%gs at %dms", c.dwell, c.ms), func(t *testing.T) {
			period := time.Duration(c.ms) * time.Millisecond
			// the other two segments hold 10 s, a whole number of every period up to 10 s
			plan := three(c.dwell, 10)
			b, err := NewFakeBoard(p, 1, fixtureSeed, period)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			_, err = Run(context.Background(), b, plan, "t", &out)
			if !c.ok {
				var pe *PlanError
				if !errors.As(err, &pe) || pe.Segment != 2 || out.Len() != 0 {
					t.Fatalf("err = %v (%d bytes written), want a *PlanError of segment 2 and no output", err, out.Len())
				}
				return
			}
			if err != nil {
				t.Fatalf("a validated plan failed to record: %v", err)
			}
			rec, err := recording.Read(&out, "f")
			if err != nil {
				t.Fatalf("the recording does not read back: %v", err)
			}
			if rec.Header.SampleMS != c.ms || len(rec.Cmds) != 3 {
				t.Errorf("sample_ms %d, %d cmds", rec.Header.SampleMS, len(rec.Cmds))
			}
		})
	}
}

func TestRecordingFromPlanFileIsSelfDescribing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plan.toml")
	content := "name = \"mine\"\n\n[[segment]]\nrole = \"rest\"\nduty = 0.0\ndwell_s = 1.0\n\n[[segment]]\nrole = \"repeat\"\nduty = 0.6\ndwell_s = 2.5\ngroup = \"pass1\"\n\n[[segment]]\nrole = \"stop\"\nduty = 0.0\ndwell_s = 1.5\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	plan, err := ResolvePlan(path, ms100)
	if err != nil {
		t.Fatal(err)
	}
	data := record(t, loadFan(t, arcticPath), fixtureSeed, ms100, plan)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	rec, err := recording.Read(bytes.NewReader(data), "f")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Header.Plan.Name != "mine" || len(rec.Header.Plan.Segments) != 3 || rec.Header.Plan.Segments[1] != (recording.Segment{Role: "repeat", Duty: 0.6, DwellS: 2.5, Group: "pass1"}) {
		t.Errorf("plan in the header = %+v", rec.Header.Plan)
	}
	if sp := rec.Spans(); len(sp) != 3 || sp[1].Group != "pass1" || sp[1].Role != "repeat" {
		t.Errorf("spans = %+v", sp)
	}
}
