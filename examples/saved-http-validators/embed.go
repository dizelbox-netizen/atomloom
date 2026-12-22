package savedhttpvalidators

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the authored formula and synthetic saved validator values.
func Fixture() (string, string) { return formula, sample }
