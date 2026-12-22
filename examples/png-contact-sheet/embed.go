package pngcontactsheet

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the exact native editable source and synthetic PNG sample.
func Fixture() (string, string) { return formula, inputs }
