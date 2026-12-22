package std

import (
	"encoding/json"
	"maps"
	"math/big"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	timeBucketSampleLimit = 16384
	timeBucketCountLimit  = 4096
	timeBucketOutputBytes = 1 << 20
)

func registerTimeBuckets(r *al.Registry) error {
	ports := al.Ports{"samples": al.Records, "origin": al.Int, "width": al.Int, "through": al.Int}
	for _, op := range []struct {
		name string
		in   al.Ports
		out  al.Kind
		run  handler
	}{
		{"time.bucket_bounds", al.Ports{"time": al.Int, "origin": al.Int, "width": al.Int}, al.Object, timeBucketBounds},
		{"metrics.bucket_stats_int", ports, al.Records, timeBucketSummaries(false)},
		{"metrics.bucket_last_int", ports, al.Records, timeBucketSummaries(true)},
	} {
		if e := add(r, op.name, op.in, op.out, op.run); e != nil {
			return e
		}
	}
	return registerIntervalGridSplit(r)
}

type timeBucketGrid struct {
	origin, width, start, end big.Int
}

func (g *timeBucketGrid) bounds(t int64) {
	g.start.SetInt64(t)
	g.start.Sub(&g.start, &g.origin)
	// Euclidean division by a positive width rounds down even before origin.
	g.start.Div(&g.start, &g.width)
	g.start.Mul(&g.start, &g.width)
	g.start.Add(&g.start, &g.origin)
	g.end.Add(&g.start, &g.width)
}

func timeBucketGridFor(in al.Inputs) (timeBucketGrid, error) {
	var g timeBucketGrid
	w := in["width"].(int64)
	if w <= 0 {
		return g, al.Reject(al.Invalid)
	}
	g.width.SetInt64(w)
	g.origin.SetInt64(in["origin"].(int64))
	return g, nil
}

func timeBucketBounds(in al.Inputs) (any, error) {
	g, e := timeBucketGridFor(in)
	if e != nil {
		return nil, e
	}
	g.bounds(in["time"].(int64))
	if !g.start.IsInt64() || !g.end.IsInt64() {
		return nil, al.Reject(al.Limit)
	}
	return al.Inputs{"start": g.start.Int64(), "end": g.end.Int64()}, nil
}

type timeBucketAccum struct {
	end, count, min, max, lastTime, lastValue int64
	sum                                       big.Int
}

func timeBucketSummaries(last bool) handler {
	return func(in al.Inputs) (any, error) {
		g, e := timeBucketGridFor(in)
		if e != nil {
			return nil, e
		}
		samples := in["samples"].([]any)
		if len(samples) > timeBucketSampleLimit {
			return nil, al.Reject(al.Limit)
		}
		through := in["through"].(int64)
		var cutoff, sample big.Int
		cutoff.SetInt64(through)
		buckets := map[int64]*timeBucketAccum{}
		for _, raw := range samples {
			row := raw.(al.Inputs)
			t, tOK := row["time"].(int64)
			v, vOK := row["value"].(int64)
			if len(row) != 2 || !tOK || !vOK {
				return nil, al.Reject(al.Invalid)
			}
			if t >= through {
				continue
			}
			g.bounds(t)
			if g.end.Cmp(&cutoff) > 0 {
				continue
			}
			if !g.start.IsInt64() || !g.end.IsInt64() {
				return nil, al.Reject(al.Limit)
			}
			start := g.start.Int64()
			b := buckets[start]
			if b == nil {
				if len(buckets) == timeBucketCountLimit {
					return nil, al.Reject(al.Limit)
				}
				b = &timeBucketAccum{end: g.end.Int64(), min: v, max: v, lastTime: t, lastValue: v}
				buckets[start] = b
			}
			if last {
				if t >= b.lastTime {
					b.lastTime, b.lastValue = t, v
				}
			} else {
				b.count++
				b.min, b.max = min(b.min, v), max(b.max, v)
				b.sum.Add(&b.sum, sample.SetInt64(v))
			}
		}
		out := make([]any, 0, len(buckets))
		size := 2
		for _, start := range slices.Sorted(maps.Keys(buckets)) {
			b := buckets[start]
			row := al.Inputs{"start": start, "end": b.end}
			if last {
				row["time"], row["value"] = b.lastTime, b.lastValue
			} else {
				if !b.sum.IsInt64() {
					return nil, al.Reject(al.Invalid)
				}
				row["count"], row["sum"], row["min"], row["max"] = b.count, b.sum.Int64(), b.min, b.max
			}
			raw, e := json.Marshal(row)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			size += len(raw)
			if len(out) > 0 {
				size++
			}
			if size > timeBucketOutputBytes {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, row)
		}
		return out, nil
	}
}
