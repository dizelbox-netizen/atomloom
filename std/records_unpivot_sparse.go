package std

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

func unpivotSparse(in al.Inputs) (any, error) {
	raw := in["rows"].([]any)
	if len(raw) > sparsePivotGroups {
		return nil, al.Reject(al.Limit)
	}
	cfg, e := parseSparsePivot(in)
	if e != nil {
		return nil, e
	}
	values := make([]any, len(cfg.keys))
	seen := make(map[string]bool, len(raw))
	out := recordPivotOutput{rows: make([]any, 0), bytes: 2}
	inputBytes := 2
	for i, v := range raw {
		row := v.(al.Inputs)
		if len(row) <= len(cfg.keys) || len(row) > len(cfg.keys)+len(cfg.inOrder) {
			return bad()
		}
		if e := cfg.fillKeys(row, values); e != nil {
			return nil, e
		}
		key, e := recordPivotKey(values)
		if e != nil {
			return nil, e
		}
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		seen[key] = true
		selected := 0
		for _, col := range cfg.inOrder {
			if value, ok := row[col.name]; ok {
				if !col.admits(value) {
					return bad()
				}
				selected++
			}
		}
		if selected == 0 || selected+len(cfg.keys) != len(row) {
			return bad()
		}
		if selected > sparsePivotCells-len(out.rows) {
			return nil, al.Reject(al.Limit)
		}
		wire, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		inputBytes += len(wire)
		if i > 0 {
			inputBytes++
		}
		if inputBytes > sparsePivotBytes {
			return nil, al.Reject(al.Limit)
		}
		for _, col := range cfg.inOrder {
			value, ok := row[col.name]
			if !ok {
				continue
			}
			cell := make(al.Inputs, len(cfg.keys)+2)
			for j, k := range cfg.keys {
				cell[k] = values[j]
			}
			cell[cfg.colField], cell[cfg.valueField] = col.id, value
			if e := out.append(cell); e != nil {
				return nil, e
			}
			if out.bytes > sparsePivotBytes {
				return nil, al.Reject(al.Limit)
			}
		}
	}
	return out.rows, nil
}
