package webdata

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedWebReconciliationReceipts(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	compiler := al.Compiler{Atoms: r.Snapshot()}
	name := func(local, ns string) al.Inputs { return al.Inputs{"local": local, "namespace": ns} }
	for _, v := range []struct {
		op       string
		in, want al.Inputs
	}{
		{"openapi.compare_declared_operations", al.Inputs{"before": `{"openapi":"3.1.0","paths":{"/old":{"get":{"operationId":"secret"}},"/keep":{"put":{}},"/updated":{"head":{}}}}`, "after": `{"openapi":"3.1.1","paths":{"/new":{"get":{"operationId":"secret"}},"/keep":{"put":{}},"/updated":{"head":{"operationId":"secret2"}}}}`}, al.Inputs{"added": int64(1), "removed": int64(1), "same_route_same_id": int64(1), "same_route_changed_id": int64(1), "shared_ids_moved": int64(1)}},
		{"html.audit_canonical_targets", al.Inputs{"expected": "/secret?a=x", "html": `<head><link rel="other CANONICAL" href=" /secret?a=x "><link rel=canonical><link rel=canonical href="/other"></head><body><link rel=canonical href="/secret?a=x"></body>`}, al.Inputs{"declarations": int64(3), "missing_target": int64(1), "matching_target": int64(1), "other_target": int64(1), "single_matching_target": false}},
		{"html.audit_label_bindings", al.Inputs{"html": `<label for=secret></label><label for=dup></label><label for=hidden></label><label for=absent></label><label for=""></label><label></label><input id=secret><div id=dup></div><input id=dup><input type=HIDDEN id=hidden>`}, al.Inputs{"without_for": int64(1), "empty_for": int64(1), "bound": int64(1), "missing": int64(1), "ambiguous": int64(1), "non_labelable": int64(1)}},
		{"html.audit_image_alt_coverage", al.Inputs{"html": `<img src=secret><img alt=" &#9; "><img alt=secret><template><img></template><svg><image/></svg>`}, al.Inputs{"images": int64(3), "missing_alt": int64(1), "blank_alt": int64(1), "nonblank_alt": int64(1)}},
		{"xml.audit_direct_child_cardinality", al.Inputs{"text": `<r xmlns:a="urn:secret" xmlns:b="urn:secret"><a:p><b:c/><b:c/><z><b:c/></z></a:p><a:p><b:c/></a:p><a:p><c/></a:p></r>`, "parent": name("p", "urn:secret"), "child": name("c", "urn:secret"), "min": int64(1), "max": int64(1)}, al.Inputs{"parents": int64(3), "matching_direct_children": int64(3), "below": int64(1), "within": int64(1), "above": int64(1)}},
		{"url.compare_query_multisets", al.Inputs{"before": "x=secret&%78=secret&z=a+b&empty", "after": "empty=&z=a%20b&x=secret&x=other&x=other"}, al.Inputs{"shared_occurrences": int64(3), "before_only_occurrences": int64(1), "after_only_occurrences": int64(2), "equal_multisets": false}},
	} {
		got, e := compiler.Invoke(t.Context(), v.op+"@1.0.0", v.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, v.want) {
			t.Fatalf("%s got %v want %v err %v", v.op, got, v.want, e)
		}
		b, e := json.Marshal(got)
		if e != nil || strings.Contains(string(b), "secret") {
			t.Fatal("raw capture disclosed")
		}
	}
}
func TestSavedWebReconciliationRejectsWhole(t *testing.T) {
	for _, v := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{compareDeclaredOperations, al.Inputs{"before": `{"openapi":"3.1.0","paths":{"/a":{"get":{"operationId":"same"}},"/b":{"get":{"operationId":"same"}}}}`, "after": `{"openapi":"3.1.0","paths":{}}`}, al.Conflict},
		{auditCanonicalTargets, al.Inputs{"html": "", "expected": " "}, al.Invalid},
		{auditLabelBindings, al.Inputs{"html": "<input id='" + strings.Repeat("x", 513) + "'>"}, al.Limit},
		{auditImageAlt, al.Inputs{"html": strings.Repeat(" ", (256<<10)+1)}, al.Limit},
		{auditXMLCardinality, al.Inputs{"text": "<p/>", "parent": al.Inputs{"local": "p", "namespace": ""}, "child": al.Inputs{"local": "c", "namespace": ""}, "min": int64(2), "max": int64(1)}, al.Invalid},
		{compareSavedQueryMultisets, al.Inputs{"before": "x=%ZZ", "after": ""}, al.Invalid},
	} {
		if got, e := v.fn(t.Context(), v.in); got != nil || !al.Is(e, v.code) {
			t.Fatal("opaque refusal mismatch", got, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if got, e := v.fn(ctx, v.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel mismatch", got, e)
		}
	}
}
