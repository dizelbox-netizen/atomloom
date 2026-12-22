package savedreleasedeadlines

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns synthetic saved release windows and receipts.
func Fixture() (string, string) { return formula, sample }
