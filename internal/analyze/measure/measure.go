// Package measure runs a measurement plan against a Board and writes the recording. The Board is the
// seam (D-01): Run drives it through Segment and Info only (D-13), so the offline FakeBoard and the real
// board of Phase 7's `run` are interchangeable, and nothing in this file knows which one it drives. Phase
// 7's run swaps only the Board.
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

// SegmentSpec is one plan segment as a board is asked to run it: Index is the plan segment index, Duty the
// plan's duty (0..1, what the board is asked to apply) and Dwell the time the duty is held, a multiple of
// model.Tick.
type SegmentSpec struct {
	Index int
	Duty  float64
	Dwell time.Duration
}

// Effect is what a board reports about a segment it has run: T is the device time the duty took effect and
// Applied the duty as the device applied it (a PWM of finite resolution applies the nearest step, D-17).
type Effect struct {
	T       time.Duration
	Applied float64
}

// Board is the device that executes a measurement plan and returns device-stamped samples. Its primitive
// is one fused call per plan segment (D-13): a device that owns dwell timing switches duty at exactly
// effect + dwell on device time, so a host-timed overshoot cannot drop or reorder samples.
type Board interface {
	// Segment steps to seg.Duty and holds it for seg.Dwell. It returns when the dwell has fully elapsed on
	// the device, with the Effect (when the duty took effect and what was applied) and every sample taken in
	// (Effect.T, Effect.T + seg.Dwell], stamped with device time. next, when non-nil, is the following plan
	// segment, so the board can arrange the switch on device time; next == nil means seg is the last one.
	Segment(ctx context.Context, seg SegmentSpec, next *SegmentSpec) (Effect, []recording.Sample, error)
	// Info describes the board for the recording header.
	Info() BoardInfo
}

// Summary is what a run produced.
type Summary struct {
	Segments, Samples int
	Duration          time.Duration
}

// Run executes plan on b and writes the recording to w: the header, then for each segment a cmd line
// and the samples of its dwell. The board's sample period and the plan are validated with the one rule
// set of package recording before the first Segment call and before the first byte is written, so
// a plan that would fail half way is a *PlanError (Flag "sample-ms" for the period, Segment for a dwell)
// and nothing else. After that it stops at the first board or context error, returned with the segment
// index; the writer has then received a partial recording, which the caller discards.
func Run(ctx context.Context, b Board, plan recording.Plan, tool string, w io.Writer) (Summary, error) {
	var sum Summary
	info := b.Info()
	ms, err := periodMS(info.SamplePeriod)
	if err != nil {
		return sum, err
	}
	if err := recording.ValidatePlan(plan, ms); err != nil {
		return sum, ruleError(err, plan.Name)
	}
	rw, err := recording.NewWriter(w, recording.Header{
		RecSchema: recording.Schema, Tool: tool, Board: info.Board, Port: info.Port,
		SampleMS: int(info.SamplePeriod / time.Millisecond), Seed: info.Seed, Date: info.Date,
		ESPHome: info.ESPHome, Plan: plan,
	})
	if err != nil {
		return sum, err
	}
	// A run that stops early leaves the whole lines of what was recorded so far in w: a caller that keeps them
	// as an invalid recording reads complete lines only.
	fail := func(err error) (Summary, error) {
		_ = rw.Flush()
		return sum, err
	}
	specs := make([]SegmentSpec, len(plan.Segments))
	for i, seg := range plan.Segments {
		specs[i] = SegmentSpec{Index: i, Duty: seg.Duty, Dwell: time.Duration(math.Round(seg.DwellS*1e3)) * time.Millisecond}
	}
	for i, spec := range specs {
		var next *SegmentSpec
		if i+1 < len(specs) {
			next = &specs[i+1]
		}
		eff, samples, err := b.Segment(ctx, spec, next)
		if err != nil {
			return fail(fmt.Errorf("segment %d: %w", i, err))
		}
		if err := rw.Cmd(recording.Cmd{Seg: i, T: eff.T.Microseconds(), Duty: eff.Applied}); err != nil {
			return fail(fmt.Errorf("segment %d: %w", i, err))
		}
		for _, s := range samples {
			if err := rw.Sample(s); err != nil {
				return fail(fmt.Errorf("segment %d: %w", i, err))
			}
		}
		sum.Segments++
		sum.Samples += len(samples)
		sum.Duration += spec.Dwell
	}
	if err := rw.Flush(); err != nil {
		return sum, err
	}
	return sum, nil
}
