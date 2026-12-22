// Package localemlreport exposes the reviewed synthetic passive MIME fixture.
package localemlreport

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns the editable MIME report and its synthetic sample.
func Fixture() (string, string) { return source, inputs }
