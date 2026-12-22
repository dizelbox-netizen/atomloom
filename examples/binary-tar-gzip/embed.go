package binarytargzip

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the pure tar.gz composition and its synthetic entries.
func Fixture() (string, string) { return formula, sample }
