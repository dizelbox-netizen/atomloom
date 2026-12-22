// Package draftcomparison embeds the exact public synthetic split fixture.
package draftcomparison

import _ "embed"

//go:embed contract.json
var contract string

//go:embed incumbent.json
var incumbent string

//go:embed candidate.json
var candidate string

//go:embed regression-split.json
var regression string

//go:embed fresh-split.json
var fresh string

// EditorFixture returns editable fixture text and the independent checked-in
// pin also used by smoke-split.py. It neither compiles nor runs a formula.
func EditorFixture() map[string]string {
	return map[string]string{"contract": contract, "incumbent": incumbent, "candidate": candidate,
		"cases": regression, "fresh": fresh,
		"expected_incumbent_plan": "119c363f8a791e3fd16891222756b8e966c4d3f7c1ff97648f50daf22c6027f7"}
}
