package std

import (
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

type recordPointerColumn struct {
	name string
	path []string
}

func registerRecordPointers(r *al.Registry) error {
	if e := add(r, "records.project_pointers", al.Ports{"rows": al.Records, "columns": al.Object, "missing": al.String}, al.Records, recordPointerProject); e != nil {
		return e
	}
	return add(r, "records.pointer_presence", al.Ports{"rows": al.Records, "columns": al.Object}, al.Records, recordPointerPresence)
}
func recordPointerColumns(raw al.Inputs) ([]recordPointerColumn, error) {
	if e := recordShapeSize(len(raw)); e != nil {
		return nil, e
	}
	out := make([]recordPointerColumn, 0, len(raw))
	for _, name := range slices.Sorted(maps.Keys(raw)) {
		if e := recordShapeName(name); e != nil {
			return nil, e
		}
		ptr, ok := raw[name].(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		path, e := jsonPointerParts(ptr)
		if e != nil {
			return nil, e
		}
		out = append(out, recordPointerColumn{name, path})
	}
	return out, nil
}
func recordPointerGet(row al.Inputs, path []string) (any, bool, error) {
	var current any = row
	for _, part := range path {
		switch node := current.(type) {
		case al.Inputs:
			value, ok := node[part]
			if !ok {
				return nil, false, nil
			}
			current = value
		case []any:
			i, e := jsonPointerIndex(part, len(node))
			if e != nil {
				return nil, false, e
			}
			if i >= len(node) {
				return nil, false, nil
			}
			current = node[i]
		default:
			return nil, false, nil
		}
	}
	return current, true, nil
}
func recordPointerProject(in al.Inputs) (any, error) {
	mode := in["missing"].(string)
	if mode != "error" && mode != "omit" {
		return bad()
	}
	columns, e := recordPointerColumns(in["columns"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	return mapRecordShapes(in["rows"].([]any), func(row al.Inputs) (al.Inputs, error) {
		out := make(al.Inputs, len(columns))
		for _, column := range columns {
			value, present, e := recordPointerGet(row, column.path)
			if e != nil {
				return nil, e
			}
			if present {
				out[column.name] = value
			} else if mode == "error" {
				return nil, al.Reject(al.Invalid)
			}
		}
		return out, nil
	})
}
func recordPointerPresence(in al.Inputs) (any, error) {
	columns, e := recordPointerColumns(in["columns"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	rows := in["rows"].([]any)
	if len(rows) > recordShapeMaxRows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(columns))
	for _, column := range columns {
		var found, missing, nulls int64
		for _, raw := range rows {
			row := raw.(al.Inputs)
			if len(row) > recordShapeMaxColumns {
				return nil, al.Reject(al.Limit)
			}
			value, present, e := recordPointerGet(row, column.path)
			if e != nil {
				return nil, e
			}
			switch {
			case !present:
				missing++
			case value == nil:
				nulls++
			default:
				found++
			}
		}
		out = append(out, al.Inputs{"column": column.name, "present": found, "null": nulls, "missing": missing})
	}
	return out, nil
}
