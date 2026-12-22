package std

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	traceSpanMaxRows  = 4096
	traceSpanMaxBytes = 1 << 20
	traceSpanIDBytes  = 128
)

func registerTraceSpanWallTime(r *al.Registry) error {
	return r.Register(al.Func{
		Descriptor: al.Spec{Name: "trace.span_wall_time_int", Version: "1.0.0", Inputs: al.Ports{"spans": al.Records}, Output: al.Records, Effect: al.Pure},
		Apply:      traceSpanWallTime,
	})
}

type spanWallKey struct{ trace, id string }
type spanWallInterval struct{ start, end int64 }
type spanWallRow struct {
	key      spanWallKey
	parentID any
	parent   int
	interval spanWallInterval
	children []spanWallInterval
	color    uint8
}

func traceSpanWallTime(ctx context.Context, in al.Inputs) (any, error) {
	reject := func(c al.Code) (any, error) { return nil, al.Reject(c) }
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}

	data := in["spans"].([]any)
	if len(data) > traceSpanMaxRows {
		return reject(al.Limit)
	}
	raw, e := json.Marshal(data)
	if e != nil {
		return reject(al.Invalid)
	}
	if len(raw) > traceSpanMaxBytes {
		return reject(al.Limit)
	}
	rows := make([]spanWallRow, 0, len(data))
	index := make(map[spanWallKey]int, len(data))
	id := func(raw any) (string, al.Code) {
		s, ok := raw.(string)
		if !ok || s == "" {
			return "", al.Invalid
		}
		if len(s) > traceSpanIDBytes {
			return "", al.Limit
		}
		return s, ""
	}
	width := func(i spanWallInterval) uint64 { return uint64(i.end) - uint64(i.start) }
	for _, v := range data {
		if ctx.Err() != nil {
			return reject(al.Canceled)
		}
		row := v.(al.Inputs)
		tr, tc := id(row["trace_id"])
		if tc != "" {
			return reject(tc)
		}
		sp, sc := id(row["span_id"])
		if sc != "" {
			return reject(sc)
		}
		parent, pok := row["parent_id"]
		start, sok := row["start"].(int64)
		end, eok := row["end"].(int64)
		if len(row) != 5 || !pok || !sok || !eok || start >= end {
			return reject(al.Invalid)
		}
		if parent != nil {
			if _, c := id(parent); c != "" {
				return reject(c)
			}
		}
		interval := spanWallInterval{start, end}
		if width(interval) > math.MaxInt64 {
			return reject(al.Invalid)
		}
		k := spanWallKey{tr, sp}
		if _, found := index[k]; found {
			return reject(al.Conflict)
		}
		index[k] = len(rows)
		rows = append(rows, spanWallRow{key: k, parentID: parent, parent: -1, interval: interval})
	}
	for i := range rows {
		if ctx.Err() != nil {
			return reject(al.Canceled)
		}
		child := &rows[i]
		if child.parentID == nil {
			continue
		}
		parent, ok := index[spanWallKey{child.key.trace, child.parentID.(string)}]
		if !ok || parent == i {
			return reject(al.Invalid)
		}
		p := &rows[parent]
		if p.interval.start > child.interval.start || p.interval.end < child.interval.end {
			return reject(al.Invalid)
		}
		child.parent = parent
		p.children = append(p.children, child.interval)
	}
	// Parent walks need an explicit cycle check: equal-interval cycles would
	// otherwise pass containment. Iterative marking bounds stack and work.
	for i := range rows {
		if ctx.Err() != nil {
			return reject(al.Canceled)
		}
		j := i
		for j >= 0 && rows[j].color == 0 {
			rows[j].color = 1
			j = rows[j].parent
		}
		if j >= 0 && rows[j].color == 1 {
			return reject(al.Invalid)
		}
		for j = i; j >= 0 && rows[j].color == 1; j = rows[j].parent {
			rows[j].color = 2
		}
	}
	slices.SortFunc(rows, func(a, b spanWallRow) int {
		if c := cmp.Compare(a.key.trace, b.key.trace); c != 0 {
			return c
		}
		return cmp.Compare(a.key.id, b.key.id)
	})
	out := make([]any, 0, len(rows))
	for _, r := range rows {
		if ctx.Err() != nil {
			return reject(al.Canceled)
		}
		slices.SortFunc(r.children, func(a, b spanWallInterval) int {
			if c := cmp.Compare(a.start, b.start); c != 0 {
				return c
			}
			return cmp.Compare(a.end, b.end)
		})
		var union uint64
		if len(r.children) > 0 {
			current := r.children[0]
			for _, child := range r.children[1:] {
				if child.start > current.end {
					union += width(current)
					current = child
				} else {
					current.end = max(current.end, child.end)
				}
			}
			union += width(current)
		}
		// All direct children lie within the parent, so disjoint component
		// widths sum to at most its already validated signed duration.
		wall := width(r.interval)
		out = append(out, al.Inputs{"trace_id": r.key.trace, "span_id": r.key.id, "parent_id": r.parentID,
			"start": r.interval.start, "end": r.interval.end, "wall_ticks": int64(wall),
			"child_union_ticks": int64(union), "uncovered_ticks": int64(wall - union)})
	}
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	raw, e = json.Marshal(out)
	if e != nil {
		return reject(al.Invalid)
	}
	if len(raw) > traceSpanMaxBytes {
		return reject(al.Limit)
	}
	if ctx.Err() != nil {
		return reject(al.Canceled)
	}
	return out, nil
}
