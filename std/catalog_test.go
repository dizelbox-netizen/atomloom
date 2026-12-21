package std_test

import (
	"context"
	"math"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

// Exercise every operation through the exported surface, including all overloads.
func TestCatalog(t *testing.T) {
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	values := map[al.Kind]any{al.String: "id", al.Int: int64(1), al.Bool: true, al.Money: al.Inputs{"currency": "USD", "minor": int64(100)}, al.Array: []any{"id"}, al.Object: al.Inputs{"id": "a"}, al.Records: []any{al.Inputs{"id": "a", "n": int64(1), "at": int64(1), "received": int64(1)}}, al.Null: nil}
	for _, spec := range c.Atoms.Catalog() {
		t.Run(spec.Name, func(t *testing.T) {
			in := al.Inputs{}
			for name, k := range spec.Inputs {
				in[name] = values[k]
			}
			if strings.HasPrefix(spec.Name, "object.get_") {
				in["object"] = al.Inputs{"id": values[spec.Output]}
			}
			switch spec.Name {
			case "json.decode", "jsonl.decode":
				in["text"] = `{"id":1}`
			case "csv.decode":
				in["text"] = "id\na\n"
			case "html.feed":
				in["html"] = `<section id="feed" data-view="current" data-complete="yes" data-count="0" data-page="1" data-pages="1"></section>`
			case "records.unique_by":
				in["policy"] = "error"
			case "records.sum":
				in["key"] = "n"
			case "time.normalize":
				in["time"] = "2020-01-01T00:00:00Z"
			case "time.delta":
				in["start"] = "2020-01-01T00:00:00Z"
				in["end"] = "2020-01-01T00:00:01Z"
			}
			got, err := c.Invoke(context.Background(), spec.Key(), in, al.Limits{})
			if err != nil || !al.Matches(spec.Output, got) {
				t.Fatalf("%v: %v", spec.Name, err)
			}
			if strings.HasPrefix(spec.Name, "logic.equal_") && got != true {
				t.Fatal("equality")
			}
			if strings.HasPrefix(spec.Name, "object.set_") && in["object"].(al.Inputs)["id"] != "a" {
				t.Fatal("mutated input")
			}
			if _, err = c.Invoke(context.Background(), spec.Key(), al.Inputs{}, al.Limits{}); !al.Is(err, al.Invalid) {
				t.Fatal("invalid input accepted")
			}
		})
	}
}

func TestArithmeticBounds(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	for _, op := range []struct {
		fn   string
		a, b int64
	}{
		{"add", math.MaxInt64, 1}, {"add", math.MinInt64, -1}, {"multiply", math.MinInt64, -1}, {"multiply", -1, math.MinInt64}, {"multiply", math.MaxInt64, 2},
	} {
		_, err := c.Invoke(context.Background(), "integer."+op.fn+"@1.0.0", al.Inputs{"left": op.a, "right": op.b}, al.Limits{})
		if !al.Is(err, al.Invalid) {
			t.Fatal(op)
		}
	}
}
