package std

import (
	al "github.com/dizelbox-netizen/atomloom"
	"maps"
)

func registerRecordCoalesce(r *al.Registry) error {
	return add(r, "records.coalesce_fields", al.Ports{"rows": al.Records, "fields": al.Array, "output": al.String, "source": al.String}, al.Records, recordCoalesceFields)
}
func recordCoalesceFields(in al.Inputs) (any, error) {
	output, source := in["output"].(string), in["source"].(string)
	for _, name := range [...]string{output, source} {
		if e := recordShapeName(name); e != nil {
			return nil, e
		}
	}
	raw := in["fields"].([]any)
	if e := recordShapeSize(len(raw)); e != nil {
		return nil, e
	}
	if output == source {
		return bad()
	}
	used := map[string]bool{output: true, source: true}
	fields := make([]string, 0, len(raw))
	for _, value := range raw {
		name, ok := value.(string)
		if !ok || used[name] {
			return bad()
		}
		if e := recordShapeName(name); e != nil {
			return nil, e
		}
		used[name] = true
		fields = append(fields, name)
	}
	return mapRecordShapes(in["rows"].([]any), func(row al.Inputs) (al.Inputs, error) {
		for _, name := range [...]string{output, source} {
			if _, exists := row[name]; exists {
				return nil, al.Reject(al.Conflict)
			}
		}
		var chosen any
		name := ""
		for _, field := range fields {
			value, present := row[field]
			if !present {
				continue
			}
			if value != nil {
				name, chosen = field, value
				break
			}
			if name == "" {
				name = field
			}
		}
		if name == "" {
			return row, nil
		}
		out := maps.Clone(row)
		out[output], out[source] = chosen, name
		return out, nil
	})
}
