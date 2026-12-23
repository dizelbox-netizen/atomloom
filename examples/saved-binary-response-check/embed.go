// Package savedbinaryresponsecheck embeds the fictional saved byte integrity example.
package savedbinaryresponsecheck

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the exact editable CLI formula and its offline sample inputs.
func Fixture() (string, string) { return source, input }
