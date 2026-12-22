package std

import (
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

type asOfRow struct {
	tick  int64
	value recordJoinRow
}

func registerRecordsAsOf(r *al.Registry) error {
	return add(r, "records.join_asof_keyed", al.Ports{
		"left": al.Records, "right": al.Records,
		"left_key": al.String, "right_key": al.String,
		"left_tick": al.String, "right_tick": al.String, "max_age": al.Int,
	}, al.Records, joinRecordsAsOf)
}

func asOfRows(in al.Inputs, side string, bytes *int) ([]asOfRow, error) {
	key := in[side+"_key"].(string)
	tick := in[side+"_tick"].(string)
	if key == "" || tick == "" {
		return nil, al.Reject(al.Invalid)
	}
	if len(key) > recordJoinMaxField || len(tick) > recordJoinMaxField {
		return nil, al.Reject(al.Limit)
	}
	rows, err := recordJoinRows(in[side].([]any), []string{key}, bytes)
	if err != nil {
		return nil, err
	}
	out := make([]asOfRow, 0, len(rows))
	for _, row := range rows {
		x, ok := row.row[tick].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, asOfRow{x, row})
	}
	return out, nil
}

func joinRecordsAsOf(i al.Inputs) (any, error) {
	rawLeft, rawRight := i["left"].([]any), i["right"].([]any)
	if len(rawLeft) > recordJoinMaxRows || len(rawRight) > recordJoinMaxRows {
		return nil, al.Reject(al.Limit)
	}
	maxAge := i["max_age"].(int64)
	if maxAge < 0 {
		return nil, al.Reject(al.Invalid)
	}
	size := 4
	left, err := asOfRows(i, "left", &size)
	if err != nil {
		return nil, err
	}
	right, err := asOfRows(i, "right", &size)
	if err != nil {
		return nil, err
	}
	index := make(map[recordJoinKey][]asOfRow)
	for _, row := range right {
		key := row.value.key
		index[key] = append(index[key], row)
	}
	for _, group := range index {
		sort.Slice(group, func(a, b int) bool { return group[a].tick < group[b].tick })
		for j := 1; j < len(group); j++ {
			if group[j-1].tick == group[j].tick {
				return nil, al.Reject(al.Conflict)
			}
		}
	}
	out := make([]any, 0, len(left))
	size = 2
	for _, row := range left {
		group := index[row.value.key]
		at := sort.Search(len(group), func(j int) bool { return group[j].tick > row.tick })
		var match any
		matchBytes := len("null")
		if at > 0 {
			candidate := group[at-1]
			// Signed order above guarantees a nonnegative mathematical age.
			// Unsigned modular subtraction preserves that difference up to 2^64-1.
			if uint64(row.tick)-uint64(candidate.tick) <= uint64(maxAge) {
				match = candidate.value.row
				matchBytes = candidate.value.bytes
			}
		}
		size += len(`{"left":,"right":}`) + row.value.bytes + matchBytes
		if len(out) > 0 {
			size++
		}
		if size > recordJoinMaxBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, al.Inputs{"left": row.value.row, "right": match})
	}
	return out, nil
}
