package staticstockchangechart

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the editable chart formula and its synthetic CSV sample.
func Fixture() (string, string) { return formula, inputs }
