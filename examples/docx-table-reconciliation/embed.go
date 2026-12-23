// Package docxtablereconciliation embeds the fictional DOCX cell comparison.
package docxtablereconciliation

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the verified editable CLI example and saved package inputs.
func Fixture() (string, string) { return source, input }
