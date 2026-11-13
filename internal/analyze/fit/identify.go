package fit

import (
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// Ident is the identifiability of one value: how much the fit objective rises, in noise variances, when
// the value is moved alone to either side of the fitted optimum (D-10).
type Ident struct {
	Path             string
	DeltaLo, DeltaHi float64
	Flat             bool
	Reason           string
}

// FlatDelta is the flatness threshold in noise variances (decision FLAT20).
const FlatDelta = 20

// Identify is not implemented yet.
func Identify(rec *recording.Recording, p model.Params, ppr int) ([]Ident, error) { return nil, nil }
