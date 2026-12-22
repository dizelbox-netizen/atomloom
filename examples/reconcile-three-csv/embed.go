// Package reconcilethreecsv exposes the exact synthetic three-CSV reconciliation example.
package reconcilethreecsv

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns the exact checked offline example.
func Fixture() (string, string) { return source, inputs }
