package binaryustar

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the authored pure binary archive formula and synthetic entries.
func Fixture() (string, string) { return formula, sample }
