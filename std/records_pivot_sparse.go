package std

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const sparsePivotCells = 4096
const sparsePivotGroups = 1024
const sparsePivotBytes = 1 << 20
const sparsePivotName = 256

type sparsePivotColumn struct {
	id       any
	name     string
	kind     al.Kind
	nullable bool
}

func registerSparsePivot(r *al.Registry) error {
	ports := al.Ports{"rows": al.Records, "keys": al.Array, "column_field": al.String, "value_field": al.String, "columns": al.Records}
	if e := add(r, "records.pivot_sparse", ports, al.Records, pivotSparse); e != nil {
		return e
	}
	return add(r, "records.unpivot_sparse", ports, al.Records, unpivotSparse)
}

func sparsePivotNameCheck(s string) error {
	if s == "" {
		return al.Reject(al.Invalid)
	}
	if len(s) > sparsePivotName {
		return al.Reject(al.Limit)
	}
	return nil
}

func sparsePivotColumnID(id any) error {
	switch v := id.(type) {
	case string:
		return sparsePivotNameCheck(v)
	case int64:
		return nil
	default:
		return al.Reject(al.Invalid)
	}
}

type sparsePivotConfig struct {
	keys                 []string
	colField, valueField string
	byID                 map[any]sparsePivotColumn
	inOrder              []sparsePivotColumn
}

func parseSparsePivot(in al.Inputs) (*sparsePivotConfig, error) {
	rawKeys, declarations := in["keys"].([]any), in["columns"].([]any)
	if len(rawKeys) > 8 || len(declarations) > 32 {
		return nil, al.Reject(al.Limit)
	}
	if len(rawKeys) == 0 || len(declarations) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	colField, valueField := in["column_field"].(string), in["value_field"].(string)
	if colField == valueField {
		return nil, al.Reject(al.Invalid)
	}
	for _, s := range []string{colField, valueField} {
		if e := sparsePivotNameCheck(s); e != nil {
			return nil, e
		}
	}
	keys := make([]string, 0, len(rawKeys))
	used := make(map[string]bool, len(rawKeys)+len(declarations))
	for _, raw := range rawKeys {
		key, ok := raw.(string)
		if !ok || used[key] || key == colField || key == valueField {
			return nil, al.Reject(al.Invalid)
		}
		if e := sparsePivotNameCheck(key); e != nil {
			return nil, e
		}
		used[key] = true
		keys = append(keys, key)
	}
	columns := make(map[any]sparsePivotColumn, len(declarations))
	order := make([]sparsePivotColumn, 0, len(declarations))
	for _, raw := range declarations {
		col := raw.(al.Inputs)
		id := col["from"]
		name, a := col["name"].(string)
		kind, b := col["kind"].(string)
		nullable, c := col["nullable"].(bool)
		if len(col) != 4 || !a || !b || !c || used[name] {
			return nil, al.Reject(al.Invalid)
		}
		if e := sparsePivotNameCheck(name); e != nil {
			return nil, e
		}
		if e := sparsePivotColumnID(id); e != nil {
			return nil, e
		}
		if _, duplicate := columns[id]; duplicate {
			return nil, al.Reject(al.Conflict)
		}
		switch al.Kind(kind) {
		case al.String, al.Bool, al.Int:
		default:
			return nil, al.Reject(al.Invalid)
		}
		used[name] = true
		spec := sparsePivotColumn{id, name, al.Kind(kind), nullable}
		columns[id] = spec
		order = append(order, spec)
	}
	return &sparsePivotConfig{keys, colField, valueField, columns, order}, nil
}

func (cfg *sparsePivotConfig) fillKeys(row al.Inputs, values []any) error {
	for j, key := range cfg.keys {
		v, ok := row[key]
		if !ok {
			return al.Reject(al.Invalid)
		}
		if s, ok := v.(string); ok && len(s) > sparsePivotName {
			return al.Reject(al.Limit)
		}
		values[j] = v
	}
	return nil
}

func (col sparsePivotColumn) admits(value any) bool {
	return value == nil && col.nullable || value != nil && al.KindOf(value) == col.kind
}

func pivotSparse(in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	if len(rows) > sparsePivotCells {
		return nil, al.Reject(al.Limit)
	}
	cfg, e := parseSparsePivot(in)
	if e != nil {
		return nil, e
	}
	keys, colField, valueField, columns := cfg.keys, cfg.colField, cfg.valueField, cfg.byID

	groups := make(map[string]al.Inputs)
	ordered := make([]al.Inputs, 0)
	bytesUsed := 2
	values := make([]any, len(keys))
	for i, raw := range rows {
		row := raw.(al.Inputs)
		if e := cfg.fillKeys(row, values); e != nil {
			return nil, e
		}
		id := row[colField]
		if e := sparsePivotColumnID(id); e != nil {
			return nil, e
		}
		col, ok := columns[id]
		value, hasValue := row[valueField]
		if !ok || !hasValue || !col.admits(value) {
			return bad()
		}
		key, e := recordPivotKey(values)
		if e != nil {
			return nil, e
		}
		group := groups[key]
		if group == nil {
			if len(ordered) == sparsePivotGroups {
				return nil, al.Reject(al.Limit)
			}
			group = make(al.Inputs, len(keys))
			for j, k := range keys {
				group[k] = values[j]
			}
			groups[key] = group
			ordered = append(ordered, group)
		}
		if _, exists := group[col.name]; exists {
			return nil, al.Reject(al.Conflict)
		}
		b, e := json.Marshal([]any{values, id, value})
		if e != nil {
			return bad()
		}
		bytesUsed += len(b)
		if i > 0 {
			bytesUsed++
		}
		if bytesUsed > sparsePivotBytes {
			return nil, al.Reject(al.Limit)
		}
		group[col.name] = value
	}
	out := recordPivotOutput{rows: make([]any, 0, len(ordered)), bytes: 2}
	for _, row := range ordered {
		if e := out.append(row); e != nil {
			return nil, e
		}
		if out.bytes > sparsePivotBytes {
			return nil, al.Reject(al.Limit)
		}
	}
	return out.rows, nil
}
