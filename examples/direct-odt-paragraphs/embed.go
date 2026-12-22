// Package directodtparagraphs exposes the synthetic plain ODT fixture.
package directodtparagraphs

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns editable source and the synthetic ODT sample.
func Fixture() (string, string) { return source, inputs }
