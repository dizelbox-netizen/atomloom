package webdata

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedWebShapesExact(t *testing.T) {
	rule := func(key string, min, max int64) al.Inputs { return al.Inputs{"name": key, "min": min, "max": max} }
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, v := range []struct {
		name     string
		in, want al.Inputs
	}{
		{"http.audit_saved_vary_coverage", al.Inputs{"vary": []any{"X-Secret, ACCEPT", "accept"}, "observed_names": []any{"Accept", "accept"}}, al.Inputs{"wildcard": false, "covered": int64(1), "missing": int64(1), "all_named_fields_present": false}},
		{"http.audit_saved_vary_coverage", al.Inputs{"vary": []any{" * "}, "observed_names": []any{"X-Secret"}}, al.Inputs{"wildcard": true, "covered": int64(0), "missing": int64(0), "all_named_fields_present": false}},
		{"http.audit_saved_header_shape", al.Inputs{"names": []any{"x-secret", "X-Secret", "other"}, "rules": []any{rule("X-SECRET", 0, 1), rule("absent", 1, 2), rule("optional", 0, 0)}}, al.Inputs{"within": int64(1), "below": int64(1), "above": int64(1), "unlisted_occurrences": int64(1)}},
		{"http.compare_content_coding_chains", al.Inputs{"before": []any{"GZIP, secret, BR"}, "after": []any{"gzip", "SECRET"}}, al.Inputs{"before_stages": int64(3), "after_stages": int64(2), "common_prefix": int64(2), "equal": false, "first_difference": int64(2)}},
		{"http.compare_content_coding_chains", al.Inputs{"before": []any{}, "after": []any{}}, al.Inputs{"before_stages": int64(0), "after_stages": int64(0), "common_prefix": int64(0), "equal": true, "first_difference": nil}},
		{"html.compare_selector_coverage", al.Inputs{"before": `<main><div class=x>secret</div><div class=x>secret</div></main><template><div class=x></div></template>`, "after": `<main><div class=x>secret</div></main>`, "selector": "main > div.x", "min_matches": int64(2), "max_matches": int64(3)}, al.Inputs{"before_matches": int64(2), "after_matches": int64(1), "before_in_range": true, "after_in_range": false}},
		{"xml.audit_expanded_namespace_usage", al.Inputs{"text": `<p:r xmlns:p="urn:secret" xmlns:q="urn:secret" xmlns="urn:a" p:flag="secret" bare="b"><q:x/><x/><x xmlns="" xml:lang="en"/></p:r>`, "allowed_namespaces": []any{"", "urn:a"}}, al.Inputs{"elements": int64(4), "attributes": int64(3), "distinct_namespaces": int64(4), "unlisted_elements": int64(2), "unlisted_attributes": int64(2)}},
		{"url.audit_query_key_shape", al.Inputs{"query": "%78=secret&x&X=secret&+=secret&%20=secret", "rules": []any{rule("x", 1, 1), rule("X", 1, 1), rule(" ", 2, 2), rule("z", 1, 1)}}, al.Inputs{"within": int64(2), "above": int64(1), "below": int64(1), "unlisted_occurrences": int64(0)}},
	} {
		got, e := c.Invoke(t.Context(), v.name+"@1.0.0", v.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, v.want) {
			t.Fatalf("%s got %#v, want %#v, err %v", v.name, got, v.want, e)
		}
		b, e := json.Marshal(got)
		if e != nil || strings.Contains(string(b), "secret") {
			t.Fatal("redaction mismatch")
		}
	}
}

func TestSavedWebShapesRefuseWhole(t *testing.T) {
	one := al.Inputs{"name": "X-secret", "min": int64(0), "max": int64(1)}
	for _, v := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{auditVaryCoverage, al.Inputs{"vary": []any{"*,X-secret"}, "observed_names": []any{}}, al.Invalid},
		{auditHeaderShape, al.Inputs{"names": []any{}, "rules": []any{one, al.Inputs{"name": "x-secret", "min": int64(0), "max": int64(1)}}}, al.Conflict},
		{compareCodingChains, al.Inputs{"before": []any{strings.Repeat("x,", 64) + "x"}, "after": []any{}}, al.Limit},
		{compareCodingChains, al.Inputs{"before": []any{"gzip,identity"}, "after": []any{}}, al.Invalid},
		{compareSelectorCoverage, al.Inputs{"before": "", "after": "", "selector": "div", "min_matches": int64(3), "max_matches": int64(2)}, al.Invalid},
		{auditExpandedNamespaces, al.Inputs{"text": "<p:x/>", "allowed_namespaces": []any{}}, al.Invalid},
		{auditExpandedNamespaces, al.Inputs{"text": "<x/>", "allowed_namespaces": []any{"", ""}}, al.Conflict},
		{auditQueryShape, al.Inputs{"query": "x=%ZZ", "rules": []any{}}, al.Invalid},
	} {
		if x, e := v.fn(t.Context(), v.in); x != nil || !al.Is(e, v.code) {
			t.Fatal("refusal mismatch", x, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if x, e := v.fn(ctx, v.in); x != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel mismatch", x, e)
		}
	}
}
