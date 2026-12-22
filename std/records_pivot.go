package std

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	recordPivotMaxWide      = 4096
	recordPivotMaxLong      = 16384
	recordPivotMaxKeys      = 16
	recordPivotMaxFields    = 64
	recordPivotMaxName      = 256
	recordPivotMaxKeyString = 4096
	recordPivotMaxOutput    = 2 << 20
)

type recordPivotColumns struct {
	keys, fields []string
	fieldSet     map[string]bool
}

func registerRecordPivot(r *al.Registry) error {
	ports := al.Ports{"rows": al.Records, "keys": al.Array, "fields": al.Array}
	if e := add(r, "records.unpivot_fields", ports, al.Records, recordPivotUnpivot); e != nil {
		return e
	}
	return add(r, "records.pivot_fields", ports, al.Records, recordPivotWide)
}

func recordPivotConfig(in al.Inputs) (recordPivotColumns, error) {
	var out recordPivotColumns
	keys, fields := in["keys"].([]any), in["fields"].([]any)
	if len(keys) == 0 || len(fields) == 0 {
		return out, al.Reject(al.Invalid)
	}
	if len(keys) > recordPivotMaxKeys || len(fields) > recordPivotMaxFields {
		return out, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	names := func(raw []any) ([]string, error) {
		out := make([]string, 0, len(raw))
		for _, value := range raw {
			name, ok := value.(string)
			if !ok || name == "" || seen[name] {
				return nil, al.Reject(al.Invalid)
			}
			if len(name) > recordPivotMaxName {
				return nil, al.Reject(al.Limit)
			}
			seen[name] = true
			out = append(out, name)
		}
		return out, nil
	}
	var e error
	if out.keys, e = names(keys); e != nil {
		return out, e
	}
	if out.fields, e = names(fields); e != nil {
		return out, e
	}
	out.fieldSet = make(map[string]bool, len(out.fields))
	for _, f := range out.fields {
		out.fieldSet[f] = true
	}
	return out, nil
}

func recordPivotKey(values []any) (string, error) {
	for _, v := range values {
		switch s := v.(type) {
		case int64, bool, nil:
		case string:
			if len(s) > recordPivotMaxKeyString {
				return "", al.Reject(al.Limit)
			}
		default:
			return "", al.Reject(al.Invalid)
		}
	}
	raw, e := json.Marshal(values)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	return string(raw), nil
}

type recordPivotOutput struct {
	rows  []any
	bytes int
}

func (out *recordPivotOutput) append(row al.Inputs) error {
	raw, e := json.Marshal(row)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	out.bytes += len(raw)
	if len(out.rows) > 0 {
		out.bytes++
	}
	if out.bytes > recordPivotMaxOutput {
		return al.Reject(al.Limit)
	}
	out.rows = append(out.rows, row)
	return nil
}

func recordPivotUnpivot(in al.Inputs) (any, error) {
	config, e := recordPivotConfig(in)
	if e != nil {
		return nil, e
	}
	rows := in["rows"].([]any)
	if len(rows) > recordPivotMaxWide || len(rows)*len(config.fields) > recordPivotMaxLong {
		return nil, al.Reject(al.Limit)
	}
	out := recordPivotOutput{rows: make([]any, 0, len(rows)*len(config.fields)), bytes: 2}
	seen := map[string]bool{}
	for _, raw := range rows {
		row := raw.(al.Inputs)
		values := make([]any, len(config.keys))
		for i, k := range config.keys {
			v, ok := row[k]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			values[i] = v
		}
		key, e := recordPivotKey(values)
		if e != nil {
			return nil, e
		}
		if seen[key] {
			return nil, al.Reject(al.Conflict)
		}
		seen[key] = true
		for _, field := range config.fields {
			v, ok := row[field]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if e = out.append(al.Inputs{"key": values, "field": field, "value": v}); e != nil {
				return nil, e
			}
		}
	}
	return out.rows, nil
}

func recordPivotWide(in al.Inputs) (any, error) {
	config, e := recordPivotConfig(in)
	if e != nil {
		return nil, e
	}
	long := in["rows"].([]any)
	if len(long) > recordPivotMaxLong {
		return nil, al.Reject(al.Limit)
	}
	rows := make([]al.Inputs, 0)
	seen := map[string]int{}
	for _, raw := range long {
		row := raw.(al.Inputs)
		keys, keysOK := row["key"].([]any)
		f, fieldOK := row["field"].(string)
		v, valueOK := row["value"]
		if len(row) != 3 || !keysOK || len(keys) != len(config.keys) || !fieldOK || !config.fieldSet[f] || !valueOK {
			return nil, al.Reject(al.Invalid)
		}
		key, e := recordPivotKey(keys)
		if e != nil {
			return nil, e
		}
		i, exists := seen[key]
		if !exists {
			if len(rows) == recordPivotMaxWide {
				return nil, al.Reject(al.Limit)
			}
			i = len(rows)
			wide := make(al.Inputs, len(config.keys)+len(config.fields))
			for j, keyName := range config.keys {
				wide[keyName] = keys[j]
			}
			rows = append(rows, wide)
			seen[key] = i
		}
		if _, duplicate := rows[i][f]; duplicate {
			return nil, al.Reject(al.Conflict)
		}
		rows[i][f] = v
	}
	out := recordPivotOutput{rows: make([]any, 0, len(rows)), bytes: 2}
	for _, row := range rows {
		if len(row) != len(config.keys)+len(config.fields) {
			return nil, al.Reject(al.Invalid)
		}
		if e = out.append(row); e != nil {
			return nil, e
		}
	}
	return out.rows, nil
}
