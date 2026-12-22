//go:build !atomloom_experimental_no_legacy_gallery

package studio

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	kirov "github.com/dizelbox-netizen/atomloom/examples/kirov-houses"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioEmbeddedGalleryBudget(t *testing.T) {
	full, err := json.Marshal(galleryExamples())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := galleryPayload()
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > maxGalleryBytes || len(full)-len(raw) < 12<<10 {
		t.Fatalf("gallery payload %d of %d bytes, before %d", len(raw), maxGalleryBytes, len(full))
	}
	t.Logf("inert gallery payload: %d bytes of %d, reduced by %d", len(raw), maxGalleryBytes, len(full)-len(raw))
}

func assertPureTwoCardBundle(t *testing.T, fixture galleryExample, plan *al.Plan) {
	t.Helper()
	if err := plan.RequirePure(); err != nil || len(plan.Capabilities()) != 0 {
		t.Fatalf("two-card bundle is not pure: %v", err)
	}
	bundle, err := textdsl.ParseBundle([]byte(fixture.Formula))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"local.m2_card@1.0.0": kirov.M2CardFormula(), "local.mir_card@1.0.0": kirov.MirCardFormula()}
	for _, decl := range bundle.Declarations {
		if decl.Key == "" {
			continue
		}
		if fixture.Formula[decl.Start:decl.End] != want[decl.Key] {
			t.Fatal("parser bodies differ", decl.Key)
		}
		delete(want, decl.Key)
	}
	if len(want) != 0 || len(bundle.Definitions) != 2 {
		t.Fatal("wrong definitions", want)
	}
	decoded, err := al.Decode([]byte(fixture.Inputs))
	if err != nil {
		t.Fatal(err)
	}
	input := decoded.(al.Inputs)
	mir := input["mir_html"].(string)
	input["mir_html"] = strings.Replace(mir, "schema.org/InStock", "schema.org/OutOfStock", 1)
	output, err := plan.Execute(context.Background(), input, al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	observations := output["observations"].(al.Inputs)
	mirEnvelope := observations["mirkvartir"].(al.Inputs)
	if record, ok := mirEnvelope["record"]; !ok || record != nil || len(mirEnvelope) != 1 ||
		observations["m2bomber"].(al.Inputs)["record"].(al.Inputs)["source"] != "m2bomber" {
		t.Fatal("ineligible card became a sale or lost independent observation", output)
	}
	input["mir_html"] = strings.Replace(mir, input["mir_url"].(string), "https://dom.mirkvartir.ru/99999999999999999997/", 1)
	if out, err := plan.Execute(context.Background(), input, al.Limits{}); err == nil || out != nil {
		t.Fatal("wrong canonical yielded partial output", err)
	}
}
