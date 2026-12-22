package std

import (
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerDistinctGroups(r *al.Registry) error {
	return add(r, "records.group_distinct_count",
		al.Ports{"rows": al.Records, "group": al.String, "field": al.String}, al.Records, distinctGroups)
}

func distinctGroups(in al.Inputs) (any, error) {
	group, field, data := in["group"].(string), in["field"].(string), rows(in)
	if group == "" || field == "" || group == field {
		return nil, al.Reject(al.Invalid)
	}
	if len(group) > 256 || len(field) > 256 || len(data) > recordGroupRows {
		return nil, al.Reject(al.Limit)
	}
	valid := func(v any) error {
		switch x := v.(type) {
		case int64, bool:
			return nil
		case string:
			if len(x) > 128 {
				return al.Reject(al.Limit)
			}
			if utf8.ValidString(x) {
				return nil
			}
		}
		return al.Reject(al.Invalid)
	}
	type tally struct {
		key  any
		rows int64
		seen map[any]struct{}
	}
	groups := map[any]*tally{}
	order := make([]*tally, 0)
	for _, raw := range data {
		row := raw.(al.Inputs)
		key, value := row[group], row[field]
		if err := valid(key); err != nil {
			return nil, err
		}
		if err := valid(value); err != nil {
			return nil, err
		}
		bucket := groups[key]
		if bucket == nil {
			if len(order) == 2048 {
				return nil, al.Reject(al.Limit)
			}
			bucket = &tally{key: key, seen: map[any]struct{}{}}
			groups[key] = bucket
			order = append(order, bucket)
		}
		bucket.rows++
		bucket.seen[value] = struct{}{}
	}
	result := make([]any, 0, len(order))
	for _, bucket := range order {
		result = append(result, al.Inputs{"group": bucket.key, "rows": bucket.rows, "distinct": int64(len(bucket.seen))})
	}
	return result, nil
}
