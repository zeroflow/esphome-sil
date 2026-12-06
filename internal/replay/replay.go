// Package replay runs a command timeline through model.Plant: the engine's tick loop without a bus, a
// clock or goroutines, so an offline analysis steps the very plant the simulator runs. It imports only
// internal/model. The cadence is the engine's (model.Tick, model.FrameStep, model.SampleStep); a later plan
// proves the result equals the engine's on the Manual clock.
package replay

import (
	"time"

	"github.com/zeroflow/esphome-sil/internal/model"
)

// Command sets the duty at device time At (relative to the start of the replay).
type Command struct {
	At   time.Duration
	Duty float64
}

// Script is a command timeline in non-decreasing At order.
type Script []Command

// Entry is the state a replay starts from. The plant is held at Duty for Hold before replay time 0, in whole
// ticks of the run's tick (truncated), so a recording whose fan was already turning when its first command
// arrived is replayed from there; the counts are rebased so Pulses[0] is 0 at time 0. The zero value is no
// entry: the replay starts from rest exactly as it always did.
type Entry struct {
	Duty float64
	Hold time.Duration
}

// Options configure a Run. Tick 0 means model.Tick. CountsOnly skips the frames and samples and fills only
// Trace.Pulses. Entry is the state the replay starts from (see Entry).
type Options struct {
	Port       int
	Seed       uint64
	Tick       time.Duration
	End        time.Duration
	CountsOnly bool
	Entry      Entry
}

// Frame is one rpm frame value, as the engine would put on the bus.
type Frame struct {
	At time.Duration
	V  float64
}

// Sample is one plot sample: the duty used for the step, the shaft rpm and the firmware's 1 s tach
// reading (nil until the first gate has ended).
type Sample struct {
	At   time.Duration
	Duty float64
	RPM  float64
	Tach *float64
}

// Trace is what a replay produced. Pulses[k] is the cumulative kept pulse count at k*Tick, Pulses[0] = 0.
type Trace struct {
	Tick    time.Duration
	Pulses  []int64
	Frames  []Frame
	Samples []Sample
}

// Run steps a fresh plant of p on o.Port with seed o.Seed from time 0 to o.End and returns the trace.
// Before the step that starts at t, every command with At <= t that is not yet applied is applied (the
// last one wins), so a command takes effect on the first step that starts at or after its At. The duty is
// 0 until the first command, or o.Entry.Duty when the replay enters from a hold (the plant continues the hold
// until the first command).
func Run(p model.Params, s Script, o Options) Trace {
	tick := o.Tick
	if tick <= 0 {
		tick = model.Tick
	}
	pl := model.NewPlant(p, o.Port, o.Seed)
	n := int(o.End / tick)
	tr := Trace{Tick: tick, Pulses: make([]int64, 1, n+1)}

	var duty float64
	var base int64
	if o.Entry.Hold > 0 {
		duty = o.Entry.Duty
		for k := 0; k < int(o.Entry.Hold/tick); k++ {
			pl.Step(duty, tick)
		}
		base = pl.Pulses()
	}
	next := 0
	var nextFrame, nextSample time.Duration = 0, model.SampleStep
	for k := 0; k < n; k++ {
		t := time.Duration(k) * tick
		for next < len(s) && s[next].At <= t {
			duty = s[next].Duty
			next++
		}
		pl.Step(duty, tick)
		now := t + tick
		tr.Pulses = append(tr.Pulses, pl.Pulses()-base)
		if o.CountsOnly {
			continue
		}
		if now >= nextSample {
			smp := Sample{At: now, Duty: duty, RPM: pl.Shaft()}
			if r, ok := pl.Reading(); ok {
				smp.Tach = &r
			}
			tr.Samples = append(tr.Samples, smp)
			for nextSample <= now {
				nextSample += model.SampleStep
			}
		}
		if now >= nextFrame {
			tr.Frames = append(tr.Frames, Frame{At: now, V: pl.Frame()})
			nextFrame = now + model.FrameStep
		}
	}
	return tr
}
