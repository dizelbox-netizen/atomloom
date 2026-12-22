package std

import (
	"container/heap"
	"context"
	"encoding/json"
	"math"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	listScheduleMaxNodes = 1024
	listScheduleMaxEdges = 4096
	listScheduleMaxBytes = 256 << 10
)

type listScheduleHeap[T any] struct {
	values []T
	less   func(T, T) bool
}

func (h listScheduleHeap[T]) Len() int           { return len(h.values) }
func (h listScheduleHeap[T]) Less(i, j int) bool { return h.less(h.values[i], h.values[j]) }
func (h listScheduleHeap[T]) Swap(i, j int)      { h.values[i], h.values[j] = h.values[j], h.values[i] }
func (h *listScheduleHeap[T]) Push(x any)        { h.values = append(h.values, x.(T)) }
func (h *listScheduleHeap[T]) Pop() any {
	i := len(h.values) - 1
	value := h.values[i]
	h.values = h.values[:i]
	return value
}

type listScheduleRun struct {
	node, slot int
	end        int64
}

func registerGraphListSchedule(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "graph.list_schedule_int", Version: "1.0.0",
		Inputs: al.Ports{"nodes": al.Records, "edges": al.Records, "slots": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: graphListSchedule})
}

func graphListSchedule(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in["nodes"].([]any)) > listScheduleMaxNodes || len(in["edges"].([]any)) > listScheduleMaxEdges {
		return nil, al.Reject(al.Limit)
	}
	slots := in["slots"].(int64)
	if slots < 1 || slots > listScheduleMaxNodes {
		return nil, al.Reject(al.Invalid)
	}
	g, e := parseDependencyGraph(in)
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	ready := listScheduleHeap[int]{less: func(a, b int) bool { return g.nodes[a].id < g.nodes[b].id }}
	free := listScheduleHeap[int]{less: func(a, b int) bool { return a < b }}
	running := listScheduleHeap[listScheduleRun]{less: func(a, b listScheduleRun) bool {
		if a.end != b.end {
			return a.end < b.end
		}
		return a.slot < b.slot
	}}
	need := make([]int, len(g.nodes))
	for i, n := range g.nodes {
		if n.duration <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		need[i] = n.in
		if need[i] == 0 {
			heap.Push(&ready, i)
		}
	}
	for slot := 1; slot <= min(int(slots), len(g.nodes)); slot++ {
		heap.Push(&free, slot)
	}
	rows := make([]any, 0, len(g.nodes))
	var now, peak int64
	for ready.Len() > 0 || running.Len() > 0 {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		// Retire every completion at this tick before considering any new
		// ready work, irrespective of the previous slots occupied.
		for running.Len() > 0 && running.values[0].end == now {
			done := heap.Pop(&running).(listScheduleRun)
			heap.Push(&free, done.slot)
			for _, next := range g.nodes[done.node].out {
				need[next]--
				if need[next] == 0 {
					heap.Push(&ready, next)
				}
			}
		}
		for ready.Len() > 0 && free.Len() > 0 {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			i := heap.Pop(&ready).(int)
			slot := heap.Pop(&free).(int)
			n := g.nodes[i]
			if now > math.MaxInt64-n.duration {
				return nil, al.Reject(al.Invalid)
			}
			end := now + n.duration
			rows = append(rows, al.Inputs{"id": n.id, "slot": int64(slot), "start": now, "end": end})
			heap.Push(&running, listScheduleRun{i, slot, end})
		}
		peak = max(peak, int64(running.Len()))
		if running.Len() > 0 {
			now = running.values[0].end
		} else if ready.Len() > 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	out := al.Inputs{"intervals": rows, "makespan": now, "peak": peak}
	wire, e := json.Marshal(out)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(wire) > listScheduleMaxBytes {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
