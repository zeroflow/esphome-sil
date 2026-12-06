package measure

import (
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/replay"
)

// This file is the one rule about how a recording is entered (gaps.go: any such rule reads EntryDuty). A board
// run leaves the fan at EntryDuty before segment 0 (the preflight's 100 % hold), so a recording whose first
// rest still turns at full speed starts from there, not from rest. The fit, verify and report replays all take
// their replay.Entry from ReplayEntry and nothing else detects an entry. The rule is read from the data,
// because rec_schema 1 has no field for it (07-08).

// EntryHold is the settled preflight hold a replay puts before segment 0 of a recording entered running. A
// candidate with tau_up under about 10 s is within 0.25 % of its settled speed after it.
const EntryHold = 60 * time.Second

const (
	// entryHeadWindow is the window from the first sample of segment 0 over which the head rate is read.
	entryHeadWindow = 500 * time.Millisecond
	// entryMinRunningRPM is the rate under which the head of segment 0 counts as at rest.
	entryMinRunningRPM = 60
	// entryTailNominal is the nominal length of the tail window of segment 0 (estimate.Tail clips it to the dwell).
	entryTailNominal = 5 * time.Second
)

// EnteredRunning reports whether the recording was entered running: segment 0's applied command is below
// EntryDuty, the fan turns at the start of segment 0 (the rate over its first 0.5 s from its first sample is at
// least 60 rpm) and turns faster there than over the tail of segment 0 (it is slowing down towards the
// segment's duty). A missing sample or window means from rest (false).
func EnteredRunning(c estimate.Counts, spans []recording.Span, ppr int) bool {
	if len(spans) == 0 || len(c.T) == 0 || spans[0].CmdDuty >= EntryDuty {
		return false
	}
	first := spans[0]
	h := int64(-1)
	for _, t := range c.T {
		if t >= first.From {
			h = t
			break
		}
	}
	if h < 0 {
		return false
	}
	head, ok := estimate.Rate(c, h, h+entryHeadWindow.Microseconds(), ppr)
	if !ok || head < entryMinRunningRPM {
		return false
	}
	w, ok := estimate.Tail(first.From, first.To, entryTailNominal)
	if !ok {
		return false
	}
	tail, ok := estimate.Rate(c, w.From, w.To, ppr)
	return ok && head > tail
}

// ReplayEntry is the replay.Entry of a recording: the hold at EntryDuty for EntryHold when the recording was
// entered running, and the zero Entry (a replay from rest, as before) otherwise.
func ReplayEntry(c estimate.Counts, spans []recording.Span, ppr int) replay.Entry {
	if EnteredRunning(c, spans, ppr) {
		return replay.Entry{Duty: EntryDuty, Hold: EntryHold}
	}
	return replay.Entry{}
}
