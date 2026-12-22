package parcelbilling

import (
	"context"
	"os"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestParcelExamples(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	for _, name := range []string{"dimensional-quote", "invoice-audit"} {
		t.Run(name, func(t *testing.T) {
			read := func(suffix string) []byte {
				t.Helper()
				b, err := os.ReadFile(name + suffix)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			fixture := func(suffix string) al.Inputs {
				t.Helper()
				v, err := al.Decode(read(suffix))
				if err != nil {
					t.Fatal(err)
				}
				return v.(al.Inputs)
			}
			f, err := textdsl.Parse(read(".loom"))
			if err != nil {
				t.Fatal(err)
			}
			source, err := c.Compile(f)
			if err != nil {
				t.Fatal(err)
			}
			portable, err := c.CompileJSON(read(".loom.json"))
			if err != nil {
				t.Fatal(err)
			}
			if source.Hash() != portable.Hash() {
				t.Fatal("text and JSON plans differ")
			}
			want := fixture(".expected.json")
			for _, plan := range []*al.Plan{source, portable} {
				in := fixture(".input.json")
				out, err := plan.Run(context.Background(), in)
				if err != nil || !reflect.DeepEqual(out, want) {
					t.Fatalf("got %v (%v), want %v", out, err, want)
				}
				if name == "dimensional-quote" {
					in["max_length_plus_girth_mm"] = int64(1419)
					if _, err := plan.Run(context.Background(), in); err == nil {
						t.Fatal("quoted a parcel one millimetre over the limit")
					}
					in = fixture(".input.json")
					in["actual_g"] = int64(8001)
					if _, err := plan.Run(context.Background(), in); err == nil {
						t.Fatal("quoted an unsupported weight")
					}
				} else {
					in["actual_g"] = int64(1)
					in["minimum_g"] = int64(775)
					out, err = plan.Run(context.Background(), in)
					if err != nil || out["billable_g"] != int64(775) || !reflect.DeepEqual(out["due"], in["base_price"]) {
						t.Fatal("contract minimum", out, err)
					}
					in["invoiced"] = al.Inputs{"currency": "EUR", "minor": int64(1125)}
					if _, err := plan.Run(context.Background(), in); err == nil {
						t.Fatal("accepted an invoice in a different currency")
					}
				}
			}
		})
	}
}
