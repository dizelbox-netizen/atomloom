package studio

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	reconcile "github.com/dizelbox-netizen/atomloom/examples/kirov-observation-reconcile"
	replay "github.com/dizelbox-netizen/atomloom/examples/kirov-two-card-replay"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioKirovExactObservationsToReconciliation(t *testing.T) {
	ctx := context.Background()
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: r.Snapshot()}
	upstream, rawUpstream := replay.Fixture()
	const neutralInputSHA256 = "e1b9ed8b2c5b0a1ba8e9e94774f90d996551547eff6214943ee99b1baf52b817"
	if fmt.Sprintf("%x", sha256.Sum256([]byte(rawUpstream))) != neutralInputSHA256 {
		t.Fatal("replay sample differs from the reviewed generated fixture")
	}
	downstream, rawDownstream := reconcile.Fixture()
	read := func(raw string) al.Inputs {
		t.Helper()
		value, err := al.Decode([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return value.(al.Inputs)
	}
	compile := func(source string) *al.Plan {
		t.Helper()
		p, b, e := wb.compilePreviewDocument(source)
		if e != nil || !b {
			t.Fatal("bundle required", e)
		}
		if e := p.RequirePure(); e != nil || len(p.Capabilities()) != 0 {
			t.Fatal("not pure", e)
		}
		return p
	}
	first, second := compile(upstream), compile(downstream)
	resolve := func(input al.Inputs) (al.Inputs, error) { return second.Execute(ctx, input, al.Limits{}) }
	observed, err := first.Execute(ctx, read(rawUpstream), al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	input := read(rawDownstream)
	input["observations"] = observed["observations"]
	got, err := resolve(input)
	want, e := os.ReadFile("../examples/kirov-observation-reconcile/expected.json")
	if e != nil || err != nil || !reflect.DeepEqual(got, read(string(want))) {
		t.Fatal("end-to-end observation mismatch", e, err, got)
	}
	none := read(rawUpstream)
	none["mir_html"] = strings.Replace(none["mir_html"].(string), "schema.org/InStock", "schema.org/OutOfStock", 1)
	observed, err = first.Execute(ctx, none, al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	input["observations"] = observed["observations"]
	nullResult, err := resolve(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(nullResult["unobserved"].([]any)) != 2 || len(nullResult["price_changes"].([]any)) != 0 || len(nullResult["new"].([]any)) != 1 {
		t.Fatal("null inferred coverage or lifecycle", nullResult)
	}
	for _, which := range []string{"duplicate", "invalid_polygon", "invalid_coordinates", "invalid_price", "invalid_id", "misattributed", "missing_record"} {
		t.Run(which, func(t *testing.T) {
			invalid := read(rawDownstream)
			previous := invalid["previous"].([]any)
			observations := invalid["observations"].(al.Inputs)
			switch which {
			case "duplicate":
				invalid["previous"] = append(previous, previous[2]) // outside polygon still duplicated
			case "invalid_polygon":
				invalid["polygon"] = invalid["polygon"].([]any)[:2]
			case "invalid_coordinates":
				previous[2].(al.Inputs)["lat_e6"] = int64(99000000)
			case "invalid_price":
				previous[2].(al.Inputs)["price_rub"] = int64(0)
			case "invalid_id":
				previous[2].(al.Inputs)["source"] = "mirkvartir"
			case "misattributed":
				observations["m2bomber"] = observations["mirkvartir"]
			case "missing_record":
				observations["m2bomber"] = al.Inputs{}
			}
			if out, err := resolve(invalid); err == nil || out != nil {
				t.Fatal("invalid replay escaped", out, err)
			}
		})
	}
}
