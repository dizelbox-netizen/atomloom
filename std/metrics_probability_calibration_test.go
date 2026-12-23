package std

import (
	"context"
	"encoding/json"
	"math"
	"math/big"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func calibrationTestInput(rows []any, scale, bins int64) al.Inputs {
	return al.Inputs{"rows": rows, "scale": scale, "bins": bins}
}
func calibrationTestRow(score int64, actual bool) al.Inputs {
	return al.Inputs{"score": score, "actual": actual}
}

// Independent oracle: compare rational probabilities against every rational
// boundary; sum the squared rational errors rather than scaled squares.
func calibrationTestOracle(rows []any, scale, bins int64) al.Inputs {
	ratio := func(r *big.Rat) al.Inputs {
		return al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}
	}
	total := new(big.Rat)
	for _, item := range rows {
		row := item.(al.Inputs)
		p := big.NewRat(row["score"].(int64), scale)
		if row["actual"].(bool) {
			p.Sub(p, big.NewRat(1, 1))
		}
		total.Add(total, new(big.Rat).Mul(p, p))
	}
	total.Quo(total, big.NewRat(int64(len(rows)), 1))
	result := make([]any, 0, bins)
	for i := int64(0); i < bins; i++ {
		low, high := big.NewRat(i, bins), big.NewRat(i+1, bins)
		sum := new(big.Rat)
		scoreSum := new(big.Int)
		var n, positives int64
		for _, item := range rows {
			row := item.(al.Inputs)
			score := row["score"].(int64)
			p := big.NewRat(score, scale)
			if p.Cmp(low) < 0 || (p.Cmp(high) >= 0 && !(i == bins-1 && p.Cmp(high) == 0)) {
				continue
			}
			n++
			if row["actual"].(bool) {
				positives++
			}
			sum.Add(sum, p)
			scoreSum.Add(scoreSum, big.NewInt(score))
		}
		var avg, observed any
		if n > 0 {
			avg = ratio(sum.Quo(sum, big.NewRat(n, 1)))
			observed = ratio(big.NewRat(positives, n))
		}
		result = append(result, al.Inputs{"index": i, "count": n, "positive_count": positives, "predicted_sum": scoreSum.String(), "mean_predicted_probability": avg, "observed_positive_fraction": observed})
	}
	return al.Inputs{"count": int64(len(rows)), "scale": scale, "brier": ratio(total), "bins": result}
}

func TestProbabilityCalibrationExact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, tc := range []struct {
		name        string
		rows        []any
		scale, bins int64
		brier       al.Inputs
	}{
		{"perfect", []any{calibrationTestRow(0, false), calibrationTestRow(100, true)}, 100, 4, al.Inputs{"numerator": "0", "denominator": "1"}},
		{"worst", []any{calibrationTestRow(100, false), calibrationTestRow(0, true)}, 100, 4, al.Inputs{"numerator": "1", "denominator": "1"}},
		{"baseline", []any{calibrationTestRow(20, false), calibrationTestRow(80, true)}, 100, 4, al.Inputs{"numerator": "1", "denominator": "25"}},
		{"candidate", []any{calibrationTestRow(40, false), calibrationTestRow(60, true)}, 100, 4, al.Inputs{"numerator": "4", "denominator": "25"}},
		{"near-one exact", []any{calibrationTestRow(math.MaxInt64-1, true)}, math.MaxInt64, 128, al.Inputs{"numerator": "1", "denominator": "85070591730234615847396907784232501249"}},
		{"boundary", []any{calibrationTestRow(0, false), calibrationTestRow(25, true), calibrationTestRow(50, false), calibrationTestRow(75, true), calibrationTestRow(100, true)}, 100, 4, nil},
		{"scale below bins", []any{calibrationTestRow(3, false), calibrationTestRow(2, true), calibrationTestRow(1, true), calibrationTestRow(0, false)}, 3, 128, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.Invoke(t.Context(), "metrics.binary_probability_calibration_int@1.0.0", calibrationTestInput(tc.rows, tc.scale, tc.bins), al.Limits{})
			want := calibrationTestOracle(tc.rows, tc.scale, tc.bins)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("result mismatch: %v %v", got, err)
			}
			if tc.brier != nil && !reflect.DeepEqual(got.(al.Inputs)["brier"], tc.brier) {
				t.Fatal("wrong pinned score")
			}
		})
	}
}

func TestProbabilityCalibrationOracle(t *testing.T) {
	for scale := int64(1); scale <= 7; scale++ {
		for bins := int64(1); bins <= 10; bins++ {
			for a := int64(0); a <= scale; a++ {
				for b := a; b <= scale; b++ {
					rows := []any{calibrationTestRow(a, true), calibrationTestRow(b, false), calibrationTestRow(a, false)}
					got, err := binaryProbabilityCalibration(t.Context(), calibrationTestInput(rows, scale, bins))
					if err != nil || !reflect.DeepEqual(got, calibrationTestOracle(rows, scale, bins)) {
						t.Fatalf("oracle mismatch at %d %d %d %d", scale, bins, a, b)
					}
				}
			}
		}
	}
}

type calibrationCancel struct {
	context.Context
	cancel func()
	checks int
}

func (c *calibrationCancel) Err() error {
	c.checks++
	if c.checks == 3 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestProbabilityCalibrationLimitsAndCancel(t *testing.T) {
	refuse := func(name string, in al.Inputs, code al.Code) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			got, err := binaryProbabilityCalibration(t.Context(), in)
			if got != nil || !al.Is(err, code) {
				t.Fatalf("want %s/no output, got %v %v", code, got, err)
			}
		})
	}
	good := []any{calibrationTestRow(1, true)}
	for _, tc := range []struct {
		name        string
		rows        []any
		scale, bins int64
		code        al.Code
	}{
		{"empty", []any{}, 1, 1, al.Invalid},
		{"missing", []any{al.Inputs{"score": int64(1)}}, 1, 1, al.Invalid},
		{"extra", []any{al.Inputs{"score": int64(1), "actual": true, "extra": nil}}, 1, 1, al.Invalid},
		{"wrong row", []any{true}, 1, 1, al.Invalid},
		{"wrong score", []any{al.Inputs{"score": true, "actual": true}}, 1, 1, al.Invalid},
		{"wrong actual", []any{al.Inputs{"score": int64(1), "actual": int64(1)}}, 1, 1, al.Invalid},
		{"negative score", []any{calibrationTestRow(-1, true)}, 1, 1, al.Invalid},
		{"overscale", []any{calibrationTestRow(2, true)}, 1, 1, al.Invalid},
		{"negative scale", good, -1, 1, al.Invalid},
		{"zero scale", good, 0, 1, al.Invalid},
		{"zero bins", good, 1, 0, al.Invalid},
		{"negative bins", good, 1, -1, al.Invalid},
		{"bin cap", good, 1, 129, al.Limit},
		{"row cap", make([]any, 8193), 1, 1, al.Limit},
	} {
		refuse(tc.name, calibrationTestInput(tc.rows, tc.scale, tc.bins), tc.code)
	}
	rows := make([]any, probabilityCalibrationMaxRows)
	for i := range rows {
		rows[i] = calibrationTestRow(math.MaxInt64, false)
	}
	got, err := binaryProbabilityCalibration(t.Context(), calibrationTestInput(rows, math.MaxInt64, 128))
	if err != nil {
		t.Fatal("exact cap", err)
	}
	o := got.(al.Inputs)
	last := o["bins"].([]any)[127].(al.Inputs)
	if o["count"] != int64(8192) || last["predicted_sum"] != "75557863725914323410944" || last["count"] != int64(8192) ||
		!reflect.DeepEqual(o["brier"], al.Inputs{"numerator": "1", "denominator": "1"}) || o["bins"].([]any)[0].(al.Inputs)["mean_predicted_probability"] != nil {
		t.Fatal("exact max row/scale/bin output")
	}
	wire, err := json.Marshal(got)
	if err != nil || len(wire) > probabilityCalibrationMaxOutput {
		t.Fatal("output cap", len(wire), err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := binaryProbabilityCalibration(ctx, calibrationTestInput(good, 1, 1)); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("pre-cancel", err)
	}
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	mid := &calibrationCancel{Context: ctx, cancel: cancel}
	if got, err := binaryProbabilityCalibration(mid, calibrationTestInput(rows, math.MaxInt64, 128)); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("mid-cancel", err)
	}
}
