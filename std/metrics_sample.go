package std

import (
	"slices"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	metricMaxSamples = 16384
	metricMaxWindows = 256
	metricMaxBounds  = 256
)

func metricSamples(r *al.Registry) error {
	for _, op := range []struct {
		name   string
		ports  al.Ports
		result al.Kind
		run    handler
	}{
		{"metrics.percentile_nearest_rank", al.Ports{"samples": al.Array, "percentile": al.Int}, al.Int, metricPercentile},
		{"metrics.threshold_count", al.Ports{"samples": al.Array, "threshold": al.Int}, al.Object, metricThreshold},
		{"metrics.histogram", al.Ports{"samples": al.Array, "bounds": al.Array}, al.Object, metricHistogram},
		{"metrics.window_percentiles", al.Ports{"windows": al.Records, "percentile": al.Int}, al.Records, metricWindows},
		{"metrics.pool_windows", al.Ports{"windows": al.Records}, al.Array, metricPoolWindows},
	} {
		if err := add(r, op.name, op.ports, op.result, op.run); err != nil {
			return err
		}
	}
	return nil
}

func metricIntegers(v []any, max int) ([]int64, error) {
	if len(v) > max {
		return nil, al.Reject(al.Limit)
	}
	nums := make([]int64, len(v))
	for n, value := range v {
		x, ok := value.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		nums[n] = x
	}
	return nums, nil
}

func metricRank(samples []int64, p int64) int64 {
	slices.Sort(samples)
	return samples[(int(p)*len(samples)+99)/100-1]
}

func metricPercentile(in al.Inputs) (any, error) {
	p := in["percentile"].(int64)
	samples, err := metricIntegers(in["samples"].([]any), metricMaxSamples)
	if err != nil {
		return nil, err
	}
	if p < 1 || p > 100 || len(samples) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	return metricRank(samples, p), nil
}

func metricThreshold(in al.Inputs) (any, error) {
	threshold := in["threshold"].(int64)
	samples, err := metricIntegers(in["samples"].([]any), metricMaxSamples)
	if err != nil {
		return nil, err
	}
	var good int64
	for _, sample := range samples {
		if sample <= threshold {
			good++
		}
	}
	return al.Inputs{"good": good, "total": int64(len(samples))}, nil
}

func metricHistogram(in al.Inputs) (any, error) {
	rawBounds := in["bounds"].([]any)
	bounds, err := metricIntegers(rawBounds, metricMaxBounds)
	if err != nil {
		return nil, err
	}
	if len(bounds) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	for n := 1; n < len(bounds); n++ {
		if bounds[n] <= bounds[n-1] {
			return nil, al.Reject(al.Invalid)
		}
	}
	samples, err := metricIntegers(in["samples"].([]any), metricMaxSamples)
	if err != nil {
		return nil, err
	}
	count := make([]int64, len(bounds)+1)
	for _, x := range samples {
		count[sort.Search(len(bounds), func(n int) bool { return bounds[n] >= x })]++
	}
	counts := make([]any, len(count))
	for n, x := range count {
		counts[n] = x
	}
	return al.Inputs{"bounds": slices.Clone(rawBounds), "counts": counts}, nil
}

func visitMetricWindows(windows []any, visit func(string, []int64)) error {
	if len(windows) > metricMaxWindows {
		return al.Reject(al.Limit)
	}
	remaining := metricMaxSamples
	seen := make(map[string]bool, len(windows))
	for _, x := range windows {
		w := x.(al.Inputs)
		id, idOK := w["window"].(string)
		raw, samplesOK := w["samples"].([]any)
		if len(w) != 2 || !idOK || id == "" || !samplesOK || seen[id] {
			return al.Reject(al.Invalid)
		}
		seen[id] = true
		samples, err := metricIntegers(raw, remaining)
		if err != nil {
			return err
		}
		remaining -= len(samples)
		if len(samples) != 0 {
			visit(id, samples)
		}
	}
	return nil
}

func metricWindows(in al.Inputs) (any, error) {
	p := in["percentile"].(int64)
	if p < 1 || p > 100 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]any, 0)
	if err := visitMetricWindows(in["windows"].([]any), func(id string, samples []int64) {
		out = append(out, al.Inputs{"window": id, "p": metricRank(samples, p)})
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func metricPoolWindows(in al.Inputs) (any, error) {
	out := make([]any, 0)
	if err := visitMetricWindows(in["windows"].([]any), func(_ string, samples []int64) {
		for _, sample := range samples {
			out = append(out, sample)
		}
	}); err != nil {
		return nil, err
	}
	return out, nil
}
