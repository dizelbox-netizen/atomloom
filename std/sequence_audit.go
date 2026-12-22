package std

import (
	"cmp"
	"encoding/json"
	"reflect"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	sequenceAuditMaxRows   = 8192
	sequenceAuditMaxField  = 256
	sequenceAuditMaxOutput = 2 << 20
)

type sequenceAuditRow struct {
	seq int64
	row al.Inputs
}

func registerSequenceAudit(r *al.Registry) error {
	ports := al.Ports{"rows": al.Records, "field": al.String, "first": al.Int, "last": al.Int}
	if e := add(r, "records.sequence_dedup", ports, al.Records, sequenceAuditDedup); e != nil {
		return e
	}
	return add(r, "records.sequence_gaps", ports, al.Records, sequenceAuditGaps)
}

func sequenceAuditOrder(in al.Inputs) ([]sequenceAuditRow, error) {
	field := in["field"].(string)
	raw := in["rows"].([]any)
	first, last := in["first"].(int64), in["last"].(int64)
	if first > last || field == "" {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > sequenceAuditMaxRows || len(field) > sequenceAuditMaxField {
		return nil, al.Reject(al.Limit)
	}
	out := make([]sequenceAuditRow, 0, len(raw))
	for _, v := range raw {
		row := v.(al.Inputs)
		n, ok := row[field].(int64)
		if !ok || n < first || n > last {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, sequenceAuditRow{seq: n, row: row})
	}
	slices.SortStableFunc(out, func(a, b sequenceAuditRow) int { return cmp.Compare(a.seq, b.seq) })
	return out, nil
}

func sequenceAuditDedup(in al.Inputs) (any, error) {
	rows, e := sequenceAuditOrder(in)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(rows))
	size := 2
	for i, r := range rows {
		if i > 0 && r.seq == rows[i-1].seq {
			if !reflect.DeepEqual(r.row, rows[i-1].row) {
				return nil, al.Reject(al.Conflict)
			}
			continue
		}
		data, e := json.Marshal(r.row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		size += len(data)
		if len(out) > 0 {
			size++
		}
		if size > sequenceAuditMaxOutput {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, r.row)
	}
	return out, nil
}

func sequenceAuditGaps(in al.Inputs) (any, error) {
	rows, e := sequenceAuditOrder(in)
	if e != nil {
		return nil, e
	}
	for i := 1; i < len(rows); i++ {
		if rows[i-1].seq == rows[i].seq {
			return nil, al.Reject(al.Conflict)
		}
	}
	cursor, last := in["first"].(int64), in["last"].(int64)
	out := make([]any, 0)
	for _, r := range rows {
		if cursor < r.seq {
			// r.seq > cursor >= MinInt64, so subtracting one is defined.
			out = append(out, al.Inputs{"first": cursor, "last": r.seq - 1})
		}
		if r.seq == last {
			// last may be MaxInt64. Nothing remains after this observation.
			return out, nil
		}
		cursor = r.seq + 1
	}
	out = append(out, al.Inputs{"first": cursor, "last": last})
	return out, nil
}
