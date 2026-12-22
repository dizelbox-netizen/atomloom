package savedgpxsegmentsummarytransform

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the authored TRANSFORM bundle and its exact synthetic sample.
func Fixture() (string, string) { return formula, inputs }
