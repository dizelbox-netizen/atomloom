package std

import (
	"cmp"
	"encoding/json"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	recordOrderMaxRows        = 8192
	recordOrderMaxKeys        = 16
	recordOrderMaxNameBytes   = 256
	recordOrderMaxStringBytes = 4096
	recordOrderMaxGroups      = 4096
	recordOrderMaxOutputBytes = 2 << 20
)

type recordOrderColumn struct {
	field      string
	kind       al.Kind
	descending bool
	nulls      string
}

type recordOrderRow struct {
	row al.Inputs
	key []any
}

func registerRecordOrder(r *al.Registry) error {
	ports := al.Ports{"rows": al.Records, "order": al.Records}
	for _, op := range []struct {
		name string
		in   al.Ports
		run  handler
	}{
		{"records.order_by", ports, recordOrdering(false)},
		{"records.dense_rank_by", ports, recordOrdering(true)},
		{"records.partition_by", al.Ports{"rows": al.Records, "keys": al.Records}, recordOrderPartition},
	} {
		if e := add(r, op.name, op.in, al.Records, op.run); e != nil {
			return e
		}
	}
	return nil
}

func parseRecordOrder(cols []any, order bool) ([]recordOrderColumn, error) {
	if len(cols) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(cols) > recordOrderMaxKeys {
		return nil, al.Reject(al.Limit)
	}
	out := make([]recordOrderColumn, 0, len(cols))
	seen := map[string]bool{}
	for _, raw := range cols {
		col := raw.(al.Inputs)
		want := 2
		if order {
			want = 4
		}
		field, fieldOK := col["field"].(string)
		kind, kindOK := col["kind"].(string)
		if len(col) != want || !fieldOK || field == "" || !kindOK || seen[field] {
			return nil, al.Reject(al.Invalid)
		}
		if len(field) > recordOrderMaxNameBytes {
			return nil, al.Reject(al.Limit)
		}
		v := recordOrderColumn{field: field, kind: al.Kind(kind)}
		switch v.kind {
		case al.Int, al.String, al.Bool:
		default:
			return nil, al.Reject(al.Invalid)
		}
		if order {
			dir, _ := col["direction"].(string)
			v.nulls, _ = col["nulls"].(string)
			switch dir {
			case "asc":
			case "desc":
				v.descending = true
			default:
				return nil, al.Reject(al.Invalid)
			}
			switch v.nulls {
			case "first", "last", "error":
			default:
				return nil, al.Reject(al.Invalid)
			}
		}
		seen[field] = true
		out = append(out, v)
	}
	return out, nil
}

func buildRecordOrderRows(raw []any, cols []recordOrderColumn) ([]recordOrderRow, error) {
	if len(raw) > recordOrderMaxRows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]recordOrderRow, 0, len(raw))
	for _, item := range raw {
		r := item.(al.Inputs)
		key := make([]any, len(cols))
		for i, c := range cols {
			v, exists := r[c.field]
			if !exists || (v == nil && c.nulls == "error") || (v != nil && !al.Matches(c.kind, v)) {
				return nil, al.Reject(al.Invalid)
			}
			if s, ok := v.(string); ok && len(s) > recordOrderMaxStringBytes {
				return nil, al.Reject(al.Limit)
			}
			key[i] = v
		}
		out = append(out, recordOrderRow{row: r, key: key})
	}
	return out, nil
}

func compareRecordOrder(a, b recordOrderRow, cols []recordOrderColumn) int {
	for i, c := range cols {
		x, y := a.key[i], b.key[i]
		if x == nil || y == nil {
			if x == nil && y == nil {
				continue
			}
			if (x == nil) == (c.nulls == "first") {
				return -1
			}
			return 1
		}
		var n int
		switch c.kind {
		case al.Int:
			n = cmp.Compare(x.(int64), y.(int64))
		case al.String:
			n = cmp.Compare(x.(string), y.(string))
		case al.Bool:
			if x != y {
				if x.(bool) {
					n = 1
				} else {
					n = -1
				}
			}
		}
		if n != 0 {
			if c.descending {
				return -n
			}
			return n
		}
	}
	return 0
}

func boundRecordOrder(out []any) (any, error) {
	size := 2
	for i, row := range out {
		data, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(data)
		if i > 0 {
			size++
		}
		if size > recordOrderMaxOutputBytes {
			return nil, al.Reject(al.Limit)
		}
	}
	return out, nil
}

func recordOrdering(rank bool) handler {
	return func(in al.Inputs) (any, error) {
		spec, e := parseRecordOrder(in["order"].([]any), true)
		if e != nil {
			return nil, e
		}
		rows, e := buildRecordOrderRows(in["rows"].([]any), spec)
		if e != nil {
			return nil, e
		}
		order := func(a, b recordOrderRow) int { return compareRecordOrder(a, b, spec) }
		slices.SortStableFunc(rows, order)
		out := make([]any, 0, len(rows))
		var nextRank int64
		for i, r := range rows {
			if rank {
				if i == 0 || order(rows[i-1], r) != 0 {
					nextRank++
				}
				out = append(out, al.Inputs{"rank": nextRank, "row": r.row})
			} else {
				out = append(out, r.row)
			}
		}
		return boundRecordOrder(out)
	}
}

func recordOrderPartition(in al.Inputs) (any, error) {
	spec, e := parseRecordOrder(in["keys"].([]any), false)
	if e != nil {
		return nil, e
	}
	rows, e := buildRecordOrderRows(in["rows"].([]any), spec)
	if e != nil {
		return nil, e
	}
	type group struct {
		key     []any
		members []any
	}
	groups := make([]group, 0)
	index := make(map[string]int)
	for _, r := range rows {
		encoded, e := json.Marshal(r.key)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		key := string(encoded)
		at, exists := index[key]
		if !exists {
			if len(groups) == recordOrderMaxGroups {
				return nil, al.Reject(al.Limit)
			}
			at = len(groups)
			index[key] = at
			groups = append(groups, group{key: r.key})
		}
		groups[at].members = append(groups[at].members, r.row)
	}
	out := make([]any, 0, len(groups))
	for _, g := range groups {
		out = append(out, al.Inputs{"key": g.key, "rows": g.members})
	}
	return boundRecordOrder(out)
}
