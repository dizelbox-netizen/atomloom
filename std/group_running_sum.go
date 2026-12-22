package std

import (
	"maps"
	"math"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerGroupRunningSum(r *al.Registry) error {
	return add(r, "records.group_running_sum_int", al.Ports{"rows": al.Records, "key": al.String, "value": al.String, "output": al.String}, al.Records, groupRunningSum)
}
func groupRunningSum(in al.Inputs) (any, error) {
	key, value, output := in["key"].(string), in["value"].(string), in["output"].(string)
	for _, field := range [...]string{key, value, output} {
		if e := recordShapeName(field); e != nil {
			return nil, e
		}
	}
	if key == value || output == key || output == value {
		return bad()
	}
	sums := make(map[any]int64)
	return mapRecordShapes(in["rows"].([]any), func(row al.Inputs) (al.Inputs, error) {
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
		n, ok := row[value].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, exists := row[output]; exists {
			return nil, al.Reject(al.Conflict)
		}
		prior := sums[g]
		if (n > 0 && prior > math.MaxInt64-n) || (n < 0 && prior < math.MinInt64-n) {
			return nil, al.Reject(al.Invalid)
		}
		next := prior + n
		sums[g] = next
		out := maps.Clone(row)
		out[output] = next
		return out, nil
	})
}
