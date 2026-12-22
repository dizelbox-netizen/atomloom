// Package fixedwidthaudit exposes the curated synthetic fixed-width demo to Studio.
package fixedwidthaudit

import _ "embed"

//go:embed flow.loom.json
var formula string

//go:embed input.json
var inputs string

// Fixture returns the exact example source and sample bytes as strings.
func Fixture() (string, string) { return formula, inputs }
