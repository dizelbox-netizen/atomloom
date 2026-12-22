// Package benchmarkedfrontier exposes the review-only fixture to Studio.
package benchmarkedfrontier

import _ "embed"

//go:embed frontier.loom
var formula string

//go:embed studio-input.json
var input string

// Fixture returns editable source and aggregated test measurements only.
func Fixture() (string, string) { return formula, input }
