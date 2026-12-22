package kirovcardreplay

import (
	_ "embed"
	"encoding/json"

	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
)

//go:embed card.html
var cardHTML string

// LocalCard returns only the synthetic URL metadata and exact HTML fixture.
func LocalCard() (string, string) { return fixtureURL, cardHTML }

const fixtureURL = "https://ru.m2bomber.com/obj/99999999999999999999/view/house-sell/synthetic-test/invalid-fixture/"

// Fixture uses the original detached parser. The URL is synthetic string
// metadata and is never requested by the parser.
func Fixture() (string, string) {
	input, _ := json.MarshalIndent(struct {
		URL  string `json:"url"`
		HTML string `json:"html"`
	}{fixtureURL, cardHTML}, "", "  ")
	return kirov.M2CardFormula(), string(input)
}
