package std

import (
	"cmp"
	"math"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerRobustMetrics(r *al.Registry) error {
	if e := add(r, "metrics.robust_spread_int", al.Ports{"samples": al.Array}, al.Object, metricRobustSpread); e != nil {
		return e
	}
	return add(r, "metrics.weighted_quantile_int", al.Ports{"samples": al.Records, "percentile": al.Int}, al.Int, metricWeightedQuantile)
}

func metricRobustSpread(in al.Inputs) (any, error) {
	samples, e := metricIntegers(in["samples"].([]any), metricMaxSamples)
	if e != nil {
		return nil, e
	}
	n := len(samples)
	if n == 0 {
		return nil, al.Reject(al.Invalid)
	}
	// Sorting a newly allocated sample slice leaves caller order unchanged.
	slices.Sort(samples)
	index := func(p int) int { return (p*n+99)/100 - 1 }
	lo, mid, hi := samples[index(25)], samples[index(50)], samples[index(75)]
	delta := uint64(hi) - uint64(lo)
	if delta > math.MaxInt64 {
		return nil, al.Reject(al.Invalid)
	}
	deviations := make([]uint64, n)
	for i, x := range samples {
		if x >= mid {
			deviations[i] = uint64(x) - uint64(mid)
		} else {
			deviations[i] = uint64(mid) - uint64(x)
		}
	}
	slices.Sort(deviations)
	mad := deviations[index(50)]
	if mad > math.MaxInt64 {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"count": int64(n), "q1": lo, "median": mid, "q3": hi, "iqr": int64(delta), "mad": int64(mad)}, nil
}

type metricWeightedSample struct {
	value, weight int64
}

func metricWeightedQuantile(in al.Inputs) (any, error) {
	p := in["percentile"].(int64)
	raw := in["samples"].([]any)
	if len(raw) > metricMaxSamples {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) == 0 || p < 1 || p > 100 {
		return nil, al.Reject(al.Invalid)
	}
	samples := make([]metricWeightedSample, 0, len(raw))
	var total, w big.Int
	for _, x := range raw {
		row := x.(al.Inputs)
		value, vOK := row["value"].(int64)
		weight, wOK := row["weight"].(int64)
		if len(row) != 2 || !vOK || !wOK || weight < 1 {
			return nil, al.Reject(al.Invalid)
		}
		samples = append(samples, metricWeightedSample{value: value, weight: weight})
		total.Add(&total, w.SetInt64(weight))
	}
	slices.SortFunc(samples, func(a, b metricWeightedSample) int { return cmp.Compare(a.value, b.value) })
	var rank, used big.Int
	rank.Mul(&total, w.SetInt64(p))
	rank.Add(&rank, w.SetInt64(99))
	rank.Quo(&rank, w.SetInt64(100))
	for _, x := range samples {
		used.Add(&used, w.SetInt64(x.weight))
		if used.Cmp(&rank) >= 0 {
			return x.value, nil
		}
	}
	return nil, al.Reject(al.Invalid)
}
