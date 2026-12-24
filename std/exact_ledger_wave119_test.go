package std

import (
	"bytes"
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestLedgerWave119Example(t *testing.T) {
	read := func(p string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	d := read("../examples/ledger-wave119/input.json")
	want := read("../examples/ledger-wave119/expected.json")
	for _, c := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		keys []string
	}{
		{"journal", a119Journal, []string{"opening", "postings"}},
		{"reverse", a119Reverse, []string{"original", "reversals"}},
		{"allocate", a119Allocate, []string{"invoices", "payments"}},
		{"match", a119Match, []string{"statements", "lines", "maximum_lag"}},
		{"aging", a119Aging, []string{"invoices", "allocations", "as_of", "overdue_boundaries"}},
		{"tax", a119Tax, []string{"lines", "rounding"}},
		{"fifo", a119FIFO, []string{"events"}},
		{"avg", a119Average, []string{"events"}},
		{"fx", a119FX, []string{"quantity", "book_numerator", "book_denominator", "side", "settlements"}},
		{"accrual", a119Accrual, []string{"amount", "boundaries", "observed"}},
		{"three", a119Three, []string{"orders", "receipts", "invoices"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := al.Inputs{}
			for _, k := range c.keys {
				in[k] = d[c.name+"_"+k]
			}
			before, _ := json.Marshal(in)
			got, e := c.fn(t.Context(), in)
			if e != nil {
				t.Fatal(e)
			}
			a, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			b, _ := json.Marshal(want[c.name])
			if !bytes.Equal(a, b) {
				t.Fatal(string(a), string(b))
			}
			after, _ := json.Marshal(in)
			if !bytes.Equal(before, after) {
				t.Fatal("mutation")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, e = c.fn(ctx, in); al.CodeOf(e) != al.Canceled {
				t.Fatal("cancellation", e)
			}
		})
	}
}
func TestLedgerWave119Boundaries(t *testing.T) {
	for _, c := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		raw  string
		code al.Code
	}{
		{a119Journal, `{"opening":[{"account":"cash","currency":"USD","balance":5},{"account":"equity","currency":"USD","balance":-5}],"postings":[{"entry":"t","account":"a","currency":"USD","debit":1,"credit":1}]}`, al.Invalid},
		{a119Reverse, `{"original":[{"entry":"a","account":"cash","currency":"USD","amount":10},{"entry":"a","account":"sales","currency":"USD","amount":-10}],"reversals":[{"entry":"r","account":"cash","currency":"USD","amount":-1,"original":"missing"}]}`, al.Invalid},
		{a119Allocate, `{"invoices":[{"id":"a","customer":"X","currency":"USD","issued":2,"due":1,"amount":5}],"payments":[{"id":"p","customer":"X","currency":"USD","tick":0,"amount":7},{"id":"q","customer":"X","currency":"USD","tick":2,"amount":4},{"id":"r","customer":"X","currency":"EUR","tick":1,"amount":5}]}`, al.Invalid},
		{a119Match, `{"statements":[{"id":"s1","currency":"USD","tick":1,"amount":5},{"id":"s2","currency":"USD","tick":1,"amount":5}],"lines":[{"id":"a","currency":"USD","tick":0,"amount":2},{"id":"b","currency":"USD","tick":1,"amount":3},{"id":"c","currency":"USD","tick":2,"amount":5}],"maximum_lag":-1}`, al.Invalid},
		{a119Aging, `{"invoices":[{"id":"a","customer":"X","currency":"USD","issued":0,"due":2,"amount":5},{"id":"b","customer":"X","currency":"USD","issued":1,"due":3,"amount":8},{"id":"c","customer":"X","currency":"EUR","issued":0,"due":2,"amount":4}],"allocations":[{"invoice":"a","tick":1,"amount":6}],"as_of":4,"overdue_boundaries":[1,3]}`, al.Conflict},
		{a119Tax, `{"lines":[{"quantity":1,"unit_minor":5,"discount_numerator":0,"discount_denominator":1,"tax_numerator":1,"tax_denominator":2,"inclusive":false},{"quantity":1,"unit_minor":5,"discount_numerator":0,"discount_denominator":1,"tax_numerator":1,"tax_denominator":2,"inclusive":true}],"rounding":"other"}`, al.Invalid},
		{a119FIFO, `{"events":[{"kind":"sale","quantity":1,"unit_cost":null}]}`, al.Conflict},
		{a119Average, `{"events":[{"kind":"sale","quantity":1,"unit_cost":null}]}`, al.Conflict},
		{a119FX, `{"quantity":6,"book_numerator":2,"book_denominator":1,"side":"receivable","settlements":[{"quantity":7,"numerator":2,"denominator":1}]}`, al.Conflict},
		{a119Accrual, `{"amount":10,"boundaries":[0,1,1],"observed":[{"index":0,"amount":2},{"index":2,"amount":4}]}`, al.Invalid},
		{a119Three, `{"orders":[{"id":"a","currency":"USD","quantity":1,"unit_price":2},{"id":"a","currency":"USD","quantity":2,"unit_price":3}],"receipts":[{"id":"r1","order":"a","quantity":3},{"id":"r2","order":"missing","quantity":1}],"invoices":[{"id":"i1","order":"a","currency":"USD","quantity":4,"unit_price":11},{"id":"i2","order":"b","currency":"USD","quantity":1,"unit_price":3}]}`, al.Invalid},
		{a119Accrual, `{"amount":1000000001,"boundaries":[0,1],"observed":[]}`, al.Limit},
	} {
		v, e := al.Decode([]byte(c.raw))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = c.fn(t.Context(), v.(al.Inputs)); al.CodeOf(e) != c.code {
			t.Fatalf("%s: got %v expected %v", c.raw, e, c.code)
		}
	}
}
