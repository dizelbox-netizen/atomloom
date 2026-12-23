package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedInventoryCompositionFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want string }{
		{"html.project_jsonld_offer_price_records", `{"html":"<script type=\"application/ld+json\">{\"@graph\":[{\"@type\":\"Offer\",\"price\":\"001.250\",\"priceCurrency\":\"USD\"},{\"@type\":\"Offer\",\"price\":0,\"priceCurrency\":\"RUB\"}]}</script>"}`, `[{"ordinal":1,"amount_decimal":"001.250","currency":"USD"},{"ordinal":2,"amount_decimal":"0","currency":"RUB"}]`},
		{"html.project_scoped_microdata_properties", `{"html":"<div id=\"demo\" itemscope><span itemprop=\"title\">Outer<span itemscope>ignored</span> label</span><meta itemprop=\"code\" content=\"0007\"><time itemprop=\"date\" datetime=\"2024-04-01\">ignored</time></div>","id":"demo","properties":["title","code","date","absent"]}`, `{"title":["Outer label"],"code":["0007"],"date":["2024-04-01"],"absent":[]}`},
		{"xml.project_schema_location_declarations", `{"text":"<r xmlns:i=\"http://www.w3.org/2001/XMLSchema-instance\" i:schemaLocation=\"urn:a a.xsd urn:b b.xsd\"><x i:noNamespaceSchemaLocation=\"local.xsd\"/></r>"}`, `[{"element_ordinal":1,"namespace":"urn:a","location":"a.xsd"},{"element_ordinal":1,"namespace":"urn:b","location":"b.xsd"},{"element_ordinal":2,"namespace":null,"location":"local.xsd"}]`},
		{"http.reconcile_saved_rate_limit_observations", `{"rows":[{"observed":1,"reset":9,"limit":100,"remaining":99},{"observed":2,"reset":9,"limit":100,"remaining":95},{"observed":3,"reset":12,"limit":20,"remaining":20}]}`, `[{"ordinal":1,"reset_relation":"first","remaining_delta":null,"used":1},{"ordinal":2,"reset_relation":"same_reset","remaining_delta":-4,"used":5},{"ordinal":3,"reset_relation":"later_reset","remaining_delta":null,"used":0}]`},
		{"http.compare_saved_content_language_sets", `{"before":["EN, fr, de"],"after":["fr, en, es"]}`, `{"added":["es"],"removed":["de"],"retained":["en","fr"],"retained_order_changed":true}`},
		{"openapi.compare_declared_request_media_profiles", `{"before":"{\"openapi\":\"3.1.0\",\"paths\":{\"/items\":{\"post\":{\"requestBody\":{\"required\":true,\"content\":{\"application/json\":{}}}}}}}","after":"{\"openapi\":\"3.1.0\",\"paths\":{\"/items\":{\"post\":{\"requestBody\":{\"required\":false,\"content\":{\"text/plain\":{},\"application/json\":{}}}}}}}","method":"POST","path":"/items"}`, `{"before_in_after":true,"after_in_before":false}`},
	} {
		v, e := al.Decode([]byte(x.in))
		if e != nil {
			t.Fatal(e)
		}
		want, e := al.Decode([]byte(x.want))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", v.(al.Inputs), al.Limits{})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, want, e)
		}
	}
}
func TestSavedInventoryCompositionRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectSavedOfferPrices, al.Inputs{"html": `<script type="application/ld+json">{"@type":"Offer","price":"-1","priceCurrency":"USD"}</script>`}, al.Invalid},
		{projectSavedMicrodata, al.Inputs{"html": `<div itemscope id="x" itemref="external"></div>`, "id": "x", "properties": []any{"title"}}, al.Invalid},
		{projectSavedSchemaLocations, al.Inputs{"text": `<r xmlns:i="http://www.w3.org/2001/XMLSchema-instance" i:schemaLocation="urn:a"/>`}, al.Invalid},
		{reconcileSavedQuotaRows, al.Inputs{"rows": []any{al.Inputs{"observed": int64(4), "reset": int64(3), "limit": int64(4), "remaining": int64(1)}}}, al.Invalid},
		{compareSavedLanguageSets, al.Inputs{"before": []any{"en, EN"}, "after": []any{}}, al.Conflict},
		{compareSavedRequestMediaProfiles, al.Inputs{"before": `{"openapi":"3.1.0","paths":{"/items":{"post":{"requestBody":{"$ref":"#/local"}}}}}`, "after": "{}", "method": "POST", "path": "/items"}, al.Invalid},
	} {
		if v, e := x.fn(t.Context(), x.in); v != nil || !al.Is(e, x.code) {
			t.Fatal("whole refusal", v, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if v, e := x.fn(ctx, x.in); v != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel", v, e)
		}
	}
}
