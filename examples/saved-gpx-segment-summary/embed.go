package savedgpxsegmentsummary

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

//go:embed expected.json
var expected string

// Fixture returns the editable GPX composition and the synthetic example.
func Fixture() (string, string) { return formula, inputs }

// Expected returns the independently generated summary for the synthetic example.
func Expected() string { return expected }
