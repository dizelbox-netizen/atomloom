// Package weightedcapacity exposes the curated synthetic capacity demo to Studio.
package weightedcapacity

import _ "embed"

//go:embed flow.loom.json
var formula string

//go:embed input.json
var inputs string

// Fixture returns the exact example source and sample bytes as strings.
func Fixture() (string, string) { return formula, inputs }
