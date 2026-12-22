package std

import (
	"encoding/json"
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	recordShapeMaxRows        = 4096
	recordShapeMaxDirectives  = 128
	recordShapeMaxColumns     = 256
	recordShapeMaxNameBytes   = 256
	recordShapeMaxOutputBytes = 1 << 20
)

func registerRecordShape(r *al.Registry) error {
	for _, op := range []struct {
		name string
		in   al.Ports
		run  handler
	}{
		{"records.project_mapping", al.Ports{"rows": al.Records, "columns": al.Object}, recordShapeProject},
		{"records.drop_columns", al.Ports{"rows": al.Records, "columns": al.Array, "missing": al.String}, recordShapeDrop},
		{"records.expand_array_field", al.Ports{"rows": al.Records, "field": al.String, "item_field": al.String, "index_field": al.String}, recordShapeExpandArray},
		{"records.fill_missing", al.Ports{"rows": al.Records, "defaults": al.Object}, recordShapeFill},
	} {
		if e := add(r, op.name, op.in, al.Records, op.run); e != nil {
			return e
		}
	}
	return nil
}

func recordShapeSize(count int) error {
	if count == 0 {
		return al.Reject(al.Invalid)
	}
	if count > recordShapeMaxDirectives {
		return al.Reject(al.Limit)
	}
	return nil
}

func recordShapeName(name string) error {
	if name == "" {
		return al.Reject(al.Invalid)
	}
	if len(name) > recordShapeMaxNameBytes {
		return al.Reject(al.Limit)
	}
	return nil
}

func mapRecordShapes(rows []any, apply func(al.Inputs) (al.Inputs, error)) (any, error) {
	if len(rows) > recordShapeMaxRows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	size := 2
	for _, raw := range rows {
		row := raw.(al.Inputs)
		if len(row) > recordShapeMaxColumns {
			return nil, al.Reject(al.Limit)
		}
		mapped, e := apply(row)
		if e != nil {
			return nil, e
		}
		if len(mapped) > recordShapeMaxColumns {
			return nil, al.Reject(al.Limit)
		}
		enc, e := json.Marshal(mapped)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(enc)
		if len(out) > 0 {
			size++
		}
		if size > recordShapeMaxOutputBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, mapped)
	}
	return out, nil
}

func recordShapeProject(in al.Inputs) (any, error) {
	columns := in["columns"].(al.Inputs)
	if e := recordShapeSize(len(columns)); e != nil {
		return nil, e
	}
	directives := make(map[string]string, len(columns))
	for _, dest := range slices.Sorted(maps.Keys(columns)) {
		raw := columns[dest]
		if e := recordShapeName(dest); e != nil {
			return nil, e
		}
		src, ok := raw.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if e := recordShapeName(src); e != nil {
			return nil, e
		}
		directives[dest] = src
	}
	return mapRecordShapes(in["rows"].([]any), func(row al.Inputs) (al.Inputs, error) {
		out := make(al.Inputs, len(directives))
		for dest, src := range directives {
			value, exists := row[src]
			if !exists {
				return nil, al.Reject(al.Invalid)
			}
			out[dest] = value
		}
		return out, nil
	})
}

func recordShapeDrop(in al.Inputs) (any, error) {
	missing := in["missing"].(string)
	if missing != "ignore" && missing != "error" {
		return nil, al.Reject(al.Invalid)
	}
	columns := in["columns"].([]any)
	if e := recordShapeSize(len(columns)); e != nil {
		return nil, e
	}
	remove := make(map[string]bool, len(columns))
	for _, raw := range columns {
		key, ok := raw.(string)
		if !ok || remove[key] {
			return nil, al.Reject(al.Invalid)
		}
		if e := recordShapeName(key); e != nil {
			return nil, e
		}
		remove[key] = true
	}
	return mapRecordShapes(in["rows"].([]any), func(row al.Inputs) (al.Inputs, error) {
		out := maps.Clone(row)
		for key := range remove {
			if _, exists := out[key]; !exists && missing == "error" {
				return nil, al.Reject(al.Invalid)
			}
			delete(out, key)
		}
		return out, nil
	})
}

func recordShapeFill(in al.Inputs) (any, error) {
	defaults := in["defaults"].(al.Inputs)
	if e := recordShapeSize(len(defaults)); e != nil {
		return nil, e
	}
	for _, key := range slices.Sorted(maps.Keys(defaults)) {
		if e := recordShapeName(key); e != nil {
			return nil, e
		}
	}
	return mapRecordShapes(in["rows"].([]any), func(row al.Inputs) (al.Inputs, error) {
		out := maps.Clone(row)
		for key, value := range defaults {
			if _, exists := row[key]; !exists {
				out[key] = value
			}
		}
		return out, nil
	})
}

// recordShapeExpandArray emits one child record per array value and retains
// the other columns. Missing and null are not silently treated as arrays.
func recordShapeExpandArray(in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	field, item, index := in["field"].(string), in["item_field"].(string), in["index_field"].(string)
	for _, name := range []string{field, item, index} {
		if err := recordShapeName(name); err != nil {
			return nil, err
		}
	}
	if field == item || field == index || item == index {
		return bad()
	}
	if len(rows) > recordShapeMaxRows {
		return nil, al.Reject(al.Limit)
	}
	out := []any{}
	size := 2
	for _, raw := range rows {
		row := raw.(al.Inputs)
		if len(row) >= recordShapeMaxColumns {
			return nil, al.Reject(al.Limit)
		}
		values, ok := row[field].([]any)
		_, itemTaken := row[item]
		_, indexTaken := row[index]
		if !ok || itemTaken || indexTaken {
			return bad()
		}
		if len(values) > recordShapeMaxRows-len(out) {
			return nil, al.Reject(al.Limit)
		}
		for ordinal, v := range values {
			next := maps.Clone(row)
			delete(next, field)
			next[item], next[index] = v, int64(ordinal)
			b, err := json.Marshal(next)
			if err != nil {
				return bad()
			}
			size += len(b)
			if len(out) > 0 {
				size++
			}
			if size > recordShapeMaxOutputBytes {
				return nil, al.Reject(al.Limit)
			}
			out = append(out, next)
		}
	}
	return out, nil
}
