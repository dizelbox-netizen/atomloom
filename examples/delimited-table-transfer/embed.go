package delimitedtabletransfer

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var inputs string

// Fixture returns the editable local formula and synthetic table.
func Fixture() (string, string) { return formula, inputs }
