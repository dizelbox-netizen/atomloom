package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
)

type wave47Sample struct {
	tick  int64
	value string
}
type wave47Data struct {
	entities []string
	sources  map[string][]string
	groups   map[string]map[string][]wave47Sample
}

func registerDataTransformWave47(r *al.Registry) error {
	for _, a := range []struct {
		name string
		f    func(context.Context, al.Inputs) (any, error)
	}{
		{"records.group_source_pair_capture_agreement_int", wave47Agreement},
		{"records.project_source_conflict_capture_runs_int", wave47ConflictRuns},
		{"records.audit_source_value_reversals_int", wave47Reversals},
		{"records.project_source_transition_pair_overlaps_int", wave47TransitionOverlaps},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: a.f}); e != nil {
			return e
		}
	}
	return nil
}
func wave47Read(ctx context.Context, in al.Inputs) (wave47Data, error) {
	d := wave47Data{sources: map[string][]string{}, groups: map[string]map[string][]wave47Sample{}}
	if ctx.Err() != nil {
		return d, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return d, al.Reject(al.Invalid)
	}
	if e := wave12Cap(in); e != nil {
		return d, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return d, e
	}
	if len(rows) > 256 {
		return d, al.Reject(al.Limit)
	}
	for _, v := range rows {
		if ctx.Err() != nil {
			return d, al.Reject(al.Canceled)
		}
		m := v.(al.Inputs)
		if len(m) != 4 {
			return d, al.Reject(al.Invalid)
		}
		entity, e := wave12Text(m["entity"])
		if e != nil {
			return d, e
		}
		source, e := wave12Text(m["source"])
		if e != nil {
			return d, e
		}
		value, e := wave12Text(m["value"])
		if e != nil {
			return d, e
		}
		tick, ok := m["tick"].(int64)
		if !ok {
			return d, al.Reject(al.Invalid)
		}
		if d.groups[entity] == nil {
			d.groups[entity] = map[string][]wave47Sample{}
			d.entities = append(d.entities, entity)
			if len(d.entities) > 64 {
				return d, al.Reject(al.Limit)
			}
		}
		if _, ok := d.groups[entity][source]; !ok {
			d.sources[entity] = append(d.sources[entity], source)
			if len(d.sources[entity]) > 16 {
				return d, al.Reject(al.Limit)
			}
		}
		d.groups[entity][source] = append(d.groups[entity][source], wave47Sample{tick, value})
	}
	sort.Strings(d.entities)
	for _, k := range d.entities {
		sort.Strings(d.sources[k])
		for _, s := range d.sources[k] {
			a := d.groups[k][s]
			sort.Slice(a, func(i, j int) bool { return a[i].tick < a[j].tick })
			for i := 1; i < len(a); i++ {
				if a[i].tick == a[i-1].tick {
					return d, al.Reject(al.Conflict)
				}
			}
		}
	}
	return d, nil
}

type wave47Joint struct {
	tick              int64
	left, right       string
	hasLeft, hasRight bool
}

func wave47Join(a, b []wave47Sample) []wave47Joint {
	out := make([]wave47Joint, 0, len(a)+len(b))
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		if j == len(b) || i < len(a) && a[i].tick < b[j].tick {
			out = append(out, wave47Joint{tick: a[i].tick, left: a[i].value, hasLeft: true})
			i++
			continue
		}
		if i == len(a) || b[j].tick < a[i].tick {
			out = append(out, wave47Joint{tick: b[j].tick, right: b[j].value, hasRight: true})
			j++
			continue
		}
		out = append(out, wave47Joint{a[i].tick, a[i].value, b[j].value, true, true})
		i++
		j++
	}
	return out
}
func wave47Agreement(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave47Read(ctx, in)
	if e != nil {
		return nil, e
	}
	o := wave12New()
	for _, k := range d.entities {
		for i, l := range d.sources[k] {
			for _, r := range d.sources[k][i+1:] {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				var left, right, equal, unequal int64
				for _, v := range wave47Join(d.groups[k][l], d.groups[k][r]) {
					switch {
					case !v.hasLeft:
						right++
					case !v.hasRight:
						left++
					case v.left == v.right:
						equal++
					default:
						unequal++
					}
				}
				if e = o.add(al.Inputs{"entity": k, "left_source": l, "right_source": r, "left_only": left, "right_only": right, "agreed": equal, "disagreed": unequal}); e != nil {
					return nil, e
				}
			}
		}
	}
	return wave12Finish(ctx, o.rows)
}
func wave47ConflictRuns(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave47Read(ctx, in)
	if e != nil {
		return nil, e
	}
	o := wave12New()
	for _, k := range d.entities {
		for i, l := range d.sources[k] {
			for _, r := range d.sources[k][i+1:] {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				a := wave47Join(d.groups[k][l], d.groups[k][r])
				for j := 0; j < len(a); {
					if !a[j].hasLeft || !a[j].hasRight || a[j].left == a[j].right {
						j++
						continue
					}
					end := j + 1
					for end < len(a) && a[end].hasLeft && a[end].hasRight && a[end].left != a[end].right {
						end++
					}
					if e = o.add(al.Inputs{"entity": k, "left_source": l, "right_source": r, "first_tick": a[j].tick, "last_tick": a[end-1].tick, "joint_disagreement_count": int64(end - j)}); e != nil {
						return nil, e
					}
					j = end
				}
			}
		}
	}
	return wave12Finish(ctx, o.rows)
}
func wave47Reversals(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave47Read(ctx, in)
	if e != nil {
		return nil, e
	}
	o := wave12New()
	for _, k := range d.entities {
		for _, s := range d.sources[k] {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			a := d.groups[k][s]
			for i := 2; i < len(a); i++ {
				x, y, z := a[i-2], a[i-1], a[i]
				if x.value != z.value || x.value == y.value {
					continue
				}
				if e = o.add(al.Inputs{"entity": k, "source": s, "first_tick": x.tick, "middle_tick": y.tick, "last_tick": z.tick, "returned_value": x.value, "middle_value": y.value}); e != nil {
					return nil, e
				}
			}
		}
	}
	return wave12Finish(ctx, o.rows)
}
func wave47TransitionOverlaps(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave47Read(ctx, in)
	if e != nil {
		return nil, e
	}
	o := wave12New()
	for _, k := range d.entities {
		for i, l := range d.sources[k] {
			for _, r := range d.sources[k][i+1:] {
				a, b := d.groups[k][l], d.groups[k][r]
				for x := 1; x < len(a); x++ {
					if ctx.Err() != nil {
						return nil, al.Reject(al.Canceled)
					}
					if a[x-1].value == a[x].value {
						continue
					}
					for y := 1; y < len(b); y++ {
						if a[x-1].value != b[y-1].value || a[x].value != b[y].value {
							continue
						}
						start, end := max(a[x-1].tick, b[y-1].tick), min(a[x].tick, b[y].tick)
						if start >= end {
							continue
						}
						if e = o.add(al.Inputs{"entity": k, "left_source": l, "right_source": r, "before_value": a[x-1].value, "after_value": a[x].value, "left_before_tick": a[x-1].tick, "left_after_tick": a[x].tick, "right_before_tick": b[y-1].tick, "right_after_tick": b[y].tick, "overlap_start_exclusive": start, "overlap_end_inclusive": end}); e != nil {
							return nil, e
						}
					}
				}
			}
		}
	}
	return wave12Finish(ctx, o.rows)
}
