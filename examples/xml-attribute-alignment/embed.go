// Package xmlattributealignment exposes the offline example to Studio.
package xmlattributealignment

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the editable formula and its synthetic input.
func Fixture() (string, string) { return formula, inputs }
