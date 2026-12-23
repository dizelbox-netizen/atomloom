// Package sqlitequeryplanreview embeds the fictional saved-plan comparison.
package sqlitequeryplanreview

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the exact editable CLI formula and synthetic capture.
func Fixture() (string, string) { return source, input }
