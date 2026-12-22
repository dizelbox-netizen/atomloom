package wallminutepreview

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the authored formula and exact synthetic clock table.
func Fixture() (string, string) { return formula, inputs }
