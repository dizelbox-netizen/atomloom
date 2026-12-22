package std

import (
	"maps"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerGroupLag(r *al.Registry) error {
	return add(r, "records.group_lag", al.Ports{"rows": al.Records, "key": al.String, "field": al.String, "output": al.String, "offset": al.Int}, al.Records, groupLag)
}
func groupLag(in al.Inputs) (any, error) {
	key, field, output := in["key"].(string), in["field"].(string), in["output"].(string)
	offset := in["offset"].(int64)
	for _, name := range [...]string{key, field, output} {
		if e := recordShapeName(name); e != nil {
			return nil, e
		}
	}
	if key == field || key == output || field == output || offset <= 0 {
		return bad()
	}
	if offset > recordShapeMaxRows {
		return nil, al.Reject(al.Limit)
	}
	series := make(map[any][]any)
	return mapRecordShapes(in["rows"].([]any), func(row al.Inputs) (al.Inputs, error) {
		g := row[key]
		switch x := g.(type) {
		case int64:
		case string:
			if x == "" {
				return nil, al.Reject(al.Invalid)
			}
			if len(x) > recordShapeMaxNameBytes {
				return nil, al.Reject(al.Limit)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		value, present := row[field]
		if !present {
			return nil, al.Reject(al.Invalid)
		}
		if _, exists := row[output]; exists {
			return nil, al.Reject(al.Conflict)
		}
		prior := series[g]
		var out = row
		if len(prior) >= int(offset) {
			out = maps.Clone(row)
			out[output] = prior[len(prior)-int(offset)]
		}
		series[g] = append(prior, value)
		return out, nil
	})
}
