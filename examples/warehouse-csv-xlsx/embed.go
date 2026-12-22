// Package warehousecsvxlsx exposes the synthetic CSV workbook fixture.
package warehousecsvxlsx

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns the editable typed CSV report and synthetic sample.
func Fixture() (string, string) { return source, inputs }
