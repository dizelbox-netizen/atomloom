package linearrationalseries

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the authored exact rational example and its synthetic readings.
func Fixture() (string, string) { return formula, sample }
