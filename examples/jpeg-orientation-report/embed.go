package jpegorientationreport

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the editable formula and synthetic JPEG sample.
func Fixture() (string, string) { return formula, sample }
