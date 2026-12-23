// Package pairedsigntest embeds the fictional paired sign test example.
package pairedsigntest

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the same editable offline formula and input as the CLI example.
func Fixture() (string, string) { return source, input }
