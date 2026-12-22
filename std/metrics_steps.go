package std

import (
	"cmp"
	"encoding/json"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	metricStepLimit       = 8192
	metricStepOutputBytes = 1 << 20
)

type metricStepSample struct{ time, value int64 }

func registerStepSeries(r *al.Registry) error {
	if e := add(r, "metrics.step_resample_int", al.Ports{"samples": al.Records, "times": al.Array}, al.Records, metricStepResample); e != nil {
		return e
	}
	if e := add(r, "metrics.step_integral_int", al.Ports{"samples": al.Records, "start": al.Int, "end": al.Int}, al.Int, metricStepIntegral); e != nil {
		return e
	}
	return registerLinearRationalSeries(r)
}

func metricStepSamples(in al.Inputs) ([]metricStepSample, error) {
	rows := in["samples"].([]any)
	if len(rows) > metricStepLimit {
		return nil, al.Reject(al.Limit)
	}
	out := make([]metricStepSample, 0, len(rows))
	for i, v := range rows {
		row := v.(al.Inputs)
		t, tOK := row["time"].(int64)
		x, xOK := row["value"].(int64)
		if len(row) != 2 || !tOK || !xOK || i > 0 && out[i-1].time >= t {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, metricStepSample{t, x})
	}
	return out, nil
}

func metricStepIndex(samples []metricStepSample, t int64) int {
	i, found := slices.BinarySearchFunc(samples, t, func(s metricStepSample, t int64) int { return cmp.Compare(s.time, t) })
	if !found {
		i--
	}
	return i
}

func metricStepResample(in al.Inputs) (any, error) {
	times := in["times"].([]any)
	if len(times) > metricStepLimit {
		return nil, al.Reject(al.Limit)
	}
	samples, e := metricStepSamples(in)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(times))
	size := 2
	for _, value := range times {
		t, ok := value.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		i := metricStepIndex(samples, t)
		if i < 0 {
			return nil, al.Reject(al.Invalid)
		}
		row := al.Inputs{"time": t, "value": samples[i].value}
		raw, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(raw)
		if len(out) > 0 {
			size++
		}
		if size > metricStepOutputBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}

func metricStepIntegral(in al.Inputs) (any, error) {
	start, end := in["start"].(int64), in["end"].(int64)
	if start > end {
		return nil, al.Reject(al.Invalid)
	}
	samples, e := metricStepSamples(in)
	if e != nil {
		return nil, e
	}
	if start == end {
		return int64(0), nil
	}
	i := metricStepIndex(samples, start)
	if i < 0 {
		return nil, al.Reject(al.Invalid)
	}
	var total, delta, from, value big.Int
	for current := start; current < end; i++ {
		next := end
		if i+1 < len(samples) {
			next = min(end, samples[i+1].time)
		}
		delta.Sub(delta.SetInt64(next), from.SetInt64(current))
		delta.Mul(&delta, value.SetInt64(samples[i].value))
		total.Add(&total, &delta)
		current = next
	}
	if !total.IsInt64() {
		return nil, al.Reject(al.Invalid)
	}
	return total.Int64(), nil
}
