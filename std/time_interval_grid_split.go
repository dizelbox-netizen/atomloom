package std

import (
	"context"

	al "github.com/dizelbox-netizen/atomloom"
)

const intervalGridInputLimit = 128
const intervalGridFragmentLimit = 2048
const intervalGridIDBytes = 128

func registerIntervalGridSplit(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{
			Name: "time.split_intervals_by_grid_int", Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records, "origin": al.Int, "width": al.Int},
			Output: al.Records, Effect: al.Pure,
		},
		Apply: splitIntervalsByGrid,
	})
}

func splitIntervalsByGrid(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	grid, err := timeBucketGridFor(in)
	if err != nil {
		return nil, err
	}
	rows := in["rows"].([]any)
	if len(rows) > intervalGridInputLimit {
		return nil, al.Reject(al.Limit)
	}
	type interval struct {
		id         string
		start, end int64
	}
	checked := make([]interval, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := raw.(al.Inputs)
		id, idOK := row["id"].(string)
		start, startOK := row["start"].(int64)
		end, endOK := row["end"].(int64)
		if len(row) != 3 || !idOK || id == "" || !startOK || !endOK || start >= end {
			return nil, al.Reject(al.Invalid)
		}
		if len(id) > intervalGridIDBytes {
			return nil, al.Reject(al.Limit)
		}
		if _, duplicate := seen[id]; duplicate {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = struct{}{}
		checked = append(checked, interval{id, start, end})
	}
	result := make([]any, 0, len(checked))
	for _, row := range checked {
		grid.bounds(row.start)
		for cursor := row.start; cursor < row.end; {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if len(result) == intervalGridFragmentLimit || !grid.start.IsInt64() || !grid.end.IsInt64() {
				return nil, al.Reject(al.Limit)
			}
			end := min(row.end, grid.end.Int64())
			// Both endpoints are inside one bucket of positive int64 width.
			result = append(result, al.Inputs{
				"id": row.id, "bucket_start": grid.start.Int64(), "start": cursor,
				"end": end, "duration": end - cursor,
			})
			cursor = end
			grid.start.Set(&grid.end)
			grid.end.Add(&grid.end, &grid.width)
		}
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return result, nil
}
