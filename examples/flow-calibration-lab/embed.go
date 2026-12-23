// Package flowcalibrationlab embeds reviewed synthetic research fixtures.
package flowcalibrationlab

import _ "embed"

//go:embed flow.loom
var source string

//go:embed input.json
var input0 string

// FlowCalibrationFixture returns the original editable source and exact synthetic sample.
func FlowCalibrationFixture() (string, string) { return source, input0 }

//go:embed holdout-shift.input.json
var input1 string

// ShiftFixture returns the original editable source and exact synthetic sample.
func ShiftFixture() (string, string) { return source, input1 }

//go:embed calibration-tradeoff.input.json
var input2 string

// TradeoffFixture returns the original editable source and exact synthetic sample.
func TradeoffFixture() (string, string) { return source, input2 }
