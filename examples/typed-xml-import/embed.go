package typedxmlimport

import (
	_ "embed"
	"encoding/json"
)

//go:embed flow.loom
var formula string

//go:embed input.xml
var xmlFixture string

// Fixture provides the authored formula and its exact handwritten XML sample.
func Fixture() (string, string) {
	sample, _ := json.Marshal(struct {
		Text string `json:"text"`
	}{xmlFixture})
	return formula, string(sample)
}
