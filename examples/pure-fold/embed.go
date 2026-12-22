package purefold

import _ "embed"

//go:embed stocktake.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the exact native editable source and synthetic sample.
func Fixture() (string, string) { return formula, inputs }
