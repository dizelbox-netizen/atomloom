package std

import (
	"encoding/json"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	snapshotDiffRows     = 4096
	snapshotDiffBytes    = 1 << 20
	snapshotDiffKeyBytes = 256
)

func registerSnapshotDiff(r *al.Registry) error {
	return add(r, "records.snapshot_diff", al.Ports{"before": al.Records, "after": al.Records, "key": al.String}, al.Records, snapshotDiff)
}

func snapshotDiffIndex(rows []any, field string, kind *al.Kind, size *int) (map[any]al.Inputs, error) {
	idx := make(map[any]al.Inputs, len(rows))
	if len(rows) > 1 {
		*size += len(rows) - 1 // array separators; brackets are counted by the caller
	}
	for _, raw := range rows {
		row := raw.(al.Inputs)
		id := row[field]
		k := al.KindOf(id)
		if k != al.String && k != al.Int || *kind != "" && *kind != k {
			return nil, al.Reject(al.Invalid)
		}
		if k == al.String {
			switch n := len(id.(string)); {
			case n == 0:
				return nil, al.Reject(al.Invalid)
			case n > snapshotDiffKeyBytes:
				return nil, al.Reject(al.Limit)
			}
		}
		*kind = k
		if _, duplicate := idx[id]; duplicate {
			return nil, al.Reject(al.Invalid)
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			return nil, al.Reject(al.Invalid)
		}
		*size += len(encoded)
		if *size > snapshotDiffBytes {
			return nil, al.Reject(al.Limit)
		}
		idx[id] = row
	}
	return idx, nil
}

func snapshotDiff(in al.Inputs) (any, error) {
	before, after := in["before"].([]any), in["after"].([]any)
	key := in["key"].(string)
	if key == "" {
		return nil, al.Reject(al.Invalid)
	}
	if len(key) > snapshotDiffKeyBytes || len(before) > snapshotDiffRows || len(after) > snapshotDiffRows {
		return nil, al.Reject(al.Limit)
	}
	var kind al.Kind
	size := 4
	left, err := snapshotDiffIndex(before, key, &kind, &size)
	if err != nil {
		return nil, err
	}
	right, err := snapshotDiffIndex(after, key, &kind, &size)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0)
	size = 2 // output array brackets
	emit := func(id any, before, after any) error {
		change := al.Inputs{"id": id, "before": before, "after": after}
		enc, err := json.Marshal(change)
		if err != nil {
			return al.Reject(al.Invalid)
		}
		size += len(enc)
		if len(out) > 0 {
			size++
		}
		if size > snapshotDiffBytes {
			return al.Reject(al.Limit)
		}
		out = append(out, change)
		return nil
	}
	for _, value := range after {
		row := value.(al.Inputs)
		id := row[key]
		if old, exists := left[id]; !exists {
			if err = emit(id, nil, row); err != nil {
				return nil, err
			}
		} else if !reflect.DeepEqual(old, row) {
			if err = emit(id, old, row); err != nil {
				return nil, err
			}
		}
	}
	for _, value := range before {
		row := value.(al.Inputs)
		id := row[key]
		if _, exists := right[id]; !exists {
			if err = emit(id, row, nil); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}
