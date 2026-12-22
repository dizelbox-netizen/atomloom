package std

import (
	"context"
	"maps"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPropertyRowsFromCards(t *testing.T) {
	var r al.Registry
	if err := registerPropertyCardsRows(&r); err != nil {
		t.Fatal(err)
	}
	if err := registerPropertyScanRows(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "property."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	run := func(rows []any, currency string, digits int64) (any, error) {
		return call("rows_from_cards", al.Inputs{"cards": rows, "currency": currency, "minor_digits": digits})
	}
	card := func(id, price string) al.Inputs {
		return al.Inputs{"external_id": id, "title": "Synthetic " + id, "price_decimal": price, "status": "active"}
	}
	row := func(id string, p int64) al.Inputs {
		return al.Inputs{"external_id": id, "title": "Synthetic " + id, "price_minor": p, "currency": "RUB", "status": "active"}
	}
	b, a, z := card("B", "12450.7"), card("A", "92233720368547758.07"), card("Z", "0.01")
	b["listing_ref"] = "  opaque fixture B  "
	a["status"] = "sold_confirmed"
	wB, wA := row("B", 1245070), row("A", math.MaxInt64)
	wB["listing_ref"], wA["status"] = b["listing_ref"], a["status"]
	got, err := run([]any{b, a, z}, "RUB", 2)
	want := []any{wB, wA, row("Z", 1)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("wanted %v; got %v (%v)", want, got, err)
	}
	if got, err = call("scan_from_rows", al.Inputs{"rows": got, "currency": "RUB", "source": "fixture", "scope": "scope", "captured_at": int64(0), "complete": false}); got != nil || !al.Is(err, al.Invalid) {
		t.Fatalf("unexpected allowed extra port: %T (%v)", got, err)
	}
	if got, err = call("scan_from_rows", al.Inputs{"rows": want, "source": "fixture", "scope": "scope", "captured_at": int64(0), "complete": false}); err != nil || got == nil {
		t.Fatalf("mapper rows incompatible with builder: %T (%v)", got, err)
	}
	for _, tc := range []struct {
		s  string
		d  int
		w  int64
		ok bool
	}{
		{"0", 0, 0, true}, {"0.0", 1, 0, true}, {"12", 2, 1200, true}, {"12", 0, 12, true}, {"0.000001", 6, 1, true},
		{"9223372036854775807", 0, math.MaxInt64, true}, {"92233720368547758.08", 2, 0, false},
		{"1,20", 2, 0, false}, {"01.00", 2, 0, false}, {"12.", 2, 0, false}, {"1.230", 2, 0, false}, {"1.2", 0, 0, false},
		{"1e2", 2, 0, false}, {"-1", 2, 0, false}, {"+1", 2, 0, false}, {" 1", 2, 0, false}, {"1 ", 2, 0, false}, {"١", 2, 0, false},
	} {
		v, ok := propertyCardMinor(tc.s, tc.d)
		if ok != tc.ok || ok && v != tc.w {
			t.Fatalf("parse %q: got %d/%v", tc.s, v, ok)
		}
	}
	changed := func(k string, v any) []any { x := maps.Clone(b); x[k] = v; return []any{x} }
	missing := maps.Clone(b)
	delete(missing, "price_decimal")
	for _, tc := range []struct {
		cards    []any
		currency string
		d        int64
	}{
		{[]any{b, b}, "RUB", 2}, {[]any{missing}, "RUB", 2}, {changed("status", "missing"), "RUB", 2},
		{changed("listing_ref", nil), "RUB", 2}, {changed("listing_ref", ""), "RUB", 2}, {changed("wrong", true), "RUB", 2},
		{changed("price_decimal", "92233720368547758.08"), "RUB", 2}, {[]any{}, "rub", 2}, {[]any{}, "RUB", 7},
	} {
		got, err := run(tc.cards, tc.currency, tc.d)
		if got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("wanted invalid; got %T (%v)", got, err)
		}
	}
}
