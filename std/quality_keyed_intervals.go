package std

import (
	"cmp"
	"context"
	"slices"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	keyedIntervalRowCap     = 2048
	keyedIntervalGroupCap   = 128
	keyedIntervalKeyCap     = 128
	keyedIntervalWitnessCap = 64
)

type keyedAuditInterval struct {
	start, end, ordinal int64
}

func registerKeyedIntervalAudit(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "quality.audit_keyed_intervals_int", Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records, "key_field": al.String, "key_kind": al.String, "witness_limit": al.Int},
			Output: al.Object, Effect: al.Pure},
		Apply: auditKeyedIntervalsInt,
	})
}

func auditKeyedIntervalsInt(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows := in["rows"].([]any)
	field := in["key_field"].(string)
	kind := al.Kind(in["key_kind"].(string))
	limit := in["witness_limit"].(int64)
	if field == "" || field == "start" || field == "end" || !utf8.ValidString(field) ||
		(kind != al.String && kind != al.Int && kind != al.Bool) || limit < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > keyedIntervalRowCap || len(field) > keyedIntervalKeyCap || limit > keyedIntervalWitnessCap {
		return nil, al.Reject(al.Limit)
	}
	counts := al.Inputs{}
	for _, status := range []string{"valid", "missing_key", "null_key", "key_type", "key_value", "missing_endpoint", "null_endpoint", "endpoint_type", "empty", "reversed", "overlap_hit", "internal_gap", "components"} {
		counts[status] = int64(0)
	}
	bump := func(status string) { counts[status] = counts[status].(int64) + 1 }
	witnesses := make([]any, 0, int(limit))
	var total int64
	add := func(status string, row int64, prior, group any) {
		bump(status)
		total++
		if int64(len(witnesses)) < limit {
			witnesses = append(witnesses, al.Inputs{"status": status, "row": row, "prior_row": prior, "group": group})
		}
	}
	slots := make(map[any]int)
	groups := make([][]keyedAuditInterval, 0, min(len(rows), keyedIntervalGroupCap))
	for i, value := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := value.(al.Inputs)
		key, found := row[field]
		ordinal := int64(i + 1)
		status := ""
		if !found {
			status = "missing_key"
		} else if key == nil {
			status = "null_key"
		} else {
			switch k := key.(type) {
			case string:
				if kind != al.String {
					status = "key_type"
				} else if k == "" || !utf8.ValidString(k) {
					status = "key_value"
				} else if len(k) > keyedIntervalKeyCap {
					return nil, al.Reject(al.Limit)
				}
			case int64:
				if kind != al.Int {
					status = "key_type"
				}
			case bool:
				if kind != al.Bool {
					status = "key_type"
				}
			default:
				status = "key_type"
			}
		}
		s, sf := row["start"]
		e, ef := row["end"]
		start, sOK := s.(int64)
		end, eOK := e.(int64)
		if status == "" {
			switch {
			case !sf || !ef:
				status = "missing_endpoint"
			case s == nil || e == nil:
				status = "null_endpoint"
			case !sOK || !eOK:
				status = "endpoint_type"
			case start == end:
				status = "empty"
			case start > end:
				status = "reversed"
			}
		}
		if status != "" {
			add(status, ordinal, nil, nil)
			continue
		}
		bump("valid")
		slot, exists := slots[key]
		if !exists {
			slot = len(groups)
			if slot == keyedIntervalGroupCap {
				return nil, al.Reject(al.Limit)
			}
			slots[key] = slot
			groups = append(groups, nil)
		}
		groups[slot] = append(groups[slot], keyedAuditInterval{start, end, ordinal})
	}
	for slot, span := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		slices.SortFunc(span, func(a, b keyedAuditInterval) int {
			if c := cmp.Compare(a.start, b.start); c != 0 {
				return c
			}
			if c := cmp.Compare(a.end, b.end); c != 0 {
				return c
			}
			return cmp.Compare(a.ordinal, b.ordinal)
		})
		frontier := span[0]
		bump("components")
		for _, next := range span[1:] {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			switch {
			case next.start > frontier.end:
				add("internal_gap", next.ordinal, frontier.ordinal, int64(slot+1))
				bump("components")
			case next.start < frontier.end:
				add("overlap_hit", next.ordinal, frontier.ordinal, int64(slot+1))
			}
			if next.end > frontier.end {
				frontier = next
			}
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"counts": counts, "groups": int64(len(groups)), "witness_total": total, "truncated": total > int64(len(witnesses)), "witnesses": witnesses}, nil
}
