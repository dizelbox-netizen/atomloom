package std

import (
	"encoding/json"
	"maps"

	al "github.com/dizelbox-netizen/atomloom"
)

const forwardFillRows = 4096
const forwardFillOutput = 512 << 10

func registerRecordsForwardFill(r *al.Registry) error {
	return add(r, "records.forward_fill_grouped", al.Ports{"rows": al.Records, "group": al.String, "field": al.String}, al.Records, recordsForwardFillGrouped)
}

func recordsForwardFillGrouped(in al.Inputs) (any, error) {
	rows, group, field := in["rows"].([]any), in["group"].(string), in["field"].(string)
	if group == "" || field == "" || group == field {
		return bad()
	}
	if len(rows) > forwardFillRows || len(group) > 256 || len(field) > 256 {
		return nil, al.Reject(al.Limit)
	}
	var prior, carry any
	out := make([]any, 0, len(rows))
	size := 2
	for i, item := range rows {
		row := item.(al.Inputs)
		key := row[group]
		switch key.(type) {
		case int64, string:
		default:
			return bad()
		}
		if key != prior {
			carry = nil
			prior = key
		}
		value, present := row[field]
		if present {
			switch value.(type) {
			case nil, bool, int64, string:
			default:
				return bad()
			}
			carry = value
		} else if carry != nil {
			row = maps.Clone(row)
			row[field] = carry
		}
		encoded, e := json.Marshal(row)
		if e != nil {
			return bad()
		}
		size += len(encoded)
		if i != 0 {
			size++
		}
		if size > forwardFillOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return out, nil
}
