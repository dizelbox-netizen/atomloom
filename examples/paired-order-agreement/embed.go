package pairedorderagreement

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the paired-order comparison and its synthetic input.
func Fixture() (string, string) { return formula, sample }
