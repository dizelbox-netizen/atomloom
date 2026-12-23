package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerDataTransformWave27(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.generate_compound_block_candidates", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records, "passes": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: generateCompoundBlockCandidates},
		{Descriptor: al.Spec{Name: "records.score_candidate_field_evidence_int", Version: "1.0.0", Inputs: al.Ports{"left": al.Records, "right": al.Records, "pairs": al.Records, "rules": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: scoreCandidateFieldEvidence},
		{Descriptor: al.Spec{Name: "records.resolve_constrained_entity_links", Version: "1.0.0", Inputs: al.Ports{"nodes": al.Records, "edges": al.Records, "cannot_link": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: resolveConstrainedEntityLinks},
		{Descriptor: al.Spec{Name: "records.compare_entity_partitions", Version: "1.0.0", Inputs: al.Ports{"before": al.Records, "after": al.Records}, Output: al.Records, Effect: al.Pure}, Apply: compareEntityPartitions},
		{Descriptor: al.Spec{Name: "records.assign_entity_continuity_labels", Version: "1.0.0", Inputs: al.Ports{"before": al.Records, "after": al.Records, "min_overlap": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: assignEntityContinuityLabels},
		{Descriptor: al.Spec{Name: "records.materialize_entity_field_evidence", Version: "1.0.0", Inputs: al.Ports{"rows": al.Records, "entities": al.Records, "id_field": al.String, "fields": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: materializeEntityFieldEvidence},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func wave27Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func wave27Names(v any, cap int) ([]string, error) {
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
func wave27Scalar(v any) (string, error) {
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

type wave27Pair struct{ a, b int }

func generateCompoundBlockCandidates(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave27Start(ctx, in, 3); e != nil {
		return nil, e
	}
	left, e := wave12Rows(in["left"])
	if e != nil {
		return nil, e
	}
	right, e := wave12Rows(in["right"])
	if e != nil {
		return nil, e
	}
	passes, e := wave12Rows(in["passes"])
	if e != nil {
		return nil, e
	}
	if len(passes) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(passes) > 8 {
		return nil, al.Reject(al.Limit)
	}
	key := func(r al.Inputs, fields []string) (string, bool, error) {
		vals := make([]any, 0, len(fields))
		complete := true
		for _, f := range fields {
			v, p := r[f]
			if !p || v == nil {
				complete = false
				continue
			}
			if _, e := wave27Scalar(v); e != nil {
				return "", false, e
			}
			vals = append(vals, v)
		}
		if !complete {
			return "", false, nil
		}
		b, e := json.Marshal(vals)
		if e != nil {
			return "", false, al.Reject(al.Invalid)
		}
		return string(b), true, nil
	}
	witnesses := map[wave27Pair][]any{}
	seen := map[string]bool{}
	refs := 0
	for _, raw := range passes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		name, e := wave12Text(r["name"])
		if e != nil {
			return nil, e
		}
		if seen[name] {
			return nil, al.Reject(al.Conflict)
		}
		seen[name] = true
		lf, e := wave27Names(r["left_fields"], 8)
		if e != nil {
			return nil, e
		}
		rf, e := wave27Names(r["right_fields"], 8)
		if e != nil {
			return nil, e
		}
		if len(lf) != len(rf) {
			return nil, al.Reject(al.Invalid)
		}
		idx := map[string][]int{}
		for j, v := range right {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			k, p, e := key(v.(al.Inputs), rf)
			if e != nil {
				return nil, e
			}
			if p {
				idx[k] = append(idx[k], j)
			}
		}
		for i, v := range left {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			k, p, e := key(v.(al.Inputs), lf)
			if e != nil {
				return nil, e
			}
			if !p {
				continue
			}
			for _, j := range idx[k] {
				pair := wave27Pair{i, j}
				if _, p := witnesses[pair]; !p && len(witnesses) >= 4096 {
					return nil, al.Reject(al.Limit)
				}
				refs++
				if refs > 32768 {
					return nil, al.Reject(al.Limit)
				}
				witnesses[pair] = append(witnesses[pair], name)
			}
		}
	}
	order := make([]wave27Pair, 0, len(witnesses))
	for p := range witnesses {
		order = append(order, p)
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if a.a != b.a {
			return a.a < b.a
		}
		return a.b < b.b
	})
	out := make([]any, 0, len(order))
	for _, p := range order {
		out = append(out, al.Inputs{"left_ordinal": int64(p.a), "right_ordinal": int64(p.b), "passes": witnesses[p]})
	}
	return wave12Finish(ctx, out)
}
func scoreCandidateFieldEvidence(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave27Start(ctx, in, 4); e != nil {
		return nil, e
	}
	l, e := wave12Rows(in["left"])
	if e != nil {
		return nil, e
	}
	r, e := wave12Rows(in["right"])
	if e != nil {
		return nil, e
	}
	pairs, e := wave12Rows(in["pairs"])
	if e != nil {
		return nil, e
	}
	rules, e := wave12Rows(in["rules"])
	if e != nil {
		return nil, e
	}
	if len(rules) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(rules) > 16 || len(pairs)*len(rules) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	type rule struct {
		l, r            string
		match, mismatch int64
	}
	rs := make([]rule, 0, len(rules))
	seenRules := map[[2]string]bool{}
	for _, raw := range rules {
		v := raw.(al.Inputs)
		if len(v) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := wave12Text(v["left_field"])
		if e != nil {
			return nil, e
		}
		b, e := wave12Text(v["right_field"])
		if e != nil {
			return nil, e
		}
		m, p := v["match_weight"].(int64)
		n, q := v["mismatch_weight"].(int64)
		k := [2]string{a, b}
		if !p || !q || seenRules[k] {
			return nil, al.Reject(al.Invalid)
		}
		seenRules[k] = true
		rs = append(rs, rule{a, b, m, n})
	}
	type cell struct {
		p    bool
		wire string
	}
	parse := func(rows []any, left bool) ([][]cell, error) {
		out := make([][]cell, len(rows))
		for i, raw := range rows {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v := raw.(al.Inputs)
			out[i] = make([]cell, len(rs))
			for j, z := range rs {
				f := z.r
				if left {
					f = z.l
				}
				x, p := v[f]
				if !p || x == nil {
					continue
				}
				w, e := wave27Scalar(x)
				if e != nil {
					return nil, e
				}
				out[i][j] = cell{true, w}
			}
		}
		return out, nil
	}
	a, e := parse(l, true)
	if e != nil {
		return nil, e
	}
	b, e := parse(r, false)
	if e != nil {
		return nil, e
	}
	seen := map[wave27Pair]bool{}
	out := make([]any, 0, len(pairs))
	for _, raw := range pairs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := raw.(al.Inputs)
		if len(p) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		i, q := p["left_ordinal"].(int64)
		j, z := p["right_ordinal"].(int64)
		if !q || !z || i < 0 || i >= int64(len(a)) || j < 0 || j >= int64(len(b)) {
			return nil, al.Reject(al.Invalid)
		}
		k := wave27Pair{int(i), int(j)}
		if seen[k] {
			return nil, al.Reject(al.Conflict)
		}
		seen[k] = true
		s := new(big.Int)
		matches, mismatches, incomparable := int64(0), int64(0), int64(0)
		for n, w := range rs {
			x, y := a[i][n], b[j][n]
			if !x.p || !y.p {
				incomparable++
			} else if x.wire == y.wire {
				matches++
				s.Add(s, big.NewInt(w.match))
			} else {
				mismatches++
				s.Add(s, big.NewInt(w.mismatch))
			}
		}
		out = append(out, al.Inputs{"left_ordinal": i, "right_ordinal": j, "score": s.String(), "matches": matches, "mismatches": mismatches, "incomparable": incomparable})
	}
	return wave12Finish(ctx, out)
}
func resolveConstrainedEntityLinks(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave27Start(ctx, in, 3); e != nil {
		return nil, e
	}
	nodes, e := wave12Rows(in["nodes"])
	if e != nil {
		return nil, e
	}
	edges, e := wave12Rows(in["edges"])
	if e != nil {
		return nil, e
	}
	cannot, e := wave12Rows(in["cannot_link"])
	if e != nil {
		return nil, e
	}
	ids, sources := make([]string, len(nodes)), make([]string, len(nodes))
	index := map[string]int{}
	parent := make([]int, len(nodes))
	members := make([][]int, len(nodes))
	src := make([]map[string]bool, len(nodes))
	veto := make([][]int, len(nodes))
	for i, raw := range nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := wave12Text(r["id"])
		if e != nil {
			return nil, e
		}
		s, e := wave12Text(r["source"])
		if e != nil {
			return nil, e
		}
		if _, p := index[id]; p {
			return nil, al.Reject(al.Conflict)
		}
		index[id] = i
		ids[i] = id
		sources[i] = s
		parent[i] = i
		members[i] = []int{i}
		src[i] = map[string]bool{s: true}
	}
	parse := func(r al.Inputs) (wave27Pair, error) {
		a, e := wave12Text(r["left"])
		if e != nil {
			return wave27Pair{}, e
		}
		b, e := wave12Text(r["right"])
		if e != nil {
			return wave27Pair{}, e
		}
		i, p := index[a]
		j, q := index[b]
		if !p || !q || i == j {
			return wave27Pair{}, al.Reject(al.Invalid)
		}
		return wave27Pair{min(i, j), max(i, j)}, nil
	}
	seen := map[wave27Pair]bool{}
	for _, raw := range cannot {
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		p, e := parse(r)
		if e != nil {
			return nil, e
		}
		if seen[p] {
			return nil, al.Reject(al.Conflict)
		}
		seen[p] = true
		veto[p.a] = append(veto[p.a], p.b)
		veto[p.b] = append(veto[p.b], p.a)
	}
	type edge struct {
		p     wave27Pair
		score int64
		i     int
	}
	es := make([]edge, 0, len(edges))
	seen = map[wave27Pair]bool{}
	for i, raw := range edges {
		r := raw.(al.Inputs)
		if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		p, e := parse(r)
		if e != nil {
			return nil, e
		}
		s, ok := r["score"].(int64)
		if !ok || seen[p] {
			return nil, al.Reject(al.Invalid)
		}
		seen[p] = true
		es = append(es, edge{p, s, i})
	}
	sort.Slice(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if a.score != b.score {
			return a.score > b.score
		}
		return a.i < b.i
	})
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	decisions := make([]any, 0, len(es))
	work := 0
	for _, edge := range es {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, b := find(edge.p.a), find(edge.p.b)
		status := "accepted"
		if a == b {
			status = "already_linked"
		} else {
			// Scan the smaller membership and its veto adjacency for cross-component conflicts.
			if len(members[a]) > len(members[b]) {
				a, b = b, a
			}
			for _, x := range members[a] {
				work++
				if work > 1<<20 {
					return nil, al.Reject(al.Limit)
				}
				for _, y := range veto[x] {
					work++
					if work > 1<<20 {
						return nil, al.Reject(al.Limit)
					}
					if find(y) == b {
						status = "cannot_link"
						break
					}
				}
				if status != "accepted" {
					break
				}
			}
			if status == "accepted" {
				for s := range src[a] {
					if src[b][s] {
						status = "source_conflict"
						break
					}
				}
			}
			if status == "accepted" {
				parent[a] = b
				members[b] = append(members[b], members[a]...)
				members[a] = nil
				for s := range src[a] {
					src[b][s] = true
				}
				src[a] = nil
			}
		}
		decisions = append(decisions, al.Inputs{"ordinal": int64(edge.i), "status": status})
	}
	groups := map[int]int{}
	entities := make([]any, 0)
	for i, id := range ids {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		root := find(i)
		j, p := groups[root]
		if !p {
			groups[root] = len(entities)
			entities = append(entities, al.Inputs{"entity": id, "members": []any{id}})
		} else {
			g := entities[j].(al.Inputs)
			g["members"] = append(g["members"].([]any), id)
		}
	}
	return wave12Finish(ctx, al.Inputs{"entities": entities, "decisions": decisions})
}

type wave27Partition struct {
	labels  []string
	members [][]string
	index   map[string]int
}

func wave27ReadPartition(ctx context.Context, raw any) (wave27Partition, error) {
	rows, e := wave12Rows(raw)
	if e != nil {
		return wave27Partition{}, e
	}
	p := wave27Partition{index: map[string]int{}}
	seen := map[string]bool{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return wave27Partition{}, al.Reject(al.Canceled)
		}
		r := raw.(al.Inputs)
		if len(r) != 2 {
			return wave27Partition{}, al.Reject(al.Invalid)
		}
		k, e := wave12Text(r["entity"])
		if e != nil {
			return wave27Partition{}, e
		}
		if seen[k] {
			return wave27Partition{}, al.Reject(al.Conflict)
		}
		seen[k] = true
		ms, e := wave27Names(r["members"], 4096)
		if e != nil {
			return wave27Partition{}, e
		}
		for _, id := range ms {
			if _, p := p.index[id]; p {
				return wave27Partition{}, al.Reject(al.Conflict)
			}
			if len(p.index) == 4096 {
				return wave27Partition{}, al.Reject(al.Limit)
			}
			p.index[id] = i
		}
		p.labels = append(p.labels, k)
		p.members = append(p.members, ms)
	}
	return p, nil
}
func wave27Overlap(ctx context.Context, in al.Inputs, n int) (wave27Partition, wave27Partition, []map[int]int, []map[int]int, error) {
	if e := wave27Start(ctx, in, n); e != nil {
		return wave27Partition{}, wave27Partition{}, nil, nil, e
	}
	a, e := wave27ReadPartition(ctx, in["before"])
	if e != nil {
		return a, wave27Partition{}, nil, nil, e
	}
	b, e := wave27ReadPartition(ctx, in["after"])
	if e != nil {
		return a, b, nil, nil, e
	}
	if len(a.index) != len(b.index) {
		return a, b, nil, nil, al.Reject(al.Conflict)
	}
	left, right := make([]map[int]int, len(a.labels)), make([]map[int]int, len(b.labels))
	for i := range left {
		left[i] = map[int]int{}
	}
	for i := range right {
		right[i] = map[int]int{}
	}
	for id, i := range a.index {
		if ctx.Err() != nil {
			return a, b, nil, nil, al.Reject(al.Canceled)
		}
		j, p := b.index[id]
		if !p {
			return a, b, nil, nil, al.Reject(al.Conflict)
		}
		left[i][j]++
		right[j][i]++
	}
	return a, b, left, right, nil
}
func compareEntityPartitions(ctx context.Context, in al.Inputs) (any, error) {
	a, b, l, r, e := wave27Overlap(ctx, in, 2)
	if e != nil {
		return nil, e
	}
	out := make([]any, 0)
	for i, m := range l {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		js := make([]int, 0, len(m))
		for j := range m {
			js = append(js, j)
		}
		sort.Ints(js)
		for _, j := range js {
			kind := "unchanged"
			if len(m) > 1 && len(r[j]) > 1 {
				kind = "complex"
			} else if len(m) > 1 {
				kind = "split"
			} else if len(r[j]) > 1 {
				kind = "merge"
			}
			out = append(out, al.Inputs{"before": a.labels[i], "after": b.labels[j], "overlap": int64(m[j]), "before_size": int64(len(a.members[i])), "after_size": int64(len(b.members[j])), "kind": kind})
		}
	}
	return wave12Finish(ctx, out)
}
func assignEntityContinuityLabels(ctx context.Context, in al.Inputs) (any, error) {
	a, b, l, r, e := wave27Overlap(ctx, in, 3)
	if e != nil {
		return nil, e
	}
	threshold, ok := in["min_overlap"].(int64)
	if !ok || threshold < 1 || threshold > 4096 {
		return nil, al.Reject(al.Invalid)
	}
	best := func(m map[int]int) (int, int, bool) {
		i, n := -1, 0
		tie := false
		for j, c := range m {
			if c > n {
				i, n, tie = j, c, false
			} else if c == n {
				tie = true
			}
		}
		return i, n, !tie && i >= 0
	}
	out := make([]any, 0, len(b.labels))
	for j, m := range r {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i, n, p := best(m)
		var prior any
		if p && int64(n) >= threshold {
			k, _, q := best(l[i])
			if q && k == j {
				prior = a.labels[i]
			}
		}
		out = append(out, al.Inputs{"entity": b.labels[j], "previous_entity": prior, "best_overlap": int64(n)})
	}
	return wave12Finish(ctx, out)
}
func materializeEntityFieldEvidence(ctx context.Context, in al.Inputs) (any, error) {
	if e := wave27Start(ctx, in, 4); e != nil {
		return nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return nil, e
	}
	p, e := wave27ReadPartition(ctx, in["entities"])
	if e != nil {
		return nil, e
	}
	idField, e := wave12Text(in["id_field"])
	if e != nil {
		return nil, e
	}
	fields, e := wave27Names(in["fields"], 16)
	if e != nil {
		return nil, e
	}
	if len(rows) != len(p.index) {
		return nil, al.Reject(al.Conflict)
	}
	if len(p.labels)*len(fields) > 4096 || len(rows)*len(fields) > 32768 {
		return nil, al.Reject(al.Limit)
	}
	idx := map[string]int{}
	for i, raw := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		id, e := wave12Text(raw.(al.Inputs)[idField])
		if e != nil {
			return nil, e
		}
		if _, q := p.index[id]; !q {
			return nil, al.Reject(al.Conflict)
		}
		if _, q := idx[id]; q {
			return nil, al.Reject(al.Conflict)
		}
		idx[id] = i
	}
	out := make([]any, 0)
	for i, label := range p.labels {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, f := range fields {
			vals, missing := make([]any, 0), make([]any, 0)
			seen := map[string]int{}
			for _, id := range p.members[i] {
				j := idx[id]
				r := rows[j].(al.Inputs)
				v, q := r[f]
				if !q {
					missing = append(missing, int64(j))
					continue
				}
				wire, e := wave27Scalar(v)
				if e != nil {
					return nil, e
				}
				k, q := seen[wire]
				if !q {
					seen[wire] = len(vals)
					vals = append(vals, al.Inputs{"value": v, "ordinals": []any{int64(j)}})
				} else {
					x := vals[k].(al.Inputs)
					x["ordinals"] = append(x["ordinals"].([]any), int64(j))
				}
			}
			out = append(out, al.Inputs{"entity": label, "field": f, "values": vals, "missing": missing})
		}
	}
	return wave12Finish(ctx, out)
}
