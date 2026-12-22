package std

import (
	"context"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const theilSenMaxRows = 128

func registerTheilSenSlope(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "metrics.theil_sen_slope_int", Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records, "x": al.String, "y": al.String},
			Output: al.Object, Effect: al.Pure,
		},
		Apply: theilSenSlope,
	})
}

type theilSenPoint struct{ x, y int64 }

func theilSenSlope(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows := in["rows"].([]any)
	if len(rows) > theilSenMaxRows {
		return nil, al.Reject(al.Limit)
	}
	x, y := in["x"].(string), in["y"].(string)
	if len(rows) < 2 || x == "" || y == "" || x == y {
		return nil, al.Reject(al.Invalid)
	}
	if len(x) > bivariateFieldBytes || len(y) > bivariateFieldBytes {
		return nil, al.Reject(al.Limit)
	}
	points := make([]theilSenPoint, len(rows))
	xSeen := make(map[int64]struct{}, len(rows))
	for i, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := v.(al.Inputs)
		a, aOK := row[x].(int64)
		b, bOK := row[y].(int64)
		if !aOK || !bOK {
			return nil, al.Reject(al.Invalid)
		}
		if _, seen := xSeen[a]; seen {
			return nil, al.Reject(al.Invalid)
		}
		xSeen[a] = struct{}{}
		points[i] = theilSenPoint{a, b}
	}
	// Each pair difference can be as large as 2^64-1, even though each
	// endpoint is int64. Form the differences and later median in wide math.
	n := len(points) * (len(points) - 1) / 2
	slopes := make([]*big.Rat, 0, n)
	var dx, dy, tmp big.Int
	for i, p := range points {
		for _, q := range points[i+1:] {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			dx.SetInt64(q.x)
			dx.Sub(&dx, tmp.SetInt64(p.x))
			dy.SetInt64(q.y)
			dy.Sub(&dy, tmp.SetInt64(p.y))
			slopes = append(slopes, new(big.Rat).SetFrac(&dy, &dx))
		}
	}
	// Sorting work is bounded by the 8,128-pair cap. The comparator
	// remains consistent even if cancellation arrives during sorting.
	slices.SortFunc(slopes, func(a, b *big.Rat) int { return a.Cmp(b) })
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	median := slopes[n/2]
	if n%2 == 0 {
		sum := new(big.Rat).Add(slopes[n/2-1], median)
		median = sum.Quo(sum, big.NewRat(2, 1))
	}
	slope, e := bivariateIntRational(median.Num(), median.Denom())
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"count": int64(len(points)), "pair_count": int64(n), "slope": slope}, nil
}
