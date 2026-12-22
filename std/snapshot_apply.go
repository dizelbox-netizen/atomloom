package std

import (
	"encoding/json"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
)

const snapshotApplyMaxRows = 4096
const snapshotApplyMaxChanges = 8192

func registerSnapshotApply(r *al.Registry) error {
	return add(r, "records.snapshot_apply", al.Ports{"base": al.Records, "changes": al.Records, "key": al.String}, al.Records, applyRecordSnapshot)
}

type snapshotApplyChange struct {
	id            any
	before, after al.Inputs
}

func applyRecordSnapshot(in al.Inputs) (any, error) {
	base, edits, key := in["base"].([]any), in["changes"].([]any), in["key"].(string)
	if len(key) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(key) > 256 || len(base) > snapshotApplyMaxRows || len(edits) > snapshotApplyMaxChanges {
		return nil, al.Reject(al.Limit)
	}
	var kind al.Kind
	acceptID := func(id any) error {
		var k al.Kind
		switch v := id.(type) {
		case int64:
			k = al.Int
		case string:
			k = al.String
			if v == "" {
				return al.Reject(al.Invalid)
			}
			if len(v) > 256 {
				return al.Reject(al.Limit)
			}
		default:
			return al.Reject(al.Invalid)
		}
		if kind != "" && kind != k {
			return al.Reject(al.Invalid)
		}
		kind = k
		return nil
	}
	baseByID := make(map[any]al.Inputs, len(base))
	for _, v := range base {
		row := v.(al.Inputs)
		id := row[key]
		if e := acceptID(id); e != nil {
			return nil, e
		}
		if _, ok := baseByID[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		baseByID[id] = row
	}
	side := func(v, id any) (al.Inputs, error) {
		if v == nil {
			return nil, nil
		}
		row, ok := v.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if e := acceptID(row[key]); e != nil {
			return nil, e
		}
		if row[key] != id {
			return nil, al.Reject(al.Invalid)
		}
		return row, nil
	}
	ordered := make([]snapshotApplyChange, 0, len(edits))
	byID := make(map[any]snapshotApplyChange, len(edits))
	for _, v := range edits {
		m := v.(al.Inputs)
		id, a := m["id"]
		from, b := m["before"]
		to, c := m["after"]
		if len(m) != 3 || !a || !b || !c {
			return nil, al.Reject(al.Invalid)
		}
		if e := acceptID(id); e != nil {
			return nil, e
		}
		if _, ok := byID[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		before, e := side(from, id)
		if e != nil {
			return nil, e
		}
		after, e := side(to, id)
		if e != nil {
			return nil, e
		}
		if reflect.DeepEqual(before, after) {
			return nil, al.Reject(al.Invalid)
		}
		change := snapshotApplyChange{id: id, before: before, after: after}
		ordered = append(ordered, change)
		byID[id] = change
	}
	// Check every precondition against the original snapshot, not a partially
	// updated one. Distinct change IDs make successful edits independent.
	count := len(base)
	for _, change := range ordered {
		old := baseByID[change.id]
		if !reflect.DeepEqual(old, change.before) {
			return nil, al.Reject(al.Conflict)
		}
		if change.before == nil {
			count++
		}
		if change.after == nil {
			count--
		}
	}
	if count > snapshotApplyMaxRows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, count)
	size := 2
	appendRow := func(row al.Inputs) error {
		if row == nil {
			return nil
		}
		b, e := json.Marshal(row)
		if e != nil {
			return al.Reject(al.Invalid)
		}
		size += len(b)
		if len(out) != 0 {
			size++
		}
		if size > al.MaxBytes {
			return al.Reject(al.Limit)
		}
		out = append(out, row)
		return nil
	}
	for _, v := range base {
		row := v.(al.Inputs)
		if change, ok := byID[row[key]]; ok {
			row = change.after
		}
		if e := appendRow(row); e != nil {
			return nil, e
		}
	}
	for _, change := range ordered {
		if change.before == nil {
			if e := appendRow(change.after); e != nil {
				return nil, e
			}
		}
	}
	return out, nil
}
