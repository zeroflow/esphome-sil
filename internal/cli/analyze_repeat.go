package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/pelletier/go-toml/v2"

	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// RepeatCmd is `sil fan-analyze repeat`.
type RepeatCmd struct {
	Fan        string   `arg:"" name:"fan.toml" help:"Fan file (schema 2 with a [tach] table): it supplies the tach and the thresholds that classify the sweep points."`
	Recordings []string `arg:"" name:"recording" help:"Two or more recordings (NDJSON) of the same plan, the repeats of one run."`
	Out        string   `required:"" name:"out" help:"Tolerance file to write (TOML, schema 1, provisional = false). It is refused (input_write_refused) when it is the fan or a recording, and (library_write_refused) when it resolves inside the fan library."`
}

// Run implements `sil fan-analyze repeat`: every ordered pair of the recordings is scored through the verify
// scorer and the rule of PD-05 turns the pair values into a tolerance (compare.DeriveTolerance). Nothing is
// written before every input has loaded and the derivation has succeeded.
func (c *RepeatCmd) Run(env *runEnv) error {
	if len(c.Recordings) < 2 {
		return apperr.Failed("invalid_argument", "repeat needs two or more recordings of the same plan", map[string]any{"recordings": len(c.Recordings)})
	}
	if err := checkLibraryPath(c.Out); err != nil {
		return err
	}
	inputs := []outInput{{"fan", c.Fan}}
	for _, r := range c.Recordings {
		inputs = append(inputs, outInput{"recording", r})
	}
	if err := checkOutNotInput(c.Out, inputs...); err != nil {
		return err
	}
	params, fanBytes, err := fanlib.LoadFile(c.Fan)
	if err != nil {
		return fanFileError(c.Fan, err)
	}
	recs := make([]*recording.Recording, 0, len(c.Recordings))
	for _, p := range c.Recordings {
		rec, err := recording.ReadFile(p)
		if err != nil {
			return recordingError(p, err)
		}
		recs = append(recs, rec)
	}

	rule := compare.CalibrationRule
	tol, der, err := compare.DeriveTolerance(recs, params, rule)
	if err != nil {
		var pm *compare.PlanMismatchError
		switch {
		case errors.Is(err, compare.ErrNoTach):
			return apperr.Failed("invalid_argument", err.Error(), map[string]any{"fan": c.Fan})
		case errors.As(err, &pm), errors.Is(err, compare.ErrNothingToScore), errors.Is(err, compare.ErrNotRepeats):
			return apperr.Failed("invalid_argument", "the recordings cannot be repeats of one plan: "+err.Error(), map[string]any{"recordings": c.Recordings})
		}
		return apperr.Infra("internal", "repeat failed: "+err.Error(), nil)
	}
	fanSum := sha256.Sum256(fanBytes)
	der.FanSHA256 = hex.EncodeToString(fanSum[:])

	data, err := compare.MarshalTolerance(tol, der.Header(rule))
	if err != nil {
		return apperr.Infra("internal", "repeat produced a tolerance file it cannot write: "+err.Error(), nil)
	}
	var file map[string]any
	if err := toml.Unmarshal(data, &file); err != nil {
		return apperr.Infra("internal", "repeat produced a tolerance file that is not TOML: "+err.Error(), nil)
	}
	if err := writeFileAtomic(c.Out, data); err != nil {
		return apperr.Infra("output_write_failed", fmt.Sprintf("cannot write %s: %v", c.Out, err), map[string]any{"out": c.Out})
	}
	sum := sha256.Sum256(data)
	env.result = map[string]any{
		"out": c.Out, "tolerance_sha256": hex.EncodeToString(sum[:]),
		"tolerance": file, "rule": rule, "derivation": der,
	}
	fmt.Fprintf(env.stderr, "repeat: wrote %s from %d recordings (%d pairs), sha256 %s; commit it before the hold-out is recorded (F-09)\n",
		c.Out, len(recs), len(der.Pairs), hex.EncodeToString(sum[:]))
	for _, f := range der.EmptyFamily {
		fmt.Fprintf(env.stderr, "repeat: family %s has no metric in any pair: its floor is the resolution and its k 0\n", f)
	}
	return nil
}
