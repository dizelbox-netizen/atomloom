// Package decimalcapacitywire exposes the exact string-boundary example.
package decimalcapacitywire

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns the editable exact-integer formula and its sample.
func Fixture() (string, string) { return source, inputs }
