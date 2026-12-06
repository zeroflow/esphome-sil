package compare

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// hostTwinRecording is the recording of the host-firmware leg's conditions, offline: the shipped Arctic on a
// FakeBoard, seed 21, 50 ms samples, the 11-bit duty of the Rev 4.0 ledc, and segment 0 entered from a settled
// 100 % hold (what the host leg's boot fail-safe and preflight leave).
func hostTwinRecording(t *testing.T) *recording.Recording {
	t.Helper()
	board, err := measure.NewFakeBoard(loadFan(t, arcticFile), 1, testSeed, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := board.SetDutyBits(11); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, _, err := board.Segment(ctx, measure.SegmentSpec{Index: measure.PreflightSeg, Duty: 1, Dwell: 30 * time.Second}, nil); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := measure.Run(ctx, board, measure.DefaultPlan(), "host twin", &buf); err != nil {
		t.Fatal(err)
	}
	rec, err := recording.Read(&buf, "host twin")
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// TestVerifyEnteredRunning: the true Arctic judged against its own host-twin recording passes. The recording
// is entered from a 100 % hold, and verify replays it the same way (measure.ReplayEntry), so the first rest
// starts at the speed the data starts at. Since 07.1-04 the default plan's first rest is 60 s, long enough
// for a fan with a 6 s coast to stop before the ramp up: the recording holds a start from rest, so start_duty
// is scored (not skipped) and passes, and rms_windowed and stop_duty are scored and pass. The skip of a fan
// that is still running before the ramp up stays covered by TestStartDutyFailsafeEntry and the real
// recordings (analyze_real_test.go, 20 s first rest).
func TestVerifyEnteredRunning(t *testing.T) {
	rec := hostTwinRecording(t)
	v, err := Verify(rec, loadFan(t, arcticFile), "", DefaultTolerance)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Pass {
		for _, m := range v.Metrics {
			if !m.Pass {
				t.Errorf("metric %s %g exceeds its limit %g", m.Name, m.Value, m.Limit)
			}
		}
		t.Fatalf("the true fan fails its own host-twin recording (code %q)", v.Code)
	}
	var startDuty *Metric
	for i := range v.Metrics {
		if v.Metrics[i].Name == "start_duty" {
			startDuty = &v.Metrics[i]
		}
	}
	for _, s := range v.Skipped {
		if s.Name == "start_duty" {
			t.Errorf("start_duty is skipped (%q), want it scored: the fan has stopped before the ramp_up", s.Reason)
		}
	}
	if startDuty == nil || !startDuty.Pass {
		t.Errorf("start_duty %+v, want it scored and passing on the 60 s first rest", startDuty)
	}
	var rms, stop *Metric
	failing := 0
	for i := range v.Metrics {
		m := &v.Metrics[i]
		switch m.Name {
		case "rms_windowed":
			rms = m
		case "stop_duty":
			stop = m
		}
		if !m.Pass {
			failing++
		}
	}
	if rms == nil || stop == nil {
		t.Fatalf("rms_windowed %v and stop_duty %v must both be scored", rms, stop)
	}
	if !rms.Pass || !stop.Pass {
		t.Errorf("rms_windowed pass %v, stop_duty pass %v, want both to pass", rms.Pass, stop.Pass)
	}
	t.Logf("host twin verdict: pass %v, failing %d, rms_windowed %.2f (limit %.2f), stop_duty %g, start_duty %g (limit %g)",
		v.Pass, failing, rms.Value, rms.Limit, stop.Value, startDuty.Value, startDuty.Limit)
}
