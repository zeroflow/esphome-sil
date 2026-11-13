package compare

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"

	"github.com/pelletier/go-toml/v2"

	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// maxToleranceBytes caps a tolerance file (T-06-11).
const maxToleranceBytes = 64 << 10

// ToleranceSchema is the tolerance file format version.
const ToleranceSchema = 1

// ToleranceError is a problem with a tolerance file: the file, and the line and column of the key at fault
// when the decoder knows them (0 otherwise).
type ToleranceError struct {
	File      string
	Line, Col int
	Msg       string
}

func (e *ToleranceError) Error() string {
	switch {
	case e.Line > 0 && e.Col > 0:
		return fmt.Sprintf("%s:%d:%d: %s", e.File, e.Line, e.Col, e.Msg)
	case e.Line > 0:
		return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg)
	}
	return e.File + ": " + e.Msg
}

// The tolerance file as decoded: every key a pointer, so a missing key is told from a zero.
type rawTolerance struct {
	Schema      *int  `toml:"schema"`
	Provisional *bool `toml:"provisional"`
	Steady      *struct {
		FloorRPM        *float64 `toml:"floor_rpm"`
		FloorRel        *float64 `toml:"floor_rel"`
		K               *float64 `toml:"k"`
		ThresholdMargin *float64 `toml:"threshold_margin"`
		NearFloorRPM    *float64 `toml:"near_floor_rpm"`
		NearFloorRel    *float64 `toml:"near_floor_rel"`
		NearK           *float64 `toml:"near_k"`
	} `toml:"steady"`
	SteadyBias *struct {
		FloorRel *float64 `toml:"floor_rel"`
		K        *float64 `toml:"k"`
	} `toml:"steady_bias"`
	T90 *struct {
		FloorS     *float64 `toml:"floor_s"`
		FloorRel   *float64 `toml:"floor_rel"`
		K          *float64 `toml:"k"`
		MinStepRPM *float64 `toml:"min_step_rpm"`
	} `toml:"t90"`
	StartLatency *struct {
		FloorS *float64 `toml:"floor_s"`
		K      *float64 `toml:"k"`
	} `toml:"start_latency"`
	Duty *struct {
		Floor *float64 `toml:"floor"`
		K     *float64 `toml:"k"`
	} `toml:"duty"`
	DutyRMS *struct {
		FloorRPM *float64 `toml:"floor_rpm"`
		K        *float64 `toml:"k"`
	} `toml:"duty_rms"`
	RMS *struct {
		FloorRPM *float64 `toml:"floor_rpm"`
		K        *float64 `toml:"k"`
	} `toml:"rms"`
}

// toleranceKey is one number of a tolerance file: its dotted name, where it goes and its allowed range.
type toleranceKey struct {
	name     string
	val      *float64 // nil when the key is missing
	dst      *float64
	min, max float64
}

// LoadTolerance reads a pre-registered tolerance from a strict TOML file (D-15): schema 1, provisional, and
// the tables [steady], [steady_bias], [t90], [start_latency], [duty], [duty_rms] and [rms], every key
// required. Unknown keys, wrong types, a missing key, a non-finite or out-of-range value and a file of more
// than 64 KiB are refused with a *ToleranceError. The result's Source is path and its SHA256 the hex sha256
// of the file bytes, so a verdict names exactly the file it was judged against. start_latency.k is required
// but must be 0: start_latency has no repeatability, its limit is floor_s alone (WR-03).
func LoadTolerance(path string) (Tolerance, error) {
	fail := func(line, col int, format string, args ...any) (Tolerance, error) {
		return Tolerance{}, &ToleranceError{File: path, Line: line, Col: col, Msg: fmt.Sprintf(format, args...)}
	}
	f, err := os.Open(path)
	if err != nil {
		return Tolerance{}, fmt.Errorf("cannot read tolerance file: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	switch {
	case err != nil:
		return Tolerance{}, fmt.Errorf("cannot read tolerance file: %w", err)
	case !fi.Mode().IsRegular():
		return fail(0, 0, "tolerance file is not a regular file")
	case fi.Size() > maxToleranceBytes:
		return fail(0, 0, "tolerance file is larger than 64 KiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxToleranceBytes+1))
	switch {
	case err != nil:
		return Tolerance{}, fmt.Errorf("cannot read tolerance file: %w", err)
	case len(data) > maxToleranceBytes:
		return fail(0, 0, "tolerance file is larger than 64 KiB")
	}

	var raw rawTolerance
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		var fe *fanlib.Error
		if errors.As(fanlib.LocateTOMLError(path, err), &fe) {
			return fail(fe.Line, fe.Col, "%s", fe.Msg)
		}
		return fail(0, 0, "%v", err)
	}
	switch {
	case raw.Schema == nil:
		return fail(0, 0, "missing required key schema")
	case *raw.Schema != ToleranceSchema:
		return fail(0, 0, "schema %d is not supported, this tool reads schema %d", *raw.Schema, ToleranceSchema)
	case raw.Provisional == nil:
		return fail(0, 0, "missing required key provisional")
	}

	var tol Tolerance
	sum := sha256.Sum256(data)
	tol.Source, tol.SHA256, tol.Provisional = path, hex.EncodeToString(sum[:]), *raw.Provisional

	const (
		rpmMax = 100000
		sMax   = 600
		kMax   = 100
	)
	var keys []toleranceKey
	add := func(name string, val *float64, dst *float64, max float64) {
		keys = append(keys, toleranceKey{name: name, val: val, dst: dst, min: 0, max: max})
	}

	// A missing table reads as all its keys missing: the first one is named.
	if s := raw.Steady; s != nil {
		add("steady.floor_rpm", s.FloorRPM, &tol.Steady.FloorRPM, rpmMax)
		add("steady.floor_rel", s.FloorRel, &tol.Steady.FloorRel, 1)
		add("steady.k", s.K, &tol.Steady.K, kMax)
		add("steady.threshold_margin", s.ThresholdMargin, &tol.Steady.ThresholdMargin, 0.5)
		add("steady.near_floor_rpm", s.NearFloorRPM, &tol.Steady.NearFloorRPM, rpmMax)
		add("steady.near_floor_rel", s.NearFloorRel, &tol.Steady.NearFloorRel, 1)
		add("steady.near_k", s.NearK, &tol.Steady.NearK, kMax)
	} else {
		return fail(0, 0, "missing required key steady.floor_rpm")
	}
	if s := raw.SteadyBias; s != nil {
		add("steady_bias.floor_rel", s.FloorRel, &tol.SteadyBias.FloorRel, 1)
		add("steady_bias.k", s.K, &tol.SteadyBias.K, kMax)
	} else {
		return fail(0, 0, "missing required key steady_bias.floor_rel")
	}
	if s := raw.T90; s != nil {
		add("t90.floor_s", s.FloorS, &tol.T90.FloorS, sMax)
		add("t90.floor_rel", s.FloorRel, &tol.T90.FloorRel, 1)
		add("t90.k", s.K, &tol.T90.K, kMax)
		add("t90.min_step_rpm", s.MinStepRPM, &tol.T90.MinStepRPM, rpmMax)
	} else {
		return fail(0, 0, "missing required key t90.floor_s")
	}
	if s := raw.StartLatency; s != nil {
		add("start_latency.floor_s", s.FloorS, &tol.StartLatency.FloorS, sMax)
		add("start_latency.k", s.K, &tol.StartLatency.K, kMax)
	} else {
		return fail(0, 0, "missing required key start_latency.floor_s")
	}
	if s := raw.Duty; s != nil {
		add("duty.floor", s.Floor, &tol.Duty.Floor, 1)
		add("duty.k", s.K, &tol.Duty.K, kMax)
	} else {
		return fail(0, 0, "missing required key duty.floor")
	}
	if s := raw.DutyRMS; s != nil {
		add("duty_rms.floor_rpm", s.FloorRPM, &tol.DutyRMS.FloorRPM, rpmMax)
		add("duty_rms.k", s.K, &tol.DutyRMS.K, kMax)
	} else {
		return fail(0, 0, "missing required key duty_rms.floor_rpm")
	}
	if s := raw.RMS; s != nil {
		add("rms.floor_rpm", s.FloorRPM, &tol.RMS.FloorRPM, rpmMax)
		add("rms.k", s.K, &tol.RMS.K, kMax)
	} else {
		return fail(0, 0, "missing required key rms.floor_rpm")
	}
	for _, k := range keys {
		switch {
		case k.val == nil:
			return fail(0, 0, "missing required key %s", k.name)
		case math.IsNaN(*k.val) || math.IsInf(*k.val, 0):
			return fail(0, 0, "%s must be a finite number", k.name)
		case k.name == "start_latency.k" && *k.val != 0:
			return fail(0, 0, "start_latency.k = %g is not allowed: start_latency has no repeatability (the repeat block holds no start from rest), so its limit is floor_s alone; set start_latency.k = 0", *k.val)
		case *k.val < k.min || *k.val > k.max:
			return fail(0, 0, "%s = %g is outside 0 to %g", k.name, *k.val, k.max)
		}
		*k.dst = *k.val
	}
	return tol, nil
}
