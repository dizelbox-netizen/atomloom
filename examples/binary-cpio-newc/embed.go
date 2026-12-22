package binarycpionewc

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the CPIO inspection formula and its synthetic archive.
func Fixture() (string, string) { return formula, sample }
