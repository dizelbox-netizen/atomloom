package std

import (
	"context"
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	purgeWindowRows   = 2048
	purgeWindowOutput = 1 << 20
)

type purgeWindow struct {
	row        al.Inputs
	start, end int64
}

func registerPurgeWindows(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "records.purge_overlapping_windows_int", Version: "1.0.0",
		Inputs: al.Ports{"candidates": al.Records, "holdout": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: purgeOverlappingWindows})
}
func purgeWindowsDecode(ctx context.Context, raw any) ([]purgeWindow, error) {
	rows, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > purgeWindowRows {
		return nil, al.Reject(al.Limit)
	}
	out := make([]purgeWindow, 0, len(rows))
	for _, item := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := item.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		start, a := row["start"].(int64)
		end, b := row["end"].(int64)
		if !a || !b || start >= end {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, purgeWindow{row, start, end})
	}
	return out, nil
}
func purgeOverlappingWindows(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	candidates, e := purgeWindowsDecode(ctx, in["candidates"])
	if e != nil {
		return nil, e
	}
	holdout, e := purgeWindowsDecode(ctx, in["holdout"])
	if e != nil {
		return nil, e
	}
	kept, excluded := make([]any, 0), make([]any, 0)
	// Exact serialized object overhead, with two empty arrays.
	size := len(`{"excluded":[],"kept":[]}`)
	for i, c := range candidates {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var count int64
		first := int64(-1)
		for j, h := range holdout {
			if j%64 == 0 && ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if c.start < h.end && h.start < c.end {
				if first < 0 {
					first = int64(j)
				}
				count++
			}
		}
		var row any = c.row
		list := &kept
		if count > 0 {
			row = al.Inputs{"row": c.row, "candidate_ordinal": int64(i), "first_holdout_ordinal": first, "overlap_count": count}
			list = &excluded
		}
		wire, e := json.Marshal(row)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		if len(*list) > 0 {
			size++
		}
		if len(wire) > purgeWindowOutput-size {
			return nil, al.Reject(al.Limit)
		}
		size += len(wire)
		*list = append(*list, row)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"kept": kept, "excluded": excluded}, nil
}
