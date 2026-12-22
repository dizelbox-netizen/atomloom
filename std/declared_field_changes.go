package std

import (
	"maps"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

type declaredField struct {
	kind     string
	required bool
}

func (d declaredField) object() al.Inputs {
	return al.Inputs{"kind": d.kind, "required": d.required}
}
func registerDeclaredFieldChanges(r *al.Registry) error {
	return add(r, "quality.declared_field_changes", al.Ports{"before": al.Object, "after": al.Object}, al.Records, declaredFieldChanges)
}
func declaredFieldChanges(in al.Inputs) (any, error) {
	decode := func(raw al.Inputs) (map[string]declaredField, error) {
		if len(raw) > 128 {
			return nil, al.Reject(al.Limit)
		}
		out := make(map[string]declaredField, len(raw))
		for key, value := range raw {
			if len(key) > 256 {
				return nil, al.Reject(al.Limit)
			}
			row, ok := value.(al.Inputs)
			if !ok || len(row) != 2 || key == "" {
				return nil, al.Reject(al.Invalid)
			}
			kind, hasKind := row["kind"].(string)
			required, hasRequired := row["required"].(bool)
			if !hasKind || !hasRequired {
				return nil, al.Reject(al.Invalid)
			}
			switch al.Kind(kind) {
			case al.Bool, al.String, al.Int, al.Object, al.Array, al.Records, al.Money, al.Null:
			default:
				return nil, al.Reject(al.Invalid)
			}
			out[key] = declaredField{kind, required}
		}
		return out, nil
	}
	before, e := decode(in["before"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	after, e := decode(in["after"].(al.Inputs))
	if e != nil {
		return nil, e
	}
	keys := make(map[string]bool, len(before)+len(after))
	for key := range before {
		keys[key] = true
	}
	for key := range after {
		keys[key] = true
	}
	out := []any{}
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		old, oldOK := before[key]
		next, nextOK := after[key]
		if oldOK && nextOK && old == next {
			continue
		}
		row := al.Inputs{"field": key, "change": "changed", "before": nil, "after": nil}
		if oldOK {
			row["before"] = old.object()
		} else {
			row["change"] = "added"
		}
		if nextOK {
			row["after"] = next.object()
		} else {
			row["change"] = "removed"
		}
		out = append(out, row)
	}
	return out, nil
}
