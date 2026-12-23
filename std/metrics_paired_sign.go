package std

import (
	"context"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

const pairedSignMaxRows = 1024

func registerPairedSignTest(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "metrics.paired_sign_test_int", Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records}, Output: al.Object, Effect: al.Pure,
		},
		Apply: pairedSignTestInt,
	})
}

// pairedSignTestInt calculates exact two-sided tail probability under fair,
// independent signs conditioned on the number of non-tied pairs. It does not
// test independence, select a winner, or apply a significance threshold.
func pairedSignTestInt(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows := in["rows"].([]any)
	if len(rows) > pairedSignMaxRows {
		return nil, al.Reject(al.Limit)
	}
	var greater, less, ties int64
	for _, item := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := item.(al.Inputs)
		left, leftOK := row["left"].(int64)
		right, rightOK := row["right"].(int64)
		if len(row) != 2 || !leftOK || !rightOK {
			return nil, al.Reject(al.Invalid)
		}
		// Comparison avoids overflow at opposite signed boundaries.
		switch {
		case right > left:
			greater++
		case right < left:
			less++
		default:
			ties++
		}
	}
	n := greater + less
	var p any
	if n != 0 {
		m := min(greater, less)
		// Exact sum of binomial coefficients C(n, 0)..C(n, m).
		// Each division is exact; even intermediate products are bounded by
		// 1024 × 2^1024.
		term, sum := big.NewInt(1), big.NewInt(1)
		var factor big.Int
		for j := int64(1); j <= m; j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			term.Mul(term, factor.SetInt64(n-j+1))
			term.Quo(term, factor.SetInt64(j))
			sum.Add(sum, term)
		}
		sum.Lsh(sum, 1)
		denom := new(big.Int).Lsh(big.NewInt(1), uint(n))
		if sum.Cmp(denom) > 0 {
			sum.Set(denom)
		}
		probability := new(big.Rat).SetFrac(sum, denom)
		p = al.Inputs{"numerator": probability.Num().String(), "denominator": probability.Denom().String()}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{
		"row_count": int64(len(rows)), "right_greater": greater, "right_less": less,
		"ties": ties, "non_tied": n, "two_sided_probability": p,
	}, nil
}
