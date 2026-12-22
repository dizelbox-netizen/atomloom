package std

import (
	"encoding/json"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
)

const snapshotFieldSummaryFields = 32

func registerSnapshotFieldSummary(r *al.Registry) error {
	return add(r, "records.snapshot_field_summary", al.Ports{"changes": al.Records, "fields": al.Array}, al.Object, snapshotFieldSummary)
}

type snapshotFieldTally struct {
	field                              string
	added, removed, changed, unchanged int64
}

func snapshotFieldSummary(in al.Inputs) (any, error) {
	raw, fields := in["changes"].([]any), in["fields"].([]any)
	if len(raw) > 2*snapshotDiffRows || len(fields) > snapshotFieldSummaryFields {
		return nil, al.Reject(al.Limit)
	}
	if len(fields) == 0 {
		return bad()
	}
	tallies := make([]snapshotFieldTally, 0, len(fields))
	selections := make(map[string]bool, len(fields))
	for _, v := range fields {
		f, ok := v.(string)
		if !ok || f == "" || selections[f] {
			return bad()
		}
		if len(f) > snapshotDiffKeyBytes {
			return nil, al.Reject(al.Limit)
		}
		selections[f] = true
		tallies = append(tallies, snapshotFieldTally{field: f})
	}
	var rowAdded, rowRemoved, rowUpdated int64
	var kind al.Kind
	seen := make(map[any]bool, len(raw))
	size := 2
	for i, value := range raw {
		change := value.(al.Inputs)
		id := change["id"]
		k := al.KindOf(id)
		before, beforePresent := change["before"]
		after, afterPresent := change["after"]
		if len(change) != 3 || !beforePresent || !afterPresent || k != al.String && k != al.Int || kind != "" && k != kind || before == nil && after == nil {
			return bad()
		}
		if s, ok := id.(string); ok {
			if s == "" {
				return bad()
			}
			if len(s) > snapshotDiffKeyBytes {
				return nil, al.Reject(al.Limit)
			}
		}
		kind = k
		if seen[id] {
			return bad()
		}
		seen[id] = true
		a, aOK := before.(al.Inputs)
		b, bOK := after.(al.Inputs)
		if before != nil && !aOK || after != nil && !bOK || aOK && bOK && reflect.DeepEqual(a, b) {
			return bad()
		}
		bin, e := json.Marshal(change)
		if e != nil {
			return bad()
		}
		size += len(bin)
		if i > 0 {
			size++
		}
		if size > snapshotDiffBytes {
			return nil, al.Reject(al.Limit)
		}
		switch {
		case before == nil:
			rowAdded++
		case after == nil:
			rowRemoved++
		default:
			rowUpdated++
			for j := range tallies {
				t := &tallies[j]
				v0, has0 := a[t.field]
				v1, has1 := b[t.field]
				switch {
				case !has0 && has1:
					t.added++
				case has0 && !has1:
					t.removed++
				case has0 && has1 && !reflect.DeepEqual(v0, v1):
					t.changed++
				default:
					t.unchanged++
				}
			}
		}
	}
	out := make([]any, 0, len(tallies))
	for _, t := range tallies {
		out = append(out, al.Inputs{"field": t.field, "added": t.added, "removed": t.removed, "changed": t.changed, "unchanged": t.unchanged})
	}
	return al.Inputs{"rows_added": rowAdded, "rows_removed": rowRemoved, "rows_updated": rowUpdated, "fields": out}, nil
}
