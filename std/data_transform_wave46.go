package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
)

const wave46TickCap int64 = 1000000000000000

type wave46Sample struct {
	tick  int64
	state string
}
type wave46Data struct {
	entities []string
	groups   map[string][]wave46Sample
}

func registerDataTransformWave46(r *al.Registry) error {
	for _, a := range []struct {
		name, port string
		kind       al.Kind
		f          func(context.Context, al.Inputs) (any, error)
	}{
		{"records.project_sampled_state_transition_brackets_int", "", al.Int, wave46Transitions},
		{"records.project_sampled_state_run_bounds_int", "", al.Int, wave46Runs},
		{"records.group_sampled_state_pair_gap_bounds_int", "", al.Int, wave46Pairs},
		{"records.audit_sampled_state_max_gap_int", "max_gap", al.Int, wave46Gaps},
		{"records.project_sampled_state_at_cutoff_int", "queries", al.Records, wave46Cutoff},
		{"records.group_sampled_state_observation_coverage_int", "windows", al.Records, wave46Coverage},
	} {
		p := al.Ports{"rows": al.Records}
		if a.port != "" {
			p[a.port] = a.kind
		}
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: p, Output: al.Records, Effect: al.Pure}, Apply: a.f}); e != nil {
			return e
		}
	}
	return nil
}
func wave46Tick(v any) (int64, error) {
	n, ok := v.(int64)
	if !ok || n < -wave46TickCap || n > wave46TickCap {
		return 0, al.Reject(al.Invalid)
	}
	return n, nil
}
func wave46Read(ctx context.Context, in al.Inputs, extra bool) (wave46Data, error) {
	d := wave46Data{groups: map[string][]wave46Sample{}}
	if ctx.Err() != nil {
		return d, al.Reject(al.Canceled)
	}
	n := 1
	if extra {
		n++
	}
	if len(in) != n {
		return d, al.Reject(al.Invalid)
	}
	if e := wave12Cap(in); e != nil {
		return d, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return d, e
	}
	if len(rows) > 512 {
		return d, al.Reject(al.Limit)
	}
	for _, v := range rows {
		if ctx.Err() != nil {
			return d, al.Reject(al.Canceled)
		}
		m := v.(al.Inputs)
		if len(m) != 3 {
			return d, al.Reject(al.Invalid)
		}
		key, e := wave12Text(m["entity"])
		if e != nil {
			return d, e
		}
		state, e := wave12Text(m["state"])
		if e != nil {
			return d, e
		}
		tick, e := wave46Tick(m["tick"])
		if e != nil {
			return d, e
		}
		if _, ok := d.groups[key]; !ok {
			d.entities = append(d.entities, key)
			if len(d.entities) > 64 {
				return d, al.Reject(al.Limit)
			}
		}
		d.groups[key] = append(d.groups[key], wave46Sample{tick, state})
	}
	sort.Strings(d.entities)
	for _, k := range d.entities {
		a := d.groups[k]
		sort.Slice(a, func(i, j int) bool { return a[i].tick < a[j].tick })
		for i := 1; i < len(a); i++ {
			if a[i].tick == a[i-1].tick {
				return d, al.Reject(al.Conflict)
			}
		}
	}
	return d, nil
}
func wave46Transitions(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave46Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	o := wave12New()
	for _, k := range d.entities {
		for i, a := range d.groups[k] {
			if i == 0 {
				continue
			}
			p := d.groups[k][i-1]
			if p.state == a.state {
				continue
			}
			if e = o.add(al.Inputs{"entity": k, "before_tick": p.tick, "after_tick": a.tick, "before_state": p.state, "after_state": a.state, "gap": a.tick - p.tick}); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, o.rows)
}
func wave46Runs(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave46Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	o := wave12New()
	for _, k := range d.entities {
		a := d.groups[k]
		for left := 0; left < len(a); {
			right := left + 1
			for right < len(a) && a[right].state == a[left].state {
				right++
			}
			var prev, next any
			if left > 0 {
				prev = a[left-1].tick
			}
			if right < len(a) {
				next = a[right].tick
			}
			if e = o.add(al.Inputs{"entity": k, "state": a[left].state, "first_tick": a[left].tick, "last_tick": a[right-1].tick, "sample_count": int64(right - left), "previous_different_tick": prev, "next_different_tick": next}); e != nil {
				return nil, e
			}
			left = right
		}
	}
	return wave12Finish(ctx, o.rows)
}

type wave46Pair struct{ before, after string }
type wave46Summary struct{ n, sum, min, max int64 }

func wave46Pairs(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave46Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	o := wave12New()
	for _, k := range d.entities {
		p := map[wave46Pair]wave46Summary{}
		a := d.groups[k]
		for i := 1; i < len(a); i++ {
			key := wave46Pair{a[i-1].state, a[i].state}
			g := a[i].tick - a[i-1].tick
			c := p[key]
			if c.n == 0 || g < c.min {
				c.min = g
			}
			if c.n == 0 || g > c.max {
				c.max = g
			}
			c.n++
			c.sum += g
			p[key] = c
		}
		keys := make([]wave46Pair, 0, len(p))
		for x := range p {
			keys = append(keys, x)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].before != keys[j].before {
				return keys[i].before < keys[j].before
			}
			return keys[i].after < keys[j].after
		})
		for _, x := range keys {
			c := p[x]
			if e = o.add(al.Inputs{"entity": k, "before_state": x.before, "after_state": x.after, "count": c.n, "gap_sum": c.sum, "min_gap": c.min, "max_gap": c.max}); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, o.rows)
}
func wave46Gaps(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave46Read(ctx, in, true)
	if e != nil {
		return nil, e
	}
	limit, ok := in["max_gap"].(int64)
	if !ok || limit < 0 || limit > 2*wave46TickCap {
		return nil, al.Reject(al.Invalid)
	}
	o := wave12New()
	for _, k := range d.entities {
		a := d.groups[k]
		for i := 1; i < len(a); i++ {
			g := a[i].tick - a[i-1].tick
			if g <= limit {
				continue
			}
			if e = o.add(al.Inputs{"entity": k, "before_tick": a[i-1].tick, "after_tick": a[i].tick, "gap": g, "excess": g - limit}); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, o.rows)
}
func wave46Cutoff(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave46Read(ctx, in, true)
	if e != nil {
		return nil, e
	}
	q, e := wave12Rows(in["queries"])
	if e != nil {
		return nil, e
	}
	if len(q) > 512 {
		return nil, al.Reject(al.Limit)
	}
	o := wave12New()
	seen := map[string]bool{}
	for _, v := range q {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := v.(al.Inputs)
		if len(m) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := wave12Text(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		k, e := wave12Text(m["entity"])
		if e != nil {
			return nil, e
		}
		t, e := wave46Tick(m["tick"])
		if e != nil {
			return nil, e
		}
		a := d.groups[k]
		j := sort.Search(len(a), func(i int) bool { return a[i].tick >= t })
		var bt, bs, at, as any
		exact := j < len(a) && a[j].tick == t
		if j < len(a) {
			at = a[j].tick
			as = a[j].state
		}
		if exact {
			bt = at
			bs = as
		} else if j > 0 {
			bt = a[j-1].tick
			bs = a[j-1].state
		}
		if e = o.add(al.Inputs{"id": id, "entity": k, "tick": t, "before_tick": bt, "before_state": bs, "after_tick": at, "after_state": as, "exact_sample": exact}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, o.rows)
}
func wave46Coverage(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave46Read(ctx, in, true)
	if e != nil {
		return nil, e
	}
	w, e := wave12Rows(in["windows"])
	if e != nil {
		return nil, e
	}
	if len(w) > 32 {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	o := wave12New()
	for _, v := range w {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := v.(al.Inputs)
		if len(m) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := wave12Text(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		start, e := wave46Tick(m["start"])
		if e != nil {
			return nil, e
		}
		end, e := wave46Tick(m["end"])
		if e != nil {
			return nil, e
		}
		if start >= end {
			return nil, al.Reject(al.Invalid)
		}
		for _, k := range d.entities {
			a := d.groups[k]
			states := map[string]bool{}
			var first, last any
			var n int64
			for _, s := range a {
				if s.tick < start || s.tick >= end {
					continue
				}
				if n == 0 {
					first = s.tick
				}
				last = s.tick
				n++
				states[s.state] = true
			}
			names := make([]string, 0, len(states))
			for s := range states {
				names = append(names, s)
			}
			sort.Strings(names)
			labels := make([]any, 0, len(names))
			for _, s := range names {
				labels = append(labels, s)
			}
			if e = o.add(al.Inputs{"window_id": id, "entity": k, "sample_count": n, "first_tick": first, "last_tick": last, "observed_states": labels}); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, o.rows)
}
