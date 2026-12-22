package sourcecoverage

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the editable coverage example and its synthetic inputs.
func Fixture() (string, string) { return source, input }
