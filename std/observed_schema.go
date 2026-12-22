package std

import (
	"encoding/json"
	"maps"
	"slices"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	observedSchemaRows       = 4096
	observedSchemaRowFields  = 128
	observedSchemaCells      = 65536
	observedSchemaFields     = 256
	observedSchemaFieldBytes = 256
	observedSchemaOutput     = 512 << 10
)

func registerObservedSchema(r *al.Registry) error {
	if e := add(r, "quality.observed_schema", al.Ports{"rows": al.Records}, al.Records, observedSchema); e != nil {
		return e
	}
	return add(r, "quality.compare_observed_schema", al.Ports{"before": al.Records, "after": al.Records}, al.Records, compareObservedSchema)
}

type observedField struct {
	present int64
	kinds   map[al.Kind]int64
}

type observedTable struct {
	rows   int64
	fields map[string]*observedField
}

func profileObservedTable(raw []any) (observedTable, error) {
	if len(raw) > observedSchemaRows {
		return observedTable{}, al.Reject(al.Limit)
	}
	table := observedTable{rows: int64(len(raw)), fields: map[string]*observedField{}}
	cells := 0
	for _, value := range raw {
		row := value.(al.Inputs)
		cells += len(row)
		if len(row) > observedSchemaRowFields || cells > observedSchemaCells {
			return observedTable{}, al.Reject(al.Limit)
		}
		for _, k := range slices.Sorted(maps.Keys(row)) {
			v := row[k]
			if len(k) > observedSchemaFieldBytes {
				return observedTable{}, al.Reject(al.Limit)
			}
			if k == "" || !utf8.ValidString(k) {
				return observedTable{}, al.Reject(al.Invalid)
			}
			kind := al.KindOf(v)
			if kind == "" {
				return observedTable{}, al.Reject(al.Invalid)
			}
			f := table.fields[k]
			if f == nil {
				if len(table.fields) >= observedSchemaFields {
					return observedTable{}, al.Reject(al.Limit)
				}
				f = &observedField{kinds: map[al.Kind]int64{}}
				table.fields[k] = f
			}
			f.present++
			f.kinds[kind]++
		}
	}
	return table, nil
}

func (t observedTable) record(name string) any {
	f := t.fields[name]
	if f == nil {
		return nil
	}
	kinds := al.Inputs{}
	for k, n := range f.kinds {
		kinds[string(k)] = n
	}
	return al.Inputs{"field": name, "rows": t.rows, "present": f.present, "missing": t.rows - f.present, "kinds": kinds}
}

func observedOutput(rows []any) (any, error) {
	raw, e := json.Marshal(rows)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > observedSchemaOutput {
		return nil, al.Reject(al.Limit)
	}
	return rows, nil
}

func observedSchema(in al.Inputs) (any, error) {
	t, e := profileObservedTable(in["rows"].([]any))
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(t.fields))
	for _, name := range slices.Sorted(maps.Keys(t.fields)) {
		out = append(out, t.record(name))
	}
	return observedOutput(out)
}

func sameObservedKinds(a, b *observedField) bool {
	if len(a.kinds) != len(b.kinds) {
		return false
	}
	for k := range a.kinds {
		if _, ok := b.kinds[k]; !ok {
			return false
		}
	}
	return true
}

func compareObservedSchema(in al.Inputs) (any, error) {
	before, e := profileObservedTable(in["before"].([]any))
	if e != nil {
		return nil, e
	}
	after, e := profileObservedTable(in["after"].([]any))
	if e != nil {
		return nil, e
	}
	names := make(map[string]bool, len(before.fields))
	for k := range before.fields {
		names[k] = true
	}
	for k := range after.fields {
		names[k] = true
		if len(names) > observedSchemaFields {
			return nil, al.Reject(al.Limit)
		}
	}
	out := make([]any, 0, len(names))
	for _, k := range slices.Sorted(maps.Keys(names)) {
		a, b := before.fields[k], after.fields[k]
		status := "changed"
		changes := make([]any, 0, 2)
		switch {
		case a == nil:
			status = "added"
		case b == nil:
			status = "removed"
		default:
			if (a.present == before.rows) != (b.present == after.rows) {
				changes = append(changes, "presence")
			}
			if !sameObservedKinds(a, b) {
				changes = append(changes, "kinds")
			}
			if len(changes) == 0 {
				continue
			}
		}
		out = append(out, al.Inputs{"field": k, "status": status, "changes": changes, "before": before.record(k), "after": after.record(k)})
	}
	return observedOutput(out)
}
