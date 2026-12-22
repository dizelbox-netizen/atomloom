package localcsvreconciliation

import (
	_ "embed"
	"encoding/json"
)

//go:embed flow.loom
var formula string

//go:embed before.csv
var before string

//go:embed after.csv
var after string

//go:embed profile.json
var profile []byte

// Fixture retains the exact source and CSV bytes from the checked-in scenario.
func Fixture() (string, string) {
	var inputs struct {
		Before  string          `json:"before_csv"`
		After   string          `json:"after_csv"`
		Columns json.RawMessage `json:"columns"`
		Schema  json.RawMessage `json:"schema"`
		Key     json.RawMessage `json:"key"`
		Fields  json.RawMessage `json:"fields"`
	}
	if err := json.Unmarshal(profile, &inputs); err != nil {
		return formula, ""
	}
	inputs.Before, inputs.After = before, after
	raw, err := json.MarshalIndent(inputs, "", "  ")
	if err != nil {
		return formula, ""
	}
	return formula, string(raw)
}
