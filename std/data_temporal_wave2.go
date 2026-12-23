package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const wave2Limit = 4096
const wave2Bytes = 1 << 20

func registerDataTemporalWave2(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.audit_event_watermarks_int", Version: "1.0.0", Inputs: al.Ports{"ticks": al.Array, "allowed_lateness": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: auditEventWatermarks},
		{Descriptor: al.Spec{Name: "records.match_lifecycle_ids_int", Version: "1.0.0", Inputs: al.Ports{"starts": al.Records, "ends": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: matchLifecycleIDs},
		{Descriptor: al.Spec{Name: "time.source_coverage_histogram_int", Version: "1.0.0", Inputs: al.Ports{"period": al.Object, "intervals": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: sourceCoverageHistogram},
		{Descriptor: al.Spec{Name: "records.audit_group_cardinality", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "rules": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: auditGroupCardinality},
		{Descriptor: al.Spec{Name: "records.reconcile_group_totals_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: reconcileGroupTotals},
		{Descriptor: al.Spec{Name: "records.audit_state_chain_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: auditStateChain},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave2String(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave2Result(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Failed)
	}
	if len(b) > wave2Bytes {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func wave2Keys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
func auditEventWatermarks(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	raw, ok := in["ticks"].([]any)
	allowed, aok := in["allowed_lateness"].(int64)
	if len(in) != 2 || !ok || !aok || allowed < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > wave2Limit {
		return nil, al.Reject(al.Limit)
	}
	ticks := make([]int64, len(raw))
	for i, v := range raw {
		n, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		ticks[i] = n
	}
	var high int64
	out := make([]any, 0, len(ticks))
	for i, t := range ticks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		var prior any
		lag := new(big.Int)
		state := "first"
		if i > 0 {
			prior = high
			state = "on_time"
			if t < high {
				lag.Sub(big.NewInt(high), big.NewInt(t))
				if lag.Cmp(big.NewInt(allowed)) > 0 {
					state = "late"
				}
			}
		}
		if i == 0 || t > high {
			high = t
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "prior_highwater": prior, "lag": lag.String(), "state": state, "highwater": high})
	}
	return wave2Result(ctx, out)
}
func matchLifecycleIDs(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	a, aok := in["starts"].([]any)
	b, bok := in["ends"].([]any)
	if len(in) != 2 || !aok || !bok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > wave2Limit || len(b) > wave2Limit {
		return nil, al.Reject(al.Limit)
	}
	type event struct{ at, ordinal int64 }
	keys := map[string]bool{}
	parse := func(rows []any) (map[string]event, error) {
		m := map[string]event{}
		for i, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			row, ok := raw.(al.Inputs)
			if !ok || len(row) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			id, e := wave2String(row["id"])
			if e != nil {
				return nil, e
			}
			at, ok := row["at"].(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if _, dup := m[id]; dup {
				return nil, al.Reject(al.Conflict)
			}
			m[id] = event{at, int64(i)}
			keys[id] = true
		}
		return m, nil
	}
	starts, e := parse(a)
	if e != nil {
		return nil, e
	}
	ends, e := parse(b)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(keys))
	for _, k := range wave2Keys(keys) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, sok := starts[k]
		t, tok := ends[k]
		var so, eo, duration any
		state := "matched"
		if sok {
			so = s.ordinal
		}
		if tok {
			eo = t.ordinal
		}
		switch {
		case !sok:
			state = "end_only"
		case !tok:
			state = "start_only"
		case t.at < s.at:
			state = "reversed"
		default:
			duration = new(big.Int).Sub(big.NewInt(t.at), big.NewInt(s.at)).String()
		}
		out = append(out, al.Inputs{"id": k, "state": state, "start_ordinal": so, "end_ordinal": eo, "duration": duration})
	}
	return wave2Result(ctx, out)
}
func sourceCoverageHistogram(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	p, pok := in["period"].(al.Inputs)
	rows, ok := in["intervals"].([]any)
	if len(in) != 2 || !pok || !ok || len(p) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	low, lok := p["start"].(int64)
	high, hok := p["end"].(int64)
	if !lok || !hok || low >= high {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave2Limit {
		return nil, al.Reject(al.Limit)
	}
	type change struct {
		source string
		delta  int
	}
	changes := map[int64][]change{low: {}, high: {}}
	labels := map[string]bool{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		s, e := wave2String(row["source"])
		if e != nil {
			return nil, e
		}
		labels[s] = true
		if len(labels) > 16 {
			return nil, al.Reject(al.Limit)
		}
		a, aok := row["start"].(int64)
		b, bok := row["end"].(int64)
		if !aok || !bok || a >= b {
			return nil, al.Reject(al.Invalid)
		}
		a = max(a, low)
		b = min(b, high)
		if a < b {
			changes[a] = append(changes[a], change{s, 1})
			changes[b] = append(changes[b], change{s, -1})
		}
	}
	all := wave2Keys(labels)
	points := make([]int64, 0, len(changes))
	for x := range changes {
		points = append(points, x)
	}
	slices.Sort(points)
	counts := map[string]int{}
	type entry struct {
		sources  []any
		duration *big.Int
	}
	totals := map[uint16]entry{}
	for i := 0; i < len(points)-1; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, c := range changes[points[i]] {
			counts[c.source] += c.delta
		}
		var mask uint16
		sources := make([]any, 0, len(all))
		for j, s := range all {
			if counts[s] > 0 {
				mask |= 1 << uint(j)
				sources = append(sources, s)
			}
		}
		e, ok := totals[mask]
		if !ok {
			e = entry{sources, new(big.Int)}
		}
		e.duration.Add(e.duration, new(big.Int).Sub(big.NewInt(points[i+1]), big.NewInt(points[i])))
		totals[mask] = e
	}
	masks := make([]uint16, 0, len(totals))
	for m := range totals {
		masks = append(masks, m)
	}
	slices.Sort(masks)
	out := make([]any, 0, len(masks))
	size := 2
	for _, m := range masks {
		e := totals[m]
		row := al.Inputs{"sources": e.sources, "duration": e.duration.String()}
		wire, err := json.Marshal(row)
		if err != nil {
			return nil, al.Reject(al.Failed)
		}
		size += len(wire) + 1
		if size-1 > wave2Bytes {
			return nil, al.Reject(al.Limit)
		}
		out = append(out, row)
	}
	return wave2Result(ctx, out)
}
func auditGroupCardinality(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	rules, rok := in["rules"].([]any)
	if len(in) != 2 || !ok || !rok || len(rules) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave2Limit || len(rules) > wave2Limit {
		return nil, al.Reject(al.Limit)
	}
	type rule struct{ min, max int64 }
	rs := map[string]rule{}
	keys := map[string]bool{}
	counts := map[string]int64{}
	for _, raw := range rules {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave2String(r["key"])
		if e != nil {
			return nil, e
		}
		lo, lok := r["min"].(int64)
		hi, hok := r["max"].(int64)
		if !lok || !hok || lo < 0 || hi < lo {
			return nil, al.Reject(al.Invalid)
		}
		if _, dup := rs[k]; dup {
			return nil, al.Reject(al.Conflict)
		}
		rs[k] = rule{lo, hi}
		keys[k] = true
	}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := raw.(al.Inputs)
		if !ok || len(r) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave2String(r["key"])
		if e != nil {
			return nil, e
		}
		counts[k]++
		keys[k] = true
	}
	out := make([]any, 0, len(keys))
	for _, k := range wave2Keys(keys) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := counts[k]
		r, ok := rs[k]
		var lo, hi any
		state := "unknown_group"
		if ok {
			lo, hi = r.min, r.max
			state = "within"
			if n < r.min {
				state = "below"
			} else if n > r.max {
				state = "above"
			}
		}
		out = append(out, al.Inputs{"key": k, "count": n, "min": lo, "max": hi, "state": state})
	}
	return wave2Result(ctx, out)
}
func reconcileGroupTotals(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	left, lok := in["left"].([]any)
	right, rok := in["right"].([]any)
	if len(in) != 2 || !lok || !rok {
		return nil, al.Reject(al.Invalid)
	}
	if len(left) > wave2Limit || len(right) > wave2Limit {
		return nil, al.Reject(al.Limit)
	}
	type total struct {
		sum   *big.Int
		count int64
	}
	keys := map[string]bool{}
	parse := func(rows []any) (map[string]total, error) {
		m := map[string]total{}
		for _, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			row, ok := raw.(al.Inputs)
			if !ok || len(row) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			k, e := wave2String(row["key"])
			if e != nil {
				return nil, e
			}
			v, ok := row["value"].(int64)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			t := m[k]
			if t.sum == nil {
				t.sum = new(big.Int)
			}
			t.sum.Add(t.sum, big.NewInt(v))
			t.count++
			m[k] = t
			keys[k] = true
		}
		return m, nil
	}
	a, e := parse(left)
	if e != nil {
		return nil, e
	}
	b, e := parse(right)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0, len(keys))
	for _, k := range wave2Keys(keys) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l, lok := a[k]
		r, rok := b[k]
		var ls, rs, delta any
		state := "equal"
		if lok {
			ls = l.sum.String()
		}
		if rok {
			rs = r.sum.String()
		}
		switch {
		case !lok:
			state = "right_only"
		case !rok:
			state = "left_only"
		default:
			d := new(big.Int).Sub(r.sum, l.sum)
			delta = d.String()
			if d.Sign() != 0 {
				state = "different"
			}
		}
		out = append(out, al.Inputs{"key": k, "left_count": l.count, "right_count": r.count, "left_total": ls, "right_total": rs, "delta": delta, "state": state})
	}
	return wave2Result(ctx, out)
}
func auditStateChain(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rows, ok := in["rows"].([]any)
	if len(in) != 1 || !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave2Limit {
		return nil, al.Reject(al.Limit)
	}
	type event struct {
		key, before, after string
		at, ordinal        int64
	}
	groups := map[string][]event{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok || len(row) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave2String(row["key"])
		if e != nil {
			return nil, e
		}
		a, e := wave2String(row["before"])
		if e != nil {
			return nil, e
		}
		b, e := wave2String(row["after"])
		if e != nil {
			return nil, e
		}
		t, ok := row["at"].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		groups[k] = append(groups[k], event{k, a, b, t, int64(i)})
	}
	out := make([]any, len(rows))
	for _, events := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sort.Slice(events, func(i, j int) bool { return events[i].at < events[j].at })
		for i, e := range events {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			var predecessor any
			state := "first"
			if i > 0 {
				p := events[i-1]
				if p.at == e.at {
					return nil, al.Reject(al.Conflict)
				}
				predecessor = p.ordinal
				state = "continuous"
				if p.after != e.before {
					state = "discontinuous"
				}
			}
			out[e.ordinal] = al.Inputs{"ordinal": e.ordinal, "predecessor_ordinal": predecessor, "state": state}
		}
	}
	return wave2Result(ctx, out)
}
