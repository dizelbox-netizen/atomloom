// Package directdocxparagraphs exposes the synthetic plain-paragraph fixture.
package directdocxparagraphs

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns editable source and the synthetic DOCX example.
func Fixture() (string, string) { return source, inputs }
