package reviewlabeldistance

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the editable formula and its synthetic input.
func Fixture() (string, string) { return formula, sample }
