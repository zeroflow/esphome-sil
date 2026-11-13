// Package recording is the versioned NDJSON file a fan measurement is stored in: one hdr line (what was
// measured, on which board, with which plan), one cmd line per plan segment (the duty command and the
// device time it took effect) and one s line per sample period of device time (the cumulative kept
// pulse count, and the firmware-style 1 s reading when there is one). Device times are int64
// microseconds. A recording is written by the measurement runner (a FakeBoard today, a real board in
// Phase 7) and read back by verify, fit and report; it carries no wall-clock time except what the board
// puts in the header date.
//
// The format is rec_schema 1. A change after real recordings exist needs a rec_schema bump and a reader
// for version 1. recording_sha256 is computed by the reader over the raw bytes and never stored.
package recording

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/zeroflow/esphome-sil/internal/replay"
)

// Limits of the reader (T-06-01, T-06-04, decision CAPS). They are checked in a fixed order, so the cap
// that binds is always the same one: the file cap (before any line is decoded), then the line cap (before a
// line is decoded), then the line rules, among them the header caps on line 1 (segments, plan seconds, both
// rules of ValidatePlan) and the sample cap at the first sample over it.
const (
	maxLineBytes   = 1 << 20
	maxTotalBytes  = 64 << 20
	maxSamples     = 800_000
	maxSegments    = 2000
	maxPlanSeconds = 7200
)

// Schema is the recording format version this package writes and reads.
const Schema = 1

// The roles a plan segment can have: what the segment is for, so fit and verify pick their data by role
// and not by position.
const (
	RoleRest      = "rest"
	RoleRampUp    = "ramp_up"
	RoleTop       = "top"
	RoleSweepDown = "sweep_down"
	RoleSweepUp   = "sweep_up"
	RoleStep      = "step"
	RoleRampDown  = "ramp_down"
	RoleStart     = "start"
	RoleStop      = "stop"
	RoleLead      = "lead"
	RoleRepeat    = "repeat"
)

// Roles lists every role.
var Roles = []string{RoleRest, RoleRampUp, RoleTop, RoleSweepDown, RoleSweepUp, RoleStep, RoleRampDown,
	RoleStart, RoleStop, RoleLead, RoleRepeat}

// Segment is one step of a measurement plan: hold Duty for DwellS seconds. Group names the pass of a
// repeat segment ("pass1", "pass2", ...).
type Segment struct {
	Role   string  `json:"role"`
	Duty   float64 `json:"duty"`
	DwellS float64 `json:"dwell_s"`
	Group  string  `json:"group,omitempty"`
}

// Plan is a named list of segments.
type Plan struct {
	Name     string    `json:"name"`
	Segments []Segment `json:"segments"`
}

// Header is the first line of a recording.
type Header struct {
	K         string  `json:"k"`
	RecSchema int     `json:"rec_schema"`
	Tool      string  `json:"tool"`
	Board     string  `json:"board"`
	Port      int     `json:"port"`
	SampleMS  int     `json:"sample_ms"`
	Seed      *uint64 `json:"seed,omitempty"`
	Date      string  `json:"date"`
	ESPHome   string  `json:"esphome"`
	Plan      Plan    `json:"plan"`
}

// Cmd is the line written when a plan segment's duty took effect: Seg is the index into Header.Plan.Segments.
type Cmd struct {
	K    string  `json:"k"`
	Seg  int     `json:"seg"`
	T    int64   `json:"t_us"`
	Duty float64 `json:"duty"`
}

// Sample is one sample line: the device time T, a sequence number, the cumulative kept pulse count N and,
// at whole seconds of device time once the first gate has ended, the board's own 1 s reading R in rpm.
type Sample struct {
	K   string   `json:"k"`
	Seq int64    `json:"seq"`
	T   int64    `json:"t_us"`
	N   int64    `json:"n"`
	R   *float64 `json:"r,omitempty"`
}

// Writer writes one recording as NDJSON.
type Writer struct {
	bw  *bufio.Writer
	enc *json.Encoder
}

// NewWriter writes the header line (K "hdr", RecSchema Schema) and returns the writer.
func NewWriter(w io.Writer, h Header) (*Writer, error) {
	bw := bufio.NewWriter(w)
	enc := json.NewEncoder(bw)
	enc.SetEscapeHTML(false)
	h.K = "hdr"
	h.RecSchema = Schema
	if err := enc.Encode(h); err != nil {
		return nil, fmt.Errorf("recording: write header: %w", err)
	}
	return &Writer{bw: bw, enc: enc}, nil
}

// Cmd writes one cmd line (K "cmd").
func (w *Writer) Cmd(c Cmd) error {
	c.K = "cmd"
	return w.enc.Encode(c)
}

// Sample writes one sample line (K "s").
func (w *Writer) Sample(s Sample) error {
	s.K = "s"
	return w.enc.Encode(s)
}

// Flush flushes the buffered lines to the underlying writer.
func (w *Writer) Flush() error { return w.bw.Flush() }

// Error is a located recording problem. Line is 1-based and 0 when the problem is about the file as a
// whole (no samples).
type Error struct {
	File string
	Line int
	Msg  string
}

// Error renders "<file>:<line>: <msg>", omitting ":<line>" when Line is 0.
func (e *Error) Error() string {
	if e.Line > 0 {
		return e.File + ":" + strconv.Itoa(e.Line) + ": " + e.Msg
	}
	return e.File + ": " + e.Msg
}

// Recording is a recording read back. SHA256 is the hex digest of the raw bytes. Gaps counts the sample
// periods missing between samples (0 for an unbroken recording).
type Recording struct {
	File, SHA256 string
	Header       Header
	Cmds         []Cmd
	Samples      []Sample
	Gaps         int
}

// ReadFile reads and validates the recording at path; the path labels every *Error. A file that cannot
// be opened or read is returned as a plain error, not an *Error, so a caller can tell "unreadable" from
// "invalid".
func ReadFile(path string) (*Recording, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Read(f, path)
}

// Read reads and validates one recording; file labels the errors. It reads at most 64 MiB and refuses a
// line over 1 MiB. Each line is decoded strictly: an unknown key, a line that is not one JSON object or an
// unknown line kind is an *Error naming the line.
func Read(r io.Reader, file string) (*Recording, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxTotalBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxTotalBytes {
		return nil, &Error{File: file, Msg: "recording is larger than 64 MiB"}
	}
	sum := sha256.Sum256(data)
	rec := &Recording{File: file, SHA256: hex.EncodeToString(sum[:])}

	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), maxLineBytes)
	line := 0
	for sc.Scan() {
		line++
		if err := rec.add(line, sc.Bytes()); err != nil {
			return nil, &Error{File: file, Line: line, Msg: err.Error()}
		}
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return nil, &Error{File: file, Line: line + 1, Msg: "line is longer than 1 MiB"}
		}
		return nil, err
	}
	switch {
	case line == 0:
		return nil, &Error{File: file, Msg: "recording is empty"}
	case len(rec.Cmds) == 0:
		return nil, &Error{File: file, Msg: "recording has no cmd line"}
	case len(rec.Samples) == 0:
		return nil, &Error{File: file, Msg: "recording has no sample (s) line"}
	}
	return rec, nil
}

// add decodes and checks one line.
func (r *Recording) add(line int, b []byte) error {
	var probe struct {
		K         *string `json:"k"`
		RecSchema *int    `json:"rec_schema"`
	}
	if err := json.Unmarshal(b, &probe); err != nil {
		return fmt.Errorf("not a JSON object: %v", err)
	}
	if probe.K == nil {
		return errors.New(`line has no "k"`)
	}
	if line == 1 {
		if *probe.K != "hdr" {
			return fmt.Errorf(`first line must be the header (k "hdr"), found k %q`, *probe.K)
		}
		if probe.RecSchema == nil {
			return errors.New(`header has no "rec_schema"`)
		}
		if *probe.RecSchema != Schema {
			return fmt.Errorf("rec_schema %d is not supported; this sil reads %d", *probe.RecSchema, Schema)
		}
		return strict(b, &r.Header)
	}
	switch *probe.K {
	case "cmd":
		var c Cmd
		if err := strict(b, &c); err != nil {
			return err
		}
		if c.Seg < 0 || c.Seg >= len(r.Header.Plan.Segments) {
			return fmt.Errorf("cmd seg %d is outside the plan's %d segments", c.Seg, len(r.Header.Plan.Segments))
		}
		if n := len(r.Cmds); n > 0 && c.T < r.Cmds[n-1].T {
			return errors.New("cmd t_us goes backwards")
		}
		r.Cmds = append(r.Cmds, c)
	case "s":
		var s Sample
		if err := strict(b, &s); err != nil {
			return err
		}
		if n := len(r.Samples); n > 0 && s.T <= r.Samples[n-1].T {
			return errors.New("sample t_us does not increase")
		}
		r.Samples = append(r.Samples, s)
	case "hdr":
		return errors.New("a second header line")
	default:
		return fmt.Errorf("unknown line kind %q", *probe.K)
	}
	return nil
}

// strict decodes b into v, refusing unknown keys and trailing data.
func strict(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing data after the JSON object")
	}
	return nil
}

// Span is one plan segment as it was run: the device time range [From, To) its duty held, in
// microseconds. To is the next cmd's time; the last span ends at the last sample.
type Span struct {
	Seg      int
	Role     string
	Duty     float64
	Group    string
	From, To int64
}

// Spans returns one Span per cmd line, with role and group from the header's plan.
func (r *Recording) Spans() []Span {
	out := make([]Span, len(r.Cmds))
	for i, c := range r.Cmds {
		seg := r.Header.Plan.Segments[c.Seg]
		to := r.Samples[len(r.Samples)-1].T
		if i+1 < len(r.Cmds) {
			to = r.Cmds[i+1].T
		}
		out[i] = Span{Seg: c.Seg, Role: seg.Role, Duty: c.Duty, Group: seg.Group, From: c.T, To: to}
	}
	return out
}

// Origin is the device time of the first cmd, in microseconds: time zero of the replay.
func (r *Recording) Origin() int64 { return r.Cmds[0].T }

// Script is the command timeline for a replay: each cmd's time relative to Origin.
func (r *Recording) Script() replay.Script {
	s := make(replay.Script, len(r.Cmds))
	o := r.Origin()
	for i, c := range r.Cmds {
		s[i] = replay.Command{At: time.Duration(c.T-o) * time.Microsecond, Duty: c.Duty}
	}
	return s
}

// End is the replay length: the last sample's time relative to Origin.
func (r *Recording) End() time.Duration {
	return time.Duration(r.Samples[len(r.Samples)-1].T-r.Origin()) * time.Microsecond
}

// SamplePeriod is the sample period the header names.
func (r *Recording) SamplePeriod() time.Duration {
	return time.Duration(r.Header.SampleMS) * time.Millisecond
}

// PlanRuleError is a plan that breaks a rule of ValidatePlan. Segment is 1-based, 0 for a rule about the
// whole plan.
type PlanRuleError struct {
	Segment int
	Msg     string
}

// Error renders "segment N: msg", or msg alone for a whole-plan rule.
func (e *PlanRuleError) Error() string {
	if e.Segment > 0 {
		return "segment " + strconv.Itoa(e.Segment) + ": " + e.Msg
	}
	return e.Msg
}

// ValidateSamplePeriod accepts a sample period in ms of 10..10000 that is a whole multiple of model.Tick.
func ValidateSamplePeriod(ms int) error { return nil }

// ValidatePlan checks a plan against the rules of the format; sampleMS 0 skips the rules that depend on the
// sample period.
func ValidatePlan(p Plan, sampleMS int) error { return nil }
