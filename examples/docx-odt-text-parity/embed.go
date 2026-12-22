// Package docxodttextparity exposes the synthetic cross-format text fixture.
package docxodttextparity

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns the editable source and the two synthetic packages.
func Fixture() (string, string) { return source, inputs }
