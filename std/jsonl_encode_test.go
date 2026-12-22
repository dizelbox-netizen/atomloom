package std

import (
	"context"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJSONLinesEncodeRoundTrip(t *testing.T) {
	var registry al.Registry
	if err := registerJSONLinesEncode(&registry); err != nil {
		t.Fatal(err)
	}
	if err := add(&registry, "jsonl.decode", al.Ports{"text": al.String}, al.Records, jsonLines); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: registry.Snapshot()}
	plan, err := c.CompileJSON([]byte(`{
		"schema":1,"name":"jsonl-roundtrip","inputs":{"rows":"records"},
		"steps":[
			{"id":"encoded","use":"jsonl.encode@1.0.0","with":{"rows":{"ref":"inputs.rows"}}},
			{"id":"decoded","use":"jsonl.decode@1.0.0","with":{"text":{"ref":"steps.encoded"}}}
		],
		"outputs":{"text":{"ref":"steps.encoded"},"rows":{"ref":"steps.decoded"}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	data := []any{
		al.Inputs{
			"z": int64(math.MaxInt64),
			"a": []any{al.Inputs{"z": nil, "a": int64(math.MinInt64)}, false, "Привет\n世界\r"},
		},
		al.Inputs{},
	}
	want := `{"a":[{"a":-9223372036854775808,"z":null},false,"Привет\n世界\r"],"z":9223372036854775807}` + "\n{}\n"
	for i := 0; i < 5; i++ {
		got, err := plan.Run(context.Background(), al.Inputs{"rows": data})
		if err != nil || got["text"] != want || !reflect.DeepEqual(got["rows"], data) {
			t.Fatalf("round trip: %#v, %v", got, err)
		}
	}
	empty := []any{}
	got, err := plan.Run(context.Background(), al.Inputs{"rows": empty})
	if err != nil || got["text"] != "" || !reflect.DeepEqual(got["rows"], empty) {
		t.Fatalf("empty round trip: %#v, %v", got, err)
	}
}

func TestJSONLinesEncodeBoundaries(t *testing.T) {
	makeRow := func(lineBytes int) al.Inputs {
		return al.Inputs{"s": strings.Repeat("x", lineBytes-len(`{"s":""}`))}
	}
	wide := al.Inputs{}
	for i := 0; i <= jsonlEncodeMaxFields; i++ {
		wide[strconv.Itoa(i)] = nil
	}
	var deep any
	for i := 0; i < jsonlEncodeMaxDepth; i++ {
		deep = []any{deep}
	}
	saturated := make([]any, jsonlEncodeMaxRows+1)
	for i := range saturated {
		saturated[i] = al.Inputs{}
	}
	full := make([]any, al.MaxBytes/(jsonlEncodeMaxLine+1)+1)
	for i := range full[:len(full)-1] {
		full[i] = makeRow(jsonlEncodeMaxLine)
	}
	last := al.MaxBytes - (len(full)-1)*(jsonlEncodeMaxLine+1) - 1
	full[len(full)-1] = makeRow(last)
	for _, tc := range []struct {
		name string
		rows []any
		size int
		code al.Code
	}{
		{"inclusive line cap", []any{makeRow(jsonlEncodeMaxLine)}, jsonlEncodeMaxLine + 1, ""},
		{"over line cap", []any{makeRow(jsonlEncodeMaxLine + 1)}, 0, al.Limit},
		{"escape expansion over line cap", []any{al.Inputs{"s": strings.Repeat("<", 12000)}}, 0, al.Limit},
		{"inclusive row cap", saturated[:jsonlEncodeMaxRows], jsonlEncodeMaxRows * 3, ""},
		{"over row cap", saturated, 0, al.Limit},
		{"inclusive overall cap", full, al.MaxBytes, ""},
		{"over overall cap", append(append([]any{}, full...), al.Inputs{}), 0, al.Limit},
		{"too many fields", []any{wide}, 0, al.Invalid},
		{"excess depth", []any{al.Inputs{"s": deep}}, 0, al.Limit},
		{"null row", []any{nil}, 0, al.Invalid},
		{"typed null row", []any{al.Inputs(nil)}, 0, al.Invalid},
		{"non-native float", []any{al.Inputs{"s": 1.5}}, 0, al.Invalid},
		{"invalid UTF-8 key", []any{al.Inputs{"\xff": true}}, 0, al.Invalid},
		{"invalid UTF-8 string", []any{al.Inputs{"s": "\xff"}}, 0, al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := encodeJSONLines(al.Inputs{"rows": tc.rows})
			if tc.code != "" {
				if !al.Is(err, tc.code) || got != nil {
					t.Fatalf("want no output and %s, got output=%t err=%v", tc.code, got != nil, err)
				}
				return
			}
			text, ok := got.(string)
			if err != nil || !ok || len(text) != tc.size {
				t.Fatalf("want %d bytes, got %d; %v", tc.size, len(text), err)
			}
			out, err := jsonLines(al.Inputs{"text": text})
			if err != nil || !reflect.DeepEqual(out, tc.rows) {
				t.Fatal("decoder did not recover rows at boundary:", err)
			}
		})
	}
}
