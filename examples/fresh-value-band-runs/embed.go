package freshvaluebandruns

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the value-band run formula and synthetic measurements.
func Fixture() (string, string) { return formula, sample }
