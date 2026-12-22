// Package plaindocxreport exposes the reviewed synthetic DOCX writer fixture.
package plaindocxreport

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns editable source and its synthetic paragraph array.
func Fixture() (string, string) { return source, inputs }
