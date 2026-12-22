package dsvdelimiteraudit

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the exact editable formula and synthetic export.
func Fixture() (string, string) { return formula, inputs }
