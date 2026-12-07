package fanlib

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"
)

// syntheticArctic is the plain P12 as the library shipped it until Phase 8 (PD-01), kept byte for
// byte outside the library as the synthetic truth of the analyze, replay and engine tests. The sha256
// is the one testdata/fans-synthetic/README.md states, so a silent edit must fail here.
const (
	syntheticArcticPath = "../../testdata/fans-synthetic/arctic-p12-pwm-pst.toml"
	syntheticArcticSHA  = "e33c9afc7c6424afd0af5d5382187f5ff36ff35f13fa11f2e758c34024ed10a5"
)

func TestSyntheticArcticPinned(t *testing.T) {
	b, err := os.ReadFile(syntheticArcticPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != syntheticArcticSHA {
		t.Errorf("synthetic Arctic sha256 = %s, want %s (the shipped plain P12 bytes)", got, syntheticArcticSHA)
	}
	p, got, err := LoadFile(syntheticArcticPath)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if string(got) != string(b) {
		t.Error("LoadFile returned bytes that differ from the file")
	}
	if p.Schema != 2 || p.MinDuty != 0.05 || p.MaxRPM != 1800 {
		t.Errorf("synthetic Arctic = schema %d, MinDuty %v, MaxRPM %v, want schema 2, 0.05, 1800", p.Schema, p.MinDuty, p.MaxRPM)
	}
}
