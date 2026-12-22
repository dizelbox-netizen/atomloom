package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestBinaryScoreMetrics(t *testing.T) {
	ctx := context.Background()
	reg := new(al.Registry)
	if err := registerBinaryScoreMetrics(reg); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: reg.Snapshot()}
	row := func(score int64, actual bool) al.Inputs { return al.Inputs{"score": score, "actual": actual} }
	call := func(op string, rows []any) (any, error) {
		return c.Invoke(ctx, "metrics.binary_score_"+op+"_int@1.0.0", al.Inputs{"rows": rows}, al.Limits{})
	}
	metric := func(threshold, tp, fp, tn, fn int64) al.Inputs {
		return al.Inputs{"threshold": threshold, "true_positive": tp, "false_positive": fp, "true_negative": tn, "false_negative": fn}
	}
	report := func(p, n, win, tie, loss int64, auc any) al.Inputs {
		return al.Inputs{"positives": p, "negatives": n, "concordant_pairs": win, "tied_pairs": tie, "discordant_pairs": loss, "auc": auc}
	}
	ratio := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	rows := []any{row(0, false), row(math.MinInt64, false), row(math.MaxInt64, true), row(0, true)}
	for _, tc := range []struct {
		rows       []any
		curve, auc any
	}{
		{rows, []any{metric(math.MaxInt64, 1, 0, 2, 1), metric(0, 2, 1, 1, 0), metric(math.MinInt64, 2, 2, 0, 0)}, report(2, 2, 3, 1, 0, ratio(7, 8))},
		{[]any{row(0, true), row(0, false)}, []any{metric(0, 1, 1, 0, 0)}, report(1, 1, 0, 1, 0, ratio(1, 2))},
		{[]any{row(-1, true), row(0, false)}, []any{metric(0, 0, 1, 0, 1), metric(-1, 1, 1, 0, 0)}, report(1, 1, 0, 0, 1, ratio(0, 1))},
		{[]any{row(9, false)}, []any{metric(9, 0, 1, 0, 0)}, report(0, 1, 0, 0, 0, nil)},
		{[]any{}, []any{}, report(0, 0, 0, 0, 0, nil)},
	} {
		for _, request := range []struct {
			name string
			want any
		}{{"curve", tc.curve}, {"auc", tc.auc}} {
			got, err := call(request.name, tc.rows)
			if err != nil || !reflect.DeepEqual(got, request.want) {
				t.Errorf("%s got %v/%v; want %v", request.name, got, err, request.want)
			}
		}
	}
	many := make([]any, binaryScoreMaxRows+1)
	for i := range many {
		many[i] = row(int64(i), i%2 == 0)
	}
	for _, op := range []string{"curve", "auc"} {
		if got, e := call(op, many); got != nil || !al.Is(e, al.Limit) {
			t.Errorf("over cap %s: %t/%v", op, got != nil, e)
		}
		for _, bad := range []al.Inputs{{"score": "1", "actual": true}, {"score": int64(1), "actual": int64(0)},
			{"score": int64(1), "actual": true, "extra": false}, {"score": int64(1)}, {"score": nil, "actual": false}} {
			got, e := call(op, []any{row(1, true), bad})
			if got != nil || !al.Is(e, al.Invalid) {
				t.Errorf("invalid %s: %t/%v", op, got != nil, e)
			}
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if got, e := binaryScoreAUC(cancelled, al.Inputs{"rows": rows}); got != nil || !al.Is(e, al.Canceled) {
		t.Errorf("canceled %v/%v", got, e)
	}
}
