// Package measure runs a measurement plan against a Board and writes the recording. The Board is the
// seam (D-01): Run drives it through SetDuty, Hold and Info only, so the offline FakeBoard of this phase
// and the real board of Phase 7's `run` are interchangeable, and nothing in this file knows which one it
// drives.
package measure

import (
	"context"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// BoardInfo is what a board says about itself; it goes into the recording header.
type BoardInfo struct {
	Board        string
	Port         int
	SamplePeriod time.Duration
	Seed         *uint64
	Date         string
	ESPHome      string
}

// Board is the device that executes a measurement plan and returns device-stamped samples.
type Board interface {
	// SetDuty commands a duty (0..1) and returns the device time it takes effect.
	SetDuty(ctx context.Context, duty float64) (time.Duration, error)
	// Hold lets d of device time pass under the current duty and returns the samples taken on the way,
	// stamped with device time.
	Hold(ctx context.Context, d time.Duration) ([]recording.Sample, error)
	// Info describes the board for the recording header.
	Info() BoardInfo
}

// Summary is what a run produced.
type Summary struct {
	Segments, Samples int
	Duration          time.Duration
}

// Run executes plan on b and writes the recording to w: the header, then for each segment a cmd line
// and the samples of its dwell. It stops at the first board or context error, returned with the
// segment index; the writer has then received a partial recording, which the caller discards.
func Run(ctx context.Context, b Board, plan recording.Plan, tool string, w io.Writer) (Summary, error) {
	var sum Summary
	if len(plan.Segments) == 0 {
		return sum, &PlanError{Msg: "plan has no segments"}
	}
	info := b.Info()
	rw, err := recording.NewWriter(w, recording.Header{
		RecSchema: recording.Schema, Tool: tool, Board: info.Board, Port: info.Port,
		SampleMS: int(info.SamplePeriod / time.Millisecond), Seed: info.Seed, Date: info.Date,
		ESPHome: info.ESPHome, Plan: plan,
	})
	if err != nil {
		return sum, err
	}
	for i, seg := range plan.Segments {
		t, err := b.SetDuty(ctx, seg.Duty)
		if err != nil {
			return sum, fmt.Errorf("segment %d: %w", i, err)
		}
		if err := rw.Cmd(recording.Cmd{Seg: i, T: t.Microseconds(), Duty: seg.Duty}); err != nil {
			return sum, fmt.Errorf("segment %d: %w", i, err)
		}
		dwell := time.Duration(math.Round(seg.DwellS*1e3)) * time.Millisecond
		samples, err := b.Hold(ctx, dwell)
		if err != nil {
			return sum, fmt.Errorf("segment %d: %w", i, err)
		}
		for _, s := range samples {
			if err := rw.Sample(s); err != nil {
				return sum, fmt.Errorf("segment %d: %w", i, err)
			}
		}
		sum.Segments++
		sum.Samples += len(samples)
		sum.Duration += dwell
	}
	if err := rw.Flush(); err != nil {
		return sum, err
	}
	return sum, nil
}
