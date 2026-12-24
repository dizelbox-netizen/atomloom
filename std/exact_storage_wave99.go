package std

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math/big"
	"sort"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerStorageWave99(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"storage.bplus_balanced_bulk_index_int", al.Ports{"keys": al.Array, "leaf_capacity": al.Int, "fanout": al.Int}, s99Tree},
		{"storage.bplus_checked_range_seek_int", al.Ports{"tree": al.Object, "lower": al.Int, "upper": al.Int}, s99Seek},
		{"storage.lsm_snapshot_visibility_int", al.Ports{"runs": al.Array, "cutoff": al.Int}, s99Visible},
		{"storage.lsm_retain_pinned_versions_int", al.Ports{"runs": al.Array, "snapshots": al.Array}, s99Compact},
		{"storage.leveled_overlap_closure_int", al.Ports{"files": al.Records, "start_ordinal": al.Int, "maximum_bytes": al.Int}, s99Closure},
		{"storage.bloom_build_int", al.Ports{"keys": al.Array, "width": al.Int, "hash_count": al.Int, "salt": al.Int}, s99BloomBuild},
		{"storage.bloom_query_int", al.Ports{"filter": al.Object, "keys": al.Array}, s99BloomQuery},
		{"storage.robin_hood_table_replay_int", al.Ports{"slots": al.Int, "operations": al.Records}, s99Robin},
		{"storage.linear_hash_split_replay_int", al.Ports{"keys": al.Array, "target_load": al.Int}, s99Linear},
		{"storage.external_merge_pass_plan_int", al.Ports{"run_pages": al.Array, "fan_in": al.Int}, s99Merge},
		{"storage.minimum_bushy_join_work_int", al.Ports{"relation_count": al.Int, "subset_cardinalities": al.Array}, s99Join},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if e != nil {
				return nil, e
			}
			b, e := json.Marshal(v)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			if len(b) > 1<<20 {
				return nil, al.Reject(al.Limit)
			}
			return v, nil
		}}); e != nil {
			return e
		}
	}
	return nil
}
func s99Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func s99Int(o al.Inputs, k string, lo, hi int64) (int64, bool) {
	v, ok := o[k].(int64)
	return v, ok && v >= lo && v <= hi
}
func s99Rows(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func s99Ints(v any, min, max int) ([]int64, error) {
	a, e := s99Rows(v, min, max)
	if e != nil {
		return nil, e
	}
	out := []int64{}
	for _, v := range a {
		x, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		out = append(out, x)
	}
	return out, nil
}
func s99Any(a []int64) []any {
	out := []any{}
	for _, v := range a {
		out = append(out, v)
	}
	return out
}
func s99Strict(a []int64) bool {
	for i := 1; i < len(a); i++ {
		if a[i] <= a[i-1] {
			return false
		}
	}
	return true
}
func s99Groups(n, cap int) []int {
	if n == 0 {
		return []int{0}
	}
	g := (n + cap - 1) / cap
	out := make([]int, g)
	for i := range out {
		out[i] = n / g
		if i < n%g {
			out[i]++
		}
	}
	return out
}

type s99Page struct {
	keys, children []int64
	leaf           bool
	next           any
	min            int64
}

func s99Build(keys []int64, leaf, fan int) (al.Inputs, []s99Page) {
	pages := []s99Page{}
	level := []int64{}
	at := 0
	groups := s99Groups(len(keys), leaf)
	for i, n := range groups {
		p := s99Page{keys: append([]int64{}, keys[at:at+n]...), children: []int64{}, leaf: true}
		if n > 0 {
			p.min = p.keys[0]
		}
		if i+1 < len(groups) {
			p.next = int64(i + 1)
		}
		pages = append(pages, p)
		level = append(level, int64(i))
		at += n
	}
	for len(level) > 1 {
		next := []int64{}
		at = 0
		for _, n := range s99Groups(len(level), fan) {
			c := level[at : at+n]
			p := s99Page{keys: []int64{}, children: append([]int64{}, c...), min: pages[c[0]].min}
			for _, id := range c[1:] {
				p.keys = append(p.keys, pages[id].min)
			}
			next = append(next, int64(len(pages)))
			pages = append(pages, p)
			at += n
		}
		level = next
	}
	out := []any{}
	for i, p := range pages {
		out = append(out, al.Inputs{"id": int64(i), "leaf": p.leaf, "keys": s99Any(p.keys), "children": s99Any(p.children), "next": p.next})
	}
	return al.Inputs{"leaf_capacity": int64(leaf), "fanout": int64(fan), "root": level[0], "pages": out}, pages
}
func s99Tree(ctx context.Context, in al.Inputs) (any, error) {
	a, e := s99Ints(in["keys"], 0, 1024)
	if e != nil {
		return nil, e
	}
	l, L := s99Int(in, "leaf_capacity", 2, 64)
	f, F := s99Int(in, "fanout", 2, 16)
	if !L || !F || !s99Strict(a) {
		return s99Err(al.Invalid)
	}
	t, _ := s99Build(a, int(l), int(f))
	return t, nil
}
func s99Seek(ctx context.Context, in al.Inputs) (any, error) {
	t, T := in["tree"].(al.Inputs)
	lo, L := in["lower"].(int64)
	hi, H := in["upper"].(int64)
	if !T || !L || !H || lo > hi || len(t) != 4 {
		return s99Err(al.Invalid)
	}
	l, A := s99Int(t, "leaf_capacity", 2, 64)
	f, B := s99Int(t, "fanout", 2, 16)
	if !A || !B {
		return s99Err(al.Invalid)
	}
	raw, e := s99Rows(t["pages"], 1, 1024)
	if e != nil {
		return nil, e
	}
	keys := []int64{}
	for _, v := range raw {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 5 {
			return s99Err(al.Invalid)
		}
		leaf, ok := o["leaf"].(bool)
		if !ok {
			return s99Err(al.Invalid)
		}
		if leaf {
			a, e := s99Ints(o["keys"], 0, 64)
			if e != nil {
				return nil, e
			}
			keys = append(keys, a...)
			if len(keys) > 1024 {
				return s99Err(al.Limit)
			}
		}
	}
	if !s99Strict(keys) {
		return s99Err(al.Invalid)
	}
	expected, pages := s99Build(keys, int(l), int(f))
	a, e := json.Marshal(t)
	if e != nil {
		return s99Err(al.Invalid)
	}
	b, e := json.Marshal(expected)
	if e != nil || string(a) != string(b) {
		return s99Err(al.Invalid)
	}
	id := expected["root"].(int64)
	path := []any{}
	visited := []any{}
	result := []any{}
	for !pages[id].leaf {
		if ctx.Err() != nil {
			return s99Err(al.Canceled)
		}
		path = append(path, id)
		p := pages[id]
		j := sort.Search(len(p.keys), func(j int) bool { return p.keys[j] > lo })
		id = p.children[j]
	}
	for {
		if ctx.Err() != nil {
			return s99Err(al.Canceled)
		}
		visited = append(visited, id)
		p := pages[id]
		done := false
		for _, k := range p.keys {
			if k > hi {
				done = true
				break
			}
			if k >= lo {
				result = append(result, k)
			}
		}
		if done || p.next == nil {
			break
		}
		id = p.next.(int64)
	}
	return al.Inputs{"internal_path": path, "leaf_visits": visited, "keys": result}, nil
}

type s99Version struct {
	key, seq int64
	tomb     bool
	value    any
}

func s99Versions(v any) ([]s99Version, error) {
	raw, e := s99Rows(v, 0, 16)
	if e != nil {
		return nil, e
	}
	all := []s99Version{}
	seen := map[[2]int64]bool{}
	for _, r := range raw {
		a, e := s99Rows(r, 0, 256)
		if e != nil {
			return nil, e
		}
		if len(all)+len(a) > 1024 {
			return nil, al.Reject(al.Limit)
		}
		for i, v := range a {
			x, ok := v.(al.Inputs)
			if !ok || len(x) != 4 {
				return nil, al.Reject(al.Invalid)
			}
			k, K := x["key"].(int64)
			seq, S := s99Int(x, "sequence", 0, 1<<63-1)
			t, T := x["tombstone"].(bool)
			val, V := x["value"]
			if !K || !S || !T || !V {
				return nil, al.Reject(al.Invalid)
			}
			if t {
				if val != nil {
					return nil, al.Reject(al.Invalid)
				}
			} else {
				s, ok := val.(string)
				if !ok || len(s) > 128 || !utf8.ValidString(s) {
					return nil, al.Reject(al.Invalid)
				}
			}
			if i > 0 {
				p := all[len(all)-1]
				if k < p.key || k == p.key && seq >= p.seq {
					return nil, al.Reject(al.Invalid)
				}
			}
			pair := [2]int64{k, seq}
			if seen[pair] {
				return nil, al.Reject(al.Invalid)
			}
			seen[pair] = true
			all = append(all, s99Version{k, seq, t, val})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.key != b.key {
			return a.key < b.key
		}
		return a.seq > b.seq
	})
	return all, nil
}
func s99Row(v s99Version) al.Inputs {
	return al.Inputs{"key": v.key, "sequence": v.seq, "tombstone": v.tomb, "value": v.value}
}
func s99Visible(ctx context.Context, in al.Inputs) (any, error) {
	a, e := s99Versions(in["runs"])
	if e != nil {
		return nil, e
	}
	cut, C := s99Int(in, "cutoff", 0, 1<<63-1)
	if !C {
		return s99Err(al.Invalid)
	}
	out := []any{}
	seen := map[int64]bool{}
	for _, v := range a {
		if ctx.Err() != nil {
			return s99Err(al.Canceled)
		}
		if v.seq <= cut && !seen[v.key] {
			out = append(out, s99Row(v))
			seen[v.key] = true
		}
	}
	return al.Inputs{"visible": out}, nil
}
func s99Compact(ctx context.Context, in al.Inputs) (any, error) {
	a, e := s99Versions(in["runs"])
	if e != nil {
		return nil, e
	}
	pins, e := s99Ints(in["snapshots"], 0, 32)
	if e != nil {
		return nil, e
	}
	if !s99Strict(pins) || len(pins) > 0 && pins[0] < 0 {
		return s99Err(al.Invalid)
	}
	out := []any{}
	for i := 0; i < len(a); {
		if ctx.Err() != nil {
			return s99Err(al.Canceled)
		}
		j := i + 1
		for j < len(a) && a[j].key == a[i].key {
			j++
		}
		keep := map[int]bool{i: true}
		for _, p := range pins {
			at := i + sort.Search(j-i, func(k int) bool { return a[i+k].seq <= p })
			if at < j {
				keep[at] = true
			}
		}
		for k := i; k < j; k++ {
			if keep[k] || a[k].tomb {
				out = append(out, s99Row(a[k]))
			}
		}
		i = j
	}
	return al.Inputs{"retained": out, "removed_count": int64(len(a) - len(out)), "snapshots": s99Any(pins)}, nil
}
func s99Closure(ctx context.Context, in al.Inputs) (any, error) {
	raw, e := s99Rows(in["files"], 1, 128)
	if e != nil {
		return nil, e
	}
	start, A := s99Int(in, "start_ordinal", 0, int64(len(raw)-1))
	budget, B := s99Int(in, "maximum_bytes", 0, 1<<63-1)
	if !A || !B {
		return s99Err(al.Invalid)
	}
	type file struct{ l, lo, hi, bytes int64 }
	a := []file{}
	for _, v := range raw {
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 4 {
			return s99Err(al.Invalid)
		}
		l, L := s99Int(o, "level", 0, 8)
		lo, O := o["minimum"].(int64)
		hi, H := o["maximum"].(int64)
		sz, S := s99Int(o, "bytes", 0, 1<<63-1)
		if !L || !O || !H || !S || lo > hi {
			return s99Err(al.Invalid)
		}
		a = append(a, file{l, lo, hi, sz})
	}
	l := a[start].l
	if l == 8 {
		return s99Err(al.Invalid)
	}
	lo, hi := a[start].lo, a[start].hi
	selected := map[int]bool{int(start): true}
	for changed := true; changed; {
		if ctx.Err() != nil {
			return s99Err(al.Canceled)
		}
		changed = false
		for i, f := range a {
			if selected[i] || f.l != l && f.l != l+1 || f.hi < lo || f.lo > hi {
				continue
			}
			selected[i] = true
			lo = min(lo, f.lo)
			hi = max(hi, f.hi)
			changed = true
		}
	}
	out := []any{}
	total := new(big.Int)
	for i, f := range a {
		if selected[i] {
			out = append(out, int64(i))
			total.Add(total, big.NewInt(f.bytes))
		}
	}
	return al.Inputs{"selected": out, "minimum": lo, "maximum": hi, "total_bytes": total.String(), "fits_budget": total.Cmp(big.NewInt(budget)) <= 0}, nil
}
func s99BloomParams(in al.Inputs) (int, int, int64, bool) {
	w, A := s99Int(in, "width", 1, 4096)
	k, B := s99Int(in, "hash_count", 1, 8)
	salt, C := in["salt"].(int64)
	return int(w), int(k), salt, A && B && C
}
func s99BloomPos(v, salt int64, w, k int) []int {
	out := []int{}
	var b [17]byte
	binary.BigEndian.PutUint64(b[:8], uint64(salt))
	binary.BigEndian.PutUint64(b[8:16], uint64(v))
	for j := 0; j < k; j++ {
		b[16] = byte(j)
		s := sha256.New()
		s.Write([]byte("atomloom.storage.bloom.v1\x00"))
		s.Write(b[:])
		sum := s.Sum(nil)
		out = append(out, int(binary.BigEndian.Uint64(sum[:8])%uint64(w)))
	}
	return out
}
func s99BloomBuild(ctx context.Context, in al.Inputs) (any, error) {
	w, k, salt, ok := s99BloomParams(in)
	if !ok {
		return s99Err(al.Invalid)
	}
	a, e := s99Ints(in["keys"], 0, 1024)
	if e != nil {
		return nil, e
	}
	b := make([]byte, (w+7)/8)
	for _, v := range a {
		if ctx.Err() != nil {
			return s99Err(al.Canceled)
		}
		for _, j := range s99BloomPos(v, salt, w, k) {
			b[j/8] |= 1 << uint(j%8)
		}
	}
	return al.Inputs{"width": int64(w), "hash_count": int64(k), "salt": salt, "bits_base64": base64.StdEncoding.EncodeToString(b)}, nil
}
func s99BloomQuery(ctx context.Context, in al.Inputs) (any, error) {
	f, ok := in["filter"].(al.Inputs)
	if !ok || len(f) != 4 {
		return s99Err(al.Invalid)
	}
	w, k, salt, ok := s99BloomParams(f)
	s, S := f["bits_base64"].(string)
	if !ok || !S || len(s) > base64.StdEncoding.EncodedLen(512) {
		return s99Err(al.Invalid)
	}
	b, e := base64.StdEncoding.Strict().DecodeString(s)
	if e != nil || base64.StdEncoding.EncodeToString(b) != s || len(b) != (w+7)/8 || w%8 != 0 && b[len(b)-1]>>uint(w%8) != 0 {
		return s99Err(al.Invalid)
	}
	a, e := s99Ints(in["keys"], 0, 1024)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, v := range a {
		if ctx.Err() != nil {
			return s99Err(al.Canceled)
		}
		yes := true
		for _, j := range s99BloomPos(v, salt, w, k) {
			if b[j/8]&(1<<uint(j%8)) == 0 {
				yes = false
			}
		}
		out = append(out, al.Inputs{"key": v, "maybe_member": yes})
	}
	return al.Inputs{"results": out}, nil
}
func s99Mod(k int64, n int) int {
	v := k % int64(n)
	if v < 0 {
		v += int64(n)
	}
	return int(v)
}

type s99Slot struct {
	key      int64
	distance int
	used     bool
}

func s99Robin(ctx context.Context, in al.Inputs) (any, error) {
	count, C := s99Int(in, "slots", 1, 128)
	if !C {
		return s99Err(al.Invalid)
	}
	n := int(count)
	raw, e := s99Rows(in["operations"], 0, 256)
	if e != nil {
		return nil, e
	}
	table := make([]s99Slot, n)
	size := 0
	trace := []any{}
	search := func(k int64) (int, []any) {
		p := s99Mod(k, n)
		probes := []any{}
		for d := 0; d < n; d++ {
			i := (p + d) % n
			probes = append(probes, int64(i))
			s := table[i]
			if !s.used || s.distance < d {
				return -1, probes
			}
			if s.key == k {
				return i, probes
			}
		}
		return -1, probes
	}
	for ord, v := range raw {
		if ctx.Err() != nil {
			return s99Err(al.Canceled)
		}
		o, ok := v.(al.Inputs)
		if !ok || len(o) != 2 {
			return s99Err(al.Invalid)
		}
		op, O := o["op"].(string)
		k, K := o["key"].(int64)
		if !O || !K {
			return s99Err(al.Invalid)
		}
		found, probes := search(k)
		insert := []any{}
		shifts := []any{}
		var slot any
		status := ""
		if found >= 0 {
			slot = int64(found)
		}
		switch op {
		case "search":
			status = "missing"
			if found >= 0 {
				status = "found"
			}
		case "insert":
			if found >= 0 {
				status = "exists"
			} else if size == n {
				status = "full"
			} else {
				status = "inserted"
				x := s99Slot{k, 0, true}
				i := s99Mod(k, n)
				for step := 0; step < n; step++ {
					insert = append(insert, int64(i))
					if !table[i].used {
						table[i] = x
						break
					}
					if table[i].distance < x.distance {
						table[i], x = x, table[i]
					}
					x.distance++
					i = (i + 1) % n
				}
				size++
				for i, s := range table {
					if s.used && s.key == k {
						slot = int64(i)
						break
					}
				}
			}
		case "delete":
			status = "missing"
			if found >= 0 {
				status = "deleted"
				i := found
				table[i] = s99Slot{}
				for step := 0; step < n-1; step++ {
					j := (i + 1) % n
					x := table[j]
					if !x.used || x.distance == 0 {
						break
					}
					x.distance--
					table[i] = x
					table[j] = s99Slot{}
					shifts = append(shifts, al.Inputs{"key": x.key, "from": int64(j), "to": int64(i)})
					i = j
				}
				size--
			}
		default:
			return s99Err(al.Invalid)
		}
		trace = append(trace, al.Inputs{"ordinal": int64(ord), "status": status, "slot": slot, "search_probes": probes, "insert_probes": insert, "shifts": shifts})
	}
	out := []any{}
	for _, v := range table {
		if !v.used {
			out = append(out, nil)
		} else {
			out = append(out, al.Inputs{"key": v.key, "distance": int64(v.distance)})
		}
	}
	return al.Inputs{"slots": out, "trace": trace}, nil
}
func s99Linear(ctx context.Context, in al.Inputs) (any, error) {
	target, T := s99Int(in, "target_load", 1, 16)
	if !T {
		return s99Err(al.Invalid)
	}
	a, e := s99Ints(in["keys"], 0, 512)
	if e != nil {
		return nil, e
	}
	seen := map[int64]bool{}
	b := [][]int64{{}, {}}
	base, split := 2, 0
	trace := []any{}
	for i, k := range a {
		if ctx.Err() != nil {
			return s99Err(al.Canceled)
		}
		if seen[k] {
			return s99Err(al.Invalid)
		}
		seen[k] = true
		j := s99Mod(k, base)
		if j < split {
			j = s99Mod(k, base*2)
		}
		b[j] = append(b[j], k)
		var witness any
		if int64(i+1) > target*int64(len(b)) {
			if len(b) >= 256 {
				return s99Err(al.Limit)
			}
			old := b[split]
			b[split] = []int64{}
			b = append(b, []int64{})
			newID := split + base
			for _, v := range old {
				q := s99Mod(v, 2*base)
				b[q] = append(b[q], v)
			}
			witness = al.Inputs{"from": int64(split), "new_bucket": int64(newID)}
			split++
			if split == base {
				base *= 2
				split = 0
			}
		}
		trace = append(trace, al.Inputs{"ordinal": int64(i), "insert_bucket": int64(j), "split": witness})
	}
	out := []any{}
	for _, r := range b {
		out = append(out, s99Any(r))
	}
	return al.Inputs{"buckets": out, "base": int64(base), "split_pointer": int64(split), "trace": trace}, nil
}
func s99Merge(ctx context.Context, in al.Inputs) (any, error) {
	a, e := s99Ints(in["run_pages"], 0, 256)
	if e != nil {
		return nil, e
	}
	fan, F := s99Int(in, "fan_in", 2, 16)
	if !F {
		return s99Err(al.Invalid)
	}
	cur := []*big.Int{}
	for _, v := range a {
		if v <= 0 {
			return s99Err(al.Invalid)
		}
		cur = append(cur, big.NewInt(v))
	}
	passes := []any{}
	total := new(big.Int)
	for len(cur) > 1 {
		if ctx.Err() != nil {
			return s99Err(al.Canceled)
		}
		next := []*big.Int{}
		out := []any{}
		read := new(big.Int)
		for i := 0; i < len(cur); i += int(fan) {
			group := cur[i:min(i+int(fan), len(cur))]
			sum := new(big.Int)
			for _, v := range group {
				sum.Add(sum, v)
			}
			if len(group) > 1 {
				read.Add(read, sum)
			}
			next = append(next, sum)
			out = append(out, sum.String())
		}
		total.Add(total, read)
		passes = append(passes, al.Inputs{"runs": out, "read_pages": read.String(), "write_pages": read.String()})
		cur = next
	}
	return al.Inputs{"passes": passes, "total_read_pages": total.String(), "total_write_pages": total.String()}, nil
}
func s99Join(ctx context.Context, in al.Inputs) (any, error) {
	n, N := s99Int(in, "relation_count", 1, 8)
	if !N {
		return s99Err(al.Invalid)
	}
	size := 1 << uint(n)
	a, e := s99Ints(in["subset_cardinalities"], size-1, size-1)
	if e != nil {
		return nil, e
	}
	cards := make([]*big.Int, size)
	for i, v := range a {
		if v < 0 {
			return s99Err(al.Invalid)
		}
		cards[i+1] = big.NewInt(v)
	}
	cost := make([]*big.Int, size)
	split := make([]int, size)
	local := make([]*big.Int, size)
	for m := 1; m < size; m++ {
		if ctx.Err() != nil {
			return s99Err(al.Canceled)
		}
		if m&(m-1) == 0 {
			cost[m] = new(big.Int)
			continue
		}
		low := m & -m
		for l := (m - 1) & m; l > 0; l = (l - 1) & m {
			if l&low == 0 {
				continue
			}
			r := m ^ l
			w := new(big.Int).Mul(cards[l], cards[r])
			w.Add(w, cards[m])
			total := new(big.Int).Add(new(big.Int).Add(cost[l], cost[r]), w)
			if cost[m] == nil || total.Cmp(cost[m]) < 0 || total.Cmp(cost[m]) == 0 && l < split[m] {
				cost[m] = total
				split[m] = l
				local[m] = w
			}
		}
	}
	out := []any{}
	var emit func(int)
	emit = func(m int) {
		l := split[m]
		if l == 0 {
			return
		}
		r := m ^ l
		emit(l)
		emit(r)
		out = append(out, al.Inputs{"mask": int64(m), "left": int64(l), "right": int64(r), "local_work": local[m].String()})
	}
	emit(size - 1)
	return al.Inputs{"total_work": cost[size-1].String(), "joins": out}, nil
}
