package std

import (
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerHistogram(r *al.Registry) error {
	return add(r, "records.histogram_int", al.Ports{"rows": al.Records, "field": al.String, "edges": al.Array}, al.Object, recordHistogram)
}

func recordHistogram(in al.Inputs) (any, error) {
	field, rawEdges, data := in["field"].(string), in["edges"].([]any), rows(in)
	if field == "" || len(rawEdges) < 2 {
		return nil, al.Reject(al.Invalid)
	}
	if len(field) > 256 || len(rawEdges) > 129 || len(data) > 16384 {
		return nil, al.Reject(al.Limit)
	}
	edges := make([]int64, len(rawEdges))
	for i, raw := range rawEdges {
		n, ok := raw.(int64)
		if !ok || i > 0 && n <= edges[i-1] {
			return nil, al.Reject(al.Invalid)
		}
		edges[i] = n
	}
	counts := make([]int64, len(edges)+1)
	for _, raw := range data {
		n, good := raw.(al.Inputs)[field].(int64)
		if !good {
			return nil, al.Reject(al.Invalid)
		}
		i := sort.Search(len(edges), func(i int) bool { return n < edges[i] })
		counts[i]++
	}
	bins := make([]any, len(edges)-1)
	for i := range bins {
		bins[i] = al.Inputs{"from": edges[i], "until": edges[i+1], "count": counts[i+1]}
	}
	return al.Inputs{"bins": bins, "below": counts[0], "at_or_above": counts[len(edges)], "total": int64(len(data))}, nil
}
