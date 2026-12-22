package capacitypolicyversions

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the authored capacity comparison and synthetic input.
func Fixture() (string, string) { return formula, sample }
