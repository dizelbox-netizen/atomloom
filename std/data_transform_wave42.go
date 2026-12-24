package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"sort"
)

func registerDataTransformWave42(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.compare_version_vector_pairs_int", Version: "1.0.0", Inputs: al.Ports{"pairs": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: compareVersionVectorPairs},
		{Descriptor: al.Spec{Name: "records.merge_version_vectors_int", Version: "1.0.0", Inputs: al.Ports{"vectors": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: mergeVersionVectors},
		{Descriptor: al.Spec{Name: "records.replay_vector_clock_events_int", Version: "1.0.0", Inputs: al.Ports{"events": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: replayVectorClockEvents},
		{Descriptor: al.Spec{Name: "records.select_causally_maximal_versions_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: selectCausallyMaximalVersions},
		{Descriptor: al.Spec{Name: "records.find_version_vector_delivery_gaps_int", Version: "1.0.0", Inputs: al.Ports{"frontier": al.Object, "events": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: findVersionVectorDeliveryGaps},
		{Descriptor: al.Spec{Name: "records.plan_causal_delivery_batches_int", Version: "1.0.0", Inputs: al.Ports{"frontier": al.Object, "events": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: planCausalDeliveryBatches},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

type wave42Clock map[string]int64

func wave42Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave42Read(v any) (wave42Clock, error) {
	r, ok := v.(al.Inputs)
	if !ok || len(r) > 64 {
		return nil, al.Reject(al.Invalid)
	}
	out := wave42Clock{}
	for k, v := range r {
		if _, e := wave12Text(k); e != nil {
			return nil, e
		}
		n, ok := v.(int64)
		if !ok || n <= 0 {
			return nil, al.Reject(al.Invalid)
		}
		out[k] = n
	}
	return out, nil
}
func wave42Wire(a wave42Clock) al.Inputs {
	r := al.Inputs{}
	for k, n := range a {
		r[k] = n
	}
	return r
}
func wave42Merge(a, b wave42Clock) error {
	for k, n := range b {
		if n > a[k] {
			a[k] = n
		}
	}
	if len(a) > 64 {
		return al.Reject(al.Limit)
	}
	return nil
}
func wave42Relation(a, b wave42Clock) string {
	lt, gt := false, false
	for k, n := range a {
		if n > b[k] {
			gt = true
		}
		if n < b[k] {
			lt = true
		}
	}
	for k, n := range b {
		if n > a[k] {
			lt = true
		}
	}
	switch {
	case lt && gt:
		return "concurrent"
	case lt:
		return "before"
	case gt:
		return "after"
	default:
		return "equal"
	}
}
func compareVersionVectorPairs(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave42Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["pairs"])
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := wave42Read(r["left"])
		if e != nil {
			return nil, e
		}
		b, e := wave42Read(r["right"])
		if e != nil {
			return nil, e
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "relation": wave42Relation(a, b)})
	}
	return wave12Finish(ctx, out)
}
func mergeVersionVectors(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave42Start(ctx, in, 1); e != nil {
		return nil, e
	}
	xs, ok := in["vectors"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(xs) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	merged := wave42Clock{}
	for _, x := range xs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, e := wave42Read(x)
		if e != nil {
			return nil, e
		}
		if e := wave42Merge(merged, a); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, wave42Wire(merged))
}
func replayVectorClockEvents(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave42Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["events"])
	if e != nil {
		return nil, e
	}
	if len(rows) > 1024 {
		return nil, al.Reject(al.Limit)
	}
	type msg struct {
		actor string
		clock wave42Clock
	}
	messages := map[string]msg{}
	clocks := map[string]wave42Clock{}
	type receipt struct{ actor, id string }
	received := map[receipt]bool{}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		actor, e := wave12Text(r["actor"])
		if e != nil {
			return nil, e
		}
		kind, ok := r["kind"].(string)
		id, ok2 := r["message"].(string)
		if len(r) != 3 || !ok || !ok2 {
			return nil, al.Reject(al.Invalid)
		}
		clock := clocks[actor]
		if clock == nil {
			if len(clocks) >= 64 {
				return nil, al.Reject(al.Limit)
			}
			clock = wave42Clock{}
			clocks[actor] = clock
		}
		switch kind {
		case "local":
			if id != "" {
				return nil, al.Reject(al.Invalid)
			}
		case "send":
			if _, e := wave12Text(id); e != nil {
				return nil, e
			}
			if _, ok := messages[id]; ok {
				return nil, al.Reject(al.Conflict)
			}
		case "receive":
			if _, e := wave12Text(id); e != nil {
				return nil, e
			}
			m, ok := messages[id]
			k := receipt{actor, id}
			if !ok || m.actor == actor || received[k] {
				return nil, al.Reject(al.Invalid)
			}
			received[k] = true
			if e := wave42Merge(clock, m.clock); e != nil {
				return nil, e
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		if clock[actor] == math.MaxInt64 {
			return nil, al.Reject(al.Limit)
		}
		clock[actor]++
		if kind == "send" {
			saved := wave42Clock{}
			if e := wave42Merge(saved, clock); e != nil {
				return nil, e
			}
			messages[id] = msg{actor, saved}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "actor": actor, "clock": wave42Wire(clock)})
	}
	return wave12Finish(ctx, out)
}

type wave42Version struct {
	row   al.Inputs
	key   string
	clock wave42Clock
}

func selectCausallyMaximalVersions(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave42Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	if len(rows) > 2048 {
		return nil, al.Reject(al.Limit)
	}
	vs := make([]wave42Version, 0, len(rows))
	groups := map[string][]int{}
	ids := map[string]bool{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		id, e := wave12Text(r["id"])
		if e != nil {
			return nil, e
		}
		_, ok := r["value"]
		if len(r) != 4 || !ok || ids[id] {
			return nil, al.Reject(al.Invalid)
		}
		ids[id] = true
		a, e := wave42Read(r["clock"])
		if e != nil {
			return nil, e
		}
		vs = append(vs, wave42Version{r, k, a})
		groups[k] = append(groups[k], i)
	}
	work := 0
	for _, g := range groups {
		work += len(g) * len(g)
		if work > 32768 {
			return nil, al.Reject(al.Limit)
		}
	}
	out := make([]any, 0, len(vs))
	for i, v := range vs {
		keep := true
		for _, j := range groups[v.key] {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if i != j && wave42Relation(v.clock, vs[j].clock) == "before" {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, v.row)
		}
	}
	return wave12Finish(ctx, out)
}

type wave42Delivery struct {
	actor   string
	counter int64
	clock   wave42Clock
}

func wave42DeliveryRead(ctx context.Context, in al.Inputs) (wave42Clock, []wave42Delivery, error) {
	frontier, e := wave42Read(in["frontier"])
	if e != nil {
		return nil, nil, e
	}
	rows, e := wave12Rows(in["events"])
	if e != nil {
		return nil, nil, e
	}
	if len(rows) > 256 {
		return nil, nil, al.Reject(al.Limit)
	}
	out := make([]wave42Delivery, 0, len(rows))
	type stamp struct {
		actor string
		n     int64
	}
	seen := map[stamp]bool{}
	union := wave42Clock{}
	if e := wave42Merge(union, frontier); e != nil {
		return nil, nil, e
	}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		actor, e := wave12Text(r["actor"])
		if e != nil {
			return nil, nil, e
		}
		n, ok := r["counter"].(int64)
		if len(r) != 3 || !ok || n <= 0 || seen[stamp{actor, n}] {
			return nil, nil, al.Reject(al.Invalid)
		}
		seen[stamp{actor, n}] = true
		clock, e := wave42Read(r["clock"])
		if e != nil {
			return nil, nil, e
		}
		if clock[actor] != n {
			return nil, nil, al.Reject(al.Invalid)
		}
		if e := wave42Merge(union, clock); e != nil {
			return nil, nil, e
		}
		out = append(out, wave42Delivery{actor, n, clock})
	}
	return frontier, out, nil
}
func wave42Missing(v wave42Delivery, f wave42Clock) []any {
	keys := make([]string, 0, len(v.clock))
	for k := range v.clock {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]any, 0)
	for _, k := range keys {
		n := v.clock[k]
		if k == v.actor {
			n--
		}
		if f[k] < n {
			out = append(out, al.Inputs{"actor": k, "required": n, "available": f[k]})
		}
	}
	return out
}
func findVersionVectorDeliveryGaps(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave42Start(ctx, in, 2); e != nil {
		return nil, e
	}
	f, vs, e := wave42DeliveryRead(ctx, in)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(vs))
	for i, v := range vs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		missing := wave42Missing(v, f)
		status := "waiting"
		if v.counter <= f[v.actor] {
			status = "covered_counter"
		} else if len(missing) == 0 {
			status = "ready"
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "status": status, "missing": missing})
	}
	return wave12Finish(ctx, out)
}
func planCausalDeliveryBatches(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave42Start(ctx, in, 2); e != nil {
		return nil, e
	}
	f, vs, e := wave42DeliveryRead(ctx, in)
	if e != nil {
		return nil, e
	}
	done := make([]bool, len(vs))
	covered := make([]any, 0)
	for i, v := range vs {
		if v.counter <= f[v.actor] {
			done[i] = true
			covered = append(covered, int64(i))
		}
	}
	batches := make([]any, 0)
	work := 0
	for {
		batch := make([]any, 0)
		indices := make([]int, 0)
		for i, v := range vs {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if done[i] {
				continue
			}
			work += len(v.clock)
			if work > 1048576 {
				return nil, al.Reject(al.Limit)
			}
			if len(wave42Missing(v, f)) == 0 {
				batch = append(batch, int64(i))
				indices = append(indices, i)
			}
		}
		if len(indices) == 0 {
			break
		}
		for _, i := range indices {
			v := vs[i]
			f[v.actor] = v.counter
			done[i] = true
		}
		batches = append(batches, batch)
	}
	blocked := make([]any, 0)
	for i, v := range vs {
		if !done[i] {
			blocked = append(blocked, al.Inputs{"ordinal": int64(i), "missing": wave42Missing(v, f)})
		}
	}
	return wave12Finish(ctx, al.Inputs{"batches": batches, "covered": covered, "blocked": blocked, "frontier": wave42Wire(f)})
}
