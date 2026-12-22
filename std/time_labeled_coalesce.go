package std

import (
	"cmp"
	"context"
	"slices"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	coalesceLabeledRows        = 1024
	coalesceLabeledGroups      = 128
	coalesceLabeledStringBytes = 64
)

type intervalCoalesceRow struct {
	id         string
	start, end int64
}

type intervalCoalesceGroup struct {
	name string
	rows []intervalCoalesceRow
}

func registerLabeledCoalescing(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "time.coalesce_labeled_intervals", Version: "1.0.0",
			Inputs: al.Ports{"rows": al.Records, "join_touching": al.Bool},
			Output: al.Records, Effect: al.Pure},
		Apply: coalesceIntervalsWithLabels,
	})
}

func coalesceIntervalsWithLabels(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw := in["rows"].([]any)
	if len(raw) > coalesceLabeledRows {
		return nil, al.Reject(al.Limit)
	}
	slots := make(map[string]int)
	ids := make(map[string]bool, len(raw))
	groups := make([]intervalCoalesceGroup, 0, min(len(raw), coalesceLabeledGroups))
	for _, r := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := r.(al.Inputs)
		group, groupOK := row["group"].(string)
		id, idOK := row["id"].(string)
		start, startOK := row["start"].(int64)
		end, endOK := row["end"].(int64)
		if len(row) != 4 || !groupOK || !idOK || !startOK || !endOK || start >= end ||
			group == "" || id == "" || !utf8.ValidString(group) || !utf8.ValidString(id) {
			return bad()
		}
		if len(group) > coalesceLabeledStringBytes || len(id) > coalesceLabeledStringBytes {
			return nil, al.Reject(al.Limit)
		}
		if ids[id] {
			return nil, al.Reject(al.Conflict)
		}
		ids[id] = true
		slot, exists := slots[group]
		if !exists {
			slot = len(groups)
			if slot == coalesceLabeledGroups {
				return nil, al.Reject(al.Limit)
			}
			slots[group] = slot
			groups = append(groups, intervalCoalesceGroup{name: group})
		}
		groups[slot].rows = append(groups[slot].rows, intervalCoalesceRow{id, start, end})
	}
	touch := in["join_touching"].(bool)
	out := make([]any, 0, len(raw))
	for _, g := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		slices.SortStableFunc(g.rows, func(a, b intervalCoalesceRow) int { return cmp.Compare(a.start, b.start) })
		start, end := g.rows[0].start, g.rows[0].end
		members := []any{g.rows[0].id}
		flush := func() {
			out = append(out, al.Inputs{"group": g.name, "start": start, "end": end, "members": members})
		}
		for _, row := range g.rows[1:] {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if row.start < end || touch && row.start == end {
				end = max(end, row.end)
				members = append(members, row.id)
			} else {
				flush()
				start, end, members = row.start, row.end, []any{row.id}
			}
		}
		flush()
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
