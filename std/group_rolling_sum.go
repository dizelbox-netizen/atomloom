package std

import (
	"maps"
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerGroupRollingSum(r *al.Registry) error {
	return add(r, "records.group_rolling_sum_int", al.Ports{
		"rows": al.Records, "key": al.String, "value": al.String, "output": al.String, "window": al.Int,
	}, al.Records, groupRollingSum)
}

func groupRollingSum(in al.Inputs) (any, error) {
	key, value, output := in["key"].(string), in["value"].(string), in["output"].(string)
	window := in["window"].(int64)
	for _, field := range [...]string{key, value, output} {
		if err := recordShapeName(field); err != nil {
			return nil, err
		}
	}
	if key == value || output == key || output == value || window < 1 {
		return bad()
	}
	if window > recordShapeMaxRows {
		return nil, al.Reject(al.Limit)
	}
	type series struct {
		// Grow only on arrival. Even with many groups, only observed values
		// occupy ring slots. No group reserves a full window up front.
		values []int64
		next   int
		sum    big.Int
	}
	groups := make(map[any]*series)
	var operand big.Int
	n := int(window)
	return mapRecordShapes(rows(in), func(row al.Inputs) (al.Inputs, error) {
		g := row[key]
		switch x := g.(type) {
		case string:
			if x == "" {
				return nil, al.Reject(al.Invalid)
			}
			if len(x) > recordShapeMaxNameBytes {
				return nil, al.Reject(al.Limit)
			}
		case int64:
		default:
			return nil, al.Reject(al.Invalid)
		}
		v, ok := row[value].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, exists := row[output]; exists {
			return nil, al.Reject(al.Conflict)
		}
		s := groups[g]
		if s == nil {
			s = &series{}
			groups[g] = s
		}
		if len(s.values) == n {
			s.sum.Sub(&s.sum, operand.SetInt64(s.values[s.next]))
			s.values[s.next] = v
			s.next = (s.next + 1) % n
		} else {
			s.values = append(s.values, v)
		}
		s.sum.Add(&s.sum, operand.SetInt64(v))
		var cell any
		if len(s.values) == n {
			if !s.sum.IsInt64() {
				return nil, al.Reject(al.Invalid)
			}
			cell = s.sum.Int64()
		}
		out := maps.Clone(row)
		out[output] = cell
		return out, nil
	})
}
