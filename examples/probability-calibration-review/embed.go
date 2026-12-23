// Package probabilitycalibrationreview embeds the fictional probability comparison.
package probabilitycalibrationreview

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input string

// Fixture returns the exact editable CLI formula and synthetic forecasts.
func Fixture() (string, string) { return source, input }
