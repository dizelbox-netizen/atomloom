// Package eventtickreconciliation embeds the fictional event matching example.
package eventtickreconciliation

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the exact editable CLI formula and synthetic observations.
func Fixture() (string, string) { return source, input }
