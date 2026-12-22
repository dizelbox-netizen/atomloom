package labeledintervalcoalescing

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the authored two-mode comparison and its synthetic windows.
func Fixture() (string, string) { return formula, sample }
