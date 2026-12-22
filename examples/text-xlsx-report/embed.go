// Package textxlsxreport exposes the reviewed synthetic XLSX fixture.
package textxlsxreport

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns the editable text-sheet writer and synthetic rows.
func Fixture() (string, string) { return source, inputs }
