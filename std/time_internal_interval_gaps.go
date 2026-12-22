package std

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const internalIntervalGapLimit = 1024

func registerInternalIntervalGaps(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "time.internal_interval_gaps", Version: "1.0.0", Inputs: al.Ports{"intervals": al.Records, "shorter_than": al.Int}, Output: al.Records, Effect: al.Pure},
		Apply:      internalIntervalGaps,
	})
}

func internalIntervalGaps(ctx context.Context, in al.Inputs) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	raw, threshold := in["intervals"].([]any), in["shorter_than"].(int64)
	if threshold <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > internalIntervalGapLimit {
		return nil, al.Reject(al.Limit)
	}
	occupied, err := intervalTimeNormalize(raw)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0)
	for j := 1; j < len(occupied); j++ {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		start, end := occupied[j-1].end, occupied[j].start
		// Ordered merged components have end > start here. Unsigned
		// subtraction yields the full signed-endpoint span without wrap
		// in its unsigned result; cast only after the positive int64 cap.
		span := uint64(end) - uint64(start)
		if span < uint64(threshold) {
			out = append(out, al.Inputs{"start": start, "end": end, "duration": int64(span)})
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
