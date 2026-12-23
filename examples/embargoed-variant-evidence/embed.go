// Package embargoedvariantevidence embeds reviewed synthetic research fixtures.
package embargoedvariantevidence

import _ "embed"

//go:embed flow.loom
var source string

//go:embed validation.json
var input0 string

// Fixture returns the original editable source and exact synthetic sample.
func Fixture() (string, string) { return source, input0 }
