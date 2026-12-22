// Package fullinventoryreconcile provides a synthetic join fixture for Studio.
package fullinventoryreconcile

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns editable source and the same inputs as the CLI fixture.
func Fixture() (string, string) { return source, inputs }
