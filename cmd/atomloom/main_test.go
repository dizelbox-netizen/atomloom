package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestCommands(t *testing.T) {
	path := "../../examples/new-open-items/"
	for _, args := range [][]string{{"atoms"}, {"catalog"}, {"operators"}, {"schema"}, {"atom", "text.trim@1.0.0"}, {"validate", path + "flow.loom.json", "--input", path + "input.json"}, {"validate", path + "flow.loom.json"}, {"explain", path + "flow.loom.json"}, {"run", path + "flow.loom.json", "--input", path + "input.json"}, {"bad"}} {
		var out, diag bytes.Buffer
		c := execute(context.Background(), args, &out, &diag)
		if args[0] == "bad" {
			if c == 0 || !json.Valid(diag.Bytes()) || out.Len() > 0 {
				t.Fatal(c)
			}
			continue
		}
		if c != 0 || diag.Len() > 0 || !json.Valid(out.Bytes()) {
			t.Fatal(c, diag.String())
		}
		if args[0] == "run" {
			b, _ := os.ReadFile(path + "expected.json")
			var v, w any
			json.Unmarshal(out.Bytes(), &v)
			json.Unmarshal(b, &w)
			if !reflect.DeepEqual(v, w) {
				t.Fatal(v, w)
			}
		}
	}
}
