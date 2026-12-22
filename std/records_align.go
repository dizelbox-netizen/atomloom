package std

import (
	"encoding/json"
	"reflect"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerRecordAlignment(r *al.Registry) error {
	if err := add(r, "records.align_left_by", al.Ports{"rows": al.Records, "lookup": al.Records, "key": al.String, "row_field": al.String, "lookup_field": al.String}, al.Records, alignRecordsLeft); err != nil {
		return err
	}
	return add(r, "records.where_fields_differ", al.Ports{"rows": al.Records, "first": al.String, "second": al.String}, al.Records, recordsWhereFieldsDiffer)
}

// alignRecordsLeft attaches one optional match to each original row.
func alignRecordsLeft(in al.Inputs) (any, error) {
	rows, lookup := in["rows"].([]any), in["lookup"].([]any)
	key, left, right := in["key"].(string), in["row_field"].(string), in["lookup_field"].(string)
	if key == "" || left == "" || right == "" || left == right || left == "id" || right == "id" {
		return bad()
	}
	if len(key) > snapshotDiffKeyBytes || len(left) > snapshotDiffKeyBytes || len(right) > snapshotDiffKeyBytes ||
		len(rows) > snapshotDiffRows || len(lookup) > snapshotDiffRows {
		return nil, al.Reject(al.Limit)
	}
	var kind al.Kind
	size := 4
	if _, err := snapshotDiffIndex(rows, key, &kind, &size); err != nil {
		return nil, err
	}
	index, err := snapshotDiffIndex(lookup, key, &kind, &size)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(rows))
	size = 2
	for _, raw := range rows {
		row := raw.(al.Inputs)
		id := row[key]
		item := al.Inputs{"id": id, left: row, right: nil}
		if found, ok := index[id]; ok {
			item[right] = found
		}
		bytes, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		size += len(bytes)
		if len(out) > 0 {
			size++
		}
		if size > snapshotDiffBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, item)
	}
	return out, nil
}

func recordsWhereFieldsDiffer(in al.Inputs) (any, error) {
	rows := in["rows"].([]any)
	first, second := in["first"].(string), in["second"].(string)
	if first == "" || second == "" {
		return bad()
	}
	if len(rows) > snapshotDiffRows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	for _, raw := range rows {
		row := raw.(al.Inputs)
		left, ok := row[first]
		right, other := row[second]
		if !ok || !other {
			return bad()
		}
		if !reflect.DeepEqual(left, right) {
			out = append(out, row)
		}
	}
	return out, nil
}
