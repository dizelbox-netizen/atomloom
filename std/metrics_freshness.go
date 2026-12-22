package std

import (
	"math"
	"strconv"

	al "github.com/dizelbox-netizen/atomloom"
)

type freshnessSpan struct {
	start, end int64
	state      string
	sample     metricStepSample
}

func registerMetricsFreshness(r *al.Registry) error {
	ports := al.Ports{"samples": al.Records, "start": al.Int, "end": al.Int, "max_age": al.Int}
	if e := add(r, "metrics.freshness_profile_int", ports, al.Records, metricFreshnessProfile); e != nil {
		return e
	}
	return add(r, "metrics.freshness_summary", ports, al.Object, metricFreshnessSummary)
}

func metricFreshness(in al.Inputs) ([]freshnessSpan, error) {
	start, end, ttl := in["start"].(int64), in["end"].(int64), in["max_age"].(int64)
	if start >= end || ttl <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	samples, e := metricStepSamples(in)
	if e != nil {
		return nil, e
	}
	out := make([]freshnessSpan, 0, min(2*len(samples)+1, 128))
	appendSpan := func(s freshnessSpan) {
		if s.start < s.end {
			out = append(out, s)
		}
	}
	i := metricStepIndex(samples, start)
	current := start
	if i < 0 {
		var next = end
		if len(samples) > 0 {
			next = min(end, samples[0].time)
		}
		appendSpan(freshnessSpan{start: start, end: next, state: "unobserved"})
		current, i = next, 0
	}
	for current < end && i < len(samples) {
		s := samples[i]
		boundary := end
		if i+1 < len(samples) {
			boundary = min(end, samples[i+1].time)
		}
		until := int64(math.MaxInt64)
		if s.time <= math.MaxInt64-ttl {
			until = s.time + ttl
		}
		freshEnd := min(boundary, until)
		appendSpan(freshnessSpan{current, freshEnd, "fresh", s})
		appendSpan(freshnessSpan{start: max(current, freshEnd), end: boundary, state: "stale"})
		current = boundary
		i++
	}
	return out, nil
}

func metricFreshnessProfile(in al.Inputs) (any, error) {
	spans, e := metricFreshness(in)
	if e != nil {
		return nil, e
	}
	if len(spans) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(spans))
	for _, s := range spans {
		row := al.Inputs{"start": s.start, "end": s.end, "state": s.state, "sample_time": nil, "value": nil}
		if s.state == "fresh" {
			row["sample_time"], row["value"] = s.sample.time, s.sample.value
		}
		out = append(out, row)
	}
	return out, nil
}

func metricFreshnessSummary(in al.Inputs) (any, error) {
	spans, e := metricFreshness(in)
	if e != nil {
		return nil, e
	}
	var fresh, stale, unobserved uint64
	for _, s := range spans {
		duration := uint64(s.end) - uint64(s.start)
		switch s.state {
		case "fresh":
			fresh += duration
		case "stale":
			stale += duration
		case "unobserved":
			unobserved += duration
		}
	}
	text := func(n uint64) string { return strconv.FormatUint(n, 10) }
	return al.Inputs{"fresh_ticks": text(fresh), "stale_ticks": text(stale), "unobserved_ticks": text(unobserved)}, nil
}
