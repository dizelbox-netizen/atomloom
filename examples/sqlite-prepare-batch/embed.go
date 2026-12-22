package sqlitepreparebatch

import _ "embed"

//go:embed prepare.loom
var authored string

//go:embed prepare.json
var input string

// Fixture exposes the editable pure planner and synthetic bindings.
func Fixture() (string, string) { return authored, input }
