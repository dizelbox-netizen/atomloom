package std

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"
)

func registerReproducibilityWave132(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"records.maximal_common_revision_ancestors_int", al.Ports{"parents": al.Array, "heads": al.Array}, r132Bases},
		{"digest.fingerprint_declared_artifact_dependency_graph", al.Ports{"artifacts": al.Records}, r132Fingerprint},
		{"records.group_declared_reproducibility_run_receipts", al.Ports{"receipts": al.Records}, r132Receipts},
		{"records.audit_paired_step_divergence_frontier_int", al.Ports{"parents": al.Array, "left": al.Records, "right": al.Records}, r132Frontier},
		{"storage.minimum_cost_fault_domain_replica_repair_int", al.Ports{"contents": al.Records, "stores": al.Records, "existing": al.Records}, r132Replica},
		{"storage.minimal_source_loss_reconstruction_cut_sets_int", al.Ports{"recipes": al.Array, "sources": al.Array, "target": al.Int}, r132Cuts},
		{"schema.compare_finite_version_migration_path_outputs_int", al.Ports{"sizes": al.Array, "edges": al.Records, "source": al.Int, "target": al.Int}, r132Migration},
		{"records.evaluate_declared_provenance_polynomial_int", al.Ports{"variables": al.Int, "nodes": al.Records}, r132Polynomial},
		{"records.audit_cross_split_declared_source_lineage_int", al.Ports{"parents": al.Array, "left": al.Array, "right": al.Array, "exempt_sources": al.Array}, r132Leakage},
		{"digest.verify_saved_merkle_prefix_frontier_consistency", al.Ports{"old_count": al.Int, "new_count": al.Int, "old_root": al.String, "new_root": al.String, "old_frontier": al.Array, "suffix": al.Array}, r132Merkle},
		{"storage.union_artifact_dependency_retention_windows_int", al.Ports{"parents": al.Array, "digests": al.Array, "roots": al.Records}, r132Retention},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func r132Start(c context.Context, in al.Inputs, n int) error {
	if c.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func r132N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func r132A(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func r132Row(v any, keys ...string) (al.Inputs, error) {
	m, ok := v.(al.Inputs)
	if !ok || len(m) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return m, nil
}
func r132IDs(v any, lo, hi, n int, unique bool) ([]int, error) {
	a, e := r132A(v, lo, hi)
	if e != nil {
		return nil, e
	}
	o := make([]int, len(a))
	seen := map[int]bool{}
	for i, x := range a {
		z, e := r132N(x, 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		o[i] = int(z)
		if unique && seen[o[i]] {
			return nil, al.Reject(al.Invalid)
		}
		seen[o[i]] = true
	}
	return o, nil
}
func r132Wire(a []int) []any {
	o := make([]any, len(a))
	for i, x := range a {
		if x >= 0 {
			o[i] = int64(x)
		}
	}
	return o
}
func r132Digest(v any) (string, error) {
	s, ok := v.(string)
	if !ok || len(s) != 64 || strings.ToLower(s) != s {
		return "", al.Reject(al.Invalid)
	}
	if _, e := hex.DecodeString(s); e != nil {
		return "", al.Reject(al.Invalid)
	}
	return s, nil
}
func r132Maybe(v any) (string, error) {
	if v == nil {
		return "", nil
	}
	return r132Digest(v)
}
func r132Topo(c context.Context, p [][]int) ([]int, error) {
	state := make([]int, len(p))
	o := []int{}
	var walk func(int) error
	walk = func(x int) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if state[x] == 1 {
			return al.Reject(al.Invalid)
		}
		if state[x] == 2 {
			return nil
		}
		state[x] = 1
		for _, j := range p[x] {
			if e := walk(j); e != nil {
				return e
			}
		}
		state[x] = 2
		o = append(o, x)
		return nil
	}
	for i := range p {
		if e := walk(i); e != nil {
			return nil, e
		}
	}
	return o, nil
}
func r132DAG(c context.Context, v any) ([][]int, []int, error) {
	a, e := r132A(v, 1, 128)
	if e != nil {
		return nil, nil, e
	}
	p := make([][]int, len(a))
	for i, x := range a {
		p[i], e = r132IDs(x, 0, 32, len(a), true)
		if e != nil {
			return nil, nil, e
		}
		sort.Ints(p[i])
	}
	o, e := r132Topo(c, p)
	return p, o, e
}
func r132Anc(p [][]int, x int) map[int]bool {
	set := map[int]bool{}
	q := []int{x}
	for len(q) > 0 {
		v := q[len(q)-1]
		q = q[:len(q)-1]
		if set[v] {
			continue
		}
		set[v] = true
		q = append(q, p[v]...)
	}
	return set
}
func r132Bases(c context.Context, in al.Inputs) (any, error) {
	if e := r132Start(c, in, 2); e != nil {
		return nil, e
	}
	p, _, e := r132DAG(c, in["parents"])
	if e != nil {
		return nil, e
	}
	heads, e := r132IDs(in["heads"], 2, 16, len(p), true)
	if e != nil {
		return nil, e
	}
	common := r132Anc(p, heads[0])
	for _, x := range heads[1:] {
		a := r132Anc(p, x)
		for v := range common {
			if !a[v] {
				delete(common, v)
			}
		}
	}
	dominated := map[int]bool{}
	for v := 0; v < len(p); v++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if common[v] {
			for x := range r132Anc(p, v) {
				if x != v {
					dominated[x] = true
				}
			}
		}
	}
	o := []int{}
	for i := range p {
		if common[i] && !dominated[i] {
			o = append(o, i)
		}
	}
	return map[string]any{"merge_bases": r132Wire(o), "common_count": int64(len(common))}, nil
}
func r132Fingerprint(c context.Context, in al.Inputs) (any, error) {
	if e := r132Start(c, in, 1); e != nil {
		return nil, e
	}
	a, e := r132A(in["artifacts"], 1, 128)
	if e != nil {
		return nil, e
	}
	type edge struct {
		role string
		n    int
	}
	type node struct {
		digest string
		edges  []edge
	}
	ns := make([]node, len(a))
	p := make([][]int, len(a))
	for i, v := range a {
		r, e := r132Row(v, "digest", "inputs")
		if e != nil {
			return nil, e
		}
		ns[i].digest, e = r132Digest(r["digest"])
		if e != nil {
			return nil, e
		}
		es, e := r132A(r["inputs"], 0, 32)
		if e != nil {
			return nil, e
		}
		seen := map[string]bool{}
		for _, x := range es {
			m, e := r132Row(x, "role", "artifact")
			if e != nil {
				return nil, e
			}
			role, ok := m["role"].(string)
			if !ok || len(role) == 0 || !utf8.ValidString(role) || seen[role] {
				return nil, al.Reject(al.Invalid)
			}
			if len(role) > 128 {
				return nil, al.Reject(al.Limit)
			}
			n, e := r132N(m["artifact"], 0, int64(len(a)-1))
			if e != nil {
				return nil, e
			}
			seen[role] = true
			ns[i].edges = append(ns[i].edges, edge{role, int(n)})
			p[i] = append(p[i], int(n))
		}
		sort.Slice(ns[i].edges, func(j, k int) bool { return ns[i].edges[j].role < ns[i].edges[k].role })
	}
	o, e := r132Topo(c, p)
	if e != nil {
		return nil, e
	}
	f := make([][32]byte, len(a))
	out := make([]any, len(a))
	for _, i := range o {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		h := sha256.New()
		h.Write([]byte("AtomLoom:artifact:v1\x00"))
		b, _ := hex.DecodeString(ns[i].digest)
		h.Write(b)
		var w [4]byte
		binary.BigEndian.PutUint32(w[:], uint32(len(ns[i].edges)))
		h.Write(w[:])
		for _, x := range ns[i].edges {
			binary.BigEndian.PutUint32(w[:], uint32(len(x.role)))
			h.Write(w[:])
			h.Write([]byte(x.role))
			h.Write(f[x.n][:])
		}
		copy(f[i][:], h.Sum(nil))
		out[i] = hex.EncodeToString(f[i][:])
	}
	return map[string]any{"fingerprints": out}, nil
}
func r132Receipts(c context.Context, in al.Inputs) (any, error) {
	if e := r132Start(c, in, 1); e != nil {
		return nil, e
	}
	a, e := r132A(in["receipts"], 1, 256)
	if e != nil {
		return nil, e
	}
	type group struct {
		ids     []int
		outputs map[string]bool
	}
	gs := []group{}
	idx := map[string]int{}
	missing := []int{}
	for i, v := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := r132Row(v, "code", "environment", "config", "inputs", "seed", "output")
		if e != nil {
			return nil, e
		}
		parts := []string{}
		complete := true
		for _, k := range []string{"code", "environment", "config", "inputs", "seed", "output"} {
			x, e := r132Maybe(r[k])
			if e != nil {
				return nil, e
			}
			if x == "" {
				complete = false
			}
			parts = append(parts, x)
		}
		if !complete {
			missing = append(missing, i)
			continue
		}
		key := strings.Join(parts[:5], "")
		j, ok := idx[key]
		if !ok {
			j = len(gs)
			idx[key] = j
			gs = append(gs, group{outputs: map[string]bool{}})
		}
		gs[j].ids = append(gs[j].ids, i)
		gs[j].outputs[parts[5]] = true
	}
	out := []any{}
	for _, g := range gs {
		status := "single"
		if len(g.ids) > 1 {
			status = "matching"
			if len(g.outputs) > 1 {
				status = "divergent"
			}
		}
		ds := []string{}
		for x := range g.outputs {
			ds = append(ds, x)
		}
		sort.Strings(ds)
		values := make([]any, len(ds))
		for i, x := range ds {
			values[i] = x
		}
		out = append(out, map[string]any{"ordinals": r132Wire(g.ids), "status": status, "outputs": values})
	}
	return map[string]any{"groups": out, "incomplete": r132Wire(missing)}, nil
}
func r132Frontier(c context.Context, in al.Inputs) (any, error) {
	if e := r132Start(c, in, 3); e != nil {
		return nil, e
	}
	p, o, e := r132DAG(c, in["parents"])
	if e != nil {
		return nil, e
	}
	parse := func(v any) ([][2]string, error) {
		a, e := r132A(v, len(p), len(p))
		if e != nil {
			return nil, e
		}
		out := make([][2]string, len(a))
		for i, x := range a {
			r, e := r132Row(x, "pin", "output")
			if e != nil {
				return nil, e
			}
			for j, k := range []string{"pin", "output"} {
				out[i][j], e = r132Maybe(r[k])
				if e != nil {
					return nil, e
				}
			}
		}
		return out, nil
	}
	l, e := parse(in["left"])
	if e != nil {
		return nil, e
	}
	r, e := parse(in["right"])
	if e != nil {
		return nil, e
	}
	st := make([]string, len(p))
	for i := range p {
		switch {
		case l[i][0] == "" || r[i][0] == "" || l[i][1] == "" || r[i][1] == "":
			st[i] = "incomplete"
		case l[i][0] != r[i][0]:
			st[i] = "changed_pin"
		case l[i][1] != r[i][1]:
			st[i] = "same_pin_divergent"
		default:
			st[i] = "same_pin_matching"
		}
	}
	up := make([]bool, len(p))
	fa := []int{}
	for _, i := range o {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, j := range p[i] {
			up[i] = up[i] || up[j] || st[j] != "same_pin_matching"
		}
		if !up[i] && st[i] != "same_pin_matching" {
			fa = append(fa, i)
		}
	}
	sort.Ints(fa)
	rows := []any{}
	for i, s := range st {
		rows = append(rows, map[string]any{"node": int64(i), "status": s, "upstream_discrepancy": up[i]})
	}
	return map[string]any{"rows": rows, "frontier": r132Wire(fa)}, nil
}
func r132Replica(c context.Context, in al.Inputs) (any, error) {
	if e := r132Start(c, in, 3); e != nil {
		return nil, e
	}
	a, e := r132A(in["contents"], 1, 8)
	if e != nil {
		return nil, e
	}
	type content struct {
		size int64
		need int
	}
	cs := []content{}
	for _, x := range a {
		r, e := r132Row(x, "size", "required_domains")
		if e != nil {
			return nil, e
		}
		s, e := r132N(r["size"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		n, e := r132N(r["required_domains"], 1, 8)
		if e != nil {
			return nil, e
		}
		cs = append(cs, content{s, int(n)})
	}
	a, e = r132A(in["stores"], 1, 8)
	if e != nil {
		return nil, e
	}
	type store struct {
		domain         int
		capacity, cost int64
	}
	ss := []store{}
	for _, x := range a {
		r, e := r132Row(x, "domain", "capacity", "write_cost")
		if e != nil {
			return nil, e
		}
		d, e := r132N(r["domain"], 0, 31)
		if e != nil {
			return nil, e
		}
		s, e := r132N(r["capacity"], 0, 8000000)
		if e != nil {
			return nil, e
		}
		co, e := r132N(r["write_cost"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		ss = append(ss, store{int(d), s, co})
	}
	a, e = r132A(in["existing"], 0, 64)
	if e != nil {
		return nil, e
	}
	exist := make([]int, len(cs))
	used := make([]int64, len(ss))
	for _, x := range a {
		r, e := r132Row(x, "content", "store")
		if e != nil {
			return nil, e
		}
		i, e := r132N(r["content"], 0, int64(len(cs)-1))
		if e != nil {
			return nil, e
		}
		j, e := r132N(r["store"], 0, int64(len(ss)-1))
		if e != nil {
			return nil, e
		}
		b := 1 << uint(j)
		if exist[i]&b != 0 {
			return nil, al.Reject(al.Invalid)
		}
		exist[i] |= b
		used[j] += cs[i].size
		if used[j] > ss[j].capacity {
			return nil, al.Reject(al.Invalid)
		}
	}
	count := func(mask int) int {
		n := 0
		for mask != 0 {
			mask &= mask - 1
			n++
		}
		return n
	}
	dom := func(mask int) int {
		d := 0
		for i, s := range ss {
			if mask&(1<<uint(i)) != 0 {
				d |= 1 << uint(s.domain)
			}
		}
		return d
	}
	var best int64 = -1
	var w []int
	work := 0
	var walk func(int, int64, []int) error
	walk = func(i int, co int64, chosen []int) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if i == len(cs) {
			if best < 0 || co < best {
				best = co
				w = append([]int{}, chosen...)
			}
			return nil
		}
		if best >= 0 && co >= best {
			return nil
		}
		base := dom(exist[i])
		need := cs[i].need - count(base)
		if need <= 0 {
			return walk(i+1, co, append(chosen, 0))
		}
		for mask := 1; mask < 1<<uint(len(ss)); mask++ {
			work++
			if work > 200000 {
				return al.Reject(al.Limit)
			}
			if mask&exist[i] != 0 || count(mask) != need || count(dom(mask)) != need || dom(mask)&base != 0 {
				continue
			}
			valid := true
			cost := co
			for j, s := range ss {
				if mask&(1<<uint(j)) != 0 {
					if used[j]+cs[i].size > s.capacity {
						valid = false
						break
					}
					cost += s.cost * cs[i].size
				}
			}
			if !valid {
				continue
			}
			for j := range ss {
				if mask&(1<<uint(j)) != 0 {
					used[j] += cs[i].size
				}
			}
			e := walk(i+1, cost, append(chosen, mask))
			for j := range ss {
				if mask&(1<<uint(j)) != 0 {
					used[j] -= cs[i].size
				}
			}
			if e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk(0, 0, nil); e != nil {
		return nil, e
	}
	out := []any{}
	if best < 0 {
		return map[string]any{"found": false, "cost": nil, "additions": out}, nil
	}
	for i, mask := range w {
		for j := range ss {
			if mask&(1<<uint(j)) != 0 {
				out = append(out, map[string]any{"content": int64(i), "store": int64(j)})
			}
		}
	}
	return map[string]any{"found": true, "cost": best, "additions": out}, nil
}
func r132Cuts(c context.Context, in al.Inputs) (any, error) {
	if e := r132Start(c, in, 3); e != nil {
		return nil, e
	}
	a, e := r132A(in["recipes"], 1, 32)
	if e != nil {
		return nil, e
	}
	recipes := make([][][]int, len(a))
	for i, x := range a {
		b, e := r132A(x, 0, 8)
		if e != nil {
			return nil, e
		}
		for _, v := range b {
			r, e := r132IDs(v, 0, 8, len(a), true)
			if e != nil {
				return nil, e
			}
			recipes[i] = append(recipes[i], r)
		}
	}
	ss, e := r132IDs(in["sources"], 1, 12, len(a), true)
	if e != nil {
		return nil, e
	}
	sort.Ints(ss)
	t, e := r132N(in["target"], 0, int64(len(a)-1))
	if e != nil {
		return nil, e
	}
	available := func(mask int) bool {
		v := make([]bool, len(a))
		for i, x := range ss {
			if mask&(1<<uint(i)) == 0 {
				v[x] = true
			}
		}
		for change := true; change; {
			change = false
			for i, alts := range recipes {
				if v[i] {
					continue
				}
				for _, r := range alts {
					ok := true
					for _, j := range r {
						if !v[j] {
							ok = false
							break
						}
					}
					if ok {
						v[i] = true
						change = true
						break
					}
				}
			}
		}
		return v[t]
	}
	initial := available(0)
	cuts := []int{}
	out := []any{}
	for mask := 0; mask < 1<<uint(len(ss)); mask++ {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		skip := false
		for _, z := range cuts {
			if mask&z == z {
				skip = true
				break
			}
		}
		if skip || available(mask) {
			continue
		}
		cuts = append(cuts, mask)
		if len(cuts) > 2048 {
			return nil, al.Reject(al.Limit)
		}
		row := []int{}
		for i, s := range ss {
			if mask&(1<<uint(i)) != 0 {
				row = append(row, s)
			}
		}
		out = append(out, r132Wire(row))
	}
	return map[string]any{"initially_reconstructible": initial, "minimal_loss_sets": out}, nil
}
func r132Migration(c context.Context, in al.Inputs) (any, error) {
	if e := r132Start(c, in, 4); e != nil {
		return nil, e
	}
	a, e := r132A(in["sizes"], 1, 16)
	if e != nil {
		return nil, e
	}
	sz := make([]int, len(a))
	for i, x := range a {
		n, e := r132N(x, 1, 32)
		if e != nil {
			return nil, e
		}
		sz[i] = int(n)
	}
	src, e := r132N(in["source"], 0, int64(len(sz)-1))
	if e != nil {
		return nil, e
	}
	dst, e := r132N(in["target"], 0, int64(len(sz)-1))
	if e != nil {
		return nil, e
	}
	a, e = r132A(in["edges"], 0, 64)
	if e != nil {
		return nil, e
	}
	type edge struct {
		from, to int
		table    []int
	}
	es := []edge{}
	p := make([][]int, len(sz))
	outgoing := make([][]int, len(sz))
	for _, x := range a {
		r, e := r132Row(x, "from", "to", "map")
		if e != nil {
			return nil, e
		}
		f, e := r132N(r["from"], 0, int64(len(sz)-1))
		if e != nil {
			return nil, e
		}
		t, e := r132N(r["to"], 0, int64(len(sz)-1))
		if e != nil {
			return nil, e
		}
		m, e := r132A(r["map"], sz[f], sz[f])
		if e != nil {
			return nil, e
		}
		v := make([]int, len(m))
		for i, x := range m {
			v[i] = -1
			if x != nil {
				z, e := r132N(x, 0, int64(sz[t]-1))
				if e != nil {
					return nil, e
				}
				v[i] = int(z)
			}
		}
		p[t] = append(p[t], int(f))
		outgoing[f] = append(outgoing[f], len(es))
		es = append(es, edge{int(f), int(t), v})
	}
	if _, e := r132Topo(c, p); e != nil {
		return nil, e
	}
	seen := make([]map[int][]int, sz[src])
	for i := range seen {
		seen[i] = map[int][]int{}
	}
	paths, work := 0, 0
	var walk func(int, []int, []int) error
	walk = func(node int, values, path []int) error {
		if c.Err() != nil {
			return al.Reject(al.Canceled)
		}
		work++
		if work > 65536 {
			return al.Reject(al.Limit)
		}
		if node == int(dst) {
			paths++
			if paths > 4096 {
				return al.Reject(al.Limit)
			}
			for i, v := range values {
				if _, ok := seen[i][v]; !ok {
					seen[i][v] = append([]int{}, path...)
				}
			}
			return nil
		}
		for _, id := range outgoing[node] {
			s := es[id]
			v := make([]int, len(values))
			for i, x := range values {
				v[i] = -1
				if x >= 0 {
					v[i] = s.table[x]
				}
			}
			if e := walk(s.to, v, append(path, id)); e != nil {
				return e
			}
		}
		return nil
	}
	initial := make([]int, sz[src])
	for i := range initial {
		initial[i] = i
	}
	if e := walk(int(src), initial, nil); e != nil {
		return nil, e
	}
	rows := []any{}
	var disagree any
	for i, m := range seen {
		keys := []int{}
		for k := range m {
			keys = append(keys, k)
		}
		sort.Ints(keys)
		a := []any{}
		for _, k := range keys {
			var v any
			if k >= 0 {
				v = int64(k)
			}
			a = append(a, map[string]any{"value": v, "path": r132Wire(m[k])})
		}
		rows = append(rows, map[string]any{"input": int64(i), "outcomes": a})
		if disagree == nil && len(keys) > 1 {
			disagree = int64(i)
		}
	}
	return map[string]any{"paths": int64(paths), "agree": paths > 0 && disagree == nil, "first_disagreement": disagree, "rows": rows}, nil
}
func r132Polynomial(c context.Context, in al.Inputs) (any, error) {
	if e := r132Start(c, in, 2); e != nil {
		return nil, e
	}
	nv, e := r132N(in["variables"], 1, 8)
	if e != nil {
		return nil, e
	}
	a, e := r132A(in["nodes"], 1, 32)
	if e != nil {
		return nil, e
	}
	type monomial [8]uint8
	type poly map[monomial]*big.Int
	ps := []poly{}
	work := 0
	add := func(p poly, k monomial, v *big.Int) error {
		if _, ok := p[k]; !ok {
			p[k] = new(big.Int)
		}
		p[k].Add(p[k], v)
		if p[k].BitLen() > 256 || len(p) > 2048 {
			return al.Reject(al.Limit)
		}
		return nil
	}
	for i, x := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		p := poly{}
		if v, ok := r["variable"]; ok {
			j, e := r132N(v, 0, nv-1)
			if e != nil {
				return nil, e
			}
			var k monomial
			k[j] = 1
			p[k] = big.NewInt(1)
		} else {
			v, ok := r["sum"]
			prod := false
			if !ok {
				v, ok = r["product"]
				prod = true
			}
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			ds, e := r132IDs(v, 0, 8, i, false)
			if e != nil {
				return nil, e
			}
			if prod {
				p[monomial{}] = big.NewInt(1)
			}
			for _, d := range ds {
				if prod {
					q := poly{}
					for k, x := range p {
						for l, y := range ps[d] {
							work++
							if work > 200000 {
								return nil, al.Reject(al.Limit)
							}
							if c.Err() != nil {
								return nil, al.Reject(al.Canceled)
							}
							var z monomial
							for j := range z {
								n := int(k[j]) + int(l[j])
								if n > 32 {
									return nil, al.Reject(al.Limit)
								}
								z[j] = uint8(n)
							}
							if e := add(q, z, new(big.Int).Mul(x, y)); e != nil {
								return nil, e
							}
						}
					}
					p = q
				} else {
					for k, v := range ps[d] {
						work++
						if work > 200000 {
							return nil, al.Reject(al.Limit)
						}
						if e := add(p, k, v); e != nil {
							return nil, e
						}
					}
				}
			}
		}
		ps = append(ps, p)
	}
	p := ps[len(ps)-1]
	keys := []monomial{}
	for k := range p {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		for k := 0; k < int(nv); k++ {
			if keys[i][k] != keys[j][k] {
				return keys[i][k] < keys[j][k]
			}
		}
		return false
	})
	out := []any{}
	for _, k := range keys {
		ex := []any{}
		for i := 0; i < int(nv); i++ {
			ex = append(ex, int64(k[i]))
		}
		out = append(out, map[string]any{"exponents": ex, "coefficient": p[k].String()})
	}
	return map[string]any{"terms": out}, nil
}
func r132Leakage(c context.Context, in al.Inputs) (any, error) {
	if e := r132Start(c, in, 4); e != nil {
		return nil, e
	}
	p, _, e := r132DAG(c, in["parents"])
	if e != nil {
		return nil, e
	}
	l, e := r132IDs(in["left"], 1, 32, len(p), true)
	if e != nil {
		return nil, e
	}
	r, e := r132IDs(in["right"], 1, 32, len(p), true)
	if e != nil {
		return nil, e
	}
	x, e := r132IDs(in["exempt_sources"], 0, len(p), len(p), true)
	if e != nil {
		return nil, e
	}
	skip := map[int]bool{}
	for _, v := range x {
		if len(p[v]) != 0 {
			return nil, al.Reject(al.Invalid)
		}
		skip[v] = true
	}
	sort.Ints(l)
	sort.Ints(r)
	paths := func(start []int) map[int][]int {
		out := map[int][]int{}
		q := []int{}
		for _, s := range start {
			out[s] = []int{s}
			q = append(q, s)
		}
		for k := 0; k < len(q); k++ {
			v := q[k]
			for _, j := range p[v] {
				if _, ok := out[j]; ok {
					continue
				}
				out[j] = append(append([]int{}, out[v]...), j)
				q = append(q, j)
			}
		}
		return out
	}
	a, b := paths(l), paths(r)
	rows, ex := []any{}, []any{}
	for i := range p {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		la, ra := a[i], b[i]
		if len(p[i]) != 0 || la == nil || ra == nil {
			continue
		}
		row := map[string]any{"source": int64(i), "left_path": r132Wire(la), "right_path": r132Wire(ra)}
		if skip[i] {
			ex = append(ex, row)
		} else {
			rows = append(rows, row)
		}
	}
	return map[string]any{"shared_sources": rows, "exempt_shared_sources": ex}, nil
}

type r132Block struct {
	size int64
	hash [32]byte
}

func r132HashPair(a, b [32]byte) [32]byte {
	var data [65]byte
	data[0] = 1
	copy(data[1:33], a[:])
	copy(data[33:], b[:])
	return sha256.Sum256(data[:])
}
func r132Root(bs []r132Block) [32]byte {
	if len(bs) == 0 {
		return sha256.Sum256(nil)
	}
	v := bs[len(bs)-1].hash
	for i := len(bs) - 2; i >= 0; i-- {
		v = r132HashPair(bs[i].hash, v)
	}
	return v
}
func r132Merkle(c context.Context, in al.Inputs) (any, error) {
	if e := r132Start(c, in, 6); e != nil {
		return nil, e
	}
	old, e := r132N(in["old_count"], 0, 1000000000)
	if e != nil {
		return nil, e
	}
	next, e := r132N(in["new_count"], old, 1000000000)
	if e != nil {
		return nil, e
	}
	or, e := r132Digest(in["old_root"])
	if e != nil {
		return nil, e
	}
	nr, e := r132Digest(in["new_root"])
	if e != nil {
		return nil, e
	}
	a, e := r132A(in["old_frontier"], 0, 32)
	if e != nil {
		return nil, e
	}
	b, e := r132A(in["suffix"], 0, 64)
	if e != nil {
		return nil, e
	}
	get := func(v any) ([32]byte, error) {
		var h [32]byte
		s, e := r132Digest(v)
		if e != nil {
			return h, e
		}
		x, _ := hex.DecodeString(s)
		copy(h[:], x)
		return h, nil
	}
	bs := []r132Block{}
	j := 0
	for k := int64(1) << 29; k > 0; k >>= 1 {
		if old&k == 0 {
			continue
		}
		if j >= len(a) {
			return nil, al.Reject(al.Invalid)
		}
		h, e := get(a[j])
		if e != nil {
			return nil, e
		}
		bs = append(bs, r132Block{k, h})
		j++
	}
	if j != len(a) {
		return nil, al.Reject(al.Invalid)
	}
	pre := r132Root(bs)
	pos := old
	j = 0
	for pos < next {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if j >= len(b) {
			return nil, al.Reject(al.Invalid)
		}
		size := int64(1)
		for size*2 <= next-pos && pos%(size*2) == 0 {
			size *= 2
		}
		h, e := get(b[j])
		if e != nil {
			return nil, e
		}
		j++
		pos += size
		v := r132Block{size, h}
		for len(bs) > 0 && bs[len(bs)-1].size == v.size {
			last := bs[len(bs)-1]
			bs = bs[:len(bs)-1]
			v = r132Block{v.size * 2, r132HashPair(last.hash, v.hash)}
		}
		bs = append(bs, v)
	}
	if j != len(b) {
		return nil, al.Reject(al.Invalid)
	}
	post := r132Root(bs)
	pr, po := hex.EncodeToString(pre[:]), hex.EncodeToString(post[:])
	return map[string]any{"computed_old_root": pr, "computed_new_root": po, "old_matches": pr == or, "new_matches": po == nr, "consistent": pr == or && po == nr}, nil
}
func r132Retention(c context.Context, in al.Inputs) (any, error) {
	if e := r132Start(c, in, 3); e != nil {
		return nil, e
	}
	p, _, e := r132DAG(c, in["parents"])
	if e != nil {
		return nil, e
	}
	a, e := r132A(in["digests"], len(p), len(p))
	if e != nil {
		return nil, e
	}
	ds := make([]string, len(a))
	type interval struct{ lo, hi int64 }
	m := map[string][]interval{}
	for i, x := range a {
		ds[i], e = r132Digest(x)
		if e != nil {
			return nil, e
		}
		m[ds[i]] = nil
	}
	a, e = r132A(in["roots"], 0, 256)
	if e != nil {
		return nil, e
	}
	for _, x := range a {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := r132Row(x, "node", "start", "end")
		if e != nil {
			return nil, e
		}
		i, e := r132N(r["node"], 0, int64(len(p)-1))
		if e != nil {
			return nil, e
		}
		l, ok := r["start"].(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		h, ok := r["end"].(int64)
		if !ok || l >= h {
			return nil, al.Reject(al.Invalid)
		}
		seen := map[string]bool{}
		for k := range r132Anc(p, int(i)) {
			if !seen[ds[k]] {
				seen[ds[k]] = true
				m[ds[k]] = append(m[ds[k]], interval{l, h})
			}
		}
	}
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []any{}
	for _, k := range keys {
		if c.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a := m[k]
		sort.Slice(a, func(i, j int) bool {
			if a[i].lo != a[j].lo {
				return a[i].lo < a[j].lo
			}
			return a[i].hi < a[j].hi
		})
		o := []interval{}
		for _, x := range a {
			if len(o) > 0 && x.lo <= o[len(o)-1].hi {
				if x.hi > o[len(o)-1].hi {
					o[len(o)-1].hi = x.hi
				}
			} else {
				o = append(o, x)
			}
		}
		ivs := []any{}
		var end any
		for _, x := range o {
			ivs = append(ivs, map[string]any{"start": x.lo, "end": x.hi})
			end = x.hi
		}
		out = append(out, map[string]any{"digest": k, "windows": ivs, "last_needed_until": end})
	}
	return map[string]any{"contents": out}, nil
}
