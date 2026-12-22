package std

import (
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

const metricsSeriesMaxSamples = 16384

func metricSeries(r *al.Registry) error {
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		fn   handler
	}{
		{"metrics.deltas", al.Ports{"samples": al.Array}, al.Array, metricSeriesDeltas},
		{"metrics.rolling_sum", al.Ports{"samples": al.Array, "size": al.Int}, al.Array, metricSeriesRolling},
		{"metrics.rolling_extrema_int", al.Ports{"samples": al.Array, "size": al.Int}, al.Records, metricSeriesExtrema},
		{"metrics.max_drop_int", al.Ports{"samples": al.Array}, al.Object, metricSeriesMaxDrop},
		{"metrics.violation_runs", al.Ports{"samples": al.Array, "threshold": al.Int}, al.Records, metricSeriesRuns},
	} {
		if e := add(r, op.name, op.in, op.out, op.fn); e != nil {
			return e
		}
	}
	if e := registerAlignedLags(r); e != nil {
		return e
	}
	return registerCounterIntervals(r)
}

func metricSeriesSamples(in al.Inputs) ([]int64, error) {
	raw := in["samples"].([]any)
	if len(raw) > metricsSeriesMaxSamples {
		return nil, al.Reject(al.Limit)
	}
	out := make([]int64, len(raw))
	for i, x := range raw {
		n, ok := x.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out[i] = n
	}
	return out, nil
}

func metricSeriesDeltas(in al.Inputs) (any, error) {
	xs, e := metricSeriesSamples(in)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, max(0, len(xs)-1))
	var delta, prev big.Int
	for i := 1; i < len(xs); i++ {
		delta.SetInt64(xs[i])
		prev.SetInt64(xs[i-1])
		delta.Sub(&delta, &prev)
		if !delta.IsInt64() {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, delta.Int64())
	}
	return out, nil
}

func metricSeriesRolling(in al.Inputs) (any, error) {
	size := in["size"].(int64)
	if size <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	if size > metricsSeriesMaxSamples {
		return nil, al.Reject(al.Limit)
	}
	xs, e := metricSeriesSamples(in)
	if e != nil {
		return nil, e
	}
	n := int(size)
	out := make([]any, 0, max(0, len(xs)-n+1))
	var sum, sample big.Int
	for i, x := range xs {
		if i >= n {
			sample.SetInt64(xs[i-n])
			sum.Sub(&sum, &sample)
		}
		sample.SetInt64(x)
		sum.Add(&sum, &sample)
		if i+1 >= n {
			if !sum.IsInt64() {
				return nil, al.Reject(al.Invalid)
			}
			out = append(out, sum.Int64())
		}
	}
	return out, nil
}

func metricSeriesRuns(in al.Inputs) (any, error) {
	xs, e := metricSeriesSamples(in)
	if e != nil {
		return nil, e
	}
	threshold := in["threshold"].(int64)
	out := []any{}
	start := -1
	appendRun := func(end int) {
		out = append(out, al.Inputs{"start": int64(start), "end": int64(end), "count": int64(end - start)})
	}
	for i, x := range xs {
		if x > threshold {
			if start < 0 {
				start = i
			}
		} else if start >= 0 {
			appendRun(i)
			start = -1
		}
	}
	if start >= 0 {
		appendRun(len(xs))
	}
	return out, nil
}

// metricSeriesExtrema uses two monotone queues of indices. Each index
// is inserted and removed at most once per queue; no sample is converted.
func metricSeriesExtrema(in al.Inputs) (any, error) {
	size := in["size"].(int64)
	if size <= 0 {
		return bad()
	}
	if size > metricsSeriesMaxSamples {
		return nil, al.Reject(al.Limit)
	}
	samples, err := metricSeriesSamples(in)
	if err != nil {
		return nil, err
	}
	n := int(size)
	if len(samples) < n {
		return []any{}, nil
	}
	mins, maxs := make([]int, 0, len(samples)), make([]int, 0, len(samples))
	out := make([]any, 0, len(samples)-n+1)
	for i, value := range samples {
		first := i + 1 - n
		if len(mins) > 0 && mins[0] < first {
			mins = mins[1:]
		}
		if len(maxs) > 0 && maxs[0] < first {
			maxs = maxs[1:]
		}
		for len(mins) > 0 && samples[mins[len(mins)-1]] >= value {
			mins = mins[:len(mins)-1]
		}
		for len(maxs) > 0 && samples[maxs[len(maxs)-1]] <= value {
			maxs = maxs[:len(maxs)-1]
		}
		mins, maxs = append(mins, i), append(maxs, i)
		if first >= 0 {
			out = append(out, al.Inputs{"start": int64(first), "end": int64(i + 1),
				"min": samples[mins[0]], "max": samples[maxs[0]]})
		}
	}
	return out, nil
}

// metricSeriesMaxDrop finds the largest decline from an earlier sample in O(n).
// Strict comparisons keep the earliest peak and the earliest winning trough.
func metricSeriesMaxDrop(in al.Inputs) (any, error) {
	xs, err := metricSeriesSamples(in)
	if err != nil {
		return nil, err
	}
	if len(xs) == 0 {
		return bad()
	}
	result := al.Inputs{"drop": int64(0), "peak_index": nil, "trough_index": nil}
	peak, best := 0, int64(0)
	var delta, lower big.Int
	for i := 1; i < len(xs); i++ {
		if xs[i] > xs[peak] {
			peak = i
		} else if xs[i] < xs[peak] {
			delta.Sub(delta.SetInt64(xs[peak]), lower.SetInt64(xs[i]))
			if !delta.IsInt64() {
				return bad()
			}
			if amount := delta.Int64(); amount > best {
				best = amount
				result["drop"], result["peak_index"], result["trough_index"] = amount, int64(peak), int64(i)
			}
		}
	}
	return result, nil
}
