package std

import (
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerLatestRecords(r *al.Registry) error {
	return add(r, "records.latest_by", al.Ports{"rows": al.Records, "key": al.String, "revision": al.String}, al.Records, latestRecords)
}

func latestRecords(in al.Inputs) (any, error) {
	data := rows(in)
	key, revision := in["key"].(string), in["revision"].(string)
	if key == "" || revision == "" || key == revision || !utf8.ValidString(key) || !utf8.ValidString(revision) {
		return nil, al.Reject(al.Invalid)
	}
	if len(key) > 256 || len(revision) > 256 || len(data) > recordGroupRows {
		return nil, al.Reject(al.Limit)
	}
	type candidate struct {
		row      al.Inputs
		revision int64
		tied     bool
	}
	byKey := make(map[any]int)
	order := make([]candidate, 0)
	for _, raw := range data {
		row := raw.(al.Inputs)
		id := row[key]
		switch x := id.(type) {
		case int64, bool:
		case string:
			if len(x) > 128 {
				return nil, al.Reject(al.Limit)
			}
			if !utf8.ValidString(x) {
				return nil, al.Reject(al.Invalid)
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		version, ok := row[revision].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		index, exists := byKey[id]
		if !exists {
			if len(order) == 2048 {
				return nil, al.Reject(al.Limit)
			}
			byKey[id] = len(order)
			order = append(order, candidate{row: row, revision: version})
		} else if version > order[index].revision {
			order[index] = candidate{row: row, revision: version}
		} else if version == order[index].revision {
			order[index].tied = true
		}
	}
	out := make([]any, 0, len(order))
	for _, c := range order {
		if c.tied {
			return nil, al.Reject(al.Conflict)
		}
		out = append(out, c.row)
	}
	return out, nil
}
