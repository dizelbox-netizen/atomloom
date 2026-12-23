package pairedclassificationtransitions

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the editable formula and its synthetic sample.
func Fixture() (string, string) { return formula, sample }
