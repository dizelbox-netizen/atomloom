package pngpixelregression

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the editable formula and generated synthetic PNG pair.
func Fixture() (string, string) { return formula, inputs }
