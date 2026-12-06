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
// starts at the speed the data starts at. A fan with a 6 s coast is still turning at the end of the 20 s first
// rest, so the recording holds no start from rest: start_duty is skipped with its reason, not scored, and
// rms_windowed and stop_duty are scored and pass.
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
	for _, m := range v.Metrics {
		if m.Name == "start_duty" {
			t.Errorf("start_duty is scored (%g, limit %g), want it skipped: the fan is running before the ramp_up", m.Value, m.Limit)
		}
	}
	reason := ""
	for _, s := range v.Skipped {
		if s.Name == "start_duty" {
			reason = s.Reason
		}
	}
	if reason != "the fan is running before the ramp_up" {
		t.Errorf("start_duty skip reason = %q, want %q", reason, "the fan is running before the ramp_up")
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
	t.Logf("host twin verdict: pass %v, failing %d, rms_windowed %.2f (limit %.2f), stop_duty %g, start_duty skipped: %s",
		v.Pass, failing, rms.Value, rms.Limit, stop.Value, reason)
}
