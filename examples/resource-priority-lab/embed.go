// Package resourceprioritylab embeds reviewed synthetic priority experiments.
package resourceprioritylab

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input0 string

// Fixture returns the original editable formula and the exact synthetic sample.
func Fixture() (string, string) { return source, input0 }
