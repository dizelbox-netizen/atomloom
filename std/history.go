package std

import (
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerHistory(r *al.Registry) error {
	shared := al.Ports{"history": al.Object, "rows": al.Records, "key": al.String, "value": al.String, "point_value": al.String, "at": al.Int, "capacity": al.Int}
	if e := add(r, "history.seed_int_points", shared, al.Object, func(in al.Inputs) (any, error) { return historyPoints(in, true) }); e != nil {
		return e
	}
	return add(r, "history.append_int_changes", shared, al.Object, func(in al.Inputs) (any, error) { return historyPoints(in, false) })
}

func historyPoints(in al.Inputs, seed bool) (any, error) {
	h, rows := in["history"].(al.Inputs), in["rows"].([]any)
	key, value, point := in["key"].(string), in["value"].(string), in["point_value"].(string)
	stamp, cap := in["at"].(int64), in["capacity"].(int64)
	if len(h) > 4096 || len(rows) > 4096 || len(key) > 64 || len(value) > 64 || len(point) > 64 || cap > 64 {
		return nil, al.Reject(al.Limit)
	}
	if key == "" || value == "" || point == "" || point == "at" || stamp < 0 || cap < 1 || stamp == 0 && !seed {
		return nil, al.Reject(al.Invalid)
	}
	out := maps.Clone(h)
	for id, raw := range h {
		points, ok := raw.([]any)
		if !ok || id == "" || len(id) > 256 || len(points) > 64 {
			return nil, al.Reject(al.Invalid)
		}
		var prev int64
		for _, rawPoint := range points {
			p, ok := rawPoint.(al.Inputs)
			at, a := p["at"].(int64)
			v, b := p[point].(int64)
			if !ok || len(p) != 2 || !a || !b || at < prev || at <= 0 || v <= 0 {
				return nil, al.Reject(al.Invalid)
			}
			prev = at
		}
	}
	if stamp == 0 {
		return out, nil
	}
	for _, raw := range rows {
		row := raw.(al.Inputs)
		id, _ := row[key].(string)
		v, _ := row[value].(int64)
		if id == "" || v <= 0 {
			continue
		}
		if len(id) > 256 {
			return nil, al.Reject(al.Invalid)
		}
		points, exists := out[id].([]any)
		if seed && exists {
			continue
		}
		nextAt := stamp
		if len(points) > 0 {
			last := points[len(points)-1].(al.Inputs)
			if last[point] == v {
				continue
			}
			nextAt = max(nextAt, last["at"].(int64))
		}
		at := max(0, len(points)-int(cap)+1)
		updated := append(slices.Clone(points[at:]), al.Inputs{"at": nextAt, point: v})
		if !exists && len(out) >= 4096 {
			return nil, al.Reject(al.Limit)
		}
		out[id] = updated
	}
	return out, nil
}
