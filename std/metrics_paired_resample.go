package std

import (
	"context"
	"encoding/json"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const pairedResampleRowCap = 1024
const pairedResampleDrawCap = 256
const pairedResampleIndexCap = 65536
const pairedResampleOutputCap = 1 << 20

func registerPairedResample(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "metrics.paired_resample_effect_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "draws": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: pairedResampleEffect})
}

func pairedEffectSummary(ctx context.Context, deltas []*big.Int) (al.Inputs, error) {
	n := len(deltas)
	// Copy only pointers; delta values are immutable throughout the calculation.
	ordered := slices.Clone(deltas)
	var sum big.Int
	var greater, equal, less int64
	for _, d := range ordered {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sum.Add(&sum, d)
		switch d.Sign() {
		case -1:
			less++
		case 0:
			equal++
		case 1:
			greater++
		}
	}
	slices.SortFunc(ordered, func(a, b *big.Int) int { return a.Cmp(b) })
	median := new(big.Rat).SetInt(ordered[n/2])
	if n%2 == 0 {
		mid := new(big.Int).Add(ordered[n/2-1], ordered[n/2])
		median.SetFrac(mid, big.NewInt(2))
	}
	ratio := func(r *big.Rat) al.Inputs {
		return al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"count": int64(n), "right_greater": greater, "equal": equal, "right_less": less, "mean_delta": ratio(new(big.Rat).SetFrac(&sum, big.NewInt(int64(n)))), "median_delta": ratio(median)}, nil
}
func pairedResampleEffect(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	draws, dok := in["draws"].([]any)
	if !ok || !dok || len(rows) == 0 || len(draws) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > pairedResampleRowCap || len(draws) > pairedResampleDrawCap || len(rows)*len(draws) > pairedResampleIndexCap {
		return nil, al.Reject(al.Limit)
	}
	deltas := make([]*big.Int, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		left, lok := row["left"].(int64)
		right, rok := row["right"].(int64)
		if !lok || !rok {
			return nil, al.Reject(al.Invalid)
		}
		deltas[i] = new(big.Int).Sub(big.NewInt(right), big.NewInt(left))
	}
	// Validate every replicate and every index before any summary is produced.
	plan := make([][]int, len(draws))
	for i, raw := range draws {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		indices, ok := raw.([]any)
		if !ok || len(indices) != len(rows) {
			return nil, al.Reject(al.Invalid)
		}
		plan[i] = make([]int, len(rows))
		for j, v := range indices {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			idx, ok := v.(int64)
			if !ok || idx < 0 || idx >= int64(len(rows)) {
				return nil, al.Reject(al.Invalid)
			}
			plan[i][j] = int(idx)
		}
	}
	original, e := pairedEffectSummary(ctx, deltas)
	if e != nil {
		return nil, e
	}
	result := make([]any, len(plan))
	selection := make([]*big.Int, len(rows))
	for i, indices := range plan {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, idx := range indices {
			selection[j] = deltas[idx]
		}
		summary, e := pairedEffectSummary(ctx, selection)
		if e != nil {
			return nil, e
		}
		result[i] = al.Inputs{"ordinal": int64(i), "summary": summary}
	}
	out := al.Inputs{"original": original, "replicates": result}
	wire, e := json.Marshal(out)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(wire) > pairedResampleOutputCap {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
