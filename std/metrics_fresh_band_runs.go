package std

import (
	"context"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

const freshBandSampleCap = 1024

func registerFreshBandRuns(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "metrics.fresh_value_band_runs_int", Version: "1.0.0",
			Inputs: al.Ports{"samples": al.Records, "start": al.Int, "end": al.Int, "max_age": al.Int, "low": al.Int, "high": al.Int},
			Output: al.Records, Effect: al.Pure},
		Apply: freshBandRuns,
	})
}

func freshBandRuns(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	lo, hi := in["low"].(int64), in["high"].(int64)
	if lo > hi {
		return nil, al.Reject(al.Invalid)
	}
	if len(in["samples"].([]any)) > freshBandSampleCap {
		return nil, al.Reject(al.Limit)
	}
	spans, err := metricFreshness(in)
	if err != nil {
		return nil, err
	}
	type run struct {
		start, end int64
		status     string
	}
	runs := make([]run, 0, len(spans))
	for _, span := range spans {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		status := span.state
		if status == "fresh" {
			switch v := span.sample.value; {
			case v < lo:
				status = "below"
			case v > hi:
				status = "above"
			default:
				status = "within"
			}
		}
		if n := len(runs); n > 0 && runs[n-1].end == span.start && runs[n-1].status == status {
			runs[n-1].end = span.end
		} else {
			runs = append(runs, run{span.start, span.end, status})
		}
	}
	out := make([]any, 0, len(runs))
	for _, r := range runs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		out = append(out, al.Inputs{"start": r.start, "end": r.end, "status": r.status,
			"ticks": strconv.FormatUint(uint64(r.end)-uint64(r.start), 10)})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
