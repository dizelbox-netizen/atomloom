// Package newopenitems exposes the curated synthetic task comparison demo to Studio.
package newopenitems

import _ "embed"

//go:embed flow.loom.json
var formula string

//go:embed input.json
var inputs string

// Fixture returns the exact example source and sample bytes as strings.
func Fixture() (string, string) { return formula, inputs }
