package webdata

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSyndicationAuditOracles(t *testing.T) {
	doc := func(k string, children ...any) al.Inputs { return al.Inputs{"document": k, "children": children} }
	lm := func(k string, v any) al.Inputs { return al.Inputs{"location": k, "lastmod": v} }
	bind := func(g, l string) al.Inputs { return al.Inputs{"guid": g, "link": l} }
	tm := func(v any) al.Inputs { return al.Inputs{"timestamp": v} }
	enc := func(a, b, c, d any) al.Inputs {
		return al.Inputs{"declared_bytes": a, "observed_bytes": b, "declared_media": c, "observed_media": d}
	}
	for _, c := range []struct {
		name     string
		in, want al.Inputs
	}{
		{"sitemap.audit_saved_topology", al.Inputs{"root": "secret-root", "documents": []any{doc("secret-detached", "secret-detached"), doc("secret-a", "lost", "secret-root"), doc("secret-root", "secret-a", "secret-b"), doc("secret-b", "lost")}}, al.Inputs{"root_present": true, "reachable_documents": int64(3), "unreachable_documents": int64(1), "missing_references": int64(1), "reachable_cycle": true}},
		{"sitemap.audit_saved_topology", al.Inputs{"root": "secret-root", "documents": []any{doc("secret-detached", "secret-detached")}}, al.Inputs{"root_present": false, "reachable_documents": int64(0), "unreachable_documents": int64(1), "missing_references": int64(1), "reachable_cycle": false}},
		{"sitemap.compare_observed_lastmod", al.Inputs{"before": []any{lm("only-a", nil), lm("secret-a", int64(math.MinInt64)), lm("secret-b", int64(math.MaxInt64)), lm("secret-c", nil), lm("secret-d", int64(0))}, "after": []any{lm("only-b", nil), lm("secret-a", int64(math.MaxInt64)), lm("secret-b", int64(math.MinInt64)), lm("secret-c", nil), lm("secret-d", int64(0))}}, al.Inputs{"before_only": int64(1), "after_only": int64(1), "unchanged": int64(1), "advanced": int64(1), "regressed": int64(1), "unknown": int64(1)}},
		{"feed.audit_page_overlap", al.Inputs{"before": []any{"secret-a", "b", "c"}, "after": []any{"b", "c", "secret-a"}}, al.Inputs{"shared": int64(3), "boundary_overlap": int64(2), "shared_outside_boundary": int64(1), "disjoint": false}},
		{"feed.audit_guid_link_bindings", al.Inputs{"rows": []any{bind("secret-a", "x"), bind("secret-b", "x"), bind("secret-a", "y"), bind("secret-a", "x")}}, al.Inputs{"guid_count": int64(2), "link_count": int64(2), "multi_link_guids": int64(1), "multi_guid_links": int64(1), "repeated_pairs": int64(1)}},
		{"feed.audit_enclosure_metadata", al.Inputs{"rows": []any{enc(int64(math.MaxInt64), int64(math.MaxInt64), "TEXT/plain; foo=secret", "text/plain"), enc(nil, int64(0), nil, "text/plain"), enc(int64(0), int64(1), "image/png", "image/jpeg")}}, al.Inputs{"rows": int64(3), "length_match": int64(1), "length_mismatch": int64(1), "length_unknown": int64(1), "media_match": int64(1), "media_mismatch": int64(1), "media_unknown": int64(1)}},
		{"feed.audit_timestamp_order", al.Inputs{"earliest": int64(0), "latest": int64(1), "rows": []any{tm("1970-01-01T00:00:01Z"), tm("1970-01-01T00:00:00Z"), tm("secret"), tm("1969-12-31T23:59:59Z"), tm(nil), tm("1970-01-01T00:00:02Z"), tm("1970-01-01T00:00:02.0Z")}}, al.Inputs{"omitted": int64(1), "malformed": int64(2), "earlier": int64(1), "later": int64(1), "within": int64(2), "descending_edges": int64(1)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := new(al.Registry)
			if e := Register(r); e != nil {
				t.Fatal(e)
			}
			compiler := al.Compiler{Atoms: r.Snapshot()}
			got, e := compiler.Invoke(t.Context(), c.name+"@1.0.0", c.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("wanted %#v, actual %#v; %v", c.want, got, e)
			}
			raw, e := json.Marshal(got)
			if e != nil || strings.Contains(string(raw), "secret") {
				t.Fatal("report disclosed data")
			}
		})
	}
}

func TestSyndicationRefusesWhole(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{auditSavedSitemapTopology, al.Inputs{"root": "a", "documents": []any{al.Inputs{"document": "a", "children": []any{"z", "z"}}}}, al.Conflict},
		{compareSavedLastmod, al.Inputs{"before": []any{al.Inputs{"location": "a", "lastmod": false}}, "after": []any{}}, al.Invalid},
		{auditSavedFeedOverlap, al.Inputs{"before": []any{"a", "a"}, "after": []any{}}, al.Conflict},
		{auditSavedGUIDLinks, al.Inputs{"rows": []any{al.Inputs{"guid": "\uFFFD", "link": "b"}}}, al.Invalid},
		{auditSavedEnclosures, al.Inputs{"rows": []any{al.Inputs{"declared_bytes": int64(-1), "observed_bytes": nil, "declared_media": nil, "observed_media": nil}}}, al.Invalid},
		{auditSavedFeedTimes, al.Inputs{"earliest": int64(8), "latest": int64(7), "rows": []any{}}, al.Invalid},
		{auditSavedFeedOverlap, al.Inputs{"before": []any{strings.Repeat("x", 1025)}, "after": []any{}}, al.Limit},
		{auditSavedGUIDLinks, al.Inputs{"rows": make([]any, 257)}, al.Limit},
	} {
		if v, e := c.fn(t.Context(), c.in); v != nil || !al.Is(e, c.code) {
			t.Fatalf("bad refusal: %v %v", v, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if v, e := c.fn(ctx, c.in); v != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("bad cancellation: %v %v", v, e)
		}
	}
	a := make([]any, 256)
	for i := range a {
		a[i] = fmt.Sprint(i)
	}
	v, e := auditSavedFeedOverlap(t.Context(), al.Inputs{"before": a, "after": a})
	if e != nil || v.(al.Inputs)["boundary_overlap"] != int64(256) {
		t.Fatal("boundary cap", e)
	}
}
