package std

import (
	"sort"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

// sqliteGuardedUpdatePlan only prepares a conditional statement. The host
// must verify that the anchor is unique and decide whether to commit.
func sqliteGuardedUpdatePlan(in al.Inputs) (any, error) {
	table, anchor := in["table"].(string), in["key"].(al.Inputs)
	if len(anchor) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	var key string
	var keyValue any
	for field, value := range anchor {
		key, keyValue = field, value
	}
	expected, patch := in["expected"].(al.Inputs), in["replace"].(al.Inputs)
	if !sqlitePlanIdentifier.MatchString(table) || !sqlitePlanIdentifier.MatchString(key) ||
		keyValue == nil || len(expected) == 0 || len(patch) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(expected) > 64 || len(patch) > 64 {
		return nil, al.Reject(al.Limit)
	}
	// Updating the anchor itself would make retry and effect checks ambiguous.
	keys := func(m al.Inputs) ([]string, []string, error) {
		names := make([]string, 0, len(m))
		for k := range m {
			if strings.EqualFold(k, key) {
				return nil, nil, al.Reject(al.Invalid)
			}
			names = append(names, k)
		}
		sort.Strings(names)
		fields := make([]any, len(names))
		for i, name := range names {
			fields[i] = name
		}
		return sqlitePlanColumns(fields)
	}
	editNames, editQuoted, err := keys(patch)
	if err != nil {
		return nil, err
	}
	guardNames, guardQuoted, err := keys(expected)
	if err != nil {
		return nil, err
	}
	parameters := make([]any, 0, len(patch)+len(expected)+1)
	slack := sqlitePlanMaxParameterBytes
	bind := func(value any) error {
		if e := sqlitePlanParameter(value, &slack); e != nil {
			return e
		}
		parameters = append(parameters, value)
		return nil
	}
	assign := make([]string, len(patch))
	for i, name := range editNames {
		if e := bind(patch[name]); e != nil {
			return nil, e
		}
		assign[i] = editQuoted[i] + " = ?"
	}
	if e := bind(keyValue); e != nil {
		return nil, e
	}
	filters := []string{`"` + key + `" = ?`}
	for i, name := range guardNames {
		value := expected[name]
		if value == nil {
			filters = append(filters, guardQuoted[i]+" IS NULL")
			continue
		}
		if e := bind(value); e != nil {
			return nil, e
		}
		filters = append(filters, guardQuoted[i]+" = ?")
	}
	return al.Inputs{
		"statement":  `UPDATE "` + table + `" SET ` + strings.Join(assign, ", ") + " WHERE " + strings.Join(filters, " AND "),
		"parameters": parameters,
	}, nil
}
