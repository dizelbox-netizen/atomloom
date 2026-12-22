package std

import (
	"context"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	counterIntervalSampleLimit = 1024
	counterIntervalSeriesLimit = 128
	counterIntervalSeriesBytes = 64
)

type counterIntervalSample struct {
	at, generation, value int64
}

func registerCounterIntervals(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "metrics.counter_intervals_int", Version: "1.0.0",
			Inputs: al.Ports{"samples": al.Records, "max_gap": al.Int},
			Output: al.Records, Effect: al.Pure,
		},
		Apply: counterIntervals,
	})
}

func counterIntervals(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	maxGap := in["max_gap"].(int64)
	if maxGap <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	samples := in["samples"].([]any)
	if len(samples) > counterIntervalSampleLimit {
		return nil, al.Reject(al.Limit)
	}
	prev := make(map[string]counterIntervalSample, min(len(samples), counterIntervalSeriesLimit))
	output := make([]any, 0, len(samples))
	for _, raw := range samples {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		series, sOK := row["series"].(string)
		at, aOK := row["at"].(int64)
		generation, gOK := row["generation"].(int64)
		value, vOK := row["value"].(int64)
		if len(row) != 4 || !sOK || series == "" || !utf8.ValidString(series) ||
			!aOK || !gOK || generation < 0 || !vOK || value < 0 {
			return nil, al.Reject(al.Invalid)
		}
		if len(series) > counterIntervalSeriesBytes {
			return nil, al.Reject(al.Limit)
		}
		last, exists := prev[series]
		if !exists && len(prev) == counterIntervalSeriesLimit {
			return nil, al.Reject(al.Limit)
		}
		item := al.Inputs{"series": series, "at": at, "previous_at": nil, "status": "baseline", "delta": nil}
		if exists {
			if at <= last.at || generation < last.generation ||
				(generation == last.generation && value < last.value) {
				return nil, al.Reject(al.Invalid)
			}
			item["previous_at"] = last.at
			switch {
			case generation > last.generation:
				item["status"] = "reset"
			case uint64(at)-uint64(last.at) > uint64(maxGap):
				// For ordered signed endpoints, this modular difference is
				// exactly their nonnegative distance, up to 2^64-1.
				item["status"] = "gap"
			default:
				item["status"] = "observed"
				item["delta"] = value - last.value
			}
		}
		prev[series] = counterIntervalSample{at, generation, value}
		output = append(output, item)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return output, nil
}
