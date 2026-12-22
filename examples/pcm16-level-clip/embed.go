// Package pcm16levelclip exposes the synthetic peak-based excerpt fixture.
package pcm16levelclip

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns editable source and the synthetic PCM sample.
func Fixture() (string, string) { return source, inputs }
