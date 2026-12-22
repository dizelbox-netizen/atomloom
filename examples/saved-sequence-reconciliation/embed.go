package savedsequencereconciliation

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the comparison of two synthetic saved event streams.
func Fixture() (string, string) { return formula, sample }
