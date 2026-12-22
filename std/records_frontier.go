package std

import (
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const frontierMaxOptions, frontierMaxObjectives = 512, 8

func registerRecordFrontier(r *al.Registry) error {
	return add(r, "records.pareto_frontier_int", al.Ports{"rows": al.Records, "objectives": al.Object}, al.Records, frontierInt)
}

func frontierInt(in al.Inputs) (any, error) {
	rows, goals := in["rows"].([]any), in["objectives"].(al.Inputs)
	if len(rows) > frontierMaxOptions || len(goals) > frontierMaxObjectives {
		return nil, al.Reject(al.Limit)
	}
	if len(goals) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	names := slices.Sorted(maps.Keys(goals))
	var maximize [frontierMaxObjectives]bool
	for i, name := range names {
		if name == "" {
			return nil, al.Reject(al.Invalid)
		}
		if len(name) > 256 {
			return nil, al.Reject(al.Limit)
		}
		direction, ok := goals[name].(string)
		if !ok || (direction != "min" && direction != "max") {
			return nil, al.Reject(al.Invalid)
		}
		maximize[i] = direction == "max"
	}
	values := make([][frontierMaxObjectives]int64, len(rows))
	for i, raw := range rows {
		row := raw.(al.Inputs)
		for j, key := range names {
			n, ok := row[key].(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			values[i][j] = n
		}
	}
	better := func(a, b [frontierMaxObjectives]int64) bool {
		strict := false
		for k := range names {
			x, y := a[k], b[k]
			if x == y {
				continue
			}
			if (x > y) != maximize[k] {
				return false
			}
			strict = true
		}
		return strict
	}
	out := make([]any, 0, len(rows))
	for i, row := range rows {
		keep := true
		for j := range rows {
			if i != j && better(values[j], values[i]) {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, row)
		}
	}
	return out, nil
}
