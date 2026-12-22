package std

import (
	"context"
	"maps"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPropertyReconcileScan(t *testing.T) {
	var r al.Registry
	if err := registerPropertyReconciliation(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	empty := []any{}
	bootstrap := al.Inputs{"source": "synthetic", "scope": "coastal", "captured_at": nil, "listings": empty}
	scan := func(at int64, complete bool, rows ...any) al.Inputs {
		if rows == nil {
			rows = []any{}
		}
		return al.Inputs{"source": "synthetic", "scope": "coastal", "captured_at": at, "complete": complete, "listings": rows}
	}
	price := func(c string, m int64) al.Inputs { return al.Inputs{"currency": c, "minor": m} }
	obs := func(id, currency string, minor int64, status string) al.Inputs {
		return al.Inputs{"external_id": id, "title": "Synthetic " + id, "price": price(currency, minor), "status": status}
	}
	event := func(id, kind string) al.Inputs { return al.Inputs{"external_id": id, "kind": kind} }
	run := func(previous, scan al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "property.reconcile_scan@1.0.0", al.Inputs{"previous": previous, "scan": scan}, al.Limits{Bytes: 4 << 20})
	}
	step := func(previous, scan al.Inputs, events []any) al.Inputs {
		t.Helper()
		raw, err := run(previous, scan)
		if err != nil {
			t.Fatal(err)
		}
		out := raw.(al.Inputs)
		if !reflect.DeepEqual(out["events"], events) {
			t.Fatalf("wanted events %v; got %v", events, out["events"])
		}
		return out["state"].(al.Inputs)
	}
	check := func(previous, scan al.Inputs, code al.Code) {
		t.Helper()
		got, err := run(previous, scan)
		if got != nil || !al.Is(err, code) {
			t.Fatalf("wanted %s; got %T (%v)", code, got, err)
		}
	}
	row := func(state al.Inputs, index int) al.Inputs { return state["listings"].([]any)[index].(al.Inputs) }
	a, b := obs("A", "USD", 100, "active"), obs("B", "RUB", 200, "active")
	b["photo_ref"], b["listing_ref"] = "synthetic-photo-B", "synthetic-B"
	s1 := step(bootstrap, scan(1, true, b, a), []any{event("A", "new"), event("B", "new")})
	s2 := step(s1, scan(2, false, obs("A", "USD", 90, "active")), []any{event("A", "changed")})
	if !reflect.DeepEqual(row(s1, 1), row(s2, 1)) {
		t.Fatal("incomplete omission changed unseen B")
	}
	s3 := step(s2, scan(3, true, obs("A", "USD", 90, "active")), []any{event("B", "missing")})
	s4 := step(s3, scan(4, true, obs("A", "USD", 90, "active")), empty)
	if row(s4, 1)["status"] != "missing" || row(s4, 1)["last_seen"] != int64(1) {
		t.Fatal("missing status advanced observation time")
	}
	s5 := step(s4, scan(5, true, obs("B", "USD", math.MaxInt64, "active"), obs("A", "USD", 90, "active")), []any{event("B", "reappeared")})
	wantHistory := []any{al.Inputs{"at": int64(1), "price": price("RUB", 200)}, al.Inputs{"at": int64(5), "price": price("USD", math.MaxInt64)}}
	if !reflect.DeepEqual(row(s5, 1)["price_history"], wantHistory) || row(s5, 1)["photo_ref"] != nil || row(s1, 1)["photo_ref"] != "synthetic-photo-B" {
		t.Fatal("price history or reference state is wrong")
	}
	s6 := step(s5, scan(6, true, obs("B", "USD", math.MaxInt64, "sold_confirmed"), obs("A", "USD", 90, "active")), []any{event("B", "sold_confirmed")})
	s7 := step(s6, scan(7, true, obs("A", "USD", 90, "active")), empty)
	if row(s7, 1)["status"] != "sold_confirmed" || row(s7, 1)["last_seen"] != int64(6) {
		t.Fatal("sold status did not remain explicit")
	}
	check(s7, scan(8, true, b), al.Conflict)
	check(s7, scan(7, true), al.Conflict)
	check(s7, scan(8, true, a, a), al.Invalid)
	mismatch := scan(8, true)
	mismatch["scope"] = "other"
	check(s7, mismatch, al.Conflict)
	negative := obs("C", "USD", -1, "active")
	check(s7, scan(8, true, negative), al.Invalid)
	check(s7, scan(8, true, obs("C", "RUB", 1, "missing")), al.Invalid)
	injected := maps.Clone(a)
	injected["unknown"] = "untrusted"
	check(s7, scan(8, true, injected), al.Invalid)
	step(bootstrap, scan(1, true, obs("C", "RUB", 1, "sold_confirmed")), []any{event("C", "sold_confirmed")})
	tooMany := make([]any, propertyListingLimit+1)
	for i := range tooMany {
		tooMany[i] = a
	}
	check(bootstrap, scan(1, true, tooMany...), al.Limit)

	badState := maps.Clone(s2)
	badRow := maps.Clone(row(s2, 0))
	badRow["price_history"] = []any{al.Inputs{"at": int64(1), "price": price("USD", 100)}}
	badState["listings"] = []any{badRow, row(s2, 1)}
	check(badState, scan(8, true), al.Invalid)
	history := make([]any, propertyHistoryLimit)
	for i := range history {
		history[i] = al.Inputs{"at": int64(i), "price": price("USD", int64(i))}
	}
	exhausted := al.Inputs{"external_id": "A", "title": "Synthetic A", "status": "active", "first_seen": int64(0), "last_seen": int64(propertyHistoryLimit - 1), "price": price("USD", propertyHistoryLimit-1), "price_history": history}
	full := maps.Clone(bootstrap)
	full["captured_at"], full["listings"] = int64(propertyHistoryLimit-1), []any{exhausted}
	check(full, scan(propertyHistoryLimit, true, a), al.Limit)
}
