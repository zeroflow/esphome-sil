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
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"time"
	"unicode"

	"github.com/zeroflow/esphome-sil/internal/model"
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
	maxDwellS      = 600
	// maxSpanUS bounds how far after the first cmd any line may lie: twice the plan cap, so a real board's
	// command overhead fits and a replay of the recording is at most 1.44 million ticks.
	maxSpanUS = 2 * maxPlanSeconds * 1_000_000
	// maxSeed is the largest seed a JSON number carries exactly (2^53-1).
	maxSeed = 1<<53 - 1
	// maxRPM bounds the board's own reading r.
	maxRPM = 100000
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

// ReadFile reads and validates the recording at path; the path labels every *Error. A regular file larger
// than 64 MiB is refused from its size without being read. A file that cannot be opened or read is returned
// as a plain error, not an *Error, so a caller can tell "unreadable" from "invalid".
func ReadFile(path string) (*Recording, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Mode().IsRegular() && fi.Size() > maxTotalBytes {
		return nil, &Error{File: path, Msg: "recording is larger than 64 MiB"}
	}
	return Read(f, path)
}

// Read reads and validates one recording; file labels the errors. The caps are checked in a fixed order
// (see the limits above): the file cap before any line is decoded, the line cap before a line is decoded,
// then the line rules, then the end-of-input rules. Each line is decoded strictly: an unknown or duplicate
// key, a missing key, a line that is not one JSON object or an unknown line kind is an *Error naming the
// line; so is a first line without a kind and a cmd line whose duty differs from its plan segment's by more
// than cmdDutyTol.
//
// A gzip stream (detected by its magic bytes) is decompressed transparently: the caps and recording_sha256
// apply to the decompressed bytes, so a recording and its gzip copy read to the same Recording.
func Read(r io.Reader, file string) (*Recording, error) {
	br := bufio.NewReader(r)
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		zr, err := gzip.NewReader(br)
		if err != nil {
			return nil, &Error{File: file, Msg: "gzip: " + err.Error()}
		}
		defer zr.Close()
		data, err := io.ReadAll(io.LimitReader(zr, maxTotalBytes+1))
		if err != nil && len(data) <= maxTotalBytes {
			return nil, &Error{File: file, Msg: "gzip: " + err.Error()}
		}
		return parse(data, file)
	}
	data, err := io.ReadAll(io.LimitReader(br, maxTotalBytes+1))
	if err != nil {
		return nil, err
	}
	return parse(data, file)
}

func parse(data []byte, file string) (*Recording, error) {
	if len(data) > maxTotalBytes {
		return nil, &Error{File: file, Msg: "recording is larger than 64 MiB"}
	}
	sum := sha256.Sum256(data)
	p := &parser{rec: &Recording{File: file, SHA256: hex.EncodeToString(sum[:])}}

	line := 0
	for pos := 0; pos < len(data); {
		var b []byte
		if i := bytes.IndexByte(data[pos:], '\n'); i < 0 {
			b, pos = data[pos:], len(data)
		} else {
			b, pos = data[pos:pos+i], pos+i+1
		}
		line++
		if len(b) > maxLineBytes {
			return nil, &Error{File: file, Line: line, Msg: "line is longer than 1 MiB"}
		}
		if err := p.add(line, b); err != nil {
			return nil, &Error{File: file, Line: line, Msg: err.Error()}
		}
	}
	if err := p.finish(line); err != nil {
		var le *lineError
		if errors.As(err, &le) {
			return nil, &Error{File: file, Line: le.line, Msg: le.msg}
		}
		return nil, err
	}
	return p.rec, nil
}

// lineError is an end-of-input problem with the line it is about (0 for the file as a whole).
type lineError struct {
	line int
	msg  string
}

func (e *lineError) Error() string { return e.msg }

// parser holds what the line rules need from the lines read so far.
type parser struct {
	rec      *Recording
	cmdLines []int // 1-based line of each cmd
	lastT    int64 // t_us of the previous cmd or sample line
	haveT    bool
	origin   int64 // t_us of the first cmd
	prevSeq  int64
	prevN    int64
}

// probe is the part of the header line read first: the kind and the schema.
type probe struct {
	K         *string `json:"k"`
	RecSchema *int    `json:"rec_schema"`
}

// bodyLine is a cmd or sample line with every key a pointer, so a missing key is told from a zero. One
// struct serves both kinds: a line is decoded once, and a key that belongs to the other kind is refused
// afterwards.
type bodyLine struct {
	K    *string  `json:"k"`
	Seg  *int     `json:"seg"`
	T    *int64   `json:"t_us"`
	Duty *float64 `json:"duty"`
	Seq  *int64   `json:"seq"`
	N    *int64   `json:"n"`
	R    *float64 `json:"r"`
}

// add decodes and checks one line.
func (p *parser) add(line int, b []byte) error {
	if len(bytes.TrimSpace(b)) == 0 {
		return errors.New("blank line")
	}
	if line == 1 {
		var pr probe
		if err := jsonv2.Unmarshal(b, &pr); err != nil {
			return fmt.Errorf("not a valid JSON object: %v", err)
		}
		return p.addHeader(b, pr)
	}
	var l bodyLine
	if err := strict(b, &l); err != nil {
		return explain(b, err)
	}
	if l.K == nil {
		return errors.New(`line has no "k"`)
	}
	switch *l.K {
	case "cmd":
		switch {
		case l.Seq != nil || l.N != nil || l.R != nil:
			return errors.New("a cmd line has a sample key (seq, n or r)")
		case l.Seg == nil:
			return errors.New(`cmd line has no "seg"`)
		case l.T == nil:
			return errors.New(`cmd line has no "t_us"`)
		case l.Duty == nil:
			return errors.New(`cmd line has no "duty"`)
		}
		return p.addCmd(line, Cmd{K: "cmd", Seg: *l.Seg, T: *l.T, Duty: *l.Duty})
	case "s":
		switch {
		case l.Seg != nil || l.Duty != nil:
			return errors.New("a sample line has a cmd key (seg or duty)")
		case l.Seq == nil:
			return errors.New(`sample line has no "seq"`)
		case l.T == nil:
			return errors.New(`sample line has no "t_us"`)
		case l.N == nil:
			return errors.New(`sample line has no "n"`)
		}
		return p.addSample(Sample{K: "s", Seq: *l.Seq, T: *l.T, N: *l.N, R: l.R})
	case "hdr":
		return errors.New("a second header line")
	}
	return fmt.Errorf("unknown line kind %q", *l.K)
}

// explain turns the error of the strict decode of a body line into the most useful message: a line that
// is not an object at all, a header line where a body line belongs, an unknown kind, or else the decoder's
// own message (unknown key, duplicate key, wrong type, trailing data).
func explain(b []byte, err error) error {
	var pr probe
	switch perr := jsonv2.Unmarshal(b, &pr); {
	case perr != nil:
		return fmt.Errorf("not a valid JSON object: %v", perr)
	case pr.K == nil:
		return errors.New(`line has no "k"`)
	case *pr.K == "hdr":
		return errors.New("a second header line")
	case *pr.K != "cmd" && *pr.K != "s":
		return fmt.Errorf("unknown line kind %q", *pr.K)
	}
	return err
}

// addHeader decodes and checks line 1. The line is checked for a kind before anything else, so a first
// line without one (`{}`, `null`, `{"rec_schema":1}`, `{"k":null,...}`) is a located refusal at line 1
// and never a nil dereference (T-06-22).
func (p *parser) addHeader(b []byte, pr probe) error {
	if pr.K == nil {
		return errors.New(`line has no "k"`)
	}
	if *pr.K != "hdr" {
		return fmt.Errorf(`first line must be the header (k "hdr"), found k %q`, *pr.K)
	}
	if pr.RecSchema == nil {
		return errors.New(`header has no "rec_schema"`)
	}
	if *pr.RecSchema != Schema {
		return fmt.Errorf("rec_schema %d is not supported; this sil reads %d", *pr.RecSchema, Schema)
	}
	h := &p.rec.Header
	if err := strict(b, h); err != nil {
		return err
	}
	for _, f := range []struct {
		name, v string
		max     int
	}{{"tool", h.Tool, 128}, {"board", h.Board, 64}, {"date", h.Date, 64}, {"esphome", h.ESPHome, 64}} {
		if err := checkText(f.name, f.v, f.max); err != nil {
			return err
		}
	}
	if h.Port < 1 || h.Port > 4 {
		return fmt.Errorf("port %d is outside 1..4", h.Port)
	}
	if err := ValidateSamplePeriod(h.SampleMS); err != nil {
		return err
	}
	if h.Seed != nil && *h.Seed > maxSeed {
		return fmt.Errorf("seed %d is above %d", *h.Seed, uint64(maxSeed))
	}
	if err := ValidatePlan(h.Plan, h.SampleMS); err != nil {
		return fmt.Errorf("plan: %w", err)
	}
	return nil
}

// cmdDutyTol is the largest difference between a cmd line's duty and the duty of the plan segment it
// names. 0.005 is half the 0.01 ramp step of the built-in plans, so a cmd can never stand for the
// neighbouring ramp step's duty, and it is wider than the 1/1024 quantisation of a 10-bit PWM that a real
// board may report. The comparison carries a 1e-9 float tolerance, like the dwell check of ValidatePlan.
const cmdDutyTol = 0.005

// addCmd checks and keeps one cmd line: a cmd line has the next segment number, a duty inside 0..1 and a
// duty within cmdDutyTol of the duty of the plan segment it names (the role and group of that segment come
// from the plan, so a cmd that disagrees with it would be scored as the wrong stimulus). The range check
// runs before the plan comparison, so an out-of-range duty keeps its range message.
func (p *parser) addCmd(line int, c Cmd) error {
	r := p.rec
	segs := len(r.Header.Plan.Segments)
	switch {
	case len(r.Cmds) >= segs:
		return fmt.Errorf("more cmd lines than the plan's %d segments", segs)
	case c.Seg != len(r.Cmds):
		return fmt.Errorf("cmd seg %d is not the next segment %d", c.Seg, len(r.Cmds))
	case math.IsNaN(c.Duty) || c.Duty < 0 || c.Duty > 1:
		return fmt.Errorf("cmd duty %g is outside 0..1", c.Duty)
	}
	if seg := r.Header.Plan.Segments[c.Seg]; math.Abs(c.Duty-seg.Duty) > cmdDutyTol+1e-9 {
		return fmt.Errorf("cmd duty %g differs from the plan's %g for segment %d (cmd seg %d) by more than %g",
			c.Duty, seg.Duty, c.Seg+1, c.Seg, cmdDutyTol)
	}
	if err := p.checkTime(c.T); err != nil {
		return err
	}
	if len(r.Cmds) == 0 {
		p.origin = c.T
	}
	p.lastT, p.haveT = c.T, true
	r.Cmds = append(r.Cmds, c)
	p.cmdLines = append(p.cmdLines, line)
	return nil
}

// addSample checks and keeps one sample line.
func (p *parser) addSample(s Sample) error {
	r := p.rec
	n := len(r.Samples)
	switch {
	case len(r.Cmds) == 0:
		return errors.New("sample before the first cmd line")
	case n >= maxSamples:
		return fmt.Errorf("more than %d samples", maxSamples)
	case s.Seq < 0:
		return fmt.Errorf("seq %d is negative", s.Seq)
	case s.N < 0:
		return fmt.Errorf("n %d is negative", s.N)
	case s.R != nil && (math.IsNaN(*s.R) || math.IsInf(*s.R, 0) || *s.R < 0 || *s.R > maxRPM):
		return fmt.Errorf("r %g is outside 0..%d", *s.R, maxRPM)
	}
	if err := p.checkTime(s.T); err != nil {
		return err
	}
	if n > 0 {
		prev := r.Samples[n-1]
		switch {
		case s.T <= prev.T:
			return errors.New("sample t_us does not increase")
		case s.Seq <= prev.Seq:
			return fmt.Errorf("seq %d does not increase (previous %d)", s.Seq, prev.Seq)
		case s.N < prev.N:
			return fmt.Errorf("n decreases from %d to %d", prev.N, s.N)
		}
		r.Gaps += int(s.Seq - prev.Seq - 1)
	}
	p.lastT = s.T
	r.Samples = append(r.Samples, s)
	return nil
}

// checkTime applies the time rules shared by cmd and sample lines: not negative, not earlier than the
// previous line, within maxSpanUS of the first cmd.
func (p *parser) checkTime(t int64) error {
	switch {
	case t < 0:
		return fmt.Errorf("t_us %d is negative", t)
	case p.haveT && t < p.lastT:
		return fmt.Errorf("t_us %d is earlier than the previous line's %d", t, p.lastT)
	case len(p.rec.Cmds) > 0 && t-p.origin > maxSpanUS:
		return errors.New("t_us is more than 4 h after the first cmd")
	}
	return nil
}

// finish applies the end-of-input rules; last is the number of the last line.
func (p *parser) finish(last int) error {
	r := p.rec
	segs := len(r.Header.Plan.Segments)
	switch {
	case last == 0:
		return &lineError{msg: "recording is empty"}
	case len(r.Cmds) == 0:
		return &lineError{msg: "recording has no cmd line"}
	case len(r.Samples) == 0:
		return &lineError{msg: "recording has no sample (s) line"}
	case len(r.Cmds) < segs:
		return &lineError{line: last, msg: fmt.Sprintf("the recording ends after segment %d of %d (truncated)", len(r.Cmds), segs)}
	}
	for i, c := range r.Cmds {
		to := r.Samples[len(r.Samples)-1].T
		if i+1 < len(r.Cmds) {
			to = r.Cmds[i+1].T
		}
		k := sort.Search(len(r.Samples), func(k int) bool { return r.Samples[k].T > c.T })
		if k == len(r.Samples) || r.Samples[k].T > to {
			return &lineError{line: p.cmdLines[i], msg: fmt.Sprintf("segment %d (cmd seg %d) has no sample inside its span", i+1, c.Seg)}
		}
	}
	return nil
}

// strict decodes b into v with encoding/json/v2: an unknown key, a duplicate key (v1 would keep the last),
// invalid UTF-8 and trailing data after the object are all refused.
func strict(b []byte, v any) error {
	return jsonv2.Unmarshal(b, v, jsonv2.RejectUnknownMembers(true))
}

// checkText checks a header or plan string: 1..max bytes and no control character.
func checkText(name, v string, max int) error {
	switch {
	case v == "":
		return fmt.Errorf("%s is empty", name)
	case len(v) > max:
		return fmt.Errorf("%s is %d bytes, at most %d", name, len(v), max)
	case slices.ContainsFunc([]rune(v), unicode.IsControl):
		return fmt.Errorf("%s holds a control character", name)
	}
	return nil
}

// Span is one plan segment as it was run: the device time range [From, To) its duty held, in
// microseconds. To is the next cmd's time; the last span ends at the last sample. Duty is the plan
// segment's duty: metric names, roles, grids and the from-rest test read it, so a board that applies a
// quantised duty (D-17) still gives the plan-named metrics (G-WR-03, D-12). CmdDuty is the duty on the
// cmd line, what the board applied; the replay uses it (see Script).
type Span struct {
	Seg      int
	Role     string
	Duty     float64
	CmdDuty  float64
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
		out[i] = Span{Seg: c.Seg, Role: seg.Role, Duty: seg.Duty, CmdDuty: c.Duty, Group: seg.Group, From: c.T, To: to}
	}
	return out
}

// Origin is the device time of the first cmd, in microseconds: time zero of the replay.
func (r *Recording) Origin() int64 { return r.Cmds[0].T }

// Script is the command timeline for a replay: each cmd's time relative to Origin and its duty as the
// board applied it, so the model sees what the plant saw.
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

var groupRE = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// tickMS is model.Tick in milliseconds, the grain of the model and of every dwell.
const tickMS = int(model.Tick / time.Millisecond)

// ValidateSamplePeriod accepts a sample period in ms of 10..10000 that is a whole multiple of model.Tick.
func ValidateSamplePeriod(ms int) error {
	if ms < 10 || ms > 10000 || ms%tickMS != 0 {
		return fmt.Errorf("sample period %d ms must be a multiple of %d ms (the model tick) between 10 and 10000 ms", ms, tickMS)
	}
	return nil
}

// ValidatePlan checks a plan against the rules of the format: a name of 1..64 bytes, 1..2000 segments of a
// known role, a duty in [0, 1], a dwell_s above 0 and at most 600 that is a whole multiple of model.Tick
// (a 1e-9 tolerance on the float), a group of at most 32 bytes of [a-z0-9_], and at most 2 h of plan in
// all. A nonzero sampleMS is checked with ValidateSamplePeriod first and every dwell must then be at least
// one sample period long; 0 skips both. The first broken rule is returned as a *PlanRuleError.
func ValidatePlan(p Plan, sampleMS int) error {
	fail := func(seg int, format string, args ...any) error {
		return &PlanRuleError{Segment: seg, Msg: fmt.Sprintf(format, args...)}
	}
	if sampleMS != 0 {
		if err := ValidateSamplePeriod(sampleMS); err != nil {
			return fail(0, "%s", err)
		}
	}
	if err := checkText("plan name", p.Name, 64); err != nil {
		return fail(0, "%s", err)
	}
	switch n := len(p.Segments); {
	case n == 0:
		return fail(0, "plan has no segments")
	case n > maxSegments:
		return fail(0, "plan has %d segments, at most %d", n, maxSegments)
	}
	ticks := 0
	for i, s := range p.Segments {
		k := i + 1
		switch {
		case !slices.Contains(Roles, s.Role):
			return fail(k, "role %q is not one of %v", s.Role, Roles)
		case math.IsNaN(s.Duty) || s.Duty < 0 || s.Duty > 1:
			return fail(k, "duty %g is outside 0..1", s.Duty)
		case math.IsNaN(s.DwellS) || math.IsInf(s.DwellS, 0):
			return fail(k, "dwell_s must be a finite number")
		case s.DwellS <= 0:
			return fail(k, "dwell_s %g must be above 0", s.DwellS)
		case s.DwellS > maxDwellS:
			return fail(k, "dwell_s %g is above the %d s maximum", s.DwellS, maxDwellS)
		case s.Group != "" && !groupRE.MatchString(s.Group):
			return fail(k, "group %q must be 1..32 bytes of [a-z0-9_]", s.Group)
		}
		t := s.DwellS * 1000 / float64(tickMS)
		if math.Abs(t-math.Round(t)) > 1e-9 {
			return fail(k, "dwell_s %g is not a multiple of %d ms (the model tick)", s.DwellS, tickMS)
		}
		if sampleMS != 0 && math.Round(s.DwellS*1000) < float64(sampleMS) {
			return fail(k, "dwell_s %g is shorter than the sample period of %d ms", s.DwellS, sampleMS)
		}
		ticks += int(math.Round(t))
	}
	if ticks > maxPlanSeconds*1000/tickMS {
		return fail(0, "plan lasts %g s, more than 2 h (%d s)", float64(ticks*tickMS)/1000, maxPlanSeconds)
	}
	return nil
}
