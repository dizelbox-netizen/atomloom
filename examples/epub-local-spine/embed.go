package epublocalspine

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the editable recipe and synthetic EPUB sample.
func Fixture() (string, string) { return formula, inputs }
