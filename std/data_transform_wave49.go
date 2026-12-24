package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
	"strings"
	"unicode/utf8"
)

type wave49Row struct {
	id, partition, label string
	features             []string
}
type wave49Data struct {
	features, partitions []string
	rows                 []wave49Row
}

func registerDataTransformWave49(r *al.Registry) error {
	for _, a := range []struct {
		name, port string
		kind       al.Kind
		apply      func(context.Context, al.Inputs) (any, error)
	}{
		{"records.audit_cross_partition_signature_overlap", "", al.Int, wave49Exact},
		{"records.audit_cross_partition_hamming_signatures_int", "max_distance", al.Int, wave49Near},
		{"records.audit_partition_feature_support_gaps", "reference_partition", al.String, wave49Support},
		{"records.project_partition_nearest_label_evidence_int", "reference_partition", al.String, wave49Nearest},
	} {
		p := al.Ports{"rows": al.Records, "partitions": al.Array, "feature_names": al.Array}
		if a.port != "" {
			p[a.port] = a.kind
		}
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: p, Output: al.Records, Effect: al.Pure}, Apply: a.apply}); e != nil {
			return e
		}
	}
	return nil
}
func wave49Category(v any) (string, error) {
	s, ok := v.(string)
	if !ok || !utf8.ValidString(s) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 256 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func wave49Read(ctx context.Context, in al.Inputs, extra bool) (wave49Data, error) {
	var d wave49Data
	if ctx.Err() != nil {
		return d, al.Reject(al.Canceled)
	}
	n := 3
	if extra {
		n++
	}
	if len(in) != n {
		return d, al.Reject(al.Invalid)
	}
	if e := wave12Cap(in); e != nil {
		return d, e
	}
	var e error
	d.features, e = wave12Names(in["feature_names"], 32, false)
	if e != nil {
		return d, e
	}
	d.partitions, e = wave12Names(in["partitions"], 16, false)
	if e != nil {
		return d, e
	}
	if len(d.partitions) < 2 {
		return d, al.Reject(al.Invalid)
	}
	known := map[string]bool{}
	for _, s := range d.partitions {
		known[s] = true
	}
	raw, e := wave12Rows(in["rows"])
	if e != nil {
		return d, e
	}
	if len(raw) > 256 {
		return d, al.Reject(al.Limit)
	}
	seen := map[string]bool{}
	for _, v := range raw {
		if ctx.Err() != nil {
			return d, al.Reject(al.Canceled)
		}
		m := v.(al.Inputs)
		if len(m) != 4 {
			return d, al.Reject(al.Invalid)
		}
		id, e := wave12Text(m["id"])
		if e != nil {
			return d, e
		}
		if seen[id] {
			return d, al.Reject(al.Conflict)
		}
		seen[id] = true
		p, e := wave12Text(m["partition"])
		if e != nil {
			return d, e
		}
		if !known[p] {
			return d, al.Reject(al.Invalid)
		}
		label, e := wave12Text(m["label"])
		if e != nil {
			return d, e
		}
		a, ok := m["features"].([]any)
		if !ok || len(a) != len(d.features) {
			return d, al.Reject(al.Invalid)
		}
		f := make([]string, 0, len(a))
		for _, v := range a {
			s, e := wave49Category(v)
			if e != nil {
				return d, e
			}
			f = append(f, s)
		}
		d.rows = append(d.rows, wave49Row{id, p, label, f})
	}
	return d, nil
}
func (d wave49Data) reference(in al.Inputs) (string, error) {
	s, ok := in["reference_partition"].(string)
	if !ok {
		return "", al.Reject(al.Invalid)
	}
	for _, p := range d.partitions {
		if p == s {
			return s, nil
		}
	}
	return "", al.Reject(al.Invalid)
}
func wave49Any(a []string) []any {
	out := make([]any, 0, len(a))
	for _, s := range a {
		out = append(out, s)
	}
	return out
}
func wave49Distance(a, b []string) int64 {
	var n int64
	for i, s := range a {
		if s != b[i] {
			n++
		}
	}
	return n
}
func wave49Exact(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave49Read(ctx, in, false)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	type group struct {
		features  []string
		partition map[string][]any
	}
	index := map[string]*group{}
	groups := make([]*group, 0)
	for _, r := range d.rows {
		wire, e := json.Marshal(r.features)
		if e != nil {
			return nil, al.Reject(al.Invalid)
		}
		k := string(wire)
		g := index[k]
		if g == nil {
			g = &group{r.features, map[string][]any{}}
			index[k] = g
			groups = append(groups, g)
		}
		g.partition[r.partition] = append(g.partition[r.partition], r.id)
	}
	for _, g := range groups {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if len(g.partition) < 2 {
			continue
		}
		part := make([]any, 0, len(g.partition))
		for _, p := range d.partitions {
			if ids, ok := g.partition[p]; ok {
				part = append(part, al.Inputs{"partition": p, "ids": ids})
			}
		}
		if e = out.add(al.Inputs{"features": wave49Any(g.features), "partitions": part}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
func wave49Near(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave49Read(ctx, in, true)
	if e != nil {
		return nil, e
	}
	limit, ok := in["max_distance"].(int64)
	if !ok || limit < 0 || limit > int64(len(d.features)) {
		return nil, al.Reject(al.Invalid)
	}
	out := wave12New()
	for i, a := range d.rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, b := range d.rows[i+1:] {
			if a.partition == b.partition {
				continue
			}
			dist := wave49Distance(a.features, b.features)
			if dist > limit {
				continue
			}
			diff := make([]any, 0, dist)
			for j, s := range a.features {
				if s != b.features[j] {
					diff = append(diff, d.features[j])
				}
			}
			if e = out.add(al.Inputs{"left_id": a.id, "right_id": b.id, "left_partition": a.partition, "right_partition": b.partition, "distance": dist, "different_features": diff, "same_label": a.label == b.label}); e != nil {
				return nil, e
			}
		}
	}
	return wave12Finish(ctx, out.rows)
}
func wave49Support(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave49Read(ctx, in, true)
	if e != nil {
		return nil, e
	}
	ref, e := d.reference(in)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for i, name := range d.features {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		known := map[string]bool{}
		for _, r := range d.rows {
			if r.partition == ref {
				known[r.features[i]] = true
			}
		}
		for _, p := range d.partitions {
			if p == ref {
				continue
			}
			counts := map[string]int64{}
			for _, r := range d.rows {
				if r.partition == p && !known[r.features[i]] {
					counts[r.features[i]]++
				}
			}
			cats := make([]string, 0, len(counts))
			for v := range counts {
				cats = append(cats, v)
			}
			sort.Strings(cats)
			for _, v := range cats {
				if e = out.add(al.Inputs{"reference_partition": ref, "target_partition": p, "feature": name, "category": v, "target_count": counts[v]}); e != nil {
					return nil, e
				}
			}
		}
	}
	return wave12Finish(ctx, out.rows)
}
func wave49Nearest(ctx context.Context, in al.Inputs) (any, error) {
	d, e := wave49Read(ctx, in, true)
	if e != nil {
		return nil, e
	}
	ref, e := d.reference(in)
	if e != nil {
		return nil, e
	}
	out := wave12New()
	for _, a := range d.rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if a.partition == ref {
			continue
		}
		best := int64(len(d.features) + 1)
		ids := []any{}
		counts := map[string]int64{}
		for _, b := range d.rows {
			if b.partition != ref {
				continue
			}
			dist := wave49Distance(a.features, b.features)
			if dist > best {
				continue
			}
			if dist < best {
				best = dist
				ids = []any{}
				counts = map[string]int64{}
			}
			ids = append(ids, b.id)
			counts[b.label]++
		}
		labels := make([]string, 0, len(counts))
		for l := range counts {
			labels = append(labels, l)
		}
		sort.Strings(labels)
		evidence := make([]any, 0, len(labels))
		for _, l := range labels {
			evidence = append(evidence, al.Inputs{"label": l, "count": counts[l]})
		}
		var dist any
		if len(ids) > 0 {
			dist = best
		}
		if e = out.add(al.Inputs{"id": a.id, "target_partition": a.partition, "reference_partition": ref, "distance": dist, "nearest_ids": ids, "label_evidence": evidence, "unanimous": len(labels) == 1}); e != nil {
			return nil, e
		}
	}
	return wave12Finish(ctx, out.rows)
}
