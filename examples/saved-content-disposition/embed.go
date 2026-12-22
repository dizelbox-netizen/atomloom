package savedcontentdisposition

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the exact authored formula and its synthetic saved HTTP header.
func Fixture() (string, string) { return formula, sample }
