// Package pointintimelab exposes the reviewed synthetic validation fixture.
package pointintimelab

import _ "embed"

//go:embed materialize.loom
var source string

//go:embed validation-input.json
var inputs string

// Fixture builds only the three validation cases, not the Lab experiment.
func Fixture() (string, string) { return source, inputs }
