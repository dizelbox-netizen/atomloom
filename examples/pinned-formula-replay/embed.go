// Package pinnedformulareplay exposes the bounded, synthetic Lab exercise.
package pinnedformulareplay

import _ "embed"

//go:embed flow.loom
var source string

//go:embed contract.json
var contract string

//go:embed cases.json
var cases string

// Fixed independent pins used by check.py; never updated by compiling the data.
const PlanSHA256 = "5e00cbe5e1cd5b5a389fbf7adc60a487d5c633b1bf49a74e73870a99cf2d0cf4"
const CasesSHA256 = "6c7b2816ae3a75c536c96a9613a3d28f38ed04aeedef4751dc3988d716df33dc"

// Fixture returns exactly the existing published exercise files.
func Fixture() (string, string, string) { return source, contract, cases }
