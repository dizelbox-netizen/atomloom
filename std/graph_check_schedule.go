package std

import (
	"cmp"
	"context"
	"slices"

	al "github.com/dizelbox-netizen/atomloom"
)

type scheduleCheckInterval struct{ start, end int64 }
type scheduleCheckEvent struct {
	at     int64
	slot   int
	starts bool
}

func registerGraphCheckSchedule(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "graph.check_schedule_int", Version: "1.0.0",
		Inputs: al.Ports{"nodes": al.Records, "edges": al.Records, "slots": al.Int, "intervals": al.Records},
		Output: al.Object, Effect: al.Pure}, Apply: graphCheckSchedule})
}

func graphCheckSchedule(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw := in["intervals"].([]any)
	slots := in["slots"].(int64)
	if len(raw) > listScheduleMaxNodes || len(in["nodes"].([]any)) > listScheduleMaxNodes ||
		len(in["edges"].([]any)) > listScheduleMaxEdges {
		return nil, al.Reject(al.Limit)
	}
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
	if len(raw) != len(g.nodes) {
		return nil, al.Reject(al.Invalid)
	}
	for _, n := range g.nodes {
		if n.duration <= 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	plan := make([]scheduleCheckInterval, len(g.nodes))
	events := make([]scheduleCheckEvent, 0, 2*len(raw))
	for _, value := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row := value.(al.Inputs)
		id, idOK := row["id"].(string)
		i, found := g.byID[id]
		slot, slotOK := row["slot"].(int64)
		start, startOK := row["start"].(int64)
		end, endOK := row["end"].(int64)
		if len(row) != 4 || !idOK || !found || plan[i].end != 0 || !slotOK || slot < 1 || slot > slots ||
			!startOK || !endOK || start < 0 || end <= start {
			return nil, al.Reject(al.Invalid)
		}
		plan[i] = scheduleCheckInterval{start, end} // A valid interval always has end > 0.
		events = append(events, scheduleCheckEvent{start, int(slot) - 1, true}, scheduleCheckEvent{end, int(slot) - 1, false})
	}

	var makespan, durationWrong, precedenceWrong int64
	for i, node := range g.nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		iv := plan[i]
		makespan = max(makespan, iv.end)
		if iv.end-iv.start != node.duration {
			durationWrong++
		} // Both endpoints nonnegative.
		for _, to := range node.out {
			if iv.end > plan[to].start {
				precedenceWrong++
			}
		}
	}

	slices.SortFunc(events, func(a, b scheduleCheckEvent) int {
		if order := cmp.Compare(a.at, b.at); order != 0 {
			return order
		}
		// Finish all half-open intervals before counting new starts.
		if a.starts != b.starts {
			if a.starts {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.slot, b.slot)
	})
	bySlot := make([]int64, int(slots))
	var collisions, active, peak int64
	for _, event := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if event.starts {
			collisions += bySlot[event.slot]
			bySlot[event.slot]++
			active++
			peak = max(peak, active)
		} else {
			bySlot[event.slot]--
			active--
		}
	}
	capacityExceeded := peak > slots
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return al.Inputs{"feasible": durationWrong == 0 && precedenceWrong == 0 && collisions == 0 && !capacityExceeded,
		"makespan": makespan, "peak": peak, "duration_mismatches": durationWrong, "precedence_violations": precedenceWrong,
		"slot_overlap_pairs": collisions, "capacity_exceeded": capacityExceeded}, nil
}
