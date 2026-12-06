package measure

import (
	"bytes"
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
	"github.com/zeroflow/esphome-sil/internal/replay"
)

const (
	realDefaultPath = "../../../testdata/real/arctic-p12-default-r1.ndjson"
	realHoldoutPath = "../../../testdata/real/arctic-p12-holdout-r1.ndjson"
)

// entryFake records the default plan on a FakeBoard of p (seed 21), sampling every period, at bits of duty
// depth (0 = exact); hold > 0 first holds the board at 100 % for hold under the preflight segment, like the
// preflight of a board run (effect and samples of the hold are not part of the recording). 11 bits is the
// Rev 4.0 ledc depth.
func entryFake(t *testing.T, p model.Params, period time.Duration, bits int, hold time.Duration) *recording.Recording {
	t.Helper()
	board, err := NewFakeBoard(p, 1, fixtureSeed, period)
	if err != nil {
		t.Fatal(err)
	}
	if bits != 0 {
		if err := board.SetDutyBits(bits); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if hold > 0 {
		if _, _, err := board.Segment(ctx, SegmentSpec{Index: PreflightSeg, Duty: 1, Dwell: hold}, nil); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if _, err := Run(ctx, board, DefaultPlan(), "entry test", &buf); err != nil {
		t.Fatal(err)
	}
	rec, err := recording.Read(&buf, "entry test")
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func entryReal(t *testing.T, path string) *recording.Recording {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rec, err := recording.Read(f, path)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// TestEnteredRunning pins the one entry rule on the recordings the phase is about: both committed real
// recordings and the host-twin recording (a 30 s hold at 100 % before segment 0) are entered running; FakeBoard
// recordings from rest are not, nor is the never-stops Noctua (its first rest still turns, but not faster in the
// head than in the tail), nor a recording whose first command already is EntryDuty, nor an empty input.
func TestEnteredRunning(t *testing.T) {
	arctic := loadFan(t, arcticPath)
	noctua := loadFan(t, noctuaPath)
	type tc struct {
		name string
		rec  *recording.Recording
		ppr  int
		want bool
	}
	cases := []tc{
		{"real default recording", entryReal(t, realDefaultPath), arctic.Tach.PPR, true},
		{"real hold-out recording", entryReal(t, realHoldoutPath), arctic.Tach.PPR, true},
		{"host twin: Arctic 50 ms 11-bit, 30 s hold at 100 %", entryFake(t, arctic, 50*time.Millisecond, 11, 30*time.Second), arctic.Tach.PPR, true},
		{"Arctic 50 ms 11-bit from rest", entryFake(t, arctic, 50*time.Millisecond, 11, 0), arctic.Tach.PPR, false},
		{"Arctic 100 ms from rest", entryFake(t, arctic, 100*time.Millisecond, 0, 0), arctic.Tach.PPR, false},
		{"never-stops Noctua 100 ms from rest", entryFake(t, noctua, 100*time.Millisecond, 0, 0), noctua.Tach.PPR, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			counts, spans, ppr := estimate.FromSamples(c.rec.Samples), c.rec.Spans(), c.ppr
			if got := EnteredRunning(counts, spans, ppr); got != c.want {
				t.Errorf("EnteredRunning = %v, want %v", got, c.want)
			}
			e := ReplayEntry(counts, spans, ppr)
			if c.want && e != (replay.Entry{Duty: EntryDuty, Hold: EntryHold}) {
				t.Errorf("ReplayEntry = %+v, want Entry{Duty: EntryDuty, Hold: EntryHold}", e)
			}
			if !c.want && e != (replay.Entry{}) {
				t.Errorf("ReplayEntry = %+v, want the zero Entry", e)
			}
			t.Logf("entered running %v (%d samples, %d spans)", c.want, len(c.rec.Samples), len(spans))
		})
	}

	twin := entryFake(t, arctic, 50*time.Millisecond, 11, 30*time.Second)
	counts, spans := estimate.FromSamples(twin.Samples), twin.Spans()
	t.Run("a first command at EntryDuty is from rest", func(t *testing.T) {
		s := append([]recording.Span(nil), spans...)
		s[0].CmdDuty = EntryDuty
		if EnteredRunning(counts, s, arctic.Tach.PPR) {
			t.Error("EnteredRunning true for spans whose first CmdDuty is EntryDuty")
		}
	})
	t.Run("empty spans and empty counts are from rest", func(t *testing.T) {
		if EnteredRunning(counts, nil, arctic.Tach.PPR) {
			t.Error("EnteredRunning true for empty spans")
		}
		if EnteredRunning(estimate.Counts{}, spans, arctic.Tach.PPR) {
			t.Error("EnteredRunning true for empty counts")
		}
		if e := ReplayEntry(estimate.Counts{}, nil, arctic.Tach.PPR); e != (replay.Entry{}) {
			t.Errorf("ReplayEntry of empty input = %+v, want the zero Entry", e)
		}
	})
}

// TestReplayEntry pins the replay side of the entry: a plant entered from the hold at Duty still turns when
// the replay starts at duty 0 and counts from 0 at time 0; a zero Hold is no entry whatever the Duty.
func TestReplayEntry(t *testing.T) {
	arctic := loadFan(t, arcticPath)
	script := replay.Script{{At: 0, Duty: 0}}
	run := func(e replay.Entry) replay.Trace {
		return replay.Run(arctic, script, replay.Options{Port: 1, Seed: fixtureSeed, End: 2 * time.Second, CountsOnly: true, Entry: e})
	}
	cold, held := run(replay.Entry{}), run(replay.Entry{Duty: EntryDuty, Hold: EntryHold})
	if held.Pulses[0] != 0 {
		t.Errorf("entered Pulses[0] = %d, want 0 (counts are rebased to time 0)", held.Pulses[0])
	}
	at1s := int(time.Second / held.Tick)
	if held.Pulses[at1s] <= 0 {
		t.Errorf("entered replay counts %d pulses in the first second, want a positive count (the fan coasts from full speed)", held.Pulses[at1s])
	}
	if cold.Pulses[at1s] != 0 {
		t.Errorf("from-rest replay counts %d pulses in the first second, want 0", cold.Pulses[at1s])
	}
	if len(held.Pulses) != len(cold.Pulses) {
		t.Errorf("entered trace has %d points, from rest %d: the hold must lie before time 0", len(held.Pulses), len(cold.Pulses))
	}
	if noHold := run(replay.Entry{Duty: EntryDuty}); !reflect.DeepEqual(noHold, cold) {
		t.Error("Entry{Duty: 1, Hold: 0} differs from the zero Entry: a zero Hold must be no entry")
	}
}
