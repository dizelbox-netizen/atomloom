// Package addresskeyreview exposes the standalone address formula to Studio.
package addresskeyreview

import (
	_ "embed"
	"strings"
)

//go:embed address-key.loom
var source string

//go:embed input.json
var inputs string

// Fixture returns one editable bundle and its synthetic input.
func Fixture() (string, string) { return source, inputs }

//go:embed pair-sections.loom
var pairSections string

//go:embed pairs-input.json
var pairInputs string

// PairFixture composes the same authored address rule with generic pair
// selection, without maintaining another copy of the extraction steps.
func PairFixture() (string, string) {
	definitions, entry, ok := strings.Cut(source, "\nentry {\n")
	if !ok {
		return "", ""
	}
	return definitions + "\ndef address.key@1.0.0 {\n" + entry + "\n" + pairSections, pairInputs
}
