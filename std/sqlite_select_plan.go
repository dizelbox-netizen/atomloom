package std

import (
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

func sqliteSelectPlan(in al.Inputs) (any, error) {
	table, columns := in["table"].(string), in["columns"].([]any)
	where, order := in["where"].([]any), in["order"].([]any)
	limit, offset := in["limit"].(int64), in["offset"].(int64)
	if !sqlitePlanIdentifier.MatchString(table) || limit < 1 || offset < 0 || (offset > 0 && len(order) == 0) {
		return nil, al.Reject(al.Invalid)
	}
	if limit > 1000 || offset > 1000000 || len(where) > 32 || len(order) > 8 {
		return nil, al.Reject(al.Limit)
	}
	_, quoted, e := sqlitePlanColumns(columns)
	if e != nil {
		return nil, e
	}
	var sql strings.Builder
	sql.WriteString("SELECT " + strings.Join(quoted, ", ") + ` FROM "` + table + `"`)
	parameters := make([]any, 0, len(where)+2)
	slack := sqlitePlanMaxParameterBytes
	for i, raw := range where {
		arg := raw.(al.Inputs)
		field, fieldOK := arg["field"].(string)
		op, opOK := arg["op"].(string)
		value, provided := arg["value"]
		if !fieldOK || !sqlitePlanIdentifier.MatchString(field) || !opOK {
			return nil, al.Reject(al.Invalid)
		}
		var suffix string
		switch op {
		case "is_null", "is_not_null":
			if len(arg) != 2 || provided {
				return nil, al.Reject(al.Invalid)
			}
			suffix = " IS NULL"
			if op == "is_not_null" {
				suffix = " IS NOT NULL"
			}
		case "eq", "ne", "lt", "le", "gt", "ge":
			if len(arg) != 3 || !provided || value == nil {
				return nil, al.Reject(al.Invalid)
			}
			if e := sqlitePlanParameter(value, &slack); e != nil {
				return nil, e
			}
			suffix = map[string]string{"eq": " = ?", "ne": " <> ?", "lt": " < ?", "le": " <= ?", "gt": " > ?", "ge": " >= ?"}[op]
			parameters = append(parameters, value)
		default:
			return nil, al.Reject(al.Invalid)
		}
		if i == 0 {
			sql.WriteString(" WHERE ")
		} else {
			sql.WriteString(" AND ")
		}
		sql.WriteString(`"` + field + `"` + suffix)
	}
	seen := map[string]bool{}
	for i, raw := range order {
		spec := raw.(al.Inputs)
		field, fieldOK := spec["field"].(string)
		dir, dirOK := spec["direction"].(string)
		if len(spec) != 2 || !fieldOK || !sqlitePlanIdentifier.MatchString(field) || !dirOK || (dir != "asc" && dir != "desc") {
			return nil, al.Reject(al.Invalid)
		}
		key := strings.ToLower(field)
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		seen[key] = true
		if i == 0 {
			sql.WriteString(" ORDER BY ")
		} else {
			sql.WriteString(", ")
		}
		sql.WriteString(`"` + field + `" ` + strings.ToUpper(dir))
	}
	sql.WriteString(" LIMIT ? OFFSET ?")
	return al.Inputs{"statement": sql.String(), "parameters": append(parameters, limit, offset)}, nil
}
