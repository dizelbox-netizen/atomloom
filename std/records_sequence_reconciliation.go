package std

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	sequenceReconRows      = 2048
	sequenceReconBytes     = 1 << 20
	sequenceReconWitnesses = 64
)

func registerSequenceReconciliation(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "records.audit_sequence_reconciliation", Version: "1.0.0",
			Inputs: al.Ports{"left": al.Records, "right": al.Records, "first": al.Int, "last": al.Int, "witness_limit": al.Int},
			Output: al.Object, Effect: al.Pure},
		Apply: auditSequenceReconciliation,
	})
}

func auditSequenceReconciliation(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	first, last, limit := in["first"].(int64), in["last"].(int64), in["witness_limit"].(int64)
	left, right := in["left"].([]any), in["right"].([]any)
	if first > last || limit < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(left) > sequenceReconRows || len(right) > sequenceReconRows || limit > sequenceReconWitnesses {
		return nil, al.Reject(al.Limit)
	}

	bytes := 4 // Two independently encoded record arrays.
	all := make(map[int64]bool)
	admit := func(rows []any) (map[int64]any, error) {
		out := make(map[int64]any, len(rows))
		for i, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			row := raw.(al.Inputs)
			seq, ok := row["sequence"].(int64)
			payload, has := row["payload"]
			if len(row) != 2 || !ok || !has || seq < first || seq > last {
				return nil, al.Reject(al.Invalid)
			}
			if _, dup := out[seq]; dup {
				return nil, al.Reject(al.Conflict)
			}
			b, err := json.Marshal(row)
			if err != nil {
				return nil, al.Reject(al.Invalid)
			}
			bytes += len(b)
			if i != 0 {
				bytes++
			}
			if bytes > sequenceReconBytes {
				return nil, al.Reject(al.Limit)
			}
			out[seq] = payload
			all[seq] = true
		}
		return out, nil
	}
	l, err := admit(left)
	if err != nil {
		return nil, err
	}
	r, err := admit(right)
	if err != nil {
		return nil, err
	}
	var same, changed, onlyLeft, onlyRight int64
	witnesses := make([]any, 0, int(limit))
	for _, seq := range slices.Sorted(maps.Keys(all)) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, aOK := l[seq]
		b, bOK := r[seq]
		var status string
		switch {
		case !aOK:
			onlyRight++
			status = "right_only"
		case !bOK:
			onlyLeft++
			status = "left_only"
		case reflect.DeepEqual(a, b):
			same++
			continue
		default:
			changed++
			status = "changed"
		}
		if int64(len(witnesses)) < limit {
			witnesses = append(witnesses, al.Inputs{"sequence": seq, "status": status})
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"same": same, "changed": changed, "left_only": onlyLeft, "right_only": onlyRight,
		"truncated": int64(len(witnesses)) < changed+onlyLeft+onlyRight, "witnesses": witnesses}, nil
}
