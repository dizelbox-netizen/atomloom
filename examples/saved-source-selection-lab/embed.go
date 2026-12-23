// Package savedsourceselectionlab embeds the reviewed synthetic research fixture.
package savedsourceselectionlab

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the original editable source and exact synthetic sample.
func Fixture() (string, string) { return source, input }
