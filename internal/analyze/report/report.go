// Package report renders the self-contained report.html of `sil fan-analyze report`.
package report

import (
	"github.com/zeroflow/esphome-sil/internal/analyze/compare"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// Input is everything a report is made of. Every *Name is a file base name chosen by the caller.
type Input struct {
	Fan                  model.Params
	FanName, FanSHA256   string
	Fit                  *recording.Recording
	FitName              string
	Holdout              *recording.Recording
	HoldoutName          string
	Base                 *model.Params
	BaseName, BaseSHA256 string
	Tolerance            compare.Tolerance
	ToleranceName        string
	Version              string
}

// Render is not implemented yet.
func Render(in Input) ([]byte, error) {
	b, _, err := RenderWithVerdict(in)
	return b, err
}

// RenderWithVerdict is not implemented yet.
func RenderWithVerdict(in Input) ([]byte, *compare.Verdict, error) { return nil, nil, nil }
