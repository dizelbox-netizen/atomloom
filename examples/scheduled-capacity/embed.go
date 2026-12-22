// Package scheduledcapacity exposes the synthetic staffing example to Studio.
package scheduledcapacity

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the editable source and its sample inputs.
func Fixture() (string, string) { return formula, inputs }
