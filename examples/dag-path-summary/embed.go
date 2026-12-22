package dagpathsummary

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the DAG path summary and its synthetic input.
func Fixture() (string, string) { return formula, sample }
