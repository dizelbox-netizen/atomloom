// Package localsearchareas exposes the synthetic overlapping-zone fixture.
package localsearchareas

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns the editable formula and synthetic local coordinates.
func Fixture() (string, string) { return source, inputs }
