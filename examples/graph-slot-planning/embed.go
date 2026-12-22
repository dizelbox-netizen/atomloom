package graphslotplanning

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the authored planning formula and synthetic job timings.
func Fixture() (string, string) { return formula, sample }
