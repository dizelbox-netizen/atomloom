package kirovobservationreconcile

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns the pure editable reconciliation and a synthetic snapshot.
func Fixture() (string, string) { return source, inputs }
