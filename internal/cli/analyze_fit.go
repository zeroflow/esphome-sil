package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/zeroflow/esphome-sil/internal/analyze/fit"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// FitCmd is `sil fan-analyze fit`.
type FitCmd struct {
	Recording    string `arg:"" name:"recording" help:"Recording (NDJSON) to fit."`
	Out          string `required:"" name:"out" help:"Fan file to write. It is refused (library_write_refused) when it resolves inside the shipped fan library or the active SIL_FAN_DIR (D-09): a fitted file is promoted by a reviewed change. It is also refused (input_write_refused) when it is the recording or the --base file."`
	Base         string `name:"base" help:"Fan file whose ppr and datasheet values are copied with their provenance (the recording cannot observe them). Without it the fitted file has no [datasheet] table (D-27) and ppr 2 is assumed."`
	ForceLibrary bool   `name:"force-library" help:"Allow --out inside the fan library (the result reports force_library true). Promotion stays a human step after the report has been reviewed (D-09)."`
	Tau2         bool   `name:"tau2" help:"Also fit a second lag dynamics.tau2_s (0.05..10 s) in series with tau_up/tau_down. Off by default: on a fan with short taus a free second lag trades with tau_up and the start delay."`
	LagSpeed     bool   `name:"lag-speed" help:"Also fit dynamics.lag_speed_exp (0..2), the exponent of a lag that grows at low speed: a running fan's lags are multiplied by (max_rpm / rpm)^k. Off by default."`
}

// Run implements `sil fan-analyze fit`. Nothing is written before the library guard has passed, every
// input has loaded and the fit has produced a file the strict loader accepts.
func (c *FitCmd) Run(env *runEnv) error {
	if !c.ForceLibrary {
		if err := checkLibraryPath(c.Out); err != nil {
			return err
		}
	}
	if err := checkOutNotInput(c.Out, outInput{"recording", c.Recording}, outInput{"base", c.Base}); err != nil {
		return err
	}
	rec, err := recording.ReadFile(c.Recording)
	if err != nil {
		return recordingError(c.Recording, err)
	}
	opts := fit.Options{Tau2: c.Tau2, LagSpeed: c.LagSpeed}
	var base any
	if c.Base != "" {
		bp, _, err := fanlib.LoadFile(c.Base)
		if err != nil {
			return fanFileError(c.Base, err)
		}
		opts.Base, base = &bp, c.Base
	}
	res, err := fit.Run(rec, opts)
	if err != nil {
		var pe *fit.ErrPlan
		if errors.As(err, &pe) {
			return apperr.Failed("invalid_argument", "the recording cannot be fitted: "+err.Error(), map[string]any{"recording": c.Recording})
		}
		return apperr.Infra("internal", "fit failed: "+err.Error(), nil)
	}
	data, err := fanlib.Marshal(res.Params)
	if err != nil {
		return apperr.Infra("internal", "fit produced a fan file the loader refuses: "+err.Error(), nil)
	}
	if err := writeFileAtomic(c.Out, data); err != nil {
		return apperr.Infra("output_write_failed", fmt.Sprintf("cannot write %s: %v", c.Out, err), map[string]any{"out": c.Out})
	}

	sum := sha256.Sum256(data)
	values := make([]map[string]any, 0, len(res.Params.Provenance))
	for _, e := range res.Params.Provenance {
		var src any
		if e.Source != "" {
			src = e.Source
		}
		values = append(values, map[string]any{"path": e.Path, "kind": e.Kind, "source": src})
	}
	unobservable := make([]map[string]any, 0, len(res.Unobservable))
	for _, f := range res.Unobservable {
		unobservable = append(unobservable, map[string]any{"path": f.Path, "reason": f.Reason})
	}
	warnings := make([]map[string]any, 0, len(res.Warnings))
	for _, w := range res.Warnings {
		warnings = append(warnings, map[string]any{"code": w.Code, "message": w.Message})
	}
	identifiability := make([]map[string]any, 0, len(res.Identifiability))
	for _, id := range res.Identifiability {
		identifiability = append(identifiability, map[string]any{"path": id.Path, "delta_lo": id.DeltaLo, "delta_hi": id.DeltaHi, "flat": id.Flat})
	}
	env.result = map[string]any{
		"out": c.Out, "fan_sha256": hex.EncodeToString(sum[:]), "recording_sha256": rec.SHA256, "base": base,
		"force_library": c.ForceLibrary, "values": values, "measured": nonNil(res.Measured), "copied": nonNil(res.Copied),
		"unobservable": unobservable, "identifiability": identifiability, "warnings": warnings,
	}
	fmt.Fprintf(env.stderr, "fit: wrote %s: measured %d, copied %d, unobservable %d; review the report before promoting it (D-09)\n",
		c.Out, len(res.Measured), len(res.Copied), len(res.Unobservable))
	for _, f := range res.Unobservable {
		fmt.Fprintf(env.stderr, "fit: unobservable %s: %s\n", f.Path, f.Reason)
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(env.stderr, "fit: warning %s: %s\n", w.Code, w.Message)
	}
	return nil
}

// nonNil is s, or an empty list for nil, so a JSON result never holds null where a list belongs.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
