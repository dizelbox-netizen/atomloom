package std

import (
	"context"
	"encoding/json"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
)

const maxSnapshotFieldChanges = 2 * snapshotDiffRows

func registerSnapshotFieldChanges(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "records.snapshot_field_changes", Version: "1.0.0",
			Inputs: al.Ports{"changes": al.Records, "fields": al.Array}, Output: al.Records, Effect: al.Pure},
		Apply: snapshotFieldChanges,
	})
}

func snapshotFieldChanges(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, rowsOK := in["changes"].([]any)
	fields, fieldsOK := in["fields"].([]any)
	if !rowsOK || !fieldsOK || len(fields) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > maxSnapshotFieldChanges || len(fields) > snapshotFieldSummaryFields {
		return nil, al.Reject(al.Limit)
	}
	selected := make([]string, 0, len(fields))
	unique := make(map[string]bool, len(fields))
	for _, v := range fields {
		f, ok := v.(string)
		if !ok || f == "" || unique[f] {
			return nil, al.Reject(al.Invalid)
		}
		if len(f) > snapshotDiffKeyBytes {
			return nil, al.Reject(al.Limit)
		}
		unique[f] = true
		selected = append(selected, f)
	}

	type matched struct {
		id            any
		before, after al.Inputs
	}
	updates := make([]matched, 0, len(raw))
	seen := make(map[any]bool, len(raw))
	var idKind al.Kind
	sourceSize := 2
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := v.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id := row["id"]
		kind := al.KindOf(id)
		before, hasBefore := row["before"]
		after, hasAfter := row["after"]
		if !hasBefore || !hasAfter || (kind != al.String && kind != al.Int) || (idKind != "" && kind != idKind) || (before == nil && after == nil) || seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		if name, ok := id.(string); ok {
			if name == "" {
				return nil, al.Reject(al.Invalid)
			}
			if len(name) > snapshotDiffKeyBytes {
				return nil, al.Reject(al.Limit)
			}
		}
		idKind = kind
		seen[id] = true
		old, bOK := before.(al.Inputs)
		new, aOK := after.(al.Inputs)
		if (before != nil && (!bOK || old == nil)) || (after != nil && (!aOK || new == nil)) || (bOK && aOK && reflect.DeepEqual(old, new)) {
			return nil, al.Reject(al.Invalid)
		}
		encoded, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		sourceSize += len(encoded)
		if i > 0 {
			sourceSize++
		}
		if sourceSize > snapshotDiffBytes {
			return nil, al.Reject(al.Limit)
		}
		if bOK && aOK {
			updates = append(updates, matched{id, old, new})
		}
	}

	// Buffer one bounded encoded result then decode it to detach all returned
	// composites and preserve exact integers. Never emit a prefix on failure.
	wire := []byte{'['}
	count := 0
	for _, edit := range updates {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, field := range selected {
			before, bOK := edit.before[field]
			after, aOK := edit.after[field]
			kind := ""
			switch {
			case !bOK && aOK:
				kind = "added"
			case bOK && !aOK:
				kind = "removed"
			case bOK && aOK && !reflect.DeepEqual(before, after):
				kind = "changed"
			default:
				continue
			}
			if count == maxSnapshotFieldChanges {
				return nil, al.Reject(al.Limit)
			}
			encoded, e := json.Marshal(al.Inputs{"id": edit.id, "field": field, "kind": kind,
				"before_present": bOK, "before": before, "after_present": aOK, "after": after})
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			size := len(wire) + len(encoded) + 1
			if count > 0 {
				size++
			}
			if size > snapshotDiffBytes {
				return nil, al.Reject(al.Limit)
			}
			if count > 0 {
				wire = append(wire, ',')
			}
			wire = append(wire, encoded...)
			count++
		}
	}
	result, e := al.Decode(append(wire, ']'))
	if e != nil {
		return nil, al.Reject(al.CodeOf(e))
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return result, nil
}
