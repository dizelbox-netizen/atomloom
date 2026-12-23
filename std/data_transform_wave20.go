package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
)

func registerDataTransformWave20(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.pack_dictionary_field", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "field": al.String}, Output: al.Object, Effect: al.Pure}, Apply: packDictionaryField},
		{Descriptor: al.Spec{Name: "records.unpack_dictionary_field", Version: "1.0.0", Inputs: al.Ports{"data": al.Object}, Output: al.Records, Effect: al.Pure}, Apply: unpackDictionaryField},
		{Descriptor: al.Spec{Name: "records.align_channel_tick_grid_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "channels": al.Array, "ticks": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: alignChannelTickGrid},
		{Descriptor: al.Spec{Name: "records.group_source_freshness_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "keys": al.Array, "sources": al.Array, "cutoff": al.Int, "max_age": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: groupSourceFreshness},
		{Descriptor: al.Spec{Name: "records.keyed_observation_value_ages_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: keyedObservationValueAges},
		{Descriptor: al.Spec{Name: "records.group_temporal_value_exposures_int", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "end": al.Int, "max_age": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: groupTemporalValueExposures},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave20Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave20Copy(r al.Inputs) al.Inputs {
	out := al.Inputs{}
	for k, v := range r {
		out[k] = v
	}
	return out
}
func packDictionaryField(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave20Start(ctx, in, 2); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	field, e := wave12Text(in["field"])
	if e != nil {
		return nil, e
	}
	dictionary, codes, residual := make([]any, 0), make([]any, 0, len(rows)), make([]any, 0, len(rows))
	seen := map[string]int64{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := wave20Copy(raw.(al.Inputs))
		v, p := r[field]
		var code any
		if p {
			bs, e := json.Marshal(v)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			i, ok := seen[string(bs)]
			if !ok {
				i = int64(len(dictionary))
				seen[string(bs)] = i
				dictionary = append(dictionary, v)
			}
			code = i
			delete(r, field)
		}
		codes = append(codes, code)
		residual = append(residual, r)
	}
	return wave12Finish(ctx, al.Inputs{"field": field, "dictionary": dictionary, "codes": codes, "rows": residual})
}
func unpackDictionaryField(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave20Start(ctx, in, 1); e != nil {
		return nil, e
	}
	d, ok := in["data"].(al.Inputs)
	if !ok || len(d) != 4 {
		return nil, al.Reject(al.Invalid)
	}
	field, e := wave12Text(d["field"])
	if e != nil {
		return nil, e
	}
	rows, e := wave12Rows(d["rows"])
	if e != nil {
		return nil, e
	}
	dictionary, p := d["dictionary"].([]any)
	codes, q := d["codes"].([]any)
	if !p || !q || len(codes) != len(rows) {
		return nil, al.Reject(al.Invalid)
	}
	if len(dictionary) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	sizes := make([]int, len(dictionary))
	for i, v := range dictionary {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		bs, e := json.Marshal(v)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		if seen[string(bs)] {
			return nil, al.Reject(al.Conflict)
		}
		seen[string(bs)] = true
		sizes[i] = len(bs)
	}
	next, total := 0, 0
	out := make([]any, 0, len(rows))
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := wave20Copy(raw.(al.Inputs))
		if _, p := r[field]; p {
			return nil, al.Reject(al.Conflict)
		}
		if codes[i] != nil {
			v, ok := codes[i].(int64)
			if !ok || v < 0 || v >= int64(len(dictionary)) || v > int64(next) {
				return nil, al.Reject(al.Invalid)
			}
			if v == int64(next) {
				next++
			}
			total += sizes[v]
			if total > wave12Wire {
				return nil, al.Reject(al.Limit)
			}
			r[field] = dictionary[v]
		}
		out = append(out, r)
	}
	if next != len(dictionary) {
		return nil, al.Reject(al.Invalid)
	}
	return wave12Finish(ctx, out)
}
func wave20Names(v any, cap int) ([]string, error) {
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	out := make([]string, 0, len(a))
	seen := map[string]bool{}
	for _, raw := range a {
		s, e := wave12Text(raw)
		if e != nil {
			return nil, e
		}
		if seen[s] {
			return nil, al.Reject(al.Conflict)
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}
func alignChannelTickGrid(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave20Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	channels, e := wave20Names(in["channels"], 32)
	if e != nil {
		return nil, e
	}
	raw, ok := in["ticks"].([]any)
	if !ok || len(raw) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 4096 || len(raw)*len(channels) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	ticks := make([]int64, 0, len(raw))
	tset := map[int64]bool{}
	for _, v := range raw {
		t, ok := v.(int64)
		if !ok || len(ticks) > 0 && t <= ticks[len(ticks)-1] {
			return nil, al.Reject(al.Invalid)
		}
		ticks = append(ticks, t)
		tset[t] = true
	}
	cset := map[string]bool{}
	for _, c := range channels {
		cset[c] = true
	}
	type key struct {
		c string
		t int64
	}
	m := map[key]int64{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		c, e := wave12Text(r["channel"])
		if e != nil {
			return nil, e
		}
		t, p := r["at"].(int64)
		v, q := r["value"].(int64)
		if !p || !q || !cset[c] || !tset[t] {
			return nil, al.Reject(al.Invalid)
		}
		k := key{c, t}
		if _, ok := m[k]; ok {
			return nil, al.Reject(al.Conflict)
		}
		m[k] = v
	}
	out := make([]any, 0, len(ticks)*len(channels))
	for _, t := range ticks {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, c := range channels {
			v, p := m[key{c, t}]
			var value any
			if p {
				value = v
			}
			out = append(out, al.Inputs{"at": t, "channel": c, "present": p, "value": value})
		}
	}
	return wave12Finish(ctx, out)
}
func wave20Scalar(v any) (string, error) {
	switch v.(type) {
	case nil, bool, int64, string:
	default:
		return "", al.Reject(al.Invalid)
	}
	b, e := json.Marshal(v)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > 4096 {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}
func wave20Diff(a, b int64) *big.Int { return new(big.Int).Sub(big.NewInt(a), big.NewInt(b)) }
func groupSourceFreshness(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave20Start(ctx, in, 5); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	keys, e := wave20Names(in["keys"], 4096)
	if e != nil {
		return nil, e
	}
	sources, e := wave20Names(in["sources"], 32)
	if e != nil {
		return nil, e
	}
	if len(keys)*len(sources) > 4096 {
		return nil, al.Reject(al.Limit)
	}
	cut, p := in["cutoff"].(int64)
	age, q := in["max_age"].(int64)
	if !p || !q || age < 0 {
		return nil, al.Reject(al.Invalid)
	}
	kset, sset := map[string]bool{}, map[string]bool{}
	for _, k := range keys {
		kset[k] = true
	}
	for _, s := range sources {
		sset[s] = true
	}
	type pair struct{ k, s string }
	type triple struct {
		p pair
		t int64
	}
	type item struct {
		at      int64
		v       any
		ordinal int64
	}
	seen := map[triple]bool{}
	latest := map[pair]item{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		s, e := wave12Text(r["source"])
		if e != nil {
			return nil, e
		}
		t, p := r["at"].(int64)
		v, q := r["value"]
		if !p || !q || !kset[k] || !sset[s] {
			return nil, al.Reject(al.Invalid)
		}
		if _, e := wave20Scalar(v); e != nil {
			return nil, e
		}
		pairKey := pair{k, s}
		z := triple{pairKey, t}
		if seen[z] {
			return nil, al.Reject(al.Conflict)
		}
		seen[z] = true
		if t <= cut {
			old, ok := latest[pairKey]
			if !ok || t > old.at {
				latest[pairKey] = item{t, v, int64(i)}
			}
		}
	}
	out := make([]any, 0, len(keys)*len(sources))
	limit := big.NewInt(age)
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, s := range sources {
			x, p := latest[pair{k, s}]
			status := "absent"
			var value, ordinal, at, delta any
			if p {
				d := wave20Diff(cut, x.at)
				status = "stale"
				if d.Cmp(limit) <= 0 {
					status = "fresh"
				}
				value = x.v
				ordinal = x.ordinal
				at = x.at
				delta = d.String()
			}
			out = append(out, al.Inputs{"key": k, "source": s, "status": status, "at": at, "age": delta, "value": value, "ordinal": ordinal})
		}
	}
	return wave12Finish(ctx, out)
}

type wave20Observation struct {
	k    string
	t    int64
	v    any
	wire string
}

func wave20Observations(ctx context.Context, raw any) ([]wave20Observation, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return nil, e
	}
	out := make([]wave20Observation, 0, len(rows))
	last := map[string]int64{}
	for _, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["key"])
		if e != nil {
			return nil, e
		}
		t, p := r["at"].(int64)
		v, q := r["value"]
		if !p || !q {
			return nil, al.Reject(al.Invalid)
		}
		wire, e := wave20Scalar(v)
		if e != nil {
			return nil, e
		}
		if prev, ok := last[k]; ok && t <= prev {
			return nil, al.Reject(al.Invalid)
		}
		last[k] = t
		out = append(out, wave20Observation{k, t, v, wire})
	}
	return out, nil
}
func keyedObservationValueAges(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave20Start(ctx, in, 1); e != nil {
		return nil, e
	}
	rows, e := wave20Observations(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	type item struct {
		last, change int64
		wire         string
	}
	prev := map[string]item{}
	out := make([]any, 0, len(rows))
	for i, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		old, p := prev[r.k]
		var age any
		changed := false
		change := r.t
		if p {
			age = wave20Diff(r.t, old.last).String()
			changed = r.wire != old.wire
			if !changed {
				change = old.change
			}
		}
		prev[r.k] = item{r.t, change, r.wire}
		out = append(out, al.Inputs{"ordinal": int64(i), "previous_age": age, "value_age": wave20Diff(r.t, change).String(), "changed": changed})
	}
	return wave12Finish(ctx, out)
}
func groupTemporalValueExposures(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave20Start(ctx, in, 3); e != nil {
		return nil, e
	}
	rows, e := wave20Observations(ctx, in["rows"])
	if e != nil {
		return nil, e
	}
	end, p := in["end"].(int64)
	age, q := in["max_age"].(int64)
	if !p || !q || age < 1 {
		return nil, al.Reject(al.Invalid)
	}
	next := map[string]int64{}
	out := make([]any, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := rows[i]
		if r.t >= end {
			return nil, al.Reject(al.Invalid)
		}
		z, ok := next[r.k]
		if !ok {
			z = end
		}
		cap := new(big.Int).Add(big.NewInt(r.t), big.NewInt(age))
		if cap.Cmp(big.NewInt(z)) < 0 {
			z = cap.Int64()
		}
		out[i] = al.Inputs{"ordinal": int64(i), "key": r.k, "start": r.t, "end": z, "value": r.v}
		next[r.k] = r.t
	}
	return wave12Finish(ctx, out)
}
