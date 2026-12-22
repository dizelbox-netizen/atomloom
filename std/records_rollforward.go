package std

import (
	"context"
	"math/big"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	rollforwardSnapshotCap = 256
	rollforwardMovementCap = 2048
	rollforwardKeyCap      = 512
	rollforwardLabelBytes  = 128
)

func registerRollforward(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "records.audit_rollforward_int", Version: "1.0.0",
			Inputs: al.Ports{"opening": al.Records, "movements": al.Records, "closing": al.Records},
			Output: al.Records, Effect: al.Pure},
		Apply: auditRollforward,
	})
}

func rollforwardLabel(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > rollforwardLabelBytes {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}

func auditRollforward(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	opening, movements, closing := in["opening"].([]any), in["movements"].([]any), in["closing"].([]any)
	if len(opening) > rollforwardSnapshotCap || len(closing) > rollforwardSnapshotCap || len(movements) > rollforwardMovementCap {
		return nil, al.Reject(al.Limit)
	}
	type item struct {
		key              string
		opening, closing any
		movementCount    int64
		net              big.Int
	}
	order := make([]*item, 0)
	seen := map[string]*item{}
	lookup := func(key string) (*item, error) {
		if entry := seen[key]; entry != nil {
			return entry, nil
		}
		if len(order) == rollforwardKeyCap {
			return nil, al.Reject(al.Limit)
		}
		entry := &item{key: key}
		order = append(order, entry)
		seen[key] = entry
		return entry, nil
	}
	snapshot := func(rows []any, isOpening bool) error {
		for _, r := range rows {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			row := r.(al.Inputs)
			value, ok := row["balance"].(int64)
			if len(row) != 2 || !ok {
				return al.Reject(al.Invalid)
			}
			key, err := rollforwardLabel(row["key"])
			if err != nil {
				return err
			}
			entry, err := lookup(key)
			if err != nil {
				return err
			}
			port := &entry.closing
			if isOpening {
				port = &entry.opening
			}
			if *port != nil {
				return al.Reject(al.Conflict)
			}
			*port = value
		}
		return nil
	}
	if err := snapshot(opening, true); err != nil {
		return nil, err
	}
	ids := make(map[string]bool, len(movements))
	var deltaValue big.Int
	for _, r := range movements {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := r.(al.Inputs)
		delta, ok := row["delta"].(int64)
		if len(row) != 3 || !ok {
			return nil, al.Reject(al.Invalid)
		}
		id, err := rollforwardLabel(row["id"])
		if err != nil {
			return nil, err
		}
		key, err := rollforwardLabel(row["key"])
		if err != nil {
			return nil, err
		}
		if ids[id] {
			return nil, al.Reject(al.Conflict)
		}
		ids[id] = true
		entry, err := lookup(key)
		if err != nil {
			return nil, err
		}
		entry.movementCount++
		entry.net.Add(&entry.net, deltaValue.SetInt64(delta))
	}
	if err := snapshot(closing, false); err != nil {
		return nil, err
	}
	out := make([]any, 0, len(order))
	for _, entry := range order {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		status := "missing_both"
		var expected, difference any
		begin, hasBegin := entry.opening.(int64)
		end, hasEnd := entry.closing.(int64)
		if hasBegin {
			sum := new(big.Int).Add(big.NewInt(begin), &entry.net)
			expected = sum.String()
			status = "missing_closing"
			if hasEnd {
				gap := new(big.Int).Sub(big.NewInt(end), sum)
				difference = gap.String()
				status = "disagrees"
				if gap.Sign() == 0 {
					status = "agrees"
				}
			}
		} else if hasEnd {
			status = "missing_opening"
		}
		out = append(out, al.Inputs{"key": entry.key, "opening_balance": entry.opening, "closing_balance": entry.closing,
			"movement_count": entry.movementCount, "movement_total": entry.net.String(), "expected_closing": expected,
			"difference": difference, "status": status})
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
