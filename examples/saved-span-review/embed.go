// Package savedspanreview embeds the exact synthetic span coverage example.
package savedspanreview

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns the exact checked offline formula and its synthetic input.
func Fixture() (string, string) { return source, inputs }
