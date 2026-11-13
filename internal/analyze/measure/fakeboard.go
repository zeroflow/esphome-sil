package measure

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// FakeBoard is a Board backed by a model.Plant on its own virtual time: Hold steps the plant in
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

// SetDuty sets the duty for the following steps and returns the device time it takes effect.
func (b *FakeBoard) SetDuty(_ context.Context, duty float64) (time.Duration, error) {
	b.duty = duty
	return b.now, nil
}

// Hold steps the plant for d (a multiple of model.Tick) and returns the samples at every multiple of the
// period on the way.
func (b *FakeBoard) Hold(ctx context.Context, d time.Duration) ([]recording.Sample, error) {
	if d < 0 || d%model.Tick != 0 {
		return nil, fmt.Errorf("hold %s must be a multiple of %s", d, model.Tick)
	}
	var out []recording.Sample
	end := b.now + d
	for b.now < end {
		if err := ctx.Err(); err != nil {
			return nil, err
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
	return out, nil
}

// Info describes the fake board: board "fake", date "synthetic", no ESPHome.
func (b *FakeBoard) Info() BoardInfo {
	seed := b.seed
	return BoardInfo{Board: "fake", Port: b.port, SamplePeriod: b.period, Seed: &seed, Date: "synthetic", ESPHome: "none"}
}
