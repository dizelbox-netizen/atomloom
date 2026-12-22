package kirovtwocardreplay

import (
	_ "embed"

	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
)

//go:embed entry.loom
var entry string

//go:embed neutral-input.json
var neutralInput string

// Fixture composes the exact maintained detached parsers. The sample is
// generated for this example; neither source is accessed.
func Fixture() (string, string) {
	source := "loom bundle 1;\ndef local.m2_card@1.0.0 {" + kirov.M2CardFormula() +
		"}\ndef local.mir_card@1.0.0 {" + kirov.MirCardFormula() +
		"}\nentry {" + entry + "}\n"
	return source, neutralInput
}
