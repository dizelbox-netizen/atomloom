package captiontimingsummary

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the authored native chain and synthetic cue timings.
func Fixture() (string, string) { return formula, sample }
