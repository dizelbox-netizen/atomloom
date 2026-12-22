// Package cutoffsourceagreement embeds a synthetic point-in-time agreement example.
package cutoffsourceagreement

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the exact checked offline formula and inputs.
func Fixture() (string, string) { return source, input }
