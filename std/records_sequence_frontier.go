package std

import (
	"context"
	"encoding/json"
	"math"
	"sort"

	al "github.com/dizelbox-netizen/atomloom"
)

const frontierRangeCap = 1024
const frontierSeenCap = 4096
const frontierOutputCap = 1 << 20

type frontierRange struct{ first, last int64 }

func frontierTouches(a, b frontierRange) bool {
	return b.first <= a.last || a.last != math.MaxInt64 && b.first == a.last+1
}
func registerSequenceFrontier(r *al.Registry) error {
	return r.Register(al.Func{Descriptor: al.Spec{Name: "records.advance_sequence_frontier_int", Version: "1.0.0", Inputs: al.Ports{"state": al.Object, "seen": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: advanceSequenceFrontier})
}
func advanceSequenceFrontier(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	state, sok := in["state"].(al.Inputs)
	seen, eok := in["seen"].([]any)
	if len(in) != 2 || !sok || !eok || len(state) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	first, fok := state["first"].(int64)
	last, lok := state["last"].(int64)
	rawNext, nok := state["next"]
	rawPending, pok := state["pending"].([]any)
	if !fok || !lok || !nok || !pok || first > last {
		return nil, al.Reject(al.Invalid)
	}
	if len(rawPending) > frontierRangeCap || len(seen) > frontierSeenCap {
		return nil, al.Reject(al.Limit)
	}
	next, hasNext := rawNext.(int64)
	if rawNext != nil && !hasNext || hasNext && (next < first || next > last) || !hasNext && len(rawPending) != 0 {
		return nil, al.Reject(al.Invalid)
	}
	pending := make([]frontierRange, 0, len(rawPending)+len(seen))
	for _, raw := range rawPending {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, aok := row["first"].(int64)
		b, bok := row["last"].(int64)
		if !aok || !bok || a > b || a <= next || b > last {
			return nil, al.Reject(al.Invalid)
		}
		item := frontierRange{a, b}
		if len(pending) > 0 && frontierTouches(pending[len(pending)-1], item) {
			return nil, al.Reject(al.Invalid)
		}
		pending = append(pending, item)
	}
	// Existing pending stays sorted for replay membership. New singleton
	// observations are collected separately and do not alter the old state.
	fresh := make(map[int64]bool, len(seen))
	var already int64
	for _, raw := range seen {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v, ok := raw.(int64)
		if !ok || v < first || v > last {
			return nil, al.Reject(al.Invalid)
		}
		if !hasNext || v < next || fresh[v] {
			already++
			continue
		}
		i := sort.Search(len(pending), func(i int) bool { return pending[i].last >= v })
		if i < len(pending) && pending[i].first <= v {
			already++
			continue
		}
		fresh[v] = true
	}
	for v := range fresh {
		pending = append(pending, frontierRange{v, v})
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].first < pending[j].first })
	merged := make([]frontierRange, 0, len(pending))
	for _, item := range pending {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(merged) > 0 && frontierTouches(merged[len(merged)-1], item) {
			m := &merged[len(merged)-1]
			if item.last > m.last {
				m.last = item.last
			}
			continue
		}
		merged = append(merged, item)
	}
	var resultNext any
	if hasNext {
		resultNext = next
		if len(merged) > 0 && merged[0].first == next {
			covered := merged[0].last
			if covered == last {
				resultNext = nil
			} else {
				resultNext = covered + 1
			}
			merged = merged[1:]
		}
	}
	if len(merged) > frontierRangeCap {
		return nil, al.Reject(al.Limit)
	}
	remainder := make([]any, 0, len(merged))
	for _, item := range merged {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		remainder = append(remainder, al.Inputs{"first": item.first, "last": item.last})
	}
	out := al.Inputs{"state": al.Inputs{"first": first, "last": last, "next": resultNext, "pending": remainder}, "new_unique": int64(len(fresh)), "already_seen": already}
	wire, e := json.Marshal(out)
	if e != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(wire) > frontierOutputCap {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return out, nil
}
