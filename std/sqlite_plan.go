package std

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const sqlitePlanMaxParameters = 999
const sqlitePlanMaxParameterBytes = 512 << 10

var sqlitePlanIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

func registerSQLitePlans(r *al.Registry) error {
	if e := add(r, "sql.sqlite_insert_plan", al.Ports{"table": al.String, "columns": al.Array, "rows": al.Records}, al.Object, sqliteInsertPlan); e != nil {
		return e
	}
	if e := add(r, "sql.sqlite_select_plan", al.Ports{"table": al.String, "columns": al.Array, "where": al.Records,
		"order": al.Records, "limit": al.Int, "offset": al.Int}, al.Object, sqliteSelectPlan); e != nil {
		return e
	}
	return add(r, "sql.sqlite_guarded_update_plan", al.Ports{"table": al.String, "key": al.Object,
		"expected": al.Object, "replace": al.Object}, al.Object, sqliteGuardedUpdatePlan)
}

// sqliteInsertPlan produces SQL and data separately. It opens no database,
// checks no table authorization, and deliberately has no syntax for SQL fragments.
func sqliteInsertPlan(in al.Inputs) (any, error) {
	table, columns, records := in["table"].(string), in["columns"].([]any), rows(in)
	if !sqlitePlanIdentifier.MatchString(table) || len(columns) == 0 || len(records) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(columns) > 64 || len(records) > sqlitePlanMaxParameters/len(columns) {
		return nil, al.Reject(al.Limit)
	}
	fields, quoted, err := sqlitePlanColumns(columns)
	if err != nil {
		return nil, err
	}
	total, slack := len(records)*len(fields), sqlitePlanMaxParameterBytes
	parameters := make([]any, 0, total)
	for _, raw := range records {
		record := raw.(al.Inputs)
		if len(record) != len(fields) {
			return nil, al.Reject(al.Invalid)
		}
		for _, name := range fields {
			v, exists := record[name]
			if !exists {
				return nil, al.Reject(al.Invalid)
			}
			if err := sqlitePlanParameter(v, &slack); err != nil {
				return nil, err
			}
			parameters = append(parameters, v)
		}
	}
	tuple := "(" + strings.Repeat("?, ", len(fields)-1) + "?)"
	statement := `INSERT INTO "` + table + `" (` + strings.Join(quoted, ", ") + ") VALUES " +
		strings.Repeat(tuple+", ", len(records)-1) + tuple
	return al.Inputs{"statement": statement, "parameters": parameters, "rows": int64(len(records))}, nil
}

func sqlitePlanColumns(columns []any) ([]string, []string, error) {
	if len(columns) == 0 {
		return nil, nil, al.Reject(al.Invalid)
	}
	if len(columns) > 64 {
		return nil, nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	fields := make([]string, len(columns))
	quoted := make([]string, len(columns))
	for j, v := range columns {
		name, ok := v.(string)
		if !ok || !sqlitePlanIdentifier.MatchString(name) {
			return nil, nil, al.Reject(al.Invalid)
		}
		key := strings.ToLower(name)
		if seen[key] {
			return nil, nil, al.Reject(al.Conflict)
		}
		seen[key] = true
		fields[j], quoted[j] = name, `"`+name+`"`
	}
	return fields, quoted, nil
}

func sqlitePlanParameter(v any, slack *int) error {
	switch x := v.(type) {
	case nil, bool, int64:
	case string:
		if len(x) > *slack {
			return al.Reject(al.Limit)
		}
		if !utf8.ValidString(x) {
			return al.Reject(al.Invalid)
		}
	default:
		return al.Reject(al.Invalid)
	}
	data, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	*slack -= len(data) + 1
	if *slack < 0 {
		return al.Reject(al.Limit)
	}
	return nil
}
