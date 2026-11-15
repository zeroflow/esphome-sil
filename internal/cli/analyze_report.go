package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/analyze/report"
	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// ReportCmd is `sil fan-analyze report`.
type ReportCmd struct {
	Fan       string `arg:"" name:"fan.toml" help:"Fitted fan file (schema 2 with a [tach] table)."`
	Fit       string `required:"" name:"fit" help:"Recording the fan was fitted from."`
	Holdout   string `name:"holdout" help:"Hold-out recording the verdict is made on; without it the report says \"no verdict\"."`
	Base      string `name:"base" help:"Fan file the fit started from; adds the base-versus-fitted table."`
	Tolerance string `name:"tolerance" help:"A pre-registered tolerance file (TOML, schema 1); default the provisional built-in tolerance."`
	Out       string `required:"" name:"out" help:"report.html to write. It is refused (input_write_refused) when it is the fan, --fit, --holdout, --base or --tolerance file."`
}

// Run implements `sil fan-analyze report`: one self-contained HTML file, written atomically after every
// input has loaded. The exit is 0 whatever the verdict (D-18); the verdict is in the result and on stderr.
// The inputs are named in the report by base name and sha256 only (D-21). A hold-out recording with no
// segment verify can score is recording_invalid (exit 2, detail file = the hold-out); a fan without a [tach]
// table is invalid_argument naming the fan (exit 1); any other render or verify error is internal (exit 2),
// as for verify: it is a failure of the embedded assets or of the tool, not of an input (G-IN-03).
func (c *ReportCmd) Run(env *runEnv) error {
	if err := checkOutNotInput(c.Out, outInput{"fan", c.Fan}, outInput{"fit", c.Fit}, outInput{"holdout", c.Holdout},
		outInput{"base", c.Base}, outInput{"tolerance", c.Tolerance}); err != nil {
		return err
	}
	params, fanBytes, err := fanlib.LoadFile(c.Fan)
	if err != nil {
		return fanFileError(c.Fan, err)
	}
	fit, err := recording.ReadFile(c.Fit)
	if err != nil {
		return recordingError(c.Fit, err)
	}
	in := report.Input{
		Fan: params, FanName: filepath.Base(c.Fan), FanSHA256: sumHex(fanBytes),
		Fit: fit, FitName: filepath.Base(c.Fit), Tolerance: compare.DefaultTolerance, ToleranceName: "builtin",
		Version: toolVersion(),
	}
	if c.Holdout != "" {
		if in.Holdout, err = recording.ReadFile(c.Holdout); err != nil {
			return recordingError(c.Holdout, err)
		}
		in.HoldoutName = filepath.Base(c.Holdout)
	}
	if c.Base != "" {
		var base model.Params
		var raw []byte
		if base, raw, err = fanlib.LoadFile(c.Base); err != nil {
			return fanFileError(c.Base, err)
		}
		in.Base, in.BaseName, in.BaseSHA256 = &base, filepath.Base(c.Base), sumHex(raw)
	}
	if c.Tolerance != "" {
		if in.Tolerance, err = compare.LoadTolerance(c.Tolerance); err != nil {
			return toleranceError(c.Tolerance, err)
		}
		in.ToleranceName = filepath.Base(c.Tolerance)
	}

	page, verdict, err := renderReport(in)
	switch {
	case err == nil:
	case errors.Is(err, compare.ErrNothingToScore):
		// only the hold-out goes through Verify (D-18): it is the recording at fault, exit 2
		return recordingError(c.Holdout, &recording.Error{File: c.Holdout, Msg: err.Error()})
	case errors.Is(err, compare.ErrNoTach):
		return apperr.Failed("invalid_argument", err.Error(), map[string]any{"fan": c.Fan})
	default:
		return apperr.Infra("internal", "report failed: "+err.Error(), nil)
	}
	if err := writeFileAtomic(c.Out, page); err != nil {
		return apperr.Infra("output_write_failed", fmt.Sprintf("cannot write %s: %v", c.Out, err), map[string]any{"out": c.Out})
	}

	word, holdout := "none", any(nil)
	if verdict != nil {
		word, holdout = "pass", verdict.Holdout
		if !verdict.Pass {
			word = "fail"
		}
		if !verdict.Holdout {
			fmt.Fprintln(env.stderr, "report: in-sample: the fan was fitted from the hold-out recording, this is not a hold-out verdict")
		}
	}
	env.result = map[string]any{"out": c.Out, "report_sha256": sumHex(page), "verdict": word, "holdout": holdout}
	fmt.Fprintf(env.stderr, "report: wrote %s (verdict %s)\n", c.Out, verdictWord(verdict))
	return nil
}

// renderReport is report.RenderWithVerdict; a test replaces it to make the render fail.
var renderReport = report.RenderWithVerdict

// sumHex is the hex sha256 of b.
func sumHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// verdictWord is PASS, FAIL or none for the stderr line.
func verdictWord(v *compare.Verdict) string {
	switch {
	case v == nil:
		return "none"
	case v.Pass:
		return "PASS"
	}
	return "FAIL"
}
