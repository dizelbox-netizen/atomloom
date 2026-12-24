package syntheticevidenceauditlab

import _ "embed"

//go:embed formula.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the exact editable formula and synthetic inputs.
func Fixture() (string, string) { return formula, sample }
