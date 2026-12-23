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

const wave10Limit = 4096
const wave10Wire = 1 << 20

func registerDataTransformWave10(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.group_frequency_table", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "group_field": al.String, "category_field": al.String}, Output: al.Records, Effect: al.Pure}, Apply: groupFrequencyTable},
		{Descriptor: al.Spec{Name: "records.group_first_last_change_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupFirstLastChange},
		{Descriptor: al.Spec{Name: "records.group_running_distinct", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupRunningDistinct},
		{Descriptor: al.Spec{Name: "records.assign_group_sessions_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "max_gap": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: assignGroupSessions},
		{Descriptor: al.Spec{Name: "records.group_interval_integral_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupIntervalIntegral},
		{Descriptor: al.Spec{Name: "records.group_value_shares_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: groupValueShares},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave10Text(v any, empty bool) (string, error) {
	s, ok := v.(string)
	if !ok || !empty && s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave10Rows(v any) ([]any, error) {
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > wave10Limit {
		return nil, al.Reject(al.Limit)
	}
	for _, r := range rows {
		if _, ok := r.(al.Inputs); !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return rows, nil
}
func wave10Finish(ctx context.Context, v any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(b) > wave10Wire {
		return nil, al.Reject(al.Limit)
	}
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	return v, nil
}
func wave10Keys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
func groupFrequencyTable(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 3 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave10Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	gf, e := wave10Text(in["group_field"], false)
	if e != nil {
		return nil, e
	}
	cf, e := wave10Text(in["category_field"], false)
	if e != nil {
		return nil, e
	}
	if gf == cf {
		return nil, al.Reject(al.Invalid)
	}
	type cat struct{ state, value string }
	groups := map[string]map[cat]int64{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		g, e := wave10Text(r[gf], false)
		if e != nil {
			return nil, e
		}
		v, ok := r[cf]
		k := cat{state: "missing"}
		if ok {
			k.state = "null"
			if v != nil {
				s, e := wave10Text(v, true)
				if e != nil {
					return nil, e
				}
				k = cat{"value", s}
			}
		}
		if groups[g] == nil {
			groups[g] = map[cat]int64{}
		}
		groups[g][k]++
	}
	out := make([]any, 0, len(rows))
	for _, g := range wave10Keys(groups) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := groups[g]
		cats := make([]cat, 0, len(m))
		for k := range m {
			cats = append(cats, k)
		}
		sort.Slice(cats, func(i, j int) bool {
			a, b := cats[i], cats[j]
			if a.state != b.state {
				return a.state < b.state
			}
			return a.value < b.value
		})
		for _, k := range cats {
			var v any
			if k.state == "value" {
				v = k.value
			}
			out = append(out, al.Inputs{"group": g, "state": k.state, "value": v, "count": m[k]})
		}
	}
	return wave10Finish(ctx, out)
}
func groupFirstLastChange(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave10Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	type event struct{ at, value, ordinal int64 }
	type group struct {
		first, last event
		count       int64
	}
	type id struct {
		key string
		at  int64
	}
	seen := map[id]bool{}
	groups := map[string]group{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave10Text(r["key"], false)
		if e != nil {
			return nil, e
		}
		t, tok := r["at"].(int64)
		v, vok := r["value"].(int64)
		if !tok || !vok {
			return nil, al.Reject(al.Invalid)
		}
		x := id{k, t}
		if seen[x] {
			return nil, al.Reject(al.Conflict)
		}
		seen[x] = true
		g := groups[k]
		event := event{t, v, int64(i)}
		if g.count == 0 || t < g.first.at {
			g.first = event
		}
		if g.count == 0 || t > g.last.at {
			g.last = event
		}
		g.count++
		groups[k] = g
	}
	out := make([]any, 0, len(groups))
	for _, k := range wave10Keys(groups) {
		g := groups[k]
		d := new(big.Int).Sub(big.NewInt(g.last.value), big.NewInt(g.first.value))
		out = append(out, al.Inputs{"key": k, "count": g.count, "first_ordinal": g.first.ordinal, "last_ordinal": g.last.ordinal, "first_value": g.first.value, "last_value": g.last.value, "delta": d.String()})
	}
	return wave10Finish(ctx, out)
}
func groupRunningDistinct(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave10Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	groups := map[string]map[string]bool{}
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave10Text(r["key"], false)
		if e != nil {
			return nil, e
		}
		v, e := wave10Text(r["item"], true)
		if e != nil {
			return nil, e
		}
		m := groups[k]
		if m == nil {
			m = map[string]bool{}
			groups[k] = m
		}
		first := !m[v]
		m[v] = true
		out = append(out, al.Inputs{"ordinal": int64(i), "count": int64(len(m)), "first_occurrence": first})
	}
	return wave10Finish(ctx, out)
}
func assignGroupSessions(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave10Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	gap, ok := in["max_gap"].(int64)
	if !ok || gap < 0 {
		return nil, al.Reject(al.Invalid)
	}
	type event struct{ at, ordinal int64 }
	groups := map[string][]event{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave10Text(r["key"], false)
		if e != nil {
			return nil, e
		}
		t, ok := r["at"].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		groups[k] = append(groups[k], event{t, int64(i)})
	}
	out := make([]any, len(rows))
	for k, g := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sort.SliceStable(g, func(i, j int) bool { return g[i].at < g[j].at })
		var session, start int64
		for i, x := range g {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if i == 0 {
				start = x.at
			} else if new(big.Int).Sub(big.NewInt(x.at), big.NewInt(g[i-1].at)).Cmp(big.NewInt(gap)) > 0 {
				session++
				start = x.at
			}
			out[x.ordinal] = al.Inputs{"ordinal": x.ordinal, "key": k, "session": session, "session_start": start}
		}
	}
	return wave10Finish(ctx, out)
}
func groupIntervalIntegral(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave10Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	type interval struct{ start, end, value int64 }
	groups := map[string][]interval{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave10Text(r["key"], false)
		if e != nil {
			return nil, e
		}
		a, aok := r["start"].(int64)
		b, bok := r["end"].(int64)
		v, vok := r["value"].(int64)
		if !aok || !bok || !vok || a >= b {
			return nil, al.Reject(al.Invalid)
		}
		groups[k] = append(groups[k], interval{a, b, v})
	}
	out := make([]any, 0, len(groups))
	for _, k := range wave10Keys(groups) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		g := groups[k]
		sort.Slice(g, func(i, j int) bool { return g[i].start < g[j].start })
		duration, integral := new(big.Int), new(big.Int)
		for i, v := range g {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if i > 0 && v.start < g[i-1].end {
				return nil, al.Reject(al.Conflict)
			}
			d := new(big.Int).Sub(big.NewInt(v.end), big.NewInt(v.start))
			duration.Add(duration, d)
			integral.Add(integral, new(big.Int).Mul(d, big.NewInt(v.value)))
		}
		out = append(out, al.Inputs{"key": k, "count": int64(len(g)), "covered_duration": duration.String(), "integral": integral.String()})
	}
	return wave10Finish(ctx, out)
}
func groupValueShares(ctx context.Context, in al.Inputs) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if len(in) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	rows, e := wave10Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	type item struct {
		key   string
		value int64
	}
	items := make([]item, len(rows))
	totals := map[string]*big.Int{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave10Text(r["key"], false)
		if e != nil {
			return nil, e
		}
		v, ok := r["value"].(int64)
		if !ok || v < 0 {
			return nil, al.Reject(al.Invalid)
		}
		items[i] = item{k, v}
		if totals[k] == nil {
			totals[k] = new(big.Int)
		}
		totals[k].Add(totals[k], big.NewInt(v))
	}
	out := make([]any, 0, len(items))
	for i, x := range items {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		total := totals[x.key]
		var share any
		if total.Sign() != 0 {
			q := new(big.Rat).SetFrac(big.NewInt(x.value), total)
			share = al.Inputs{"numerator": q.Num().String(), "denominator": q.Denom().String()}
		}
		out = append(out, al.Inputs{"ordinal": int64(i), "group_total": total.String(), "share": share})
	}
	return wave10Finish(ctx, out)
}
