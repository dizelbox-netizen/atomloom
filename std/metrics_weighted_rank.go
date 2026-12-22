package std

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	weightedRankSamples = 16384
	weightedRankQueries = 4096
	weightedRankBytes   = 1 << 20
)

type weightedRankDatum struct{ value, weight int64 }

func registerWeightedRank(r *al.Registry) error {
	return add(r, "metrics.weighted_rank_int", al.Ports{"samples": al.Records, "queries": al.Array}, al.Records, weightedRank)
}

func weightedRank(in al.Inputs) (any, error) {
	raw, queries := in["samples"].([]any), in["queries"].([]any)
	if len(raw) > weightedRankSamples || len(queries) > weightedRankQueries {
		return nil, al.Reject(al.Limit)
	}
	for _, q := range queries {
		if _, ok := q.(int64); !ok {
			return bad()
		}
	}
	samples := make([]weightedRankDatum, 0, len(raw))
	var total int64
	for _, v := range raw {
		row := v.(al.Inputs)
		x, a := row["value"].(int64)
		w, b := row["weight"].(int64)
		if len(row) != 2 || !a || !b || w < 0 {
			return bad()
		}
		if w == 0 {
			continue
		}
		if w > math.MaxInt64-total {
			return bad()
		}
		total += w
		samples = append(samples, weightedRankDatum{x, w})
	}
	if total == 0 {
		return bad()
	}
	slices.SortFunc(samples, func(a, b weightedRankDatum) int { return cmp.Compare(a.value, b.value) })
	prefix := make([]int64, len(samples)+1)
	for i, v := range samples {
		prefix[i+1] = prefix[i] + v.weight
	}
	out := make([]any, 0, len(queries))
	size := 2
	for _, q := range queries {
		x := q.(int64)
		lo := sort.Search(len(samples), func(i int) bool { return samples[i].value >= x })
		hi := sort.Search(len(samples), func(i int) bool { return samples[i].value > x })
		row := al.Inputs{"query": x, "below": prefix[lo], "equal": prefix[hi] - prefix[lo], "above": total - prefix[hi], "total": total}
		wire, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		size += len(wire)
		if len(out) > 0 {
			size++
		}
		if size > weightedRankBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}
