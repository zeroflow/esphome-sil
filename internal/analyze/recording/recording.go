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
	"encoding/json"
	"fmt"
	"io"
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
