package binaryscorediagnostics

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the authored report and its synthetic score observations.
func Fixture() (string, string) { return formula, sample }
