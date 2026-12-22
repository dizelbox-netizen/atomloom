// Package docxparagraphrevisions exposes the synthetic paragraph comparison fixture.
package docxparagraphrevisions

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns editable source and the synthetic DOCX inputs.
func Fixture() (string, string) { return source, inputs }
