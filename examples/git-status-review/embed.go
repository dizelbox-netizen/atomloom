package gitstatusreview

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the authored decoder and owned synthetic transcript.
func Fixture() (string, string) { return formula, sample }
