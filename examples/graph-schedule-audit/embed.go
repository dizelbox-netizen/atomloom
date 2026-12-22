package graphscheduleaudit

import _ "embed"

//go:embed flow.loom
var formula string

//go:embed input.json
var sample string

// Fixture returns the editable schedule checker and synthetic timetable.
func Fixture() (string, string) { return formula, sample }
