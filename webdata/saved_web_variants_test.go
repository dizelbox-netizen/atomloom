package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebVariantReceipts(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct {
		op   string
		in   al.Inputs
		want any
	}{
		{"html.project_figure_records", al.Inputs{"html": `<figure><img src="img.png" alt=""><figcaption>A <em>figure</em></figcaption></figure><figure><p>No image</p></figure>`}, []any{al.Inputs{"caption": "A figure", "has_direct_image": true, "src": "img.png", "alt": ""}, al.Inputs{"caption": nil, "has_direct_image": false, "src": nil, "alt": nil}}},
		{"html.extract_marked_code_blocks", al.Inputs{"html": "<pre><code class='example go'>a &lt; b\n  c</code></pre><pre><code>ignored</code></pre>", "class": "go"}, []any{al.Inputs{"ordinal": int64(1), "text": "a < b\n  c"}}},
		{"xml.project_qualified_attribute_tokens", al.Inputs{"text": `<r xmlns:q="urn:q"><a q:tags="one&#9;two one"/><a tags="ignored"/><a q:tags=""/></r>`, "element": al.Inputs{"local": "a", "namespace": ""}, "attribute": al.Inputs{"local": "tags", "namespace": "urn:q"}}, []any{al.Inputs{"occurrence": int64(1), "present": true, "tokens": []any{"one", "two", "one"}}, al.Inputs{"occurrence": int64(2), "present": false, "tokens": []any{}}, al.Inputs{"occurrence": int64(3), "present": true, "tokens": []any{}}}},
		{"http.choose_saved_representation_variant", al.Inputs{"accept": []any{"text/html;q=0.9,application/json;q=0.6"}, "accept_encoding": []any{"br;q=0.3,gzip;q=0.7,identity;q=0"}, "variants": []any{al.Inputs{"media": "text/html", "coding": "br"}, al.Inputs{"media": "application/json", "coding": "gzip"}, al.Inputs{"media": "text/html", "coding": "identity"}}}, al.Inputs{"selected": true, "variant_index": int64(1), "media_quality_milli": int64(600), "coding_quality_milli": int64(700)}},
		{"http.decode_cors_metadata_shape", al.Inputs{"allow_origin": []any{"https://fixture.invalid:8443"}, "allow_credentials": []any{"true"}}, al.Inputs{"origin_kind": "origin", "credentials_declared": true, "wildcard_with_credentials": false}},
		{"http.decode_cors_metadata_shape", al.Inputs{"allow_origin": []any{"*"}, "allow_credentials": []any{"true"}}, al.Inputs{"origin_kind": "wildcard", "credentials_declared": true, "wildcard_with_credentials": true}},
		{"openapi.project_declared_form_fields", al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/demo":{"post":{"requestBody":{"content":{"application/x-www-form-urlencoded":{"schema":{"type":"object","additionalProperties":false,"properties":{"x":{"type":"string"},"n":{"type":"integer","format":"int64"}},"required":["n"]}}}}}}}}`, "method": "POST", "path": "/demo"}, []any{al.Inputs{"name": "n", "kind": "int64", "required": true}, al.Inputs{"name": "x", "kind": "string", "required": false}}},
	} {
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", x.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, x.want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, x.want, e)
		}
	}
}
func TestSavedWebVariantRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectSavedFigures, al.Inputs{"html": "<figure><img><img></figure>"}, al.Conflict},
		{extractSavedCodeBlocks, al.Inputs{"html": "", "class": "not one"}, al.Invalid},
		{projectSavedXMLAttrTokens, al.Inputs{"text": "<p:a/>", "element": al.Inputs{"local": "a", "namespace": ""}, "attribute": al.Inputs{"local": "x", "namespace": ""}}, al.Invalid},
		{chooseSavedVariant, al.Inputs{"accept": []any{}, "accept_encoding": []any{}, "variants": []any{al.Inputs{"media": "text/html", "coding": "gzip"}, al.Inputs{"media": "TEXT/html", "coding": "GZIP"}}}, al.Conflict},
		{decodeSavedCORSShape, al.Inputs{"allow_origin": []any{"https://fixture.invalid/path"}, "allow_credentials": []any{}}, al.Invalid},
		{projectSavedFormFields, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"post":{"requestBody":{"content":{"application/x-www-form-urlencoded":{"encoding":{}}}}}}}}`, "method": "POST", "path": "/"}, al.Invalid},
	} {
		if v, e := x.fn(t.Context(), x.in); v != nil || !al.Is(e, x.code) {
			t.Fatal("whole refusal mismatch", v, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if v, e := x.fn(ctx, x.in); v != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel mismatch", v, e)
		}
	}
}
