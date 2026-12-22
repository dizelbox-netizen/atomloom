package std

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const mergeRecordRows = 1024

func registerRecordsThreeWayMerge(r *al.Registry) error {
	return add(r, "records.merge_three_way", al.Ports{"base": al.Records, "left": al.Records, "right": al.Records, "key": al.String}, al.Object, mergeRecordsThreeWay)
}

type mergeRecordCell struct {
	Present bool
	Value   any
}

func recordMergeCell(r al.Inputs, k string) mergeRecordCell {
	v, ok := r[k]
	return mergeRecordCell{ok, v}
}

// Every input cell is a comparable scalar. The explicit presence bit makes
// field omission different from an authored null.
func mergeRecordsThreeWay(in al.Inputs) (any, error) {
	column := in["key"].(string)
	if err := recordShapeName(column); err != nil {
		return nil, err
	}
	keyset := map[any]bool{}
	inputBytes := 6
	index := func(rows []any) (map[any]al.Inputs, error) {
		if len(rows) > mergeRecordRows {
			return nil, al.Reject(al.Limit)
		}
		if len(rows) > 1 {
			inputBytes += len(rows) - 1
		}
		out := map[any]al.Inputs{}
		for _, v := range rows {
			row := v.(al.Inputs)
			if len(row) > recordShapeMaxColumns {
				return nil, al.Reject(al.Limit)
			}
			for _, name := range slices.Sorted(maps.Keys(row)) {
				value := row[name]
				if e := recordShapeName(name); e != nil {
					return nil, e
				}
				switch value.(type) {
				case nil, bool, int64, string:
				default:
					return nil, al.Reject(al.Invalid)
				}
			}
			key := row[column]
			switch k := key.(type) {
			case int64:
			case string:
				if k == "" {
					return nil, al.Reject(al.Invalid)
				}
				if len(k) > recordShapeMaxNameBytes {
					return nil, al.Reject(al.Limit)
				}
			default:
				return nil, al.Reject(al.Invalid)
			}
			if _, present := out[key]; present {
				return nil, al.Reject(al.Conflict)
			}
			raw, e := json.Marshal(row)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			inputBytes += len(raw)
			if inputBytes > recordShapeMaxOutputBytes {
				return nil, al.Reject(al.Limit)
			}
			out[key] = row
			keyset[key] = true
		}
		return out, nil
	}
	base, e := index(in["base"].([]any))
	if e != nil {
		return nil, e
	}
	left, e := index(in["left"].([]any))
	if e != nil {
		return nil, e
	}
	right, e := index(in["right"].([]any))
	if e != nil {
		return nil, e
	}
	keys := slices.SortedFunc(maps.Keys(keyset), func(a, b any) int {
		switch x := a.(type) {
		case int64:
			if y, ok := b.(int64); ok {
				return cmp.Compare(x, y)
			}
			return -1
		default:
			if y, ok := b.(string); ok {
				return cmp.Compare(x.(string), y)
			}
			return 1
		}
	})
	rows, conflicts := []any{}, []any{}
	same := func(a, b al.Inputs) bool { return (a == nil) == (b == nil) && maps.Equal(a, b) }
	report := func(key any, reason string, fields []string) {
		cells := make([]any, len(fields))
		for i, field := range fields {
			cells[i] = field
		}
		conflicts = append(conflicts, al.Inputs{"key": key, "reason": reason, "fields": cells})
	}
	for _, key := range keys {
		b, l, r := base[key], left[key], right[key]
		var merged al.Inputs
		switch {
		case same(l, r):
			merged = l
		case same(l, b):
			merged = r
		case same(r, b):
			merged = l
		case b == nil:
			report(key, "add_add", nil)
			continue
		case l == nil || r == nil:
			report(key, "delete_edit", nil)
			continue
		default:
			fields := map[string]bool{}
			for k := range b {
				fields[k] = true
			}
			for k := range l {
				fields[k] = true
			}
			for k := range r {
				fields[k] = true
			}
			merged = al.Inputs{}
			bad := []string{}
			for _, f := range slices.Sorted(maps.Keys(fields)) {
				bv, lv, rv := recordMergeCell(b, f), recordMergeCell(l, f), recordMergeCell(r, f)
				cell := lv
				switch {
				case lv == rv || rv == bv:
				case lv == bv:
					cell = rv
				default:
					bad = append(bad, f)
					continue
				}
				if cell.Present {
					merged[f] = cell.Value
				}
			}
			if len(bad) > 0 {
				report(key, "field_conflict", bad)
				continue
			}
			if len(merged) > recordShapeMaxColumns {
				return nil, al.Reject(al.Limit)
			}
		}
		if merged != nil {
			rows = append(rows, merged)
		}
	}
	var result al.Inputs
	if len(conflicts) > 0 {
		result = al.Inputs{"status": "conflict", "conflicts": conflicts}
	} else {
		result = al.Inputs{"status": "merged", "rows": rows}
	}
	raw, e := json.Marshal(result)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > recordShapeMaxOutputBytes {
		return nil, al.Reject(al.Limit)
	}
	return result, nil
}
