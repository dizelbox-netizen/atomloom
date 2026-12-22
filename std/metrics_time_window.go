package std

import (
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

const trailingTimeMaxRows = 4096

func trailingTimeMetrics(r *al.Registry) error {
	return add(r, "metrics.trailing_time_stats_int",
		al.Ports{"samples": al.Records, "width": al.Int}, al.Records, trailingTimeStats)
}

// The left boundary is exclusive. Sorted input makes each observation
// enter and leave once. A wide accumulator prevents intermediate overflow.
func trailingTimeStats(in al.Inputs) (any, error) {
	rows := in["samples"].([]any)
	width := in["width"].(int64)
	if width <= 0 {
		return bad()
	}
	if len(rows) > trailingTimeMaxRows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	var sum, n big.Int
	start := 0
	var prior int64
	for i, item := range rows {
		row := item.(al.Inputs)
		at, aOK := row["at"].(int64)
		value, vOK := row["value"].(int64)
		if len(row) != 2 || !aOK || !vOK || (i > 0 && at <= prior) {
			return bad()
		}
		prior = at
		for start < i {
			old := rows[start].(al.Inputs)
			if uint64(at)-uint64(old["at"].(int64)) < uint64(width) {
				break
			}
			sum.Sub(&sum, n.SetInt64(old["value"].(int64)))
			start++
		}
		sum.Add(&sum, n.SetInt64(value))
		if !sum.IsInt64() {
			return bad()
		}
		out = append(out, al.Inputs{"at": at, "count": int64(i - start + 1), "sum": sum.Int64()})
	}
	return out, nil
}
