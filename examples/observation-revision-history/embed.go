package observationrevisionhistory

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns synthetic release history with an explicit cutoff.
func Fixture() (string, string) { return formula, sample }
