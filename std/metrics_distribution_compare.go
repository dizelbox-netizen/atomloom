package std

import (
	"context"
	"encoding/json"
	"math/big"
	"slices"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const distributionSampleCap = 8192
const distributionCategoryCap = 4096
const distributionOutputCap = 1 << 20

func registerDistributionCompare(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "metrics.compare_empirical_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: compareEmpiricalInt},
		{Descriptor: al.Spec{Name: "metrics.categorical_total_variation", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: categoricalTotalVariation},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func distributionRatio(n, d *big.Int) al.Inputs {
	r := new(big.Rat).SetFrac(n, d)
	return al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}
}
func distributionAbs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
func integerDistribution(ctx context.Context, v any) ([]int64, error) {
	rows, ok := v.([]any)
	if !ok || len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > distributionSampleCap {
		return nil, al.Reject(al.Limit)
	}
	out := make([]int64, len(rows))
	for i, x := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n, ok := x.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = n
	}
	slices.Sort(out)
	return out, nil
}

// Descriptive empirical distance, not a hypothesis test. The common
// denominator is n*m; exact CDF numerators fit bounded int64. Wide
// tick gaps and accumulated area use arbitrary-precision integers.
func compareEmpiricalInt(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, e := integerDistribution(ctx, in["left"])
	if e != nil {
		return nil, e
	}
	b, e := integerDistribution(ctx, in["right"])
	if e != nil {
		return nil, e
	}
	n, m := int64(len(a)), int64(len(b))
	var i, j int
	var previous, gapBefore, maxGap int64
	var witness any
	var area, width, product big.Int
	have := false
	for i < len(a) || j < len(b) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var x int64
		if j == len(b) || i < len(a) && a[i] < b[j] {
			x = a[i]
		} else {
			x = b[j]
		}
		if have {
			width.Sub(big.NewInt(x), big.NewInt(previous))
			product.Mul(&width, big.NewInt(gapBefore))
			area.Add(&area, &product)
		}
		for i < len(a) && a[i] == x {
			i++
		}
		for j < len(b) && b[j] == x {
			j++
		}
		gap := distributionAbs(int64(i)*m - int64(j)*n)
		if gap > maxGap {
			maxGap = gap
			witness = x
		}
		previous, gapBefore, have = x, gap, true
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	denom := big.NewInt(n * m)
	return al.Inputs{"left_count": n, "right_count": m,
		"max_cdf_gap": distributionRatio(big.NewInt(maxGap), denom), "first_max_tick": witness,
		"wasserstein_1": distributionRatio(&area, denom)}, nil
}

type categoryCounts struct{ left, right int64 }

func categoricalTotalVariation(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, ok := in["left"].([]any)
	b, bok := in["right"].([]any)
	if !ok || !bok || len(a) == 0 || len(b) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > distributionSampleCap || len(b) > distributionSampleCap {
		return nil, al.Reject(al.Limit)
	}
	counts := map[string]categoryCounts{}
	keys := make([]string, 0)
	for side, rows := range [][]any{a, b} {
		for _, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			key, ok := raw.(string)
			if !ok || key == "" || !utf8.ValidString(key) || strings.ContainsRune(key, '\uFFFD') {
				return nil, al.Reject(al.Invalid)
			}
			if len(key) > 128 {
				return nil, al.Reject(al.Limit)
			}
			c, exists := counts[key]
			if !exists {
				if len(keys) == distributionCategoryCap {
					return nil, al.Reject(al.Limit)
				}
				keys = append(keys, key)
			}
			if side == 0 {
				c.left++
			} else {
				c.right++
			}
			counts[key] = c
		}
	}
	slices.Sort(keys)
	n, m := int64(len(a)), int64(len(b))
	var absSum int64
	rows := make([]any, 0, len(keys))
	// Bounded serialized output, including escaped category strings.
	size := 0
	for _, key := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := counts[key]
		delta := c.right*n - c.left*m
		absSum += distributionAbs(delta)
		row := al.Inputs{"category": key, "left_count": c.left, "right_count": c.right,
			"right_minus_left": distributionRatio(big.NewInt(delta), big.NewInt(n*m))}
		wire, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(wire) + 1
		if size > distributionOutputCap {
			return nil, al.Reject(al.Limit)
		}
		rows = append(rows, row)
	}
	out := al.Inputs{"left_count": n, "right_count": m, "total_variation": distributionRatio(big.NewInt(absSum), big.NewInt(2*n*m)), "categories": rows}
	wire, e := json.Marshal(out)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(wire) > distributionOutputCap {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
