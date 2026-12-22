package std

import (
	"context"
	"maps"
	"slices"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

const timeWeightedSampleCap = 2048
const timeWeightedPercentileCap = 16

func registerTimeWeightedQuantiles(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "metrics.time_weighted_quantiles_int", Version: "1.0.0",
			Inputs: al.Ports{"samples": al.Records, "start": al.Int, "end": al.Int, "max_age": al.Int, "percentiles": al.Array},
			Output: al.Object, Effect: al.Pure},
		Apply: timeWeightedQuantiles,
	})
}

func timeWeightedQuantiles(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw := in["percentiles"].([]any)
	if len(in["samples"].([]any)) > timeWeightedSampleCap || len(raw) > timeWeightedPercentileCap {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	percs := make([]int64, 0, len(raw))
	seen := map[int64]bool{}
	for _, v := range raw {
		p, ok := v.(int64)
		if !ok || p < 1 || p > 100 || seen[p] {
			return nil, al.Reject(al.Invalid)
		}
		seen[p] = true
		percs = append(percs, p)
	}
	// The existing profile gives disjoint half-open spans and validates all
	// samples, even outside the requested window. This profile is bounded
	// further above. Reuse its exact expiry and boundary semantics.
	spans, err := metricFreshness(in)
	if err != nil {
		return nil, err
	}
	var covered uint64
	weights := make(map[int64]uint64)
	for _, s := range spans {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if s.state == "fresh" {
			span := uint64(s.end) - uint64(s.start)
			weights[s.sample.value] += span
			covered += span
		}
	}
	size := uint64(in["end"].(int64)) - uint64(in["start"].(int64))
	values := slices.Sorted(maps.Keys(weights))
	out := make([]any, 0, len(percs))
	for _, p := range percs {
		var value any
		if covered != 0 {
			// ceil(covered*p/100), without overflowing even at MaxUint64.
			u := uint64(p)
			rank := (covered/100)*u + ((covered%100)*u+99)/100
			var sum uint64
			for _, x := range values {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				sum += weights[x]
				if sum >= rank {
					value = x
					break
				}
			}
		}
		out = append(out, al.Inputs{"percentile": p, "value": value})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"covered_ticks": strconv.FormatUint(covered, 10),
		"uncovered_ticks": strconv.FormatUint(size-covered, 10), "quantiles": out}, nil
}
