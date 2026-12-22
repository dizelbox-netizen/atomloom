package inventorylossscan

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var input string

// Fixture returns the text formula and synthetic inputs for Studio.
func Fixture() (string, string) { return formula, input }
