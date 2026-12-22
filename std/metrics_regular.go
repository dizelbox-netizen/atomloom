package std

import (
	"encoding/json"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerRegularBuckets(r *al.Registry) error {
	ports := al.Ports{"samples": al.Records, "start": al.Int, "end": al.Int, "step": al.Int, "width": al.Int}
	if err := add(r, "metrics.bucket_regular_int", ports, al.Records, func(i al.Inputs) (any, error) {
		return bucketRegularInt(i, false)
	}); err != nil {
		return err
	}
	return add(r, "metrics.bucket_regular_edges_int", ports, al.Records, func(i al.Inputs) (any, error) {
		return bucketRegularInt(i, true)
	})
}

func ceilRegular(n, d uint64) uint64 {
	q := n / d
	if n%d != 0 {
		q++
	}
	return q
}

type regularBucket struct {
	firstAt, lastAt  int64
	first, last      int64
	count, low, high int64
	sum              big.Int
}

func bucketRegularInt(i al.Inputs, edges bool) (any, error) {
	start, end := i["start"].(int64), i["end"].(int64)
	step, width := i["step"].(int64), i["width"].(int64)
	if start >= end || step <= 0 || width <= 0 || width%step != 0 {
		return bad()
	}
	span, s, w := uint64(end)-uint64(start), uint64(step), uint64(width)
	slots, bins := ceilRegular(span, s), ceilRegular(span, w)
	raw := i["samples"].([]any)
	if slots > timeBucketSampleLimit || bins > timeBucketCountLimit || len(raw) > timeBucketSampleLimit {
		return nil, al.Reject(al.Limit)
	}
	used := make([]bool, int(slots))
	stats := make([]regularBucket, int(bins))
	var v big.Int
	for _, item := range raw {
		row := item.(al.Inputs)
		t, a := row["time"].(int64)
		x, b := row["value"].(int64)
		if len(row) != 2 || !a || !b || t < start || t >= end {
			return bad()
		}
		offset := uint64(t) - uint64(start)
		if offset%s != 0 {
			return bad()
		}
		slot := offset / s
		if used[slot] {
			return nil, al.Reject(al.Conflict)
		}
		used[slot] = true
		acc := &stats[offset/w]
		if acc.count == 0 {
			acc.low, acc.high = x, x
		} else {
			acc.low = min(acc.low, x)
			acc.high = max(acc.high, x)
		}
		if edges {
			if acc.count == 0 || t < acc.firstAt {
				acc.firstAt, acc.first = t, x
			}
			if acc.count == 0 || t > acc.lastAt {
				acc.lastAt, acc.last = t, x
			}
		} else {
			acc.sum.Add(&acc.sum, v.SetInt64(x))
		}
		acc.count++
	}
	out := make([]any, 0, int(bins))
	size := 2
	var offset uint64
	for j := range stats {
		a := &stats[j]
		extent := min(w, span-offset)
		expected := int64(ceilRegular(extent, s))
		status := "gap"
		var summary any
		if extent != w {
			status = "partial"
		} else if a.count == expected {
			status = "complete"
			if edges {
				summary = al.Inputs{"min": a.low, "max": a.high, "first": a.first, "last": a.last}
			} else {
				if !a.sum.IsInt64() {
					return bad()
				}
				summary = al.Inputs{"min": a.low, "max": a.high, "sum": a.sum.Int64()}
			}
		}
		// Every computed endpoint is inside the original signed interval.
		row := al.Inputs{"start": int64(uint64(start) + offset), "end": int64(uint64(start) + offset + extent),
			"expected": expected, "observed": a.count, "status": status, "stats": summary}
		wire, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		size += len(wire)
		if len(out) > 0 {
			size++
		}
		if size > timeBucketOutputBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
		offset += extent
	}
	return out, nil
}
