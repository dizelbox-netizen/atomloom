package std

import (
	"cmp"
	"container/heap"
	"context"
	"slices"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	maxOverlapCountRows      = 1024
	maxOverlapCountWitnesses = 64
)

type overlapEndHeap []int64

func (h overlapEndHeap) Len() int           { return len(h) }
func (h overlapEndHeap) Less(i, j int) bool { return h[i] < h[j] }
func (h overlapEndHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *overlapEndHeap) Push(x any)        { *h = append(*h, x.(int64)) }
func (h *overlapEndHeap) Pop() any {
	last := len(*h) - 1
	x := (*h)[last]
	*h = (*h)[:last]
	return x
}

func registerIntervalOverlapCount(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "time.count_interval_overlaps", Version: "1.0.0",
		Inputs: al.Ports{"rows": al.Records, "witness_limit": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: countIntervalOverlaps})
}

func countIntervalOverlaps(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw := in["rows"].([]any)
	limit := in["witness_limit"].(int64)
	if len(raw) > maxOverlapCountRows {
		return nil, al.Reject(al.Limit)
	}
	if limit < 0 || limit > maxOverlapCountWitnesses {
		return nil, al.Reject(al.Invalid)
	}
	rows := make([]labeledInterval, 0, len(raw))
	ids := make(map[string]bool, len(raw))
	for _, value := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := value.(al.Inputs)
		id, idOK := row["id"].(string)
		start, startOK := row["start"].(int64)
		end, endOK := row["end"].(int64)
		if len(row) != 3 || !idOK || id == "" || !startOK || !endOK || start >= end || ids[id] {
			return nil, al.Reject(al.Invalid)
		}
		if len(id) > 64 {
			return nil, al.Reject(al.Limit)
		}
		if !utf8.ValidString(id) {
			return nil, al.Reject(al.Invalid)
		}
		ids[id] = true
		rows = append(rows, labeledInterval{id, start, end})
	}
	slices.SortStableFunc(rows, func(a, b labeledInterval) int { return cmp.Compare(a.start, b.start) })
	witness := make([]any, 0, int(limit))
	active := make(overlapEndHeap, 0, len(rows))
	var count int64
	for i, current := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for len(active) > 0 && active[0] <= current.start {
			heap.Pop(&active)
		}
		count += int64(len(active))
		if len(active) > 0 && len(witness) < int(limit) {
			// This scan only runs while at least one known overlap can add a
			// witness. It executes at most limit times, including sparse data.
			for j := 0; j < i && len(witness) < int(limit); j++ {
				prior := rows[j]
				if prior.end > current.start {
					witness = append(witness, al.Inputs{"left_id": prior.id, "right_id": current.id,
						"start": current.start, "end": min(prior.end, current.end)})
				}
			}
		}
		heap.Push(&active, current.end)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"pair_count": count, "witnesses": witness, "truncated": count > int64(len(witness))}, nil
}
