// Package localpcm16excerpt exposes the synthetic frame-exact WAV fixture.
package localpcm16excerpt

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns editable source and the synthetic PCM sample.
func Fixture() (string, string) { return source, inputs }
