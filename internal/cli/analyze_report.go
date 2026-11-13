package cli

import "github.com/zeroflow/esphome-sil/internal/apperr"

// ReportCmd is `sil fan-analyze report`.
type ReportCmd struct {
	Fan       string `arg:"" name:"fan.toml" help:"Fitted fan file (schema 2 with a [tach] table)."`
	Fit       string `required:"" name:"fit" help:"Recording the fan was fitted from."`
	Holdout   string `name:"holdout" help:"Hold-out recording the verdict is made on; without it the report says \"no verdict\"."`
	Base      string `name:"base" help:"Fan file the fit started from; adds the base-versus-fitted table."`
	Tolerance string `name:"tolerance" help:"A pre-registered tolerance file (TOML, schema 1); default the provisional built-in tolerance."`
	Out       string `required:"" name:"out" help:"report.html to write."`
}

// Run is not implemented yet.
func (c *ReportCmd) Run(env *runEnv) error {
	return apperr.Failed("invalid_argument", "report is not implemented", nil)
}
