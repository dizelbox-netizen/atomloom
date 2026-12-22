package std

import (
	"encoding/json"
	"maps"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerValueAliases(r *al.Registry) error {
	return add(r, "records.map_value_aliases", al.Ports{"rows": al.Records, "aliases": al.Records, "field": al.String, "output": al.String, "missing": al.String}, al.Records, recordMapValueAliases)
}
func recordAliasKey(value any) bool {
	switch value.(type) {
	case nil, string, bool, int64:
		return true
	}
	return false
}
func recordMapValueAliases(in al.Inputs) (any, error) {
	field, output, mode := in["field"].(string), in["output"].(string), in["missing"].(string)
	for _, name := range [...]string{field, output} {
		if e := recordShapeName(name); e != nil {
			return nil, e
		}
	}
	if field == output || (mode != "omit" && mode != "error") {
		return bad()
	}
	rawAliases := in["aliases"].([]any)
	if len(rawAliases) > 512 {
		return nil, al.Reject(al.Limit)
	}
	size := 0
	aliases := make(map[any]any, len(rawAliases))
	for _, raw := range rawAliases {
		row := raw.(al.Inputs)
		from, hasFrom := row["from"]
		to, hasTo := row["to"]
		if len(row) != 2 || !hasFrom || !hasTo || !recordAliasKey(from) {
			return bad()
		}
		if s, ok := from.(string); ok && len(s) > recordShapeMaxNameBytes {
			return nil, al.Reject(al.Limit)
		}
		if _, dup := aliases[from]; dup {
			return nil, al.Reject(al.Conflict)
		}
		b, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		size += len(b)
		if size > 512<<10 {
			return nil, al.Reject(al.Limit)
		}
		aliases[from] = to
	}
	return mapRecordShapes(in["rows"].([]any), func(row al.Inputs) (al.Inputs, error) {
		if _, exists := row[output]; exists {
			return nil, al.Reject(al.Conflict)
		}
		value, present := row[field]
		if present && !recordAliasKey(value) {
			return nil, al.Reject(al.Invalid)
		}
		if key, ok := value.(string); ok && len(key) > recordShapeMaxNameBytes {
			return nil, al.Reject(al.Limit)
		}
		if mapped, found := aliases[value]; present && found {
			out := maps.Clone(row)
			out[output] = mapped
			return out, nil
		}
		if mode == "error" {
			return nil, al.Reject(al.Invalid)
		}
		return row, nil
	})
}
