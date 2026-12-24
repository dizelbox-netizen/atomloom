// Package apicontractreplaylab embeds the reviewed synthetic contract replay fixture.
package apicontractreplaylab

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the original editable source and exact synthetic sample.
func Fixture() (string, string) { return source, input }
