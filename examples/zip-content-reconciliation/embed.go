// Package zipcontentreconciliation embeds the fictional offline ZIP comparison.
package zipcontentreconciliation

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns exactly the editable CLI formula and sample inputs.
func Fixture() (string, string) { return source, input }
