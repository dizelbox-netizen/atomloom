// Package sessionbucketaudit embeds the fictional session-completeness example.
package sessionbucketaudit

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the same editable offline formula and inputs as the CLI example.
func Fixture() (string, string) { return source, input }
