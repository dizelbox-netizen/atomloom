package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func listingRecipeFixture() al.Inputs {
	return al.Inputs{
		"schema":  int64(1),
		"columns": []any{"Название", "Цена коп.", "Код", "Карточка", "Валюта", "Состояние", "Фото"},
		"mapping": al.Inputs{
			"external_id": "Код", "title": "Название", "currency": "Валюта", "price_minor": "Цена коп.",
			"status": "Состояние", "photo_ref": "Фото", "listing_ref": "Карточка",
		},
	}
}

func listingRecipeJSON(t *testing.T, v al.Inputs) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestListingRecipePreviewLocalizedColumns(t *testing.T) {
	ctx := context.Background()
	snapshot := std.Registry().Snapshot()
	raw := listingRecipeJSON(t, listingRecipeFixture())
	review, err := ReviewListingRecipe(ctx, snapshot, raw)
	if err != nil {
		t.Fatal(err)
	}
	if review.Status != "review_candidate" || review.Mode != "local_preview_only" || review.Coverage != "partial_only" {
		t.Fatalf("unexpected review: %+v", review)
	}
	if len(review.Fields) != 7 || review.Fields[3] != (ListingRecipeField{"price_minor", "Цена коп.", al.Int}) || len(review.Inputs) != 5 || review.Inputs["complete"] != "" {
		t.Fatalf("unexpected review controls: %+v / %v", review.Fields, review.Inputs)
	}
	repeat, err := ReviewListingRecipe(ctx, snapshot, raw)
	if err != nil || !reflect.DeepEqual(repeat, review) {
		t.Fatalf("same recipe was not deterministic: %v", err)
	}
	f, err := textdsl.Parse([]byte(review.Formula))
	if err != nil {
		t.Fatal(err)
	}
	text, err := al.Compile(snapshot, f)
	if err != nil || text.Hash() != review.PlanSHA256 {
		t.Fatalf("text plan identity %v", err)
	}
	p, err := (al.Compiler{Atoms: snapshot}).CompileJSON([]byte(review.Canonical))
	if err != nil || p.Hash() != review.PlanSHA256 || !reflect.DeepEqual(p.Canonical(), text.Canonical()) {
		t.Fatalf("canonical plan identity %v", err)
	}
	b, err := os.ReadFile("../examples/listing-csv-workflow/input.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := al.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	in := v.(al.Inputs)
	delete(in, "complete")
	in["csv"] = "Название,Цена коп.,Код,Карточка,Валюта,Состояние,Фото\r\n" +
		fmt.Sprintf("Квартира А,%d,A,opaque-list-a,RUB,active,opaque-photo-a\r\n", int64(math.MaxInt64)) +
		"Студия,710000000,C,,RUB,active,\r\n"
	got, err := p.Run(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	other, err := text.Run(ctx, in)
	if err != nil || !reflect.DeepEqual(other, got) {
		t.Fatalf("text/JSON execution differs: %v", err)
	}
	report := got["report"].(al.Inputs)
	rows := report["state"].(al.Inputs)["listings"].([]any)
	if len(rows) != 3 {
		t.Fatalf("unexpected rows: %v", rows)
	}
	a, bRow := rows[0].(al.Inputs), rows[1].(al.Inputs)
	if a["external_id"] != "A" || a["price"].(al.Inputs)["minor"] != int64(math.MaxInt64) ||
		a["photo_ref"] != "opaque-photo-a" || bRow["external_id"] != "B" || bRow["status"] != "active" {
		t.Fatalf("amount/opaque references/partial coverage disagree with oracle: %v", rows)
	}
	wantEvents := []any{al.Inputs{"external_id": "A", "kind": "changed"}, al.Inputs{"external_id": "C", "kind": "new"}}
	if !reflect.DeepEqual(report["events"], wantEvents) {
		t.Fatalf("unexpected events %v", report["events"])
	}
	in["complete"] = true
	if _, err := p.Run(ctx, in); !al.Is(err, al.Invalid) {
		t.Fatalf("unexpected caller coverage override: %v", err)
	}
	delete(in, "complete")
	in["csv"] = strings.Replace(in["csv"].(string), "Название,Цена коп.", "Цена коп.,Название", 1)
	if _, err := p.Run(ctx, in); !al.Is(err, al.Invalid) {
		t.Fatalf("unexpected header order drift: %v", err)
	}
}

func TestListingRecipeAuthoringIsClosedAndCompileOnly(t *testing.T) {
	ctx := context.Background()
	official := std.Registry().Snapshot()
	for _, tc := range []struct {
		name string
		edit func(al.Inputs)
		code al.Code
	}{
		{"duplicate-alias", func(m al.Inputs) { m["mapping"].(al.Inputs)["title"] = "Код" }, al.Invalid},
		{"missing-alias", func(m al.Inputs) { delete(m["mapping"].(al.Inputs), "title") }, al.Invalid},
		{"outside-header", func(m al.Inputs) { m["mapping"].(al.Inputs)["title"] = "Другой" }, al.Invalid},
		{"duplicate-header", func(m al.Inputs) { m["columns"].([]any)[1] = "Название" }, al.Invalid},
		{"extra-coverage-option", func(m al.Inputs) { m["complete"] = true }, al.Invalid},
		{"control-header", func(m al.Inputs) { m["columns"].([]any)[1] = "Цена\nкоп" }, al.Invalid},
		{"oversize-header", func(m al.Inputs) { m["columns"].([]any)[1] = strings.Repeat("a", 129) }, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := listingRecipeFixture()
			tc.edit(m)
			got, err := ReviewListingRecipe(ctx, official, listingRecipeJSON(t, m))
			if !al.Is(err, tc.code) || got.Formula != "" || got.PlanSHA256 != "" {
				t.Fatalf("invalid authoring material produced candidate: %+v %v", got, err)
			}
		})
	}
	raw := listingRecipeJSON(t, listingRecipeFixture())
	var probes al.Registry
	for _, key := range []string{"csv.require_header@1.0.0", "csv.decode_typed@1.0.0", "records.project_mapping@1.0.0", "property.scan_from_rows@1.0.0", "property.reconcile_scan@1.0.0"} {
		spec, found := official.Lookup(key)
		if !found {
			t.Fatal(key)
		}
		if err := probes.Register(al.Func{
			Descriptor: spec,
			Apply: func(context.Context, al.Inputs) (any, error) {
				t.Errorf("authoring invoked %s", key)
				return nil, al.Reject(al.Failed)
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if r, err := ReviewListingRecipe(ctx, probes.Snapshot(), raw); err != nil || r.PlanSHA256 == "" {
		t.Fatalf("compile-only authoring failed: %v", err)
	}
	var missing al.Registry
	if _, err := ReviewListingRecipe(ctx, missing.Snapshot(), raw); !al.Is(err, al.Version) {
		t.Fatalf("missing exact catalog: %v", err)
	}
}
