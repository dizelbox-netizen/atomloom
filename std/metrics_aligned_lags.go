package std

import (
	"context"
	"math"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	alignedLagSampleCap = 1024
	alignedLagCountCap  = 33
)

type alignedLagSample struct{ at, value int64 }

func registerAlignedLags(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "metrics.compare_aligned_lags_int", Version: "1.0.0",
			Inputs: al.Ports{"left": al.Records, "right": al.Records, "lags": al.Array},
			Output: al.Records, Effect: al.Pure},
		Apply: compareAlignedLags,
	})
}

func parseAlignedLagSamples(ctx context.Context, raw []any) ([]alignedLagSample, error) {
	if len(raw) > alignedLagSampleCap {
		return nil, al.Reject(al.Limit)
	}
	rows := make([]alignedLagSample, 0, len(raw))
	for _, rawRow := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := rawRow.(al.Inputs)
		at, okAt := row["at"].(int64)
		value, okValue := row["value"].(int64)
		if len(row) != 2 || !okAt || !okValue || len(rows) > 0 && rows[len(rows)-1].at >= at {
			return nil, al.Reject(al.Invalid)
		}
		rows = append(rows, alignedLagSample{at, value})
	}
	return rows, nil
}

func compareAlignedLags(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rawLags := in["lags"].([]any)
	if len(rawLags) == 0 {
		return bad()
	}
	if len(rawLags) > alignedLagCountCap {
		return nil, al.Reject(al.Limit)
	}
	seen := make(map[int64]struct{}, len(rawLags))
	lags := make([]int64, 0, len(rawLags))
	for _, raw := range rawLags {
		lag, ok := raw.(int64)
		if !ok {
			return bad()
		}
		if _, duplicate := seen[lag]; duplicate {
			return bad()
		}
		seen[lag] = struct{}{}
		lags = append(lags, lag)
	}
	left, err := parseAlignedLagSamples(ctx, in["left"].([]any))
	if err != nil {
		return nil, err
	}
	right, err := parseAlignedLagSamples(ctx, in["right"].([]any))
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(lags))
	for _, lag := range lags {
		n, j := 0, 0
		var total, d big.Int
		for _, a := range left {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			// Below MinInt64, there is no matching right timestamp.
			// Above MaxInt64, this and every later target is unrepresentable.
			if lag < 0 && a.at < math.MinInt64-lag {
				continue
			}
			if lag > 0 && a.at > math.MaxInt64-lag {
				break
			}
			target := a.at + lag
			for j < len(right) && right[j].at < target {
				j++
			}
			if j == len(right) {
				break
			}
			if right[j].at != target {
				continue
			}
			b := right[j].value
			// Signed ordering chooses the nonnegative difference; unsigned
			// subtraction preserves it even when greater than MaxInt64.
			if b >= a.value {
				d.SetUint64(uint64(b) - uint64(a.value))
			} else {
				d.SetUint64(uint64(a.value) - uint64(b))
			}
			total.Add(&total, &d)
			n++
			j++
		}
		var sum any
		if n != 0 {
			sum = total.String()
		}
		out = append(out, al.Inputs{"lag": lag, "paired": int64(n), "left_unpaired": int64(len(left) - n),
			"right_unpaired": int64(len(right) - n), "absolute_error_sum": sum})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
