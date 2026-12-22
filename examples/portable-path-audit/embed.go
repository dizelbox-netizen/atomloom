package portablepathaudit

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the offline path review and synthetic manifests.
func Fixture() (string, string) { return formula, sample }
