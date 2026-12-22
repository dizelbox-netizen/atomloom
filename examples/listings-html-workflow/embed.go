// Package listingshtmlworkflow exposes the synthetic HTML listings example to Studio.
package listingshtmlworkflow

import _ "embed"

//go:embed flow.loom.json
var formula string

//go:embed input.json
var inputs string

// Fixture returns the exact native formula and its synthetic inputs.
func Fixture() (string, string) { return formula, inputs }
