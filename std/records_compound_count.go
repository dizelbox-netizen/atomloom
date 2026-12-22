package std

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

type compoundCountGroup struct {
	key   al.Inputs
	count int64
}

func registerCompoundCount(r *al.Registry) error {
	return add(r, "records.group_count_compound", al.Ports{"rows": al.Records, "keys": al.Array}, al.Records, groupCountCompound)
}

func groupCountCompound(in al.Inputs) (any, error) {
	rows, rawKeys := in["rows"].([]any), in["keys"].([]any)
	if len(rows) > recordShapeMaxRows || len(rawKeys) > 16 {
		return nil, al.Reject(al.Limit)
	}
	if len(rawKeys) == 0 {
		return bad()
	}
	seen := make(map[string]bool, len(rawKeys))
	keys := make([]string, 0, len(rawKeys))
	for _, raw := range rawKeys {
		k, ok := raw.(string)
		if !ok || seen[k] {
			return bad()
		}
		if e := recordShapeName(k); e != nil {
			return nil, e
		}
		seen[k] = true
		keys = append(keys, k)
	}
	groups := make(map[string]*compoundCountGroup, len(rows))
	order := make([]*compoundCountGroup, 0, len(rows))
	keyBytes := 0
	for _, raw := range rows {
		row := raw.(al.Inputs)
		values := make(al.Inputs, len(keys))
		for _, k := range keys {
			v, ok := row[k]
			if !ok {
				continue
			}
			switch x := v.(type) {
			case nil, bool, int64:
			case string:
				if len(x) > recordShapeMaxNameBytes {
					return nil, al.Reject(al.Limit)
				}
			default:
				return bad()
			}
			values[k] = v
		}
		b, e := json.Marshal(values)
		if e != nil {
			return bad()
		}
		keyBytes += len(b)
		if keyBytes > recordShapeMaxOutputBytes {
			return nil, al.Reject(al.Limit)
		}
		signature := string(b)
		g := groups[signature]
		if g == nil {
			g = &compoundCountGroup{key: values}
			groups[signature] = g
			order = append(order, g)
		}
		g.count++
	}
	out := make([]any, 0, len(order))
	size := 2
	for _, g := range order {
		row := al.Inputs{"key": g.key, "count": g.count}
		b, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		size += len(b)
		if len(out) > 0 {
			size++
		}
		if size > recordShapeMaxOutputBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}
