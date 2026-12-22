package std

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	recordJoinMaxRows    = 4096
	recordJoinMaxBytes   = 1 << 20
	recordJoinMaxParts   = 8
	recordJoinMaxField   = 256
	recordJoinMaxKeyText = 1024
)

type recordJoinMode uint8

const (
	recordJoinInner recordJoinMode = iota
	recordJoinLeft
	recordJoinSemi
	recordJoinAnti
	recordJoinFull
)

func registerRecordsJoins(r *al.Registry) error {
	inputs := al.Ports{"left": al.Records, "right": al.Records, "left_keys": al.Array, "right_keys": al.Array}
	for _, op := range []struct {
		name string
		mode recordJoinMode
	}{
		{"records.join_inner", recordJoinInner}, {"records.join_left", recordJoinLeft},
		{"records.join_semi", recordJoinSemi}, {"records.join_anti", recordJoinAnti},
		{"records.join_full", recordJoinFull},
	} {
		if e := add(r, op.name, inputs, al.Records, func(i al.Inputs) (any, error) { return joinRecordsTyped(i, op.mode) }); e != nil {
			return e
		}
	}
	return registerOrderedQuantityMatch(r)
}

func recordJoinFields(raw []any) ([]string, error) {
	if len(raw) > recordJoinMaxParts {
		return nil, al.Reject(al.Limit)
	}
	if len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, item := range raw {
		field, ok := item.(string)
		if !ok || field == "" || seen[field] {
			return nil, al.Reject(al.Invalid)
		}
		if len(field) > recordJoinMaxField {
			return nil, al.Reject(al.Limit)
		}
		seen[field] = true
		out = append(out, field)
	}
	return out, nil
}

// Only comparable, typed scalar components reach keys. Keeping each position
// distinct avoids delimiter collisions and string/int64 coercion.
type recordJoinKey [recordJoinMaxParts]any

type recordJoinRow struct {
	key     recordJoinKey
	row     al.Inputs
	bytes   int
	matched bool
}

func recordJoinRows(raw []any, fields []string, bytes *int) ([]recordJoinRow, error) {
	out := make([]recordJoinRow, 0, len(raw))
	if len(raw) > 1 {
		*bytes += len(raw) - 1
	}
	for _, v := range raw {
		row := v.(al.Inputs)
		var key recordJoinKey
		for j, f := range fields {
			part := row[f]
			switch p := part.(type) {
			case string:
				if len(p) > recordJoinMaxKeyText {
					return nil, al.Reject(al.Limit)
				}
			case int64:
			default:
				return nil, al.Reject(al.Invalid)
			}
			key[j] = part
		}
		encoded, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		*bytes += len(encoded)
		if *bytes > recordJoinMaxBytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, recordJoinRow{key: key, row: row, bytes: len(encoded)})
	}
	return out, nil
}

func joinRecordsTyped(i al.Inputs, mode recordJoinMode) (any, error) {
	left, right := i["left"].([]any), i["right"].([]any)
	if len(left) > recordJoinMaxRows || len(right) > recordJoinMaxRows {
		return nil, al.Reject(al.Limit)
	}
	lkeys, e := recordJoinFields(i["left_keys"].([]any))
	if e != nil {
		return nil, e
	}
	rkeys, e := recordJoinFields(i["right_keys"].([]any))
	if e != nil {
		return nil, e
	}
	if len(lkeys) != len(rkeys) {
		return nil, al.Reject(al.Invalid)
	}
	inputBytes := 4 // two arrays' brackets
	lrows, e := recordJoinRows(left, lkeys, &inputBytes)
	if e != nil {
		return nil, e
	}
	rrows, e := recordJoinRows(right, rkeys, &inputBytes)
	if e != nil {
		return nil, e
	}
	index := make(map[recordJoinKey]recordJoinRow, len(rrows))
	pairs := mode == recordJoinLeft || mode == recordJoinInner || mode == recordJoinFull
	for _, r := range rrows {
		if _, ok := index[r.key]; ok {
			if pairs {
				return nil, al.Reject(al.Conflict)
			}
			continue
		}
		index[r.key] = r
	}
	out := make([]any, 0, len(lrows))
	outputBytes := 2
	appendEntry := func(entry any, size int) error {
		outputBytes += size
		if len(out) > 0 {
			outputBytes++
		}
		if outputBytes > recordJoinMaxBytes {
			return al.Reject(al.Limit)
		}
		out = append(out, entry)
		return nil
	}
	const pairOverhead = len(`{"left":,"right":}`)
	for _, l := range lrows {
		r, match := index[l.key]
		if (mode == recordJoinInner || mode == recordJoinSemi) && !match || mode == recordJoinAnti && match {
			continue
		}
		var entry any = l.row
		size := l.bytes
		if pairs {
			var value any
			rightSize := len("null")
			if match {
				value = r.row
				rightSize = r.bytes
				if mode == recordJoinFull {
					// Keep the row for repeated left keys while marking it matched.
					r.matched = true
					index[l.key] = r
				}
			}
			entry = al.Inputs{"left": l.row, "right": value}
			size += pairOverhead + rightSize
		}
		if e := appendEntry(entry, size); e != nil {
			return nil, e
		}
	}
	if mode == recordJoinFull {
		for _, r := range rrows {
			if index[r.key].matched {
				continue
			}
			if e := appendEntry(al.Inputs{"left": nil, "right": r.row}, pairOverhead+len("null")+r.bytes); e != nil {
				return nil, e
			}
		}
	}
	return out, nil
}
