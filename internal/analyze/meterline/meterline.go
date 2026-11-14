// Package meterline is the device-to-host wire grammar of the measuring firmware (MEAS-03): the
// batched sample lines, the event lines and the info text a board publishes, and the commands the
// host writes to it. The vectors file analyze/firmware/vectors/meter_lines.tsv is the specification;
// the portable C++ core analyze/firmware/components/fan_meter/meter_core.h and this package both
// run it.
//
// The package is pure parse and format: it reads no clock, does no I/O and imports nothing from
// the analyze tree, so the measure package, the fake device and the firmware config lint can all
// share it. A line outside the grammar is refused with a *LineError, never skipped or repaired.
package meterline

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Wire limits, shared with meter_core.h.
const (
	Proto          = 1
	MaxCommand     = 64
	MaxSamplesLine = 1024
	MaxEventLine   = 128
	MaxInfo        = 255
	MaxRecords     = 10

	// MaxSeg is the highest plan segment index; MaxLevel caps every duty level k and max_duty.
	MaxSeg   = 1999
	MaxLevel = 65535
	// Ports is the number of fan ports on the measuring board.
	Ports = 4
)

// Entity names, the shared contract of the firmware YAML, the lint and the native board client.
const (
	EntityCommand = "Meter Command"
	EntitySamples = "Meter Samples"
	EntityEvents  = "Meter Events"
	EntityInfo    = "Meter Info"
)

// EntityStock is the name of the stock fan speed sensor of a port (1..4), the cross-check channel.
func EntityStock(port int) string { return fmt.Sprintf("Stock Fan %d Speed", port) }

// Error kinds of a LineError, the codes of the vectors file.
const (
	ErrEmpty    = "empty"
	ErrTooLong  = "too_long"
	ErrTooMany  = "too_many"
	ErrField    = "bad_field"
	ErrNumber   = "bad_number"
	ErrKind     = "bad_kind"
	ErrRange    = "bad_range"
	ErrProto    = "bad_proto"
	ErrDupKey   = "dup_key"
	ErrTrailing = "trailing"
)

// LineError is a refused device line; Kind is one of the Err* codes.
type LineError struct {
	Kind, Msg string
}

func (e *LineError) Error() string { return "meterline: " + e.Kind + ": " + e.Msg }

func refuse(kind, format string, a ...any) *LineError {
	return &LineError{Kind: kind, Msg: fmt.Sprintf(format, a...)}
}

// Record is one sample: device time, the segment in force (-1 when none), the applied level of that
// segment's port as an integer of max (max itself when Seg is -1) and the four cumulative counts.
type Record struct {
	Seq uint32
	T   int64
	Seg int
	K   uint32
	N   [4]int64
}

// Event is one line of the events text sensor. Kind selects the fields in use: go (Seg, T, Port, K,
// Max), end (Seg, T), fs (Reason, T), cfg (SampleMS, Batch, T), err (Code, T), ledc (Port, DutyReg,
// FreqHz, T).
type Event struct {
	Kind            string
	Seg             int
	T               int64
	Port            int
	K, Max          uint32
	Reason, Code    string
	SampleMS, Batch int
	DutyReg, FreqHz uint32
}

// Info is the info text sensor.
type Info struct {
	Proto           int
	FW              string
	SampleMS, Batch int
	Ports           int
	MaxDuty         uint32
	FSReason        string
	FST             int64
	Drops           uint32
}

// Quantise is the applied level of a duty (D-17) and the C++ rule on float32 operands: the float32
// product rounded half away from zero, clamped to 0..max. NaN and negatives give 0.
func Quantise(duty float64, max uint32) uint32 {
	p := float32(duty) * float32(max)
	if !(p > 0) {
		return 0
	}
	r := math.Round(float64(p))
	if r >= float64(max) {
		return max
	}
	return uint32(r)
}

// Applied is the duty a level k of max stands for.
func Applied(k, max uint32) float64 {
	if max == 0 {
		return 0
	}
	return float64(k) / float64(max)
}

// canonical unsigned decimal: digits only, no sign, no leading zero except "0" itself.
func parseUint(s string, bits int, what string) (uint64, error) {
	if s == "" {
		return 0, refuse(ErrField, "empty %s", what)
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, refuse(ErrNumber, "%s %q is not an unsigned decimal", what, s)
		}
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, refuse(ErrNumber, "%s %q has a leading zero", what, s)
	}
	v, err := strconv.ParseUint(s, 10, bits)
	if err != nil {
		return 0, refuse(ErrRange, "%s %q is out of range", what, s)
	}
	return v, nil
}

func parseInt64(s, what string) (int64, error) {
	v, err := parseUint(s, 63, what)
	return int64(v), err
}

// parseSeg reads a segment field: -1 (none) or a canonical unsigned decimal, within -1..MaxSeg.
func parseSeg(s string) (int, error) {
	if s == "-1" {
		return -1, nil
	}
	if strings.HasPrefix(s, "-") {
		if _, err := parseUint(s[1:], 63, "seg"); err != nil {
			return 0, err
		}
		return 0, refuse(ErrRange, "seg %s is below -1", s)
	}
	v, err := parseUint(s, 32, "seg")
	if err != nil {
		return 0, err
	}
	if v > MaxSeg {
		return 0, refuse(ErrRange, "seg %d is above %d", v, MaxSeg)
	}
	return int(v), nil
}

// ParseSamples reads one S line: 1..MaxRecords records `seq,t_us,seg,k,n1,n2,n3,n4` after `S|`,
// separated by `|`. Length is checked first, then the record count, then each field.
func ParseSamples(line string) ([]Record, error) {
	if line == "" {
		return nil, refuse(ErrEmpty, "empty sample line")
	}
	if len(line) > MaxSamplesLine {
		return nil, refuse(ErrTooLong, "sample line is %d bytes, over %d", len(line), MaxSamplesLine)
	}
	if !strings.HasPrefix(line, "S|") {
		return nil, refuse(ErrKind, "sample line does not start with S|")
	}
	recs := strings.Split(line[2:], "|")
	if len(recs) > MaxRecords {
		return nil, refuse(ErrTooMany, "%d records, over %d", len(recs), MaxRecords)
	}
	out := make([]Record, 0, len(recs))
	for i, rs := range recs {
		if rs == "" {
			if i == len(recs)-1 && i > 0 {
				return nil, refuse(ErrTrailing, "trailing record separator")
			}
			return nil, refuse(ErrField, "empty record %d", i)
		}
		r, err := parseRecord(rs)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func parseRecord(s string) (Record, error) {
	f := strings.Split(s, ",")
	if len(f) != 8 {
		return Record{}, refuse(ErrField, "record %q has %d fields, want 8", s, len(f))
	}
	var r Record
	seq, err := parseUint(f[0], 32, "seq")
	if err != nil {
		return r, err
	}
	r.Seq = uint32(seq)
	if r.T, err = parseInt64(f[1], "t_us"); err != nil {
		return r, err
	}
	if r.Seg, err = parseSeg(f[2]); err != nil {
		return r, err
	}
	k, err := parseUint(f[3], 32, "k")
	if err != nil {
		return r, err
	}
	if k > MaxLevel {
		return r, refuse(ErrRange, "k %d is above %d", k, MaxLevel)
	}
	r.K = uint32(k)
	for i := 0; i < 4; i++ {
		if r.N[i], err = parseInt64(f[4+i], fmt.Sprintf("n%d", i+1)); err != nil {
			return r, err
		}
	}
	return r, nil
}

// ParseEvent reads one E line.
func ParseEvent(line string) (Event, error) {
	if line == "" {
		return Event{}, refuse(ErrEmpty, "empty event line")
	}
	if len(line) > MaxEventLine {
		return Event{}, refuse(ErrTooLong, "event line is %d bytes, over %d", len(line), MaxEventLine)
	}
	if !strings.HasPrefix(line, "E|") {
		return Event{}, refuse(ErrKind, "event line does not start with E|")
	}
	f := strings.Split(line[2:], ",")
	ev := Event{Kind: f[0]}
	switch ev.Kind {
	case "go":
		return parseGo(ev, f)
	}
	return Event{}, refuse(ErrKind, "unknown event kind %q", ev.Kind)
}

func parseGo(ev Event, f []string) (Event, error) {
	if len(f) != 6 {
		return Event{}, refuse(ErrField, "go event has %d fields, want 6", len(f))
	}
	var err error
	if ev.Seg, err = parseSeg(f[1]); err != nil {
		return Event{}, err
	}
	if ev.Seg < 0 {
		return Event{}, refuse(ErrRange, "go event with seg %d", ev.Seg)
	}
	if ev.T, err = parseInt64(f[2], "t_us"); err != nil {
		return Event{}, err
	}
	port, err := parseUint(f[3], 32, "port")
	if err != nil {
		return Event{}, err
	}
	if port < 1 || port > Ports {
		return Event{}, refuse(ErrRange, "port %d outside 1..%d", port, Ports)
	}
	ev.Port = int(port)
	k, err := parseUint(f[4], 32, "k")
	if err != nil {
		return Event{}, err
	}
	max, err := parseUint(f[5], 32, "max")
	if err != nil {
		return Event{}, err
	}
	if max < 1 || max > MaxLevel || k > max {
		return Event{}, refuse(ErrRange, "k %d of max %d", k, max)
	}
	ev.K, ev.Max = uint32(k), uint32(max)
	return ev, nil
}

// FormatSamples renders records as one S line (the device side, used by the fake device).
func FormatSamples(recs []Record) string {
	var sb strings.Builder
	sb.WriteString("S")
	for _, r := range recs {
		fmt.Fprintf(&sb, "|%d,%d,%d,%d,%d,%d,%d,%d", r.Seq, r.T, r.Seg, r.K, r.N[0], r.N[1], r.N[2], r.N[3])
	}
	return sb.String()
}

// FormatEvent renders an event as its E line; an unknown kind gives "".
func FormatEvent(ev Event) string {
	switch ev.Kind {
	case "go":
		return fmt.Sprintf("E|go,%d,%d,%d,%d,%d", ev.Seg, ev.T, ev.Port, ev.K, ev.Max)
	}
	return ""
}

// FormatQ is the command queueing one plan segment. It refuses what the core would refuse.
func FormatQ(seg, port int, duty float64, dwellMS int) (string, error) {
	if seg < 0 || seg > MaxSeg {
		return "", refuse(ErrRange, "seg %d outside 0..%d", seg, MaxSeg)
	}
	if port < 1 || port > Ports {
		return "", refuse(ErrRange, "port %d outside 1..%d", port, Ports)
	}
	if math.IsNaN(duty) || duty < 0 || duty > 1 {
		return "", refuse(ErrRange, "duty %v outside 0..1", duty)
	}
	if dwellMS < 10 || dwellMS > 600000 {
		return "", refuse(ErrRange, "dwell_ms %d outside 10..600000", dwellMS)
	}
	if duty == 0 {
		duty = 0 // no negative zero on the wire
	}
	s := fmt.Sprintf("Q,%d,%d,%s,%d", seg, port, strconv.FormatFloat(duty, 'f', -1, 64), dwellMS)
	if len(s) > MaxCommand {
		return "", refuse(ErrTooLong, "command is %d bytes, over %d", len(s), MaxCommand)
	}
	return s, nil
}

// ParseInfo reads the info text sensor (Task 3 stub: not implemented yet).
func ParseInfo(line string) (Info, error) {
	return Info{}, refuse(ErrKind, "ParseInfo is not implemented")
}

// FormatInfo renders the info text (Task 3 stub: not implemented yet).
func FormatInfo(in Info) string { return "" }

// FormatX is the fail-safe-now command (Task 3 stub: not implemented yet).
func FormatX() string { return "" }

// FormatI asks the device to republish its info text (Task 3 stub: not implemented yet).
func FormatI() string { return "" }

// FormatC sets the sample period and records per publish (Task 3 stub: not implemented yet).
func FormatC(sampleMS, batch int) (string, error) {
	return "", refuse(ErrKind, "FormatC is not implemented")
}

// FormatD asks for a duty-register diagnostic event (Task 3 stub: not implemented yet).
func FormatD(port int) (string, error) {
	return "", refuse(ErrKind, "FormatD is not implemented")
}
