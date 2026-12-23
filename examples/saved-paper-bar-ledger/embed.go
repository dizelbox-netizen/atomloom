// Package savedpaperbarledger embeds reviewed synthetic research fixtures.
package savedpaperbarledger

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input0 string

// Fixture returns the original editable source and exact synthetic sample.
func Fixture() (string, string) { return source, input0 }
