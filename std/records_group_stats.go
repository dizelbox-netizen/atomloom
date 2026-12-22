package std

import (
	"encoding/json"
	"maps"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	recordGroupRows        = 16384
	recordGroupCount       = 4096
	recordGroupFieldBytes  = 256
	recordGroupOutputBytes = 1 << 20
)

func registerRecordGroupStats(r *al.Registry) error {
	ports := al.Ports{"rows": al.Records, "key": al.String, "field": al.String}
	if err := add(r, "records.group_stats_int", ports, al.Records, recordGroupedStats); err != nil {
		return err
	}
	p := maps.Clone(ports)
	p["percentile"] = al.Int
	return add(r, "records.group_percentile_int", p, al.Records, recordGroupedPercentile)
}

type recordGroupSummary struct {
	key             any
	count, min, max int64
	sum             big.Int
	samples         []int64
}

func collectRecordGroups(in al.Inputs, samples bool) ([]*recordGroupSummary, error) {
	rows := in["rows"].([]any)
	key, field := in["key"].(string), in["field"].(string)
	if key == "" || field == "" {
		return nil, al.Reject(al.Invalid)
	}
	if len(key) > recordGroupFieldBytes || len(field) > recordGroupFieldBytes || len(rows) > recordGroupRows {
		return nil, al.Reject(al.Limit)
	}
	ordered := make([]*recordGroupSummary, 0)
	byKey := map[any]*recordGroupSummary{}
	var v big.Int
	for _, raw := range rows {
		row := raw.(al.Inputs)
		g, ok := row[key]
		n, valid := row[field].(int64)
		if !ok || !valid {
			return nil, al.Reject(al.Invalid)
		}
		switch x := g.(type) {
		case string:
			if len(x) > recordGroupFieldBytes {
				return nil, al.Reject(al.Limit)
			}
		case nil, int64, bool:
		default:
			return nil, al.Reject(al.Invalid)
		}
		bucket := byKey[g]
		if bucket == nil {
			if len(ordered) == recordGroupCount {
				return nil, al.Reject(al.Limit)
			}
			bucket = &recordGroupSummary{key: g, min: n, max: n}
			byKey[g] = bucket
			ordered = append(ordered, bucket)
		}
		bucket.count++
		if samples {
			bucket.samples = append(bucket.samples, n)
		} else {
			bucket.min = min(bucket.min, n)
			bucket.max = max(bucket.max, n)
			bucket.sum.Add(&bucket.sum, v.SetInt64(n))
		}
	}
	return ordered, nil
}

func finishRecordGroups(groups []*recordGroupSummary, result func(*recordGroupSummary) (al.Inputs, error)) (any, error) {
	out := make([]any, 0, len(groups))
	size := 2
	for _, g := range groups {
		row, e := result(g)
		if e != nil {
			return nil, e
		}
		enc, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(enc)
		if len(out) > 0 {
			size++
		}
		if size > recordGroupOutputBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}

func recordGroupedStats(in al.Inputs) (any, error) {
	groups, e := collectRecordGroups(in, false)
	if e != nil {
		return nil, e
	}
	return finishRecordGroups(groups, func(g *recordGroupSummary) (al.Inputs, error) {
		if !g.sum.IsInt64() {
			return nil, al.Reject(al.Invalid)
		}
		return al.Inputs{"key": g.key, "count": g.count, "sum": g.sum.Int64(), "min": g.min, "max": g.max}, nil
	})
}

func recordGroupedPercentile(in al.Inputs) (any, error) {
	p := in["percentile"].(int64)
	if p < 1 || p > 100 {
		return nil, al.Reject(al.Invalid)
	}
	groups, e := collectRecordGroups(in, true)
	if e != nil {
		return nil, e
	}
	return finishRecordGroups(groups, func(g *recordGroupSummary) (al.Inputs, error) {
		return al.Inputs{"key": g.key, "count": g.count, "p": metricRank(g.samples, p)}, nil
	})
}
