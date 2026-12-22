package process

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

type countedPrefixView struct {
	al.Store
	views int
}

func (c *countedPrefixView) View(f func(al.State) error) error  { c.views++; return c.Store.View(f) }
func (c *countedPrefixView) Update(func(*al.State) error) error { panic("pinned read attempted write") }

func TestPrefixCheckpointPinnedResultOneSnapshot(t *testing.T) {
	calls := 0
	p := prefixTestPlan(t, "pinned", func(context.Context, string) error { calls++; return nil })
	db := &al.Memory{}
	h := PrefixHost{DB: db}
	reads := &countedPrefixView{Store: db}
	reader := PrefixHost{DB: reads}
	start, e := h.Start(t.Context(), "proof", p, al.Inputs{"n": int64(math.MinInt64)}, prefixTestLimits())
	if e != nil {
		t.Fatal(e)
	}
	if got, e := reader.ResultPinned("proof", p.Hash(), start.Revision); !al.Is(e, al.Unavailable) || !reflect.DeepEqual(got, PinnedPrefixResult{}) || reads.views != 1 {
		t.Fatal(got, e, reads.views)
	}
	done := start
	for !done.Done {
		done, e = h.Advance(t.Context(), "proof", done.Revision, p)
		if e != nil {
			t.Fatal(e)
		}
	}
	callsBefore := calls
	reads.views = 0
	exact, e := reader.ResultPinned("proof", p.Hash(), done.Revision)
	legacy, legacyErr := h.Result("proof")
	if e != nil || legacyErr != nil || exact.PrefixStatus != done || !reflect.DeepEqual(exact.Result, legacy) || reads.views != 1 || callsBefore != calls {
		t.Fatal(exact, e, legacyErr, reads.views, calls)
	}
	found := false
	for _, v := range exact.Result {
		if v == int64(math.MinInt64+2) {
			found = true
		}
	}
	if !found {
		t.Fatal("missing exact signed result (input plus two)", exact.Result)
	}
	// A canonical record can still hold a scalar as RawMessage. Legacy result
	// decode exposes its validation error; revision/plan conflict must win
	// before the pinned reader attempts to interpret that payload.
	if e = db.Update(func(st *al.State) error {
		r, e := prefixRead(*st, "proof")
		if e != nil {
			return e
		}
		r.Result = []byte("42")
		return prefixPut(st, r)
	}); e != nil {
		t.Fatal(e)
	}
	if _, e = h.Result("proof"); !al.Is(e, al.Invalid) {
		t.Fatal(e)
	}
	for _, x := range []struct {
		pin  string
		rev  uint64
		code al.Code
	}{
		{strings.Repeat("f", 64), done.Revision, al.Conflict}, {p.Hash(), done.Revision + 1, al.Conflict}, {p.Hash(), done.Revision, al.Conflict},
	} {
		reads.views = 0
		got, e := reader.ResultPinned("proof", x.pin, x.rev)
		if !al.Is(e, x.code) || !reflect.DeepEqual(got, PinnedPrefixResult{}) || reads.views != 1 || calls != callsBefore {
			t.Fatal(got, e, reads.views, calls)
		}
	}
}
