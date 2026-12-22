// Package savedrsscapturecompare embeds the two synthetic RSS captures and formula.
package savedrsscapturecompare

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the exact checked offline formula and inputs.
func Fixture() (string, string) { return source, input }
