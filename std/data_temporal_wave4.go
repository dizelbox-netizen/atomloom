package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const wave4Limit = 4096
const wave4Wire = 1 << 20

func registerDataTemporalWave4(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.build_keyed_validity_int", Version: "1.0.0", Inputs: al.Ports{"events": al.Records, "end": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: buildKeyedValidity},
		{Descriptor: al.Spec{Name: "records.match_keyed_interval_containment_int", Version: "1.0.0", Inputs: al.Ports{"children": al.Records, "parents": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: matchIntervalContainment},
		{Descriptor: al.Spec{Name: "records.align_occurrences_by_key", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: alignOccurrences},
		{Descriptor: al.Spec{Name: "records.audit_snapshot_revisions_int", Version: "1.0.0", Inputs: al.Ports{"before": al.Records, "after": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: auditSnapshotRevisions},
		{Descriptor: al.Spec{Name: "records.audit_bitemporal_cutoff_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: auditBitemporalCutoff},
		{Descriptor: al.Spec{Name: "records.trace_revision_ancestry_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "key": al.String, "head": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: traceRevisionAncestry},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave4Text(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave4Cap(v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return al.Reject(al.Invalid)
	}
	if len(b) > wave4Wire {
		return al.Reject(al.Limit)
	}
	return nil
}
func wave4Finish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if e := wave4Cap(v); e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func buildKeyedValidity(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["events"].([]any)
	end, eok := in["end"].(int64)
	if len(in) != 2 || !ok || !eok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave4Limit {
		return nil, al.Reject(al.Limit)
	}
	type ev struct {
		key         string
		at, ordinal int64
	}
	events := make([]ev, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave4Text(r["key"])
		if e != nil {
			return nil, e
		}
		at, ok := r["at"].(int64)
		if !ok || at >= end {
			return nil, al.Reject(al.Invalid)
		}
		events = append(events, ev{k, at, int64(i)})
	}
	sort.Slice(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if a.key != b.key {
			return a.key < b.key
		}
		return a.at < b.at
	})
	out := make([]any, 0, len(events))
	for i, x := range events {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		stop := end
		if i+1 < len(events) && events[i+1].key == x.key {
			stop = events[i+1].at
			if stop == x.at {
				return nil, al.Reject(al.Conflict)
			}
		}
		out = append(out, al.Inputs{"key": x.key, "event_ordinal": x.ordinal, "start": x.at, "end": stop})
	}
	return wave4Finish(ctx, out)
}
func matchIntervalContainment(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	parents, pok := in["parents"].([]any)
	children, cok := in["children"].([]any)
	if len(in) != 2 || !pok || !cok {
		return nil, al.Reject(al.Invalid)
	}
	if len(parents) > wave4Limit || len(children) > wave4Limit {
		return nil, al.Reject(al.Limit)
	}
	type interval struct {
		key                 string
		start, end, ordinal int64
	}
	parse := func(rows []any) ([]interval, error) {
		res := make([]interval, 0, len(rows))
		for i, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r, ok := raw.(al.Inputs)
			if !ok || len(r) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			k, e := wave4Text(r["key"])
			if e != nil {
				return nil, e
			}
			a, aok := r["start"].(int64)
			b, bok := r["end"].(int64)
			if !aok || !bok || a >= b {
				return nil, al.Reject(al.Invalid)
			}
			res = append(res, interval{k, a, b, int64(i)})
		}
		return res, nil
	}
	p, e := parse(parents)
	if e != nil {
		return nil, e
	}
	c, e := parse(children)
	if e != nil {
		return nil, e
	}
	groups := map[string][]interval{}
	for _, x := range p {
		groups[x.key] = append(groups[x.key], x)
	}
	for _, g := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sort.Slice(g, func(i, j int) bool { return g[i].start < g[j].start })
		for i := 1; i < len(g); i++ {
			if g[i].start < g[i-1].end {
				return nil, al.Reject(al.Conflict)
			}
		}
	}
	out := make([]any, 0, len(c))
	for _, x := range c {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g, ok := groups[x.key]
		state := "unknown_key"
		var ordinal any
		if ok {
			state = "gap"
			j := sort.Search(len(g), func(i int) bool { return g[i].end > x.start })
			if j < len(g) && g[j].start < x.end {
				state = "crossing"
				if g[j].start <= x.start && x.end <= g[j].end {
					state = "contained"
					ordinal = g[j].ordinal
				}
			}
		}
		out = append(out, al.Inputs{"child_ordinal": x.ordinal, "state": state, "parent_ordinal": ordinal})
	}
	return wave4Finish(ctx, out)
}
func alignOccurrences(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	left, lok := in["left"].([]any)
	right, rok := in["right"].([]any)
	if len(in) != 2 || !lok || !rok {
		return nil, al.Reject(al.Invalid)
	}
	if len(left) > wave4Limit || len(right) > wave4Limit {
		return nil, al.Reject(al.Limit)
	}
	parse := func(rows []any) ([]string, error) {
		out := make([]string, 0, len(rows))
		for _, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r, ok := raw.(al.Inputs)
			if !ok || len(r) != 1 {
				return nil, al.Reject(al.Invalid)
			}
			s, e := wave4Text(r["key"])
			if e != nil {
				return nil, e
			}
			out = append(out, s)
		}
		return out, nil
	}
	a, e := parse(left)
	if e != nil {
		return nil, e
	}
	b, e := parse(right)
	if e != nil {
		return nil, e
	}
	groups := map[string][]int64{}
	for i, k := range b {
		groups[k] = append(groups[k], int64(i))
	}
	used := make([]bool, len(b))
	counts := map[string]int{}
	out := make([]any, 0, len(a)+len(b))
	for i, k := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		j := counts[k]
		counts[k]++
		var match any
		if j < len(groups[k]) {
			v := groups[k][j]
			used[v] = true
			match = v
		}
		out = append(out, al.Inputs{"key": k, "left_ordinal": int64(i), "right_ordinal": match})
	}
	for i, k := range b {
		if !used[i] {
			out = append(out, al.Inputs{"key": k, "left_ordinal": nil, "right_ordinal": int64(i)})
		}
	}
	return wave4Finish(ctx, out)
}
func auditSnapshotRevisions(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	before, bok := in["before"].([]any)
	after, aok := in["after"].([]any)
	if len(in) != 2 || !bok || !aok {
		return nil, al.Reject(al.Invalid)
	}
	if len(before) > wave4Limit || len(after) > wave4Limit {
		return nil, al.Reject(al.Limit)
	}
	if e := wave4Cap([]any{before, after}); e != nil {
		return nil, e
	}
	type rev struct {
		version int64
		payload any
	}
	keys := map[string]bool{}
	parse := func(rows []any) (map[string]rev, error) {
		out := map[string]rev{}
		for _, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			r, ok := raw.(al.Inputs)
			if !ok || len(r) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			k, e := wave4Text(r["key"])
			if e != nil {
				return nil, e
			}
			v, vok := r["version"].(int64)
			p, pok := r["payload"]
			if !vok || !pok {
				return nil, al.Reject(al.Invalid)
			}
			if _, dup := out[k]; dup {
				return nil, al.Reject(al.Conflict)
			}
			out[k] = rev{v, p}
			keys[k] = true
		}
		return out, nil
	}
	a, e := parse(before)
	if e != nil {
		return nil, e
	}
	b, e := parse(after)
	if e != nil {
		return nil, e
	}
	all := make([]string, 0, len(keys))
	for k := range keys {
		all = append(all, k)
	}
	slices.Sort(all)
	out := make([]any, 0, len(all))
	for _, k := range all {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x, xok := a[k]
		y, yok := b[k]
		var xv, yv, p any
		state := "unchanged"
		if xok {
			xv = x.version
		}
		if yok {
			yv = y.version
		}
		switch {
		case !xok:
			state = "added"
		case !yok:
			state = "removed"
		default:
			changed := !reflect.DeepEqual(x.payload, y.payload)
			p = changed
			if y.version > x.version {
				state = "forward"
			} else if y.version < x.version {
				state = "regression"
			} else if changed {
				state = "same_version_conflict"
			}
		}
		out = append(out, al.Inputs{"key": k, "before_version": xv, "after_version": yv, "payload_changed": p, "state": state})
	}
	return wave4Finish(ctx, out)
}
func auditBitemporalCutoff(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave4Limit {
		return nil, al.Reject(al.Limit)
	}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		o, ook := r["observed"].(int64)
		a, aok := r["available"].(int64)
		d, dok := r["decision"].(int64)
		if !ook || !aok || !dok {
			return nil, al.Reject(al.Invalid)
		}
		state := "eligible"
		if a < o {
			state = "invalid_chronology"
		} else if o > d {
			state = "future_observation"
		} else if a > d {
			state = "not_available"
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "state": state})
	}
	return wave4Finish(ctx, out)
}
func traceRevisionAncestry(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	key, e := wave4Text(in["key"])
	if e != nil {
		return nil, e
	}
	head, hok := in["head"].(int64)
	if len(in) != 3 || !ok || !hok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave4Limit {
		return nil, al.Reject(al.Limit)
	}
	type id struct {
		key     string
		version int64
	}
	type rev struct {
		ordinal  int64
		previous any
	}
	known := map[id]rev{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave4Text(r["key"])
		if e != nil {
			return nil, e
		}
		v, vok := r["version"].(int64)
		p, pok := r["previous"]
		_, pint := p.(int64)
		if !vok || !pok || p != nil && !pint {
			return nil, al.Reject(al.Invalid)
		}
		kver := id{k, v}
		if _, dup := known[kver]; dup {
			return nil, al.Reject(al.Conflict)
		}
		known[kver] = rev{int64(i), p}
	}
	path := make([]any, 0)
	current := head
	state := "root"
	var stop any
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := known[id{key, current}]
		if !ok {
			state = "missing_predecessor"
			if len(path) == 0 {
				state = "missing_head"
			}
			stop = current
			break
		}
		path = append(path, al.Inputs{"ordinal": r.ordinal, "version": current})
		if r.previous == nil {
			break
		}
		p := r.previous.(int64)
		if p >= current {
			state = "nonincreasing"
			stop = p
			break
		}
		current = p
	}
	return wave4Finish(ctx, al.Inputs{"path": path, "state": state, "stop_version": stop})
}
