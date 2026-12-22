package savedhtmlattributes

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the authored attribute-only formula and its synthetic HTML.
func Fixture() (string, string) { return formula, sample }
