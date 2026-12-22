package cpionewcroundtrip

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the CPIO roundtrip and its synthetic entries.
func Fixture() (string, string) { return formula, sample }
