package compare

import (
	"bytes"
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// simulateBits records the plan on a FakeBoard that applies duties like a PWM of bits bits (0 = exact),
// in process, 100 ms samples.
func simulateBits(t testing.TB, plan recording.Plan, seed uint64, bits int) *recording.Recording {
	t.Helper()
	board, err := measure.NewFakeBoard(loadFan(t, arcticFile), 1, seed, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := board.SetDutyBits(bits); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := measure.Run(context.Background(), board, plan, "compare test", &buf); err != nil {
		t.Fatal(err)
	}
	rec, err := recording.Read(&buf, "simulated")
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func metricNames(v Verdict) []string {
	names := make([]string, len(v.Metrics))
	for i, m := range v.Metrics {
		names[i] = m.Name
	}
	return names
}

// TestQuantisedCmdDuty is the G-WR-03 regression (D-12): a recording whose cmd duties are what an 11-bit
// ledc applies gives the same metric names, in the same order, as the exact recording, because names, roles
// and the from-rest test of start_latency read the plan duty. Before the fix the cmd duty 0.35 became the
// name steady_down_0.3503..., and a rest cmd of 0.004 hid start_latency. Seed 21 (D-30).
func TestQuantisedCmdDuty(t *testing.T) {
	plan := measure.HoldoutPlan()
	fan := loadFan(t, arcticFile)
	exact := verify(t, simulateBits(t, plan, testSeed, 0), fan)
	quant := simulateBits(t, plan, testSeed, 11)
	q := verify(t, quant, fan)

	t.Run("same names in the same order, start_latency in both", func(t *testing.T) {
		ne, nq := metricNames(exact), metricNames(q)
		if len(ne) == 0 || !slices.Equal(ne, nq) {
			t.Errorf("exact names %v\nquantised names %v", ne, nq)
		}
		for _, names := range [][]string{ne, nq} {
			if !slices.Contains(names, "start_latency") {
				t.Errorf("start_latency missing from %v", names)
			}
		}
	})

	t.Run("a rest cmd duty of 0.004 before the start segment still scores start_latency", func(t *testing.T) {
		rec := simulateBits(t, plan, testSeed, 11)
		start := slices.IndexFunc(rec.Header.Plan.Segments, func(s recording.Segment) bool { return s.Role == recording.RoleStart })
		if start < 1 || rec.Header.Plan.Segments[start-1].Duty != 0 {
			t.Fatalf("the holdout plan has no start from rest (start segment %d)", start)
		}
		rec.Cmds[start-1].Duty = 0.004
		v := verify(t, rec, fan)
		if _, ok := find(v, "start_latency"); !ok {
			t.Errorf("start_latency is not scored after a rest cmd of 0.004; names %v, skipped %v", metricNames(v), v.Skipped)
		}
		if ne := metricNames(v); !slices.Equal(ne, metricNames(exact)) {
			t.Errorf("names with the edited rest cmd %v\nexact names %v", ne, metricNames(exact))
		}
	})

	t.Run("no metric name carries a duty with more than three decimals", func(t *testing.T) {
		for _, name := range metricNames(q) {
			tail := name[strings.LastIndex(name, "_")+1:]
			if _, err := strconv.ParseFloat(tail, 64); err != nil {
				continue // not a duty suffix, e.g. start_latency
			}
			if dot := strings.IndexByte(tail, '.'); dot >= 0 && len(tail)-dot-1 > 3 {
				t.Errorf("metric name %q has a duty with more than three decimals", name)
			}
		}
	})
}
