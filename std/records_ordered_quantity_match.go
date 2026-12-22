package std

import (
	"context"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const quantityMatchRows = 128
const quantityMatchTextBytes = 128

type quantityMatchRow struct {
	id, key   string
	remaining int64
}

func registerOrderedQuantityMatch(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "records.match_ordered_quantities_int", Version: "1.0.0",
			Inputs: al.Ports{"supply": al.Records, "demand": al.Records},
			Output: al.Object, Effect: al.Pure,
		},
		Apply: matchOrderedQuantities,
	})
}

func normalizeQuantityMatchRows(ctx context.Context, raw []any) ([]quantityMatchRow, error) {
	if len(raw) > quantityMatchRows {
		return nil, al.Reject(al.Limit)
	}
	rows := make([]quantityMatchRow, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, value := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := value.(al.Inputs)
		id, idOK := row["id"].(string)
		key, keyOK := row["key"].(string)
		qty, qtyOK := row["quantity"].(int64)
		if len(row) != 3 || !idOK || !keyOK || id == "" || key == "" || !utf8.ValidString(id) ||
			!utf8.ValidString(key) || !qtyOK || qty <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		if len(id) > quantityMatchTextBytes || len(key) > quantityMatchTextBytes {
			return nil, al.Reject(al.Limit)
		}
		if _, duplicate := seen[id]; duplicate {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = struct{}{}
		rows = append(rows, quantityMatchRow{id, key, qty})
	}
	return rows, nil
}

func matchOrderedQuantities(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	supply, e := normalizeQuantityMatchRows(ctx, in["supply"].([]any))
	if e != nil {
		return nil, e
	}
	demand, e := normalizeQuantityMatchRows(ctx, in["demand"].([]any))
	if e != nil {
		return nil, e
	}
	queues := make(map[string][]int, len(supply))
	for i, row := range supply {
		queues[row.key] = append(queues[row.key], i)
	}
	matches := make([]any, 0, len(supply)+len(demand))
	for i := range demand {
		d := &demand[i]
		queue := queues[d.key]
		for len(queue) > 0 && d.remaining > 0 {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			s := &supply[queue[0]]
			// The decrement is bounded by both positive individual residuals.
			// No per-key total or cumulative coordinate is formed.
			q := min(s.remaining, d.remaining)
			matches = append(matches, al.Inputs{"key": d.key, "supply_id": s.id, "demand_id": d.id, "quantity": q})
			s.remaining -= q
			d.remaining -= q
			if s.remaining == 0 {
				queue = queue[1:]
			}
		}
		queues[d.key] = queue
	}
	remaining := func(rows []quantityMatchRow) []any {
		out := make([]any, 0, len(rows))
		for _, row := range rows {
			if row.remaining > 0 {
				out = append(out, al.Inputs{"id": row.id, "key": row.key, "quantity": row.remaining})
			}
		}
		return out
	}
	result := al.Inputs{"matches": matches, "supply_remaining": remaining(supply), "demand_remaining": remaining(demand)}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return result, nil
}
