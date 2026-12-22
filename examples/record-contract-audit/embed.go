package recordcontractaudit

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns two row-contract checks and synthetic records.
func Fixture() (string, string) { return formula, sample }
