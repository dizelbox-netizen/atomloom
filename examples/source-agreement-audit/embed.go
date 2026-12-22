// Package sourceagreementaudit exposes the exact synthetic source audit.
package sourceagreementaudit

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns the exact checked offline example.
func Fixture() (string, string) { return source, inputs }
