package measure

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// FakeBoard is a Board backed by a model.Plant on its own virtual time: Segment steps the plant in
// model.Tick steps and advances a time.Duration, with no goroutine, no clock and no sleep, so a run is
// deterministic and as fast as the model (D-26). Its samples are the cumulative kept pulse count of the
// plant and, at whole seconds, the plant's own 1 s reading. It samples on the absolute period grid (every
// multiple of the period of its own time), so any dwell of at least one period holds a sample.
type FakeBoard struct {
	plant  *model.Plant
	port   int
	seed   uint64
	period time.Duration
	now    time.Duration
	duty   float64
	bits   int // 0 = the duty is applied exactly, else the resolution of the simulated PWM in bits
	seq    int64
}

// NewFakeBoard builds a board around a fresh plant of p on port with the noise seed seed, sampling every
// period. A fan with an ideal tach has no pulse count to record and is refused; so is a period that
// recording.ValidateSamplePeriod refuses, the rule plan validation uses too (a multiple of model.Tick from
// 10 ms to 10 s).
func NewFakeBoard(p model.Params, port int, seed uint64, period time.Duration) (*FakeBoard, error) {
	if p.Tach.PPR == 0 {
		return nil, errors.New("an ideal-tach fan has no pulse count to record; give the fan a [tach] table")
	}
	if period%time.Millisecond != 0 {
		return nil, fmt.Errorf("sample period %s is not a whole number of milliseconds", period)
	}
	if err := recording.ValidateSamplePeriod(int(period / time.Millisecond)); err != nil {
		return nil, err
	}
	return &FakeBoard{plant: model.NewPlant(p, port, seed), port: port, seed: seed, period: period}, nil
}

// SetDutyBits makes the board apply duties like a PWM of this many bits: 0 (the default) applies the
// commanded duty exactly, else 8 to 16. Segment then reports the quantised duty as Effect.Applied and the
// plant is driven by it (D-17).
func (b *FakeBoard) SetDutyBits(bits int) error {
	if bits != 0 && (bits < 8 || bits > 16) {
		return fmt.Errorf("duty bits %d: want 0 (exact) or 8 to 16", bits)
	}
	b.bits = bits
	return nil
}

// quantiseDuty is the duty a PWM of bits resolution applies for the commanded duty: k = round half away
// from zero of float32(duty) x (2^bits - 1), clamped to 0..2^bits - 1, applied k / (2^bits - 1). It is the
// rule of meterline.Quantise of plan 07-01 (the firmware's rule, pinned by TestQuantise there and by
// TestFakeBoardSegment here); plan 07-05 replaces this copy with that call.
func quantiseDuty(duty float64, bits int) float64 {
	top := float32(int(1)<<bits - 1)
	p := float32(duty) * top
	if !(p > 0) { // negative and NaN apply no duty
		return 0
	}
	return math.Min(math.Round(float64(p)), float64(top)) / float64(top)
}

// Segment sets the duty (quantised when SetDutyBits asked for it), then steps the plant for seg.Dwell (a
// multiple of model.Tick) and returns the Effect and the samples at every multiple of the period on the
// way. The fake board is not device-timed, so it has no use for next.
func (b *FakeBoard) Segment(ctx context.Context, seg SegmentSpec, _ *SegmentSpec) (Effect, []recording.Sample, error) {
	if seg.Dwell < 0 || seg.Dwell%model.Tick != 0 {
		return Effect{}, nil, fmt.Errorf("dwell %s must be a multiple of %s", seg.Dwell, model.Tick)
	}
	b.duty = seg.Duty
	if b.bits > 0 {
		b.duty = quantiseDuty(seg.Duty, b.bits)
	}
	eff := Effect{T: b.now, Applied: b.duty}
	var out []recording.Sample
	end := b.now + seg.Dwell
	for b.now < end {
		if err := ctx.Err(); err != nil {
			return Effect{}, nil, err
		}
		b.plant.Step(b.duty, model.Tick)
		b.now += model.Tick
		if b.now%b.period != 0 {
			continue
		}
		b.seq++
		s := recording.Sample{Seq: b.seq, T: b.now.Microseconds(), N: b.plant.Pulses()}
		if b.now%time.Second == 0 {
			if r, ok := b.plant.Reading(); ok {
				s.R = &r
			}
		}
		out = append(out, s)
	}
	return eff, out, nil
}

// Info describes the fake board: board "fake", date "synthetic", no ESPHome.
func (b *FakeBoard) Info() BoardInfo {
	seed := b.seed
	return BoardInfo{Board: "fake", Port: b.port, SamplePeriod: b.period, Seed: &seed, Date: "synthetic", ESPHome: "none"}
}
