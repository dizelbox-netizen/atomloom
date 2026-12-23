// Package typedtableheaderalignment embeds fictional two-source CSV data.
package typedtableheaderalignment

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the editable offline formula and JSON inputs.
func Fixture() (string, string) { return source, input }
