package lab

import (
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestComparisonWireDoesNotRoundOracleInts(t *testing.T) {
	raw, err := al.Decode([]byte(`[{"case_id":"exact","input":{"a":9223372036854775807},"expected":{"z":-9223372036854775808}}]`))
	if err != nil {
		t.Fatal(err)
	}
	cases, err := DecodeDraftCases(raw)
	want := []Scenario{{Schema: 1, ID: "exact", Input: al.Inputs{"a": int64(9223372036854775807)}, Expected: al.Inputs{"z": int64(-9223372036854775808)}}}
	if err != nil || !reflect.DeepEqual(cases, want) {
		t.Fatal(cases, err)
	}
	for _, input := range []string{`[]`, `[{"case_id":"a","input":false,"expected":{}}]`, `[{"case_id":"a","input":{},"expected":{},"extra":true}]`} {
		raw, err := al.Decode([]byte(input))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := DecodeDraftCases(raw); got != nil || !al.Is(err, al.Invalid) {
			t.Fatal(got, err)
		}
	}
}
