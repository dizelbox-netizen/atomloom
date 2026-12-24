package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"math/big"
	"math/rand"
	"testing"
)

func w52Input(xs ...int64) []any {
	a := make([]any, len(xs))
	for i, x := range xs {
		a[i] = x
	}
	return a
}
func w52Eq(t *testing.T, got, want any, e error) {
	t.Helper()
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if e != nil || string(a) != string(b) {
		t.Fatalf("got %s want %s err %v", a, b, e)
	}
}
func w52R(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
func TestWave52ExactWitnesses(t *testing.T) {
	ctx := t.Context()
	v, e := w52Match(ctx, al.Inputs{"expected": w52Input(0), "observed": w52Input(-3, 1), "max_lag": int64(3)})
	w52Eq(t, v, al.Inputs{"count": int64(1), "total_absolute_lag": "1", "pairs": []any{al.Inputs{"expected_ordinal": int64(0), "observed_ordinal": int64(1), "expected": int64(0), "observed": int64(1)}}}, e)
	v, e = w52Lateness(ctx, al.Inputs{"jobs": []any{al.Inputs{"release": int64(0), "duration": int64(5), "due": int64(10)}, al.Inputs{"release": int64(1), "duration": int64(1), "due": int64(2)}}})
	w52Eq(t, v, al.Inputs{"maximum_lateness": "0", "schedule": []any{al.Inputs{"job_ordinal": int64(1), "start": "1", "finish": "2"}, al.Inputs{"job_ordinal": int64(0), "start": "2", "finish": "7"}}}, e)
	v, e = w52Shift(ctx, al.Inputs{"left": w52Input(1, 2, 3), "right": w52Input(1, 2, 3)})
	w52Eq(t, v, al.Inputs{"centered_cross_products": []any{"6", "-3", "-3"}, "at_least_observed": int64(1), "enumerated": int64(3), "fraction": w52R("1", "3")}, e)
	v, e = w52Randomization(ctx, al.Inputs{"rows": []any{
		al.Inputs{"block": "A", "value": int64(3), "treated": true}, al.Inputs{"block": "A", "value": int64(1), "treated": false},
		al.Inputs{"block": "B", "value": int64(5), "treated": true}, al.Inputs{"block": "B", "value": int64(2), "treated": false}}})
	w52Eq(t, v, al.Inputs{"observed_sum_block_contrasts": w52R("5", "1"), "enumerated": int64(4), "at_least_observed": int64(2), "fraction": w52R("1", "2")}, e)
	v, e = w52Gap(ctx, al.Inputs{"rows": []any{
		al.Inputs{"group": "A", "actual": true, "predicted": true}, al.Inputs{"group": "A", "actual": false, "predicted": false},
		al.Inputs{"group": "B", "actual": true, "predicted": false}, al.Inputs{"group": "B", "actual": false, "predicted": true}}})
	w52Eq(t, v, al.Inputs{"groups": []any{al.Inputs{"group": "A", "tp": int64(1), "fp": int64(0), "tn": int64(1), "fn": int64(0), "tpr": w52R("1", "1"), "fpr": w52R("0", "1")}, al.Inputs{"group": "B", "tp": int64(0), "fp": int64(1), "tn": int64(0), "fn": int64(1), "tpr": w52R("0", "1"), "fpr": w52R("1", "1")}}, "tpr_gap": w52R("1", "1"), "fpr_gap": w52R("1", "1")}, e)
	v, e = w52AUC(ctx, al.Inputs{"rows": []any{al.Inputs{"stratum": "A", "positive": true, "score": int64(9)}, al.Inputs{"stratum": "A", "positive": false, "score": int64(9)}, al.Inputs{"stratum": "A", "positive": false, "score": int64(1)}, al.Inputs{"stratum": "B", "positive": true, "score": int64(0)}, al.Inputs{"stratum": "B", "positive": false, "score": int64(1)}}})
	w52Eq(t, v, al.Inputs{"within_stratum_pairs": int64(3), "double_credit": int64(3), "auc": w52R("1", "2"), "strata": []any{al.Inputs{"stratum": "A", "pairs": int64(2), "double_credit": int64(3), "auc": w52R("3", "4")}, al.Inputs{"stratum": "B", "pairs": int64(1), "double_credit": int64(0), "auc": w52R("0", "1")}}}, e)
	v, e = w52Regret(ctx, al.Inputs{"losses": []any{w52Input(0, 2), w52Input(3, 0)}, "chosen": w52Input(1, 0)})
	w52Eq(t, v, al.Inputs{"prefix": []any{al.Inputs{"round": int64(0), "chosen_loss": "2", "best_fixed_ordinal": int64(0), "best_fixed_loss": "0", "regret": "2"}, al.Inputs{"round": int64(1), "chosen_loss": "5", "best_fixed_ordinal": int64(1), "best_fixed_loss": "2", "regret": "3"}}}, e)
	// Wide absolute difference cannot wrap into an admissible lag.
	v, e = w52Match(ctx, al.Inputs{"expected": w52Input(math.MinInt64), "observed": w52Input(math.MaxInt64), "max_lag": int64(math.MaxInt64)})
	w52Eq(t, v, al.Inputs{"count": int64(0), "total_absolute_lag": "0", "pairs": []any{}}, e)
}

func TestWave52MatchBruteOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(52))
	for trial := 0; trial < 180; trial++ {
		n, m := 1+rng.Intn(5), 1+rng.Intn(5)
		a, b := make([]int64, n), make([]int64, m)
		for i := 1; i < n; i++ {
			a[i] = a[i-1] + int64(rng.Intn(4))
		}
		for j := 1; j < m; j++ {
			b[j] = b[j-1] + int64(rng.Intn(4))
		}
		lag := int64(rng.Intn(5))
		bestN, bestCost, bestPath := -1, int64(0), ""
		bestPairs := []any{}
		// Enumerate complete edit paths and rank the whole action string
		// lexicographically, not the DP's local decisions.
		var brute func(int, int, int, int64, string, []any)
		brute = func(i, j, k int, c int64, path string, pairs []any) {
			if i == n || j == m {
				if k > bestN || k == bestN && (c < bestCost || c == bestCost && path < bestPath) {
					bestN, bestCost, bestPath = k, c, path
					bestPairs = append([]any{}, pairs...)
				}
				return
			}
			d := a[i] - b[j]
			if d < 0 {
				d = -d
			}
			if d <= lag {
				brute(i+1, j+1, k+1, c+d, path+"0", append(pairs, al.Inputs{"expected_ordinal": int64(i), "observed_ordinal": int64(j), "expected": a[i], "observed": b[j]}))
			}
			brute(i, j+1, k, c, path+"1", pairs)
			brute(i+1, j, k, c, path+"2", pairs)
		}
		brute(0, 0, 0, 0, "", []any{})
		v, e := w52Match(t.Context(), al.Inputs{"expected": w52Input(a...), "observed": w52Input(b...), "max_lag": lag})
		w52Eq(t, v, al.Inputs{"count": int64(bestN), "total_absolute_lag": big.NewInt(bestCost).String(), "pairs": bestPairs}, e)
	}
}

func TestWave52Refusals(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, f := range []func(context.Context, al.Inputs) (any, error){w52Match, w52Lateness, w52Shift, w52Randomization, w52Gap, w52AUC, w52Regret} {
		if v, e := f(ctx, al.Inputs{}); v != nil || !al.Is(e, al.Canceled) {
			t.Fatal(v, e)
		}
	}
	cases := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w52Match, al.Inputs{"expected": w52Input(1, 0), "observed": w52Input(0), "max_lag": int64(1)}},
		{w52Lateness, al.Inputs{"jobs": []any{al.Inputs{"release": int64(0), "duration": int64(0), "due": int64(1)}}}},
		{w52Shift, al.Inputs{"left": w52Input(1, 2), "right": w52Input(1)}},
		{w52Randomization, al.Inputs{"rows": []any{al.Inputs{"block": "a", "value": int64(0), "treated": true}}}},
		{w52Gap, al.Inputs{"rows": []any{al.Inputs{"group": "a", "actual": true, "predicted": true}}}},
		{w52AUC, al.Inputs{"rows": []any{al.Inputs{"stratum": "a", "positive": true, "score": int64(0)}}}},
		{w52Regret, al.Inputs{"losses": []any{w52Input(-1, 0)}, "chosen": w52Input(0)}},
	}
	for _, c := range cases {
		if v, e := c.f(t.Context(), c.in); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
}
