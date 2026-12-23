package webdata

import (
	"context"
	"encoding/json"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedWebAuditReceipts(t *testing.T) {
	dom := al.Inputs{"html": `<div id="secret"></div><span id=secret></span><p id=ok></p><i aria-labelledby="secret ok gone ok" aria-controls="ok"></i><template><b id=ok aria-controls=gone></b></template><svg><g id="ok"/></svg>`}
	methods := al.Inputs{"GET": true, "HEAD": false, "POST": false, "PUT": false, "DELETE": false, "CONNECT": false, "OPTIONS": true, "TRACE": false, "PATCH": false}
	for _, c := range []struct {
		fn       func(context.Context, al.Inputs) (any, error)
		in, want al.Inputs
	}{
		{auditSavedLength, al.Inputs{"values": []any{" \t0007 "}, "body_bytes": int64(6)}, al.Inputs{"matches": false, "observed_short": true, "observed_long": false}},
		{auditSavedLength, al.Inputs{"values": []any{"0"}, "body_bytes": int64(math.MaxInt64)}, al.Inputs{"matches": false, "observed_short": false, "observed_long": true}},
		{auditSavedMedia, al.Inputs{"before": []any{`TEXT/HTML;charset="UTF-8";foo=secret`}, "after": []any{"text/html;charset=utf-8"}}, al.Inputs{"same_media_type": true, "before_has_charset": true, "after_has_charset": true, "same_declared_charset": true}},
		{auditSavedMedia, al.Inputs{"before": []any{"text/plain"}, "after": []any{"text/html;charset=utf-8"}}, al.Inputs{"same_media_type": false, "before_has_charset": false, "after_has_charset": true, "same_declared_charset": false}},
		{inventorySavedAllow, al.Inputs{"values": []any{"GET, secret", "OPTIONS, GET, get, secret"}}, al.Inputs{"standard": methods, "extension_count": int64(2)}},
		{auditSavedIDs, dom, al.Inputs{"id_count": int64(3), "distinct_id_count": int64(2), "duplicate_id_count": int64(1)}},
		{auditSavedIDRefs, dom, al.Inputs{"references": int64(5), "unique": int64(3), "missing": int64(1), "ambiguous": int64(1)}},
	} {
		got, e := c.fn(t.Context(), c.in)
		if e != nil || !reflect.DeepEqual(got, c.want) {
			t.Fatalf("unexpected receipt %v: %v", got, e)
		}
		enc, e := json.Marshal(got)
		if e != nil || strings.Contains(string(enc), "secret") {
			t.Fatal("receipt leak")
		}
	}
}
func TestSavedAgeWideOracle(t *testing.T) {
	for _, age := range []int64{0, 1, 9, math.MaxInt64} {
		for _, elapsed := range []int64{0, 1, 9, math.MaxInt64} {
			for _, budget := range []int64{0, 1, 9, math.MaxInt64} {
				sum := new(big.Int).Add(big.NewInt(age), big.NewInt(elapsed))
				remain := new(big.Int).Sub(big.NewInt(budget), sum)
				n := remain.Sign()
				if n < 0 {
					remain.SetInt64(0)
				}
				got, e := auditSavedAge(t.Context(), al.Inputs{"values": []any{big.NewInt(age).String()}, "elapsed_seconds": elapsed, "budget_seconds": budget})
				want := al.Inputs{"within_budget": n > 0, "at_budget": n == 0, "over_budget": n < 0, "remaining_seconds": remain.Int64()}
				if e != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("age wide oracle mismatch: %v %v", got, e)
				}
			}
		}
	}
}
func TestSavedWebAuditRefusals(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{auditSavedLength, al.Inputs{"values": []any{"7", "7"}, "body_bytes": int64(7)}, al.Invalid},
		{auditSavedLength, al.Inputs{"values": []any{"9223372036854775808"}, "body_bytes": int64(0)}, al.Invalid},
		{auditSavedLength, al.Inputs{"values": []any{"1,1"}, "body_bytes": int64(1)}, al.Invalid},
		{auditSavedAge, al.Inputs{"values": []any{"+1"}, "elapsed_seconds": int64(0), "budget_seconds": int64(1)}, al.Invalid},
		{auditSavedAge, al.Inputs{"values": []any{"1"}, "elapsed_seconds": int64(-1), "budget_seconds": int64(1)}, al.Invalid},
		{auditSavedMedia, al.Inputs{"before": []any{`text/html;charset="secret invalid"`}, "after": []any{"text/html"}}, al.Invalid},
		{inventorySavedAllow, al.Inputs{"values": []any{"GET, secret,"}}, al.Invalid},
		{inventorySavedAllow, al.Inputs{"values": []any{"GET, MÉTHOD"}}, al.Invalid},
		{auditSavedIDs, al.Inputs{"html": "<p id='" + strings.Repeat("x", 513) + "'>"}, al.Limit},
		{auditSavedIDRefs, al.Inputs{"html": "<i aria-controls='" + strings.Repeat("x", 513) + "'>"}, al.Limit},
	} {
		got, e := c.fn(t.Context(), c.in)
		if got != nil || !al.Is(e, c.code) {
			t.Fatalf("expected opaque full refusal, got %v %v", got, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if got, e = c.fn(ctx, c.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("expected cancellation, got %v %v", got, e)
		}
	}
}

func TestSavedWebAuditCatalog(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	want := map[string]al.Ports{
		"http.audit_saved_content_length": {"values": al.Array, "body_bytes": al.Int},
		"http.audit_saved_age_budget":     {"values": al.Array, "elapsed_seconds": al.Int, "budget_seconds": al.Int},
		"http.audit_saved_media_type":     {"before": al.Array, "after": al.Array},
		"http.inventory_allow_methods":    {"values": al.Array},
		"html.audit_document_ids":         {"html": al.String},
		"html.audit_id_references":        {"html": al.String},
	}
	for _, a := range r.Snapshot().Catalog() {
		if ports, ok := want[a.Name]; ok {
			if a.Version != "1.0.0" || a.Output != al.Object || a.Effect != al.Pure || !reflect.DeepEqual(ports, a.Inputs) {
				t.Fatal("unexpected descriptor", a.Name)
			}
			delete(want, a.Name)
		}
	}
	if len(want) != 0 {
		t.Fatal("missing saved data descriptors", want)
	}
}
