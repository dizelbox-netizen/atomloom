package std

import (
	"context"
	"math/bits"
	"sort"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func registerRelationalSchemaWave58(r *al.Registry) error {
	fds := al.Ports{"fields": al.Array, "rules": al.Records}
	comps := al.Ports{"fields": al.Array, "rules": al.Records, "components": al.Array}
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "schema.enumerate_candidate_keys_fd", Version: "1.0.0", Inputs: fds, Output: al.Object, Effect: al.Pure}, Apply: fd58Keys},
		{Descriptor: al.Spec{Name: "schema.audit_normal_forms_fd", Version: "1.0.0", Inputs: fds, Output: al.Object, Effect: al.Pure}, Apply: fd58Normal},
		{Descriptor: al.Spec{Name: "schema.project_fd_minimal_determinants", Version: "1.0.0", Inputs: al.Ports{"fields": al.Array, "rules": al.Records, "selected": al.Array}, Output: al.Records, Effect: al.Pure}, Apply: fd58Project},
		{Descriptor: al.Spec{Name: "schema.audit_lossless_fd_decomposition", Version: "1.0.0", Inputs: comps, Output: al.Object, Effect: al.Pure}, Apply: fd58Lossless},
		{Descriptor: al.Spec{Name: "schema.audit_fd_dependency_preservation", Version: "1.0.0", Inputs: comps, Output: al.Object, Effect: al.Pure}, Apply: fd58Preserve},
		{Descriptor: al.Spec{Name: "schema.decompose_bcnf_fd", Version: "1.0.0", Inputs: fds, Output: al.Object, Effect: al.Pure}, Apply: fd58BCNF},
		{Descriptor: al.Spec{Name: "schema.synthesize_3nf_fd", Version: "1.0.0", Inputs: fds, Output: al.Object, Effect: al.Pure}, Apply: fd583NF},
		{Descriptor: al.Spec{Name: "records.audit_multivalued_dependency", Version: "1.0.0", Inputs: al.Ports{"fields": al.Array, "rows": al.Records, "determinant": al.Array, "dependent": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: fd58MVD},
		{Descriptor: al.Spec{Name: "records.audit_join_dependency", Version: "1.0.0", Inputs: al.Ports{"fields": al.Array, "rows": al.Records, "components": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: fd58Join},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

type fd58Rule struct{ lhs, rhs uint }
type fd58Model struct {
	fields   []string
	index    map[string]uint
	rules    []fd58Rule
	full     uint
	closures []uint
}

func fd58Fail(c al.Code) (any, error)        { return nil, al.Reject(c) }
func fd58Names(m fd58Model, mask uint) []any { return wave36Names(m.fields, mask) }
func fd58Start(ctx context.Context, in al.Inputs, n int) (fd58Model, error) {
	var m fd58Model
	if e := wave36Start(ctx, in, n); e != nil {
		return m, e
	}
	f, e := wave12Names(in["fields"], 12, false)
	if e != nil {
		return m, e
	}
	m.fields = f
	m.index = map[string]uint{}
	m.full = (1 << len(f)) - 1
	for i, k := range f {
		m.index[k] = 1 << i
	}
	return m, nil
}
func fd58Mask(m fd58Model, raw any, empty bool) (uint, error) {
	names, e := wave12Names(raw, len(m.fields), empty)
	if e != nil {
		return 0, e
	}
	var mask uint
	for _, name := range names {
		b := m.index[name]
		if b == 0 {
			return 0, al.Reject(al.Invalid)
		}
		mask |= b
	}
	return mask, nil
}
func fd58FDModel(ctx context.Context, in al.Inputs, n int) (fd58Model, error) {
	m, e := fd58Start(ctx, in, n)
	if e != nil {
		return m, e
	}
	rows, e := wave12Rows(in["rules"])
	if e != nil {
		return m, e
	}
	if len(rows) > 128 {
		return m, al.Reject(al.Limit)
	}
	seen := map[fd58Rule]bool{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return m, al.Reject(al.Canceled)
		}
		r := v.(al.Inputs)
		if len(r) != 2 {
			return m, al.Reject(al.Invalid)
		}
		lhs, e := fd58Mask(m, r["lhs"], true)
		if e != nil {
			return m, e
		}
		rhs, ok := r["rhs"].(string)
		b := m.index[rhs]
		if !ok || b == 0 {
			return m, al.Reject(al.Invalid)
		}
		rule := fd58Rule{lhs, b}
		if seen[rule] {
			return m, al.Reject(al.Conflict)
		}
		seen[rule] = true
		m.rules = append(m.rules, rule)
	}
	m.closures = make([]uint, m.full+1)
	for x := uint(0); x <= m.full; x++ {
		if ctx.Err() != nil {
			return m, al.Reject(al.Canceled)
		}
		m.closures[x] = fd58Closure(x, m.rules, -1)
	}
	return m, nil
}
func fd58Closure(seed uint, rules []fd58Rule, skip int) uint {
	for {
		old := seed
		for i, r := range rules {
			if i != skip && seed&r.lhs == r.lhs {
				seed |= r.rhs
			}
		}
		if old == seed {
			return seed
		}
	}
}
func fd58Ordered(mask uint) []uint {
	out := []uint{}
	for sub := mask; ; sub = (sub - 1) & mask {
		out = append(out, sub)
		if sub == 0 {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := bits.OnesCount(out[i]), bits.OnesCount(out[j])
		if a != b {
			return a < b
		}
		return out[i] < out[j]
	})
	return out
}
func fd58CandidateKeys(ctx context.Context, m fd58Model, rel uint) ([]uint, error) {
	keys := []uint{}
	for _, x := range fd58Ordered(rel) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if m.closures[x]&rel != rel {
			continue
		}
		minimal := true
		for _, k := range keys {
			if x&k == k {
				minimal = false
				break
			}
		}
		if minimal {
			keys = append(keys, x)
		}
	}
	return keys, nil
}
func fd58MaskList(m fd58Model, masks []uint) []any {
	out := []any{}
	for _, v := range masks {
		out = append(out, fd58Names(m, v))
	}
	return out
}
func fd58Keys(ctx context.Context, in al.Inputs) (any, error) {
	m, e := fd58FDModel(ctx, in, 2)
	if e != nil {
		return nil, e
	}
	keys, e := fd58CandidateKeys(ctx, m, m.full)
	if e != nil {
		return nil, e
	}
	var prime uint
	for _, k := range keys {
		prime |= k
	}
	return wave12Finish(ctx, al.Inputs{"keys": fd58MaskList(m, keys), "prime_fields": fd58Names(m, prime)})
}
func fd58Witness(m fd58Model, lhs, rhs uint) al.Inputs {
	return al.Inputs{"lhs": fd58Names(m, lhs), "rhs": m.fields[bits.TrailingZeros(rhs)]}
}
func fd58Normal(ctx context.Context, in al.Inputs) (any, error) {
	m, e := fd58FDModel(ctx, in, 2)
	if e != nil {
		return nil, e
	}
	keys, e := fd58CandidateKeys(ctx, m, m.full)
	if e != nil {
		return nil, e
	}
	var prime uint
	for _, key := range keys {
		prime |= key
	}
	var second, third, bcnf any
	for _, key := range keys {
		for _, x := range fd58Ordered(key) {
			if ctx.Err() != nil {
				return fd58Fail(al.Canceled)
			}
			if x == key {
				continue
			}
			rhs := m.closures[x] &^ prime
			if rhs != 0 && second == nil {
				w := fd58Witness(m, x, rhs&-rhs)
				w["key"] = fd58Names(m, key)
				second = w
			}
		}
	}
	for _, x := range fd58Ordered(m.full) {
		if ctx.Err() != nil {
			return fd58Fail(al.Canceled)
		}
		cl := m.closures[x]
		if cl == m.full {
			continue
		}
		rhs := cl &^ x
		if rhs != 0 && bcnf == nil {
			bcnf = fd58Witness(m, x, rhs&-rhs)
		}
		nonprime := rhs &^ prime
		if nonprime != 0 && third == nil {
			third = fd58Witness(m, x, nonprime&-nonprime)
		}
	}
	return wave12Finish(ctx, al.Inputs{"keys": fd58MaskList(m, keys), "prime_fields": fd58Names(m, prime), "second_normal_form": second == nil, "third_normal_form": third == nil, "bcnf": bcnf == nil, "second_witness": second, "third_witness": third, "bcnf_witness": bcnf})
}
func fd58Project(ctx context.Context, in al.Inputs) (any, error) {
	m, e := fd58FDModel(ctx, in, 3)
	if e != nil {
		return nil, e
	}
	rel, e := fd58Mask(m, in["selected"], false)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, x := range fd58Ordered(rel) {
		if ctx.Err() != nil {
			return fd58Fail(al.Canceled)
		}
		available := m.closures[x] & rel &^ x
		for rest := available; rest != 0; rest &= rest - 1 {
			b := rest & -rest
			minimal := true
			for bitsLeft := x; bitsLeft != 0; bitsLeft &= bitsLeft - 1 {
				if m.closures[x&^(bitsLeft&-bitsLeft)]&b != 0 {
					minimal = false
					break
				}
			}
			if minimal {
				if len(out) >= 2048 {
					return fd58Fail(al.Limit)
				}
				out = append(out, fd58Witness(m, x, b))
			}
		}
	}
	return wave12Finish(ctx, out)
}
func fd58Components(m fd58Model, raw any) ([]uint, error) {
	a, ok := raw.([]any)
	if !ok || len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > 16 {
		return nil, al.Reject(al.Limit)
	}
	seen := map[uint]bool{}
	out := []uint{}
	var union uint
	for _, v := range a {
		x, e := fd58Mask(m, v, false)
		if e != nil {
			return nil, e
		}
		if seen[x] {
			return nil, al.Reject(al.Conflict)
		}
		seen[x] = true
		out = append(out, x)
		union |= x
	}
	if union != m.full {
		return nil, al.Reject(al.Invalid)
	}
	return out, nil
}
func fd58Lossless(ctx context.Context, in al.Inputs) (any, error) {
	m, e := fd58FDModel(ctx, in, 3)
	if e != nil {
		return nil, e
	}
	cs, e := fd58Components(m, in["components"])
	if e != nil {
		return nil, e
	}
	n := len(m.fields)
	// Distinguished column labels 0..n-1, one fresh symbol for each absent cell.
	parent := make([]int, n+len(cs)*n)
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			i = parent[i]
		}
		return i
	}
	rows := make([][]int, len(cs))
	for i, c := range cs {
		rows[i] = make([]int, n)
		for j := 0; j < n; j++ {
			if c&(1<<j) != 0 {
				rows[i][j] = j
			} else {
				rows[i][j] = n + i*n + j
			}
		}
	}
	merges := int64(0)
	for {
		old := merges
		for _, rule := range m.rules {
			rhs := bits.TrailingZeros(rule.rhs)
			for i := 0; i < len(rows); i++ {
				for j := i + 1; j < len(rows); j++ {
					if ctx.Err() != nil {
						return fd58Fail(al.Canceled)
					}
					same := true
					for left := rule.lhs; left != 0; left &= left - 1 {
						k := bits.TrailingZeros(left)
						if find(rows[i][k]) != find(rows[j][k]) {
							same = false
							break
						}
					}
					if !same {
						continue
					}
					x, y := find(rows[i][rhs]), find(rows[j][rhs])
					if x != y {
						if x > y {
							x, y = y, x
						}
						parent[y] = x
						merges++
					}
				}
			}
		}
		if merges == old {
			break
		}
	}
	var witness any
	for i, row := range rows {
		ok := true
		for j, v := range row {
			if find(v) != j {
				ok = false
				break
			}
		}
		if ok {
			witness = int64(i)
			break
		}
	}
	return wave12Finish(ctx, al.Inputs{"lossless": witness != nil, "witness_component": witness, "merges": merges})
}
func fd58Preserve(ctx context.Context, in al.Inputs) (any, error) {
	m, e := fd58FDModel(ctx, in, 3)
	if e != nil {
		return nil, e
	}
	cs, e := fd58Components(m, in["components"])
	if e != nil {
		return nil, e
	}
	out := []any{}
	all := true
	for i, r := range m.rules {
		z := r.lhs
		for {
			if ctx.Err() != nil {
				return fd58Fail(al.Canceled)
			}
			old := z
			for _, c := range cs {
				z |= m.closures[z&c] & c
			}
			if old == z {
				break
			}
		}
		ok := z&r.rhs != 0
		all = all && ok
		out = append(out, al.Inputs{"rule_ordinal": int64(i), "preserved": ok, "reachable": fd58Names(m, z)})
	}
	return wave12Finish(ctx, al.Inputs{"preserved": all, "rules": out})
}
func fd58BCNF(ctx context.Context, in al.Inputs) (any, error) {
	m, e := fd58FDModel(ctx, in, 2)
	if e != nil {
		return nil, e
	}
	out := []uint{}
	trace := []any{}
	seen := map[uint]bool{}
	var split func(uint) error
	split = func(rel uint) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		if seen[rel] {
			return nil
		}
		seen[rel] = true
		for _, x := range fd58Ordered(rel) {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			cl := m.closures[x] & rel
			y := cl &^ x
			if y == 0 || cl == rel {
				continue
			}
			if len(trace) >= 32 {
				return al.Reject(al.Limit)
			}
			a, b := cl, rel&^y
			trace = append(trace, al.Inputs{"parent": fd58Names(m, rel), "determinant": fd58Names(m, x), "dependent": fd58Names(m, y), "left": fd58Names(m, a), "right": fd58Names(m, b)})
			if e := split(a); e != nil {
				return e
			}
			return split(b)
		}
		if len(out) >= 16 {
			return al.Reject(al.Limit)
		}
		out = append(out, rel)
		return nil
	}
	if e := split(m.full); e != nil {
		return nil, e
	}
	return wave12Finish(ctx, al.Inputs{"components": fd58MaskList(m, out), "splits": trace})
}
func fd583NF(ctx context.Context, in al.Inputs) (any, error) {
	m, e := fd58FDModel(ctx, in, 2)
	if e != nil {
		return nil, e
	}
	rules := append([]fd58Rule{}, m.rules...)
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].lhs != rules[j].lhs {
			return rules[i].lhs < rules[j].lhs
		}
		return rules[i].rhs < rules[j].rhs
	})
	for i := range rules {
		for left := rules[i].lhs; left != 0; left &= left - 1 {
			if ctx.Err() != nil {
				return fd58Fail(al.Canceled)
			}
			b := left & -left
			if fd58Closure(rules[i].lhs&^b, rules, -1)&rules[i].rhs != 0 {
				rules[i].lhs &^= b
			}
		}
	}
	for i := 0; i < len(rules); {
		if ctx.Err() != nil {
			return fd58Fail(al.Canceled)
		}
		r := rules[i]
		if fd58Closure(r.lhs, rules, i)&r.rhs != 0 {
			rules = append(rules[:i], rules[i+1:]...)
		} else {
			i++
		}
	}
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].lhs != rules[j].lhs {
			return rules[i].lhs < rules[j].lhs
		}
		return rules[i].rhs < rules[j].rhs
	})
	cover := []any{}
	groups := map[uint]uint{}
	for _, r := range rules {
		cover = append(cover, fd58Witness(m, r.lhs, r.rhs))
		groups[r.lhs] |= r.rhs
	}
	unique := map[uint]bool{}
	for x, y := range groups {
		unique[x|y] = true
	}
	cs := []uint{}
	for x := range unique {
		sub := false
		for y := range unique {
			if x != y && x&y == x {
				sub = true
				break
			}
		}
		if !sub {
			cs = append(cs, x)
		}
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i] < cs[j] })
	keys, e := fd58CandidateKeys(ctx, m, m.full)
	if e != nil {
		return nil, e
	}
	covered := false
	for _, c := range cs {
		for _, k := range keys {
			if c&k == k {
				covered = true
			}
		}
	}
	if !covered {
		cs = append(cs, keys[0])
	}
	if len(cs) > 16 {
		return fd58Fail(al.Limit)
	}
	return wave12Finish(ctx, al.Inputs{"components": fd58MaskList(m, cs), "cover": cover, "added_key_component": !covered})
}

func fd58Records(ctx context.Context, in al.Inputs, n int) (fd58Model, [][]any, error) {
	m, e := fd58Start(ctx, in, n)
	if e != nil {
		return m, nil, e
	}
	rows, e := wave12Rows(in["rows"])
	if e != nil {
		return m, nil, e
	}
	if len(rows) > 256 {
		return m, nil, al.Reject(al.Limit)
	}
	for _, v := range rows {
		if ctx.Err() != nil {
			return m, nil, al.Reject(al.Canceled)
		}
		if len(v.(al.Inputs)) != len(m.fields) {
			return m, nil, al.Reject(al.Invalid)
		}
	}
	vals, e := wave36FieldValues(ctx, in["rows"], m.fields)
	if e != nil {
		return m, nil, e
	}
	seen := map[string][]any{}
	for _, v := range vals {
		if ctx.Err() != nil {
			return m, nil, al.Reject(al.Canceled)
		}
		for _, scalar := range v {
			if text, ok := scalar.(string); ok && !utf8.ValidString(text) {
				return m, nil, al.Reject(al.Invalid)
			}
		}
		seen[wave36Key(v)] = v
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([][]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, seen[k])
	}
	return m, out, nil
}
func fd58Record(m fd58Model, row []any) al.Inputs {
	r := al.Inputs{}
	for i, k := range m.fields {
		r[k] = row[i]
	}
	return r
}
func fd58MaskedKey(row []any, m uint) string { return wave36Key(wave36MaskValues(row, m)) }
func fd58SortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

type fd58MVDGroup struct {
	ys, zs map[string][]any
	seen   map[string]map[string]bool
	count  int64
}

func fd58MVD(ctx context.Context, in al.Inputs) (any, error) {
	m, rows, e := fd58Records(ctx, in, 4)
	if e != nil {
		return nil, e
	}
	x, e := fd58Mask(m, in["determinant"], true)
	if e != nil {
		return nil, e
	}
	y, e := fd58Mask(m, in["dependent"], false)
	if e != nil {
		return nil, e
	}
	z := m.full &^ (x | y)
	if x&y != 0 || z == 0 {
		return fd58Fail(al.Invalid)
	}
	groups := map[string]*fd58MVDGroup{}
	for _, r := range rows {
		if ctx.Err() != nil {
			return fd58Fail(al.Canceled)
		}
		kx, ky, kz := fd58MaskedKey(r, x), fd58MaskedKey(r, y), fd58MaskedKey(r, z)
		g := groups[kx]
		if g == nil {
			g = &fd58MVDGroup{ys: map[string][]any{}, zs: map[string][]any{}, seen: map[string]map[string]bool{}}
			groups[kx] = g
		}
		g.ys[ky] = r
		g.zs[kz] = r
		if g.seen[ky] == nil {
			g.seen[ky] = map[string]bool{}
		}
		g.seen[ky][kz] = true
		g.count++
	}
	var required int64
	var witness any
	for _, key := range fd58SortedKeys(groups) {
		if ctx.Err() != nil {
			return fd58Fail(al.Canceled)
		}
		g := groups[key]
		n := int64(len(g.ys)) * int64(len(g.zs))
		required += n
		if n == g.count || witness != nil {
			continue
		}
		for _, ky := range fd58SortedKeys(g.ys) {
			for _, kz := range fd58SortedKeys(g.zs) {
				if ctx.Err() != nil {
					return fd58Fail(al.Canceled)
				}
				if g.seen[ky][kz] {
					continue
				}
				row := append([]any(nil), g.ys[ky]...)
				for i := range row {
					if z&(1<<i) != 0 {
						row[i] = g.zs[kz][i]
					}
				}
				witness = fd58Record(m, row)
				break
			}
			if witness != nil {
				break
			}
		}
	}
	count := int64(len(rows))
	return wave12Finish(ctx, al.Inputs{"satisfied": count == required, "source_distinct_count": count, "required_distinct_count": required, "missing_count": required - count, "missing_witness": witness})
}
func fd58Join(ctx context.Context, in al.Inputs) (any, error) {
	m, rows, e := fd58Records(ctx, in, 3)
	if e != nil {
		return nil, e
	}
	cs, e := fd58Components(m, in["components"])
	if e != nil {
		return nil, e
	}
	const capRows = 32768
	source := map[string]bool{}
	for _, r := range rows {
		source[wave36Key(r)] = true
	}
	current := [][]any{make([]any, len(m.fields))}
	var known uint
	for _, c := range cs {
		if ctx.Err() != nil {
			return fd58Fail(al.Canceled)
		}
		proj := map[string][]any{}
		for _, row := range rows {
			if ctx.Err() != nil {
				return fd58Fail(al.Canceled)
			}
			proj[fd58MaskedKey(row, c)] = row
		}
		shared := c & known
		index := map[string][][]any{}
		for _, k := range fd58SortedKeys(proj) {
			r := proj[k]
			key := fd58MaskedKey(r, shared)
			index[key] = append(index[key], r)
		}
		next := [][]any{}
		for _, before := range current {
			if ctx.Err() != nil {
				return fd58Fail(al.Canceled)
			}
			for _, after := range index[fd58MaskedKey(before, shared)] {
				if ctx.Err() != nil {
					return fd58Fail(al.Canceled)
				}
				if len(next) >= capRows {
					return fd58Fail(al.Limit)
				}
				joined := append([]any(nil), before...)
				for i := range joined {
					if c&(1<<i) != 0 {
						joined[i] = after[i]
					}
				}
				next = append(next, joined)
			}
		}
		current = next
		known |= c
	}
	var witness any
	for _, row := range current {
		if ctx.Err() != nil {
			return fd58Fail(al.Canceled)
		}
		if !source[wave36Key(row)] {
			witness = fd58Record(m, row)
			break
		}
	}
	count, joined := int64(len(rows)), int64(len(current))
	return wave12Finish(ctx, al.Inputs{"lossless": count == joined, "source_distinct_count": count, "join_distinct_count": joined, "spurious_count": joined - count, "spurious_witness": witness})
}
