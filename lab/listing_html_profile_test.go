package lab

import (
	"context"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

const listingHTMLScope = "Киров, продажа"

func listingHTMLRegistry(t *testing.T) al.Snapshot {
	t.Helper()
	r := std.Registry()
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	return r.Snapshot()
}

func readListingHTMLFixture(t *testing.T, name string) al.Inputs {
	t.Helper()
	raw, err := os.ReadFile("../examples/listings-html-workflow/" + name)
	if err != nil {
		t.Fatal(err)
	}
	v, err := al.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return v.(al.Inputs)
}

func listingHTMLProfileFixture(t *testing.T) al.Inputs {
	t.Helper()
	flow := readListingHTMLFixture(t, "flow.loom.json")
	card := flow["steps"].([]any)[0].(al.Inputs)["with"].(al.Inputs)
	return al.Inputs{
		"schema": int64(1), "id": "synthetic-html-v1", "source": "approved-synthetic-snapshot",
		"scopes": []any{listingHTMLScope, "Другой район, продажа"}, "currency": "RUB", "minor_digits": int64(2),
		"card_selector": card["card_selector"].(al.Inputs)["value"], "fields": card["fields"].(al.Inputs)["value"],
	}
}

func TestListingHTMLProfileCheckedPartialPreview(t *testing.T) {
	ctx := context.Background()
	s := listingHTMLRegistry(t)
	raw := listingRecipeJSON(t, listingHTMLProfileFixture(t))
	hash := chainDigest(raw)
	got, err := ReviewListingHTMLProfile(ctx, s, raw, hash, listingHTMLScope)
	if err != nil {
		t.Fatal(err)
	}
	wantInputs := al.Ports{"html": al.String, "previous": al.Object, "captured_at": al.Int}
	if got.Status != "review_candidate" || got.Mode != "local_preview_only" || got.Coverage != "partial_only" ||
		got.ProfileSHA256 != hash || got.ProfileID != "synthetic-html-v1" || got.Scope != listingHTMLScope ||
		got.Source != "approved-synthetic-snapshot" || got.Currency != "RUB" || got.MinorDigits != 2 ||
		!reflect.DeepEqual(got.Inputs, wantInputs) {
		t.Fatalf("unexpected preview contract: %+v", got)
	}
	other, err := ReviewListingHTMLProfile(ctx, s, raw, hash, "Другой район, продажа")
	if err != nil || got.PlanSHA256 == other.PlanSHA256 {
		t.Fatalf("scope not independently bound by the plan: %v", err)
	}
	text, err := textdsl.Parse([]byte(got.Formula))
	if err != nil {
		t.Fatal(err)
	}
	tp, err := al.Compile(s, text)
	if err != nil {
		t.Fatal(err)
	}
	jp, err := (al.Compiler{Atoms: s}).CompileJSON([]byte(got.Canonical))
	if err != nil || got.PlanSHA256 != tp.Hash() || got.PlanSHA256 != jp.Hash() {
		t.Fatalf("text/canonical pin disagreement: %v", err)
	}
	fixture := readListingHTMLFixture(t, "input.json")
	in := al.Inputs{"html": fixture["html"], "previous": fixture["previous"], "captured_at": fixture["captured_at"]}
	expect := readListingHTMLFixture(t, "expected.json")
	for _, plan := range []*al.Plan{tp, jp} {
		report, err := plan.Run(ctx, in)
		if err != nil || !reflect.DeepEqual(report, expect) {
			t.Fatalf("actual stored HTML preview differs from independent oracle: %v / %v", report, err)
		}
		rows := report["report"].(al.Inputs)["state"].(al.Inputs)["listings"].([]any)
		if rows[1].(al.Inputs)["price"].(al.Inputs)["minor"] != int64(math.MaxInt64) ||
			rows[2].(al.Inputs)["status"] != "active" {
			t.Fatalf("exact amount or partial coverage lost: %v", rows)
		}
	}
	in["complete"] = true
	if _, err := jp.Run(ctx, in); !al.Is(err, al.Invalid) {
		t.Fatalf("caller could override coverage: %v", err)
	}
	delete(in, "complete")
	in["previous"].(al.Inputs)["scope"] = "Другой район, продажа"
	if _, err := jp.Run(ctx, in); !al.Is(err, al.Conflict) {
		t.Fatalf("caller supplied prior state for unselected scope: %v", err)
	}
	in["previous"].(al.Inputs)["scope"] = listingHTMLScope
	in["html"] = strings.ReplaceAll(fixture["html"].(string), "data-decimal", "data-undocumented")
	if _, err := jp.Run(ctx, in); !al.Is(err, al.Invalid) {
		t.Fatalf("damaged required selector incorrectly produced usable preview: %v", err)
	}
}

func TestListingHTMLProfileStrictAndNoHandlers(t *testing.T) {
	ctx := context.Background()
	official := listingHTMLRegistry(t)
	for _, tc := range []struct {
		name string
		edit func(al.Inputs)
		code al.Code
	}{
		{"no-source-url", func(m al.Inputs) { m["source"] = "https://source.example.invalid" }, al.Invalid},
		{"no-completeness-flag", func(m al.Inputs) { m["complete"] = true }, al.Invalid},
		{"currency-is-exact", func(m al.Inputs) { m["currency"] = "rub" }, al.Invalid},
		{"scale-out-of-range", func(m al.Inputs) { m["minor_digits"] = int64(7) }, al.Invalid},
		{"invalid-card-selector", func(m al.Inputs) { m["card_selector"] = "article:nth-child(1)" }, al.Invalid},
		{"invalid-child-selector", func(m al.Inputs) { m["fields"].([]any)[0].(al.Inputs)["selector"] = "#" }, al.Invalid},
		{"selector-extra-keys", func(m al.Inputs) { m["fields"].([]any)[0].(al.Inputs)["unexpected"] = true }, al.Invalid},
		{"required-id-not-optional", func(m al.Inputs) { m["fields"].([]any)[0].(al.Inputs)["required"] = false }, al.Invalid},
		{"field-not-in-domain", func(m al.Inputs) { m["fields"].([]any)[0].(al.Inputs)["name"] = "markup" }, al.Invalid},
		{"duplicate-scope", func(m al.Inputs) { m["scopes"] = []any{listingHTMLScope, listingHTMLScope} }, al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := listingHTMLProfileFixture(t)
			tc.edit(m)
			raw := listingRecipeJSON(t, m)
			report, err := ReviewListingHTMLProfile(ctx, official, raw, chainDigest(raw), listingHTMLScope)
			if !al.Is(err, tc.code) || report.Formula != "" || report.PlanSHA256 != "" {
				t.Fatalf("bad source profile produced a plan: %v / %v", report, err)
			}
		})
	}
	raw := listingRecipeJSON(t, listingHTMLProfileFixture(t))
	pin := chainDigest(raw)
	if _, err := ReviewListingHTMLProfile(ctx, official, []byte("{"), pin, listingHTMLScope); !al.Is(err, al.Conflict) {
		t.Fatalf("wrong independent pin did not precede invalid JSON: %v", err)
	}
	if _, err := ReviewListingHTMLProfile(ctx, official, raw, pin, "Not an approved scope"); !al.Is(err, al.Denied) {
		t.Fatalf("unknown scope accepted: %v", err)
	}
	var probes al.Registry
	for _, key := range []string{"html.card_fields@1.0.0", "property.rows_from_cards@1.0.0", "property.scan_from_rows@1.0.0", "property.reconcile_scan@1.0.0"} {
		spec, ok := official.Lookup(key)
		if !ok {
			t.Fatal(key)
		}
		if err := probes.Register(al.Func{Descriptor: spec, Apply: func(context.Context, al.Inputs) (any, error) {
			t.Errorf("authoring invoked %s", key)
			return nil, al.Reject(al.Failed)
		}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ReviewListingHTMLProfile(ctx, probes.Snapshot(), raw, pin, listingHTMLScope); err != nil {
		t.Fatalf("compile-only reviewed selectors: %v", err)
	}
}
