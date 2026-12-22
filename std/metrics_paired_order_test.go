package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestPairedOrderAgreement(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	row := func(l, r int64) any { return al.Inputs{"left": l, "right": r} }
	run := func(rows []any) (any, error) {
		return c.Invoke(t.Context(), "metrics.paired_order_agreement_int@1.0.0", al.Inputs{"rows": rows}, al.Limits{})
	}
	rows := []any{row(math.MinInt64, 0), row(0, math.MaxInt64), row(0, 0), row(math.MaxInt64, math.MinInt64), row(0, 0)}
	want := al.Inputs{"row_count": int64(5), "pair_count": int64(10), "concordant": int64(1), "discordant": int64(4), "left_tie_only": int64(2), "right_tie_only": int64(2), "both_tied": int64(1), "comparable_agreement": al.Inputs{"numerator": int64(-3), "denominator": int64(5)}}
	if got, err := run(rows); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("pair partition: %v / %v", got, err)
	}
	for _, rows := range [][]any{{}, {row(0, 1)}, {row(0, 1), row(0, 1)}, {row(0, 1), row(0, 2)}} {
		got, err := run(rows)
		if err != nil || got.(al.Inputs)["comparable_agreement"] != nil {
			t.Fatalf("expected undefined agreement: %v / %v", got, err)
		}
	}
	for _, tail := range []any{al.Inputs{"left": true, "right": int64(0)}, al.Inputs{"left": int64(0)}, al.Inputs{"left": int64(0), "right": int64(1), "extra": nil}} {
		if got, err := run(append(rows[:len(rows):len(rows)], tail)); got != nil || !al.Is(err, al.Invalid) {
			t.Fatalf("late malformed row: %v / %v", got, err)
		}
	}
	dense := make([]any, pairedOrderMaxRows+1)
	for i := range dense {
		dense[i] = row(int64(i), int64(-i))
	}
	got, err := run(dense[:pairedOrderMaxRows])
	if err != nil || got.(al.Inputs)["discordant"] != int64(130816) || !reflect.DeepEqual(got.(al.Inputs)["comparable_agreement"], al.Inputs{"numerator": int64(-1), "denominator": int64(1)}) {
		t.Fatalf("wrong dense cap: %v / %v", got, err)
	}
	if got, err := run(dense); got != nil || !al.Is(err, al.Limit) {
		t.Fatalf("accepted over cap: %v / %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := pairedOrderAgreement(ctx, al.Inputs{"rows": rows}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancellation: %v / %v", got, err)
	}
}
