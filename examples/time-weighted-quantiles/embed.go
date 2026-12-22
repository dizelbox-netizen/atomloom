package timeweightedquantiles

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the time-weighted percentile formula and synthetic readings.
func Fixture() (string, string) { return formula, sample }
