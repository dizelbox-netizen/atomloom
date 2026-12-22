package mergedhtmltable

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the native editable formula and its synthetic sample.
func Fixture() (string, string) { return formula, inputs }
