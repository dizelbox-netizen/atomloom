package maintenanceslotassignment

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the editable pure matching formula and synthetic eligibility.
func Fixture() (string, string) { return formula, inputs }
