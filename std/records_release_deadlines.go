package std

import (
	"context"
	"strconv"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const releaseDeadlineExpectedCap = 512
const releaseDeadlineReceiptCap = 2048
const releaseDeadlineKeyBytes = 128

func registerReleaseDeadlines(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "records.audit_release_deadlines_int", Version: "1.0.0",
			Inputs: al.Ports{"expected": al.Records, "receipts": al.Records, "cutoff": al.Int},
			Output: al.Records, Effect: al.Pure},
		Apply: auditReleaseDeadlines,
	})
}

func releaseDeadlineDelta(at, due int64) string {
	if at >= due {
		return strconv.FormatUint(uint64(at)-uint64(due), 10)
	}
	return "-" + strconv.FormatUint(uint64(due)-uint64(at), 10)
}

func auditReleaseDeadlines(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	expected, receipts, cut := in["expected"].([]any), in["receipts"].([]any), in["cutoff"].(int64)
	if len(expected) > releaseDeadlineExpectedCap || len(receipts) > releaseDeadlineReceiptCap {
		return nil, al.Reject(al.Limit)
	}
	type key struct {
		label    string
		observed int64
	}
	type schedule struct {
		key
		opens, due, first int64
		seen              bool
	}
	type receipt struct {
		key
		available int64
	}
	identity := func(r al.Inputs) (key, error) {
		label, lOK := r["key"].(string)
		observed, oOK := r["observed"].(int64)
		if !lOK || !oOK || label == "" || !utf8.ValidString(label) {
			return key{}, al.Reject(al.Invalid)
		}
		if len(label) > releaseDeadlineKeyBytes {
			return key{}, al.Reject(al.Limit)
		}
		return key{label, observed}, nil
	}
	positions := make(map[key]int, len(expected))
	rows := make([]schedule, 0, len(expected))
	for _, raw := range expected {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		opens, oOK := r["opens"].(int64)
		due, dOK := r["due"].(int64)
		if len(r) != 4 || !oOK || !dOK {
			return nil, al.Reject(al.Invalid)
		}
		id, err := identity(r)
		if err != nil {
			return nil, err
		}
		if id.observed > opens || opens > due {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok := positions[id]; ok {
			return nil, al.Reject(al.Conflict)
		}
		positions[id] = len(rows)
		rows = append(rows, schedule{key: id, opens: opens, due: due})
	}
	seen := make(map[receipt]bool, len(receipts))
	for _, raw := range receipts {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		available, ok := r["available"].(int64)
		if len(r) != 3 || !ok {
			return nil, al.Reject(al.Invalid)
		}
		id, err := identity(r)
		if err != nil {
			return nil, err
		}
		i, found := positions[id]
		if !found || available < id.observed {
			return nil, al.Reject(al.Invalid)
		}
		rec := receipt{id, available}
		if seen[rec] {
			return nil, al.Reject(al.Conflict)
		}
		seen[rec] = true
		current := &rows[i]
		if available <= cut && (!current.seen || available < current.first) {
			current.first, current.seen = available, true
		}
	}
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		status := "pending"
		var available, delta any
		switch {
		case row.seen:
			switch {
			case row.first < row.opens:
				status = "early"
			case row.first <= row.due:
				status = "on_time"
			default:
				status = "late"
			}
			available, delta = row.first, releaseDeadlineDelta(row.first, row.due)
		case cut >= row.due:
			status = "missing_as_of"
		}
		out = append(out, al.Inputs{"key": row.label, "observed": row.observed, "opens": row.opens,
			"due": row.due, "first_available": available, "offset_from_due": delta, "status": status})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
