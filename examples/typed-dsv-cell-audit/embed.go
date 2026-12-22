package typeddsvcellaudit

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the authored typed-cell audit and its synthetic DSV input.
func Fixture() (string, string) { return formula, sample }
