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
	// PreflightSeg is the plan segment number the host queues its preflight hold (100 %) under. It is the
	// highest one, so a plan of fewer than 2000 segments never uses it; the hold ends before the plan is queued.
	PreflightSeg = MaxSeg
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

// ParseEvent reads one E line: `E|<kind>,<fields...>`.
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
	if strings.HasSuffix(line, ",") {
		return Event{}, refuse(ErrTrailing, "trailing field separator")
	}
	f := strings.Split(line[2:], ",")
	ev := Event{Kind: f[0]}
	want := map[string]int{"go": 6, "end": 3, "fs": 3, "cfg": 4, "err": 3, "ledc": 5}
	n, known := want[ev.Kind]
	if !known {
		return Event{}, refuse(ErrKind, "unknown event kind %q", ev.Kind)
	}
	if len(f) != n {
		return Event{}, refuse(ErrField, "%s event has %d fields, want %d", ev.Kind, len(f), n)
	}
	var err error
	switch ev.Kind {
	case "go":
		return parseGo(ev, f)
	case "end":
		if ev.Seg, err = parseSeg(f[1]); err != nil {
			return Event{}, err
		}
		if ev.Seg < 0 {
			return Event{}, refuse(ErrRange, "end event with seg %d", ev.Seg)
		}
		ev.T, err = parseInt64(f[2], "t_us")
	case "fs":
		if ev.Reason = f[1]; !validFSReason(ev.Reason, false) {
			return Event{}, refuse(ErrField, "unknown fail-safe reason %q", ev.Reason)
		}
		ev.T, err = parseInt64(f[2], "t_us")
	case "cfg":
		var ms, batch uint64
		if ms, err = parseUint(f[1], 32, "sample_ms"); err != nil {
			return Event{}, err
		}
		if batch, err = parseUint(f[2], 32, "batch"); err != nil {
			return Event{}, err
		}
		if !cfgValid(ms, batch) {
			return Event{}, refuse(ErrRange, "cfg %d ms x %d outside the grammar", ms, batch)
		}
		ev.SampleMS, ev.Batch = int(ms), int(batch)
		ev.T, err = parseInt64(f[3], "t_us")
	case "err":
		if ev.Code = f[1]; !validErrCode(ev.Code) {
			return Event{}, refuse(ErrField, "unknown error code %q", ev.Code)
		}
		ev.T, err = parseInt64(f[2], "t_us")
	case "ledc":
		var port, reg, freq uint64
		if port, err = parseUint(f[1], 32, "port"); err != nil {
			return Event{}, err
		}
		if port < 1 || port > Ports {
			return Event{}, refuse(ErrRange, "port %d outside 1..%d", port, Ports)
		}
		if reg, err = parseUint(f[2], 32, "duty_reg"); err != nil {
			return Event{}, err
		}
		if freq, err = parseUint(f[3], 32, "freq_hz"); err != nil {
			return Event{}, err
		}
		ev.Port, ev.DutyReg, ev.FreqHz = int(port), uint32(reg), uint32(freq)
		ev.T, err = parseInt64(f[4], "t_us")
	}
	if err != nil {
		return Event{}, err
	}
	return ev, nil
}

// cfgValid is the sample period / batch rule of the C command and the cfg event: sample_ms a multiple of
// 10 in 10..1000, batch 1..MaxRecords, and at most 2000 ms of samples per publish.
func cfgValid[T int | uint64](sampleMS, batch T) bool {
	return sampleMS >= 10 && sampleMS <= 1000 && sampleMS%10 == 0 && batch >= 1 && batch <= MaxRecords &&
		sampleMS*batch <= 2000
}

// validFSReason: the fail-safe triggers; the info text may also carry "none" before the first boot.
func validFSReason(r string, allowNone bool) bool {
	switch r {
	case "boot", "abort", "disconnect":
		return true
	case "none":
		return allowNone
	}
	return false
}

func validErrCode(c string) bool {
	switch c {
	case "bad_command", "bad_port", "out_of_range", "queue_full", "busy":
		return true
	}
	return false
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
	case "end":
		return fmt.Sprintf("E|end,%d,%d", ev.Seg, ev.T)
	case "fs":
		return fmt.Sprintf("E|fs,%s,%d", ev.Reason, ev.T)
	case "cfg":
		return fmt.Sprintf("E|cfg,%d,%d,%d", ev.SampleMS, ev.Batch, ev.T)
	case "err":
		return fmt.Sprintf("E|err,%s,%d", ev.Code, ev.T)
	case "ledc":
		return fmt.Sprintf("E|ledc,%d,%d,%d,%d", ev.Port, ev.DutyReg, ev.FreqHz, ev.T)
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

var infoKeys = [...]string{"proto", "fw", "sample_ms", "batch", "ports", "max_duty", "fs", "drops"}

// ParseInfo reads the info text sensor: `key=value` pairs separated by `;`, exactly the keys of infoKeys
// in that order. A missing proto, or a proto other than Proto, is refused first so a firmware of another
// generation is never read with this grammar.
func ParseInfo(line string) (Info, error) {
	if line == "" {
		return Info{}, refuse(ErrEmpty, "empty info text")
	}
	if len(line) > MaxInfo {
		return Info{}, refuse(ErrTooLong, "info text is %d bytes, over %d", len(line), MaxInfo)
	}
	if strings.HasSuffix(line, ";") {
		return Info{}, refuse(ErrTrailing, "trailing pair separator")
	}
	var keys, vals []string
	seen := map[string]bool{}
	for _, part := range strings.Split(line, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok || k == "" {
			return Info{}, refuse(ErrField, "info pair %q is not key=value", part)
		}
		if seen[k] {
			return Info{}, refuse(ErrDupKey, "info key %q appears twice", k)
		}
		seen[k] = true
		known := false
		for _, want := range infoKeys {
			known = known || k == want
		}
		if !known {
			return Info{}, refuse(ErrField, "unknown info key %q", k)
		}
		keys, vals = append(keys, k), append(vals, v)
	}
	if !seen["proto"] {
		return Info{}, refuse(ErrProto, "info text has no proto")
	}
	for i, k := range keys {
		if k == "proto" && vals[i] != strconv.Itoa(Proto) {
			return Info{}, refuse(ErrProto, "proto=%s, want %d", vals[i], Proto)
		}
	}
	if len(keys) != len(infoKeys) {
		return Info{}, refuse(ErrField, "info text has %d keys, want %d", len(keys), len(infoKeys))
	}
	for i, k := range keys {
		if k != infoKeys[i] {
			return Info{}, refuse(ErrField, "info key %q at position %d, want %q", k, i, infoKeys[i])
		}
	}
	in := Info{Proto: Proto}
	if !validFW(vals[1]) {
		return Info{}, refuse(ErrField, "fw %q is not 1..32 of [A-Za-z0-9._+-]", vals[1])
	}
	in.FW = vals[1]
	ms, err := parseUint(vals[2], 32, "sample_ms")
	if err != nil {
		return Info{}, err
	}
	batch, err := parseUint(vals[3], 32, "batch")
	if err != nil {
		return Info{}, err
	}
	if !cfgValid(ms, batch) {
		return Info{}, refuse(ErrRange, "sample_ms %d x batch %d outside the grammar", ms, batch)
	}
	in.SampleMS, in.Batch = int(ms), int(batch)
	ports, err := parseUint(vals[4], 32, "ports")
	if err != nil {
		return Info{}, err
	}
	if ports != Ports {
		return Info{}, refuse(ErrRange, "ports=%d, want %d", ports, Ports)
	}
	in.Ports = Ports
	maxDuty, err := parseUint(vals[5], 32, "max_duty")
	if err != nil {
		return Info{}, err
	}
	if maxDuty < 1 || maxDuty > MaxLevel {
		return Info{}, refuse(ErrRange, "max_duty %d outside 1..%d", maxDuty, MaxLevel)
	}
	in.MaxDuty = uint32(maxDuty)
	reason, at, ok := strings.Cut(vals[6], "@")
	if !ok || !validFSReason(reason, true) {
		return Info{}, refuse(ErrField, "fs %q is not <reason>@<t_us>", vals[6])
	}
	in.FSReason = reason
	if in.FST, err = parseInt64(at, "fs time"); err != nil {
		return Info{}, err
	}
	drops, err := parseUint(vals[7], 32, "drops")
	if err != nil {
		return Info{}, err
	}
	in.Drops = uint32(drops)
	return in, nil
}

func validFW(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '.' || c == '_' || c == '-' || c == '+'
		if !ok {
			return false
		}
	}
	return true
}

// FormatInfo renders the info text (the device side, used by the fake device).
func FormatInfo(in Info) string {
	return fmt.Sprintf("proto=%d;fw=%s;sample_ms=%d;batch=%d;ports=%d;max_duty=%d;fs=%s@%d;drops=%d",
		in.Proto, in.FW, in.SampleMS, in.Batch, in.Ports, in.MaxDuty, in.FSReason, in.FST, in.Drops)
}

// FormatX is the fail-safe-now command: all four ports to 100 %, queue cleared.
func FormatX() string { return "X" }

// FormatI asks the device to republish its info text.
func FormatI() string { return "I" }

// FormatC sets the sample period and the records per publish; the device accepts it only while idle.
func FormatC(sampleMS, batch int) (string, error) {
	if !cfgValid(sampleMS, batch) {
		return "", refuse(ErrRange, "sample_ms %d x batch %d outside the grammar", sampleMS, batch)
	}
	return fmt.Sprintf("C,%d,%d", sampleMS, batch), nil
}

// FormatD asks for a duty-register diagnostic event (the C6 backend only).
func FormatD(port int) (string, error) {
	if port < 1 || port > Ports {
		return "", refuse(ErrRange, "port %d outside 1..%d", port, Ports)
	}
	return fmt.Sprintf("D,%d", port), nil
}
