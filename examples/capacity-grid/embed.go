// Package capacitygrid provides the synthetic planning example to Studio.
package capacitygrid

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the editable source and hand-checked sample input.
func Fixture() (string, string) { return formula, inputs }
