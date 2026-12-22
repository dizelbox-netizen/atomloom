package std

import (
	"context"
	"maps"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPropertyScanFromRows(t *testing.T) {
	var r al.Registry
	for _, f := range []func(*al.Registry) error{registerPropertyScanRows, registerPropertyReconciliation, registerCSVSchema} {
		if err := f(&r); err != nil {
			t.Fatal(err)
		}
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	csv := "external_id,title,currency,price_minor,status,photo_ref,listing_ref\nB,Synthetic B,RUB,9223372036854775807,active,,listing B\nA,Synthetic A,USD,10,sold_confirmed,photo A,\n"
	data, err := call("csv.decode_typed", al.Inputs{"text": csv, "schema": al.Inputs{"external_id": "string", "title": "string", "currency": "string", "price_minor": "int64", "status": "string", "photo_ref": "string", "listing_ref": "string"}})
	if err != nil {
		t.Fatal(err)
	}
	build := func(rows []any, complete bool) (any, error) {
		return call("property.scan_from_rows", al.Inputs{"rows": rows, "source": "fixture", "scope": "zone", "captured_at": int64(42), "complete": complete})
	}
	got, err := build(data.([]any), false)
	want := al.Inputs{"source": "fixture", "scope": "zone", "captured_at": int64(42), "complete": false, "listings": []any{
		al.Inputs{"external_id": "A", "title": "Synthetic A", "price": al.Inputs{"currency": "USD", "minor": int64(10)}, "status": "sold_confirmed", "photo_ref": "photo A"},
		al.Inputs{"external_id": "B", "title": "Synthetic B", "price": al.Inputs{"currency": "RUB", "minor": int64(math.MaxInt64)}, "status": "active", "listing_ref": "listing B"},
	}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("wanted %v; got %v (%v)", want, got, err)
	}
	out, err := call("property.reconcile_scan", al.Inputs{"scan": got, "previous": al.Inputs{"source": "fixture", "scope": "zone", "captured_at": nil, "listings": []any{}}})
	if err != nil || !reflect.DeepEqual(out.(al.Inputs)["events"], []any{al.Inputs{"external_id": "A", "kind": "sold_confirmed"}, al.Inputs{"external_id": "B", "kind": "new"}}) {
		t.Fatalf("could not consume scan: %v (%v)", out, err)
	}
	for _, complete := range []bool{true, false} {
		got, err := build([]any{}, complete)
		if err != nil || got.(al.Inputs)["complete"] != complete {
			t.Fatalf("completeness changed: %v (%v)", got, err)
		}
	}
	rows := data.([]any)
	base := rows[0].(al.Inputs)
	changed := func(k string, v any) []any { row := maps.Clone(base); row[k] = v; return []any{row} }
	missing := maps.Clone(base)
	delete(missing, "title")
	for _, tc := range []struct {
		name string
		rows []any
	}{
		{"duplicate", []any{base, base}}, {"missing", []any{missing}}, {"negative", changed("price_minor", int64(-1))},
		{"wrong price type", changed("price_minor", "10")}, {"unsupported status", changed("status", "missing")},
		{"currency case", changed("currency", "rub")}, {"no extra fields", changed("ignored", "x")},
		{"null ref", changed("photo_ref", nil)}, {"oversize ref", changed("photo_ref", strings.Repeat("x", 1025))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := build(tc.rows, true)
			if got != nil || !al.Is(e, al.Invalid) {
				t.Fatalf("wanted Invalid, got %T (%v)", got, e)
			}
		})
	}
	many := make([]any, propertyListingLimit+1)
	for i := range many {
		many[i] = base
	}
	got, err = build(many, true)
	if got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("wanted Limit, got %T (%v)", got, err)
	}
}
