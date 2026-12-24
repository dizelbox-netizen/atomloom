package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
)

func registerTensorWave85(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"tensor.audit_signed_strided_view_int", al.Ports{"shape": al.Array, "strides": al.Array, "offset": al.Int, "storage_count": al.Int}, w85Audit},
		{"tensor.materialize_signed_strided_view_int", al.Ports{"shape": al.Array, "strides": al.Array, "offset": al.Int, "storage": al.Array}, w85Materialize},
		{"tensor.contract_labeled_dense_int", al.Ports{"left": al.Object, "right": al.Object, "output_labels": al.Array}, w85Dense},
		{"tensor.coalesce_sparse_coordinates_int", al.Ports{"shape": al.Array, "entries": al.Array}, w85Coalesce},
		{"tensor.contract_labeled_sparse_int", al.Ports{"left": al.Object, "right": al.Object, "output_labels": al.Array}, w85Sparse},
		{"tensor.plan_rectangular_chunks_with_halo_int", al.Ports{"shape": al.Array, "chunk_shape": al.Array, "halo": al.Array}, w85Chunks},
		{"tensor.stitch_rectangular_chunk_cores_int", al.Ports{"shape": al.Array, "chunks": al.Array}, w85Stitch},
		{"tensor.scatter_coordinate_reduce_int", al.Ports{"shape": al.Array, "entries": al.Array, "reducer": al.String}, w85Scatter},
		{"tensor.scan_axis_exact_int", al.Ports{"shape": al.Array, "values": al.Array, "axis": al.Int}, w85Scan},
		{"tensor.reduce_ragged_offset_segments_int", al.Ports{"offsets": al.Array, "values": al.Array, "reducer": al.String}, w85Ragged},
		{"tensor.query_summed_rectangles_int", al.Ports{"shape": al.Array, "values": al.Array, "queries": al.Array}, w85Rects},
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

const w85Cap = 16384

func w85Array(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w85Ints(v any, cap int) ([]int64, error) {
	a, e := w85Array(v, cap)
	if e != nil {
		return nil, e
	}
	o := make([]int64, len(a))
	for i, x := range a {
		n, ok := x.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		o[i] = n
	}
	return o, nil
}
func w85Shape(v any) ([]int, int, error) {
	a, e := w85Ints(v, 6)
	if e != nil {
		return nil, 0, e
	}
	s := make([]int, len(a))
	n := 1
	for i, d := range a {
		if d <= 0 {
			return nil, 0, al.Reject(al.Invalid)
		}
		if d > w85Cap || n > w85Cap/int(d) {
			return nil, 0, al.Reject(al.Limit)
		}
		s[i] = int(d)
		n *= int(d)
	}
	return s, n, nil
}
func w85Coord(v any, s []int, edge bool) ([]int, error) {
	a, e := w85Ints(v, 6)
	if e != nil {
		return nil, e
	}
	if len(a) != len(s) {
		return nil, al.Reject(al.Invalid)
	}
	o := make([]int, len(a))
	for i, x := range a {
		if x < 0 || x > int64(s[i]) || (!edge && x == int64(s[i])) {
			return nil, al.Reject(al.Invalid)
		}
		o[i] = int(x)
	}
	return o, nil
}
func w85ID(c, s []int) int {
	n := 0
	for i, x := range c {
		n = n*s[i] + x
	}
	return n
}
func w85C(n int, s []int) []int {
	a := make([]int, len(s))
	for i := len(s) - 1; i >= 0; i-- {
		a[i] = n % s[i]
		n /= s[i]
	}
	return a
}
func w85Out(a []int) []any {
	o := make([]any, len(a))
	for i, x := range a {
		o[i] = int64(x)
	}
	return o
}
func w85Prod(s []int) int {
	p := 1
	for _, x := range s {
		p *= x
	}
	return p
}
func w85Obj(v any, keys ...string) (al.Inputs, error) {
	o, ok := v.(al.Inputs)
	if !ok || len(o) != len(keys) {
		return nil, al.Reject(al.Invalid)
	}
	for _, k := range keys {
		if _, ok := o[k]; !ok {
			return nil, al.Reject(al.Invalid)
		}
	}
	return o, nil
}
func w85Big(v any) (*big.Int, error) {
	if n, ok := v.(int64); ok {
		return big.NewInt(n), nil
	}
	s, ok := v.(string)
	if !ok || len(s) > 129 || len(s) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	n, ok := new(big.Int).SetString(s, 10)
	if !ok || n.String() != s {
		return nil, al.Reject(al.Invalid)
	}
	return n, nil
}
func w85Values(v any, n int) ([]*big.Int, error) {
	a, e := w85Array(v, w85Cap)
	if e != nil {
		return nil, e
	}
	if len(a) != n {
		return nil, al.Reject(al.Invalid)
	}
	r := make([]*big.Int, n)
	for i, x := range a {
		r[i], e = w85Big(x)
		if e != nil {
			return nil, e
		}
	}
	return r, nil
}
func w85Zeros(n int) []*big.Int {
	r := make([]*big.Int, n)
	for i := range r {
		r[i] = new(big.Int)
	}
	return r
}
func w85Strings(r []*big.Int) []any {
	a := make([]any, len(r))
	for i, x := range r {
		a[i] = x.String()
	}
	return a
}
func w85View(ctx context.Context, in al.Inputs, count int64) (al.Inputs, []int, error) {
	s, n, e := w85Shape(in["shape"])
	if e != nil {
		return nil, nil, e
	}
	str, e := w85Ints(in["strides"], 6)
	if e != nil {
		return nil, nil, e
	}
	off, ok := in["offset"].(int64)
	if !ok || len(str) != len(s) || count < 0 {
		return nil, nil, al.Reject(al.Invalid)
	}
	if count > w85Cap {
		return nil, nil, al.Reject(al.Limit)
	}
	idx := make([]int, n)
	seen := map[int]int{}
	var alias any
	lo, hi := count, int64(-1)
	valid := true
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, nil, al.Reject(al.Canceled)
		}
		v := big.NewInt(off)
		for j, x := range w85C(i, s) {
			v.Add(v, new(big.Int).Mul(big.NewInt(int64(x)), big.NewInt(str[j])))
		}
		if !v.IsInt64() || v.Sign() < 0 || v.Cmp(big.NewInt(count)) >= 0 {
			valid = false
			continue
		}
		k := int(v.Int64())
		idx[i] = k
		lo = min(lo, int64(k))
		hi = max(hi, int64(k))
		if first, ok := seen[k]; ok {
			if alias == nil {
				alias = al.Inputs{"first": w85Out(w85C(first, s)), "second": w85Out(w85C(i, s)), "storage_index": int64(k)}
			}
		} else {
			seen[k] = i
		}
	}
	r := al.Inputs{"in_bounds": valid, "non_aliasing": false, "minimum_index": nil, "maximum_index": nil, "alias": nil}
	if valid {
		r["non_aliasing"] = alias == nil
		r["minimum_index"] = lo
		r["maximum_index"] = hi
		r["alias"] = alias
	}
	return r, idx, nil
}
func w85Audit(ctx context.Context, in al.Inputs) (any, error) {
	n, ok := in["storage_count"].(int64)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	r, _, e := w85View(ctx, in, n)
	return r, e
}
func w85Materialize(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w85Array(in["storage"], w85Cap)
	if e != nil {
		return nil, e
	}
	vals, e := w85Values(in["storage"], len(a))
	if e != nil {
		return nil, e
	}
	r, ix, e := w85View(ctx, in, int64(len(a)))
	if e != nil {
		return nil, e
	}
	if !r["in_bounds"].(bool) {
		return nil, al.Reject(al.Invalid)
	}
	v := make([]any, len(ix))
	for i, k := range ix {
		v[i] = vals[k].String()
	}
	return al.Inputs{"shape": in["shape"], "values": v}, nil
}
func w85Labels(v any) ([]string, error) {
	a, e := w85Array(v, 6)
	if e != nil {
		return nil, e
	}
	r := make([]string, len(a))
	seen := map[string]bool{}
	for i, x := range a {
		s, ok := x.(string)
		if !ok || len(s) == 0 || len(s) > 16 || seen[s] {
			return nil, al.Reject(al.Invalid)
		}
		for _, c := range s {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
				return nil, al.Reject(al.Invalid)
			}
		}
		seen[s] = true
		r[i] = s
	}
	return r, nil
}

type w85Tensor struct {
	s      []int
	l      []string
	v      []*big.Int
	sparse map[int]*big.Int
}

func w85TensorParse(v any, sparse bool) (w85Tensor, error) {
	k := "values"
	if sparse {
		k = "entries"
	}
	o, e := w85Obj(v, "shape", "labels", k)
	if e != nil {
		return w85Tensor{}, e
	}
	s, n, e := w85Shape(o["shape"])
	if e != nil {
		return w85Tensor{}, e
	}
	l, e := w85Labels(o["labels"])
	if e != nil {
		return w85Tensor{}, e
	}
	if len(l) != len(s) {
		return w85Tensor{}, al.Reject(al.Invalid)
	}
	t := w85Tensor{s: s, l: l}
	if sparse {
		t.sparse, e = w85Entries(o[k], s, "sum")
	} else {
		t.v, e = w85Values(o[k], n)
	}
	return t, e
}
func w85Axes(a, b w85Tensor, v any) ([]string, []int, []string, []int, error) {
	out, e := w85Labels(v)
	if e != nil {
		return nil, nil, nil, nil, e
	}
	dims := map[string]int{}
	all := []string{}
	for _, t := range []w85Tensor{a, b} {
		for i, l := range t.l {
			if d, ok := dims[l]; ok {
				if d != t.s[i] {
					return nil, nil, nil, nil, al.Reject(al.Invalid)
				}
			} else {
				dims[l] = t.s[i]
				all = append(all, l)
			}
		}
	}
	os := make([]int, len(out))
	for i, l := range out {
		d, ok := dims[l]
		if !ok {
			return nil, nil, nil, nil, al.Reject(al.Invalid)
		}
		os[i] = d
	}
	n := 1
	for _, d := range os {
		if n > w85Cap/d {
			return nil, nil, nil, nil, al.Reject(al.Limit)
		}
		n *= d
	}
	as := make([]int, len(all))
	for i, l := range all {
		as[i] = dims[l]
	}
	return out, os, all, as, nil
}
func w85Project(labels []string, env map[string]int) []int {
	r := make([]int, len(labels))
	for i, l := range labels {
		r[i] = env[l]
	}
	return r
}
func w85Dense(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w85TensorParse(in["left"], false)
	if e != nil {
		return nil, e
	}
	b, e := w85TensorParse(in["right"], false)
	if e != nil {
		return nil, e
	}
	out, os, all, as, e := w85Axes(a, b, in["output_labels"])
	if e != nil {
		return nil, e
	}
	n := 1
	for _, d := range as {
		if n > 262144/d {
			return nil, al.Reject(al.Limit)
		}
		n *= d
	}
	v := w85Zeros(w85Prod(os))
	env := map[string]int{}
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		c := w85C(i, as)
		for j, l := range all {
			env[l] = c[j]
		}
		x := a.v[w85ID(w85Project(a.l, env), a.s)]
		y := b.v[w85ID(w85Project(b.l, env), b.s)]
		k := w85ID(w85Project(out, env), os)
		v[k].Add(v[k], new(big.Int).Mul(x, y))
	}
	return al.Inputs{"shape": w85Out(os), "labels": in["output_labels"], "values": w85Strings(v)}, nil
}
func w85Entries(v any, s []int, mode string) (map[int]*big.Int, error) {
	a, e := w85Array(v, w85Cap)
	if e != nil {
		return nil, e
	}
	if mode != "sum" && mode != "min" && mode != "max" && mode != "error" {
		return nil, al.Reject(al.Invalid)
	}
	m := map[int]*big.Int{}
	for _, x := range a {
		o, e := w85Obj(x, "coordinate", "value")
		if e != nil {
			return nil, e
		}
		c, e := w85Coord(o["coordinate"], s, false)
		if e != nil {
			return nil, e
		}
		v, e := w85Big(o["value"])
		if e != nil {
			return nil, e
		}
		k := w85ID(c, s)
		if p, ok := m[k]; ok {
			switch mode {
			case "error":
				return nil, al.Reject(al.Invalid)
			case "sum":
				p.Add(p, v)
			case "min":
				if p.Cmp(v) > 0 {
					m[k] = v
				}
			case "max":
				if p.Cmp(v) < 0 {
					m[k] = v
				}
			}
		} else {
			m[k] = v
		}
	}
	return m, nil
}
func w85EntryOut(m map[int]*big.Int, s []int, zero bool) []any {
	keys := make([]int, 0, len(m))
	for k, v := range m {
		if zero || v.Sign() != 0 {
			keys = append(keys, k)
		}
	}
	sort.Ints(keys)
	r := make([]any, 0, len(keys))
	for _, k := range keys {
		r = append(r, al.Inputs{"coordinate": w85Out(w85C(k, s)), "value": m[k].String()})
	}
	return r
}
func w85Coalesce(ctx context.Context, in al.Inputs) (any, error) {
	s, _, e := w85Shape(in["shape"])
	if e != nil {
		return nil, e
	}
	m, e := w85Entries(in["entries"], s, "sum")
	if e != nil {
		return nil, e
	}
	return al.Inputs{"shape": w85Out(s), "entries": w85EntryOut(m, s, false)}, nil
}
func w85Sparse(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w85TensorParse(in["left"], true)
	if e != nil {
		return nil, e
	}
	b, e := w85TensorParse(in["right"], true)
	if e != nil {
		return nil, e
	}
	out, os, _, _, e := w85Axes(a, b, in["output_labels"])
	if e != nil {
		return nil, e
	}
	if len(a.sparse) > 0 && len(b.sparse) > 262144/len(a.sparse) {
		return nil, al.Reject(al.Limit)
	}
	m := map[int]*big.Int{}
	for i, x := range a.sparse {
		env := map[string]int{}
		for j, l := range a.l {
			env[l] = w85C(i, a.s)[j]
		}
		for j, y := range b.sparse {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			c := w85C(j, b.s)
			valid := true
			for k, l := range b.l {
				if v, ok := env[l]; ok && v != c[k] {
					valid = false
					break
				}
			}
			if !valid {
				continue
			}
			all := map[string]int{}
			for l, v := range env {
				all[l] = v
			}
			for k, l := range b.l {
				all[l] = c[k]
			}
			k := w85ID(w85Project(out, all), os)
			if m[k] == nil {
				m[k] = new(big.Int)
			}
			m[k].Add(m[k], new(big.Int).Mul(x, y))
		}
	}
	return al.Inputs{"shape": w85Out(os), "labels": in["output_labels"], "entries": w85EntryOut(m, os, false)}, nil
}
func w85Chunks(ctx context.Context, in al.Inputs) (any, error) {
	s, _, e := w85Shape(in["shape"])
	if e != nil {
		return nil, e
	}
	c, _, e := w85Shape(in["chunk_shape"])
	if e != nil {
		return nil, e
	}
	h, e := w85Ints(in["halo"], 6)
	if e != nil {
		return nil, e
	}
	if len(s) != len(c) || len(s) != len(h) {
		return nil, al.Reject(al.Invalid)
	}
	g := make([]int, len(s))
	for i, x := range s {
		if h[i] < 0 || h[i] > w85Cap {
			return nil, al.Reject(al.Invalid)
		}
		g[i] = (x + c[i] - 1) / c[i]
	}
	n := w85Prod(g)
	if n > 4096 {
		return nil, al.Reject(al.Limit)
	}
	r := make([]any, n)
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := w85C(i, g)
		lo, hi, hl, hh := make([]int, len(s)), make([]int, len(s)), make([]int, len(s)), make([]int, len(s))
		for j, x := range p {
			lo[j] = x * c[j]
			hi[j] = min(s[j], lo[j]+c[j])
			hl[j] = max(0, lo[j]-int(h[j]))
			hh[j] = min(s[j], hi[j]+int(h[j]))
		}
		r[i] = al.Inputs{"core_start": w85Out(lo), "core_end": w85Out(hi), "halo_start": w85Out(hl), "halo_end": w85Out(hh)}
	}
	return al.Inputs{"shape": w85Out(s), "chunks": r}, nil
}
func w85Box(o al.Inputs, s []int) ([]int, []int, []int, error) {
	lo, e := w85Coord(o["start"], s, true)
	if e != nil {
		return nil, nil, nil, e
	}
	hi, e := w85Coord(o["end"], s, true)
	if e != nil {
		return nil, nil, nil, e
	}
	d := make([]int, len(s))
	for j := range s {
		if hi[j] <= lo[j] {
			return nil, nil, nil, al.Reject(al.Invalid)
		}
		d[j] = hi[j] - lo[j]
	}
	return lo, hi, d, nil
}
func w85Stitch(ctx context.Context, in al.Inputs) (any, error) {
	s, n, e := w85Shape(in["shape"])
	if e != nil {
		return nil, e
	}
	a, e := w85Array(in["chunks"], 4096)
	if e != nil {
		return nil, e
	}
	v := make([]*big.Int, n)
	for _, x := range a {
		o, e := w85Obj(x, "start", "end", "values")
		if e != nil {
			return nil, e
		}
		lo, _, d, e := w85Box(o, s)
		if e != nil {
			return nil, e
		}
		vv, e := w85Values(o["values"], w85Prod(d))
		if e != nil {
			return nil, e
		}
		for i, x := range vv {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			c := w85C(i, d)
			for j := range c {
				c[j] += lo[j]
			}
			k := w85ID(c, s)
			if v[k] != nil {
				return nil, al.Reject(al.Invalid)
			}
			v[k] = x
		}
	}
	for _, x := range v {
		if x == nil {
			return nil, al.Reject(al.Invalid)
		}
	}
	return al.Inputs{"shape": w85Out(s), "values": w85Strings(v)}, nil
}
func w85Scatter(ctx context.Context, in al.Inputs) (any, error) {
	s, n, e := w85Shape(in["shape"])
	if e != nil {
		return nil, e
	}
	mode, ok := in["reducer"].(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	m, e := w85Entries(in["entries"], s, mode)
	if e != nil {
		return nil, e
	}
	r := make([]any, n)
	for k, v := range m {
		r[k] = v.String()
	}
	return al.Inputs{"shape": w85Out(s), "values": r, "touched": int64(len(m))}, nil
}
func w85Scan(ctx context.Context, in al.Inputs) (any, error) {
	s, n, e := w85Shape(in["shape"])
	if e != nil {
		return nil, e
	}
	a, ok := in["axis"].(int64)
	if !ok || a < 0 || a >= int64(len(s)) {
		return nil, al.Reject(al.Invalid)
	}
	v, e := w85Values(in["values"], n)
	if e != nil {
		return nil, e
	}
	stride := w85Prod(s[int(a)+1:])
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if (i/stride)%s[a] != 0 {
			v[i].Add(v[i], v[i-stride])
		}
	}
	return al.Inputs{"shape": w85Out(s), "values": w85Strings(v)}, nil
}
func w85Ragged(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w85Array(in["values"], w85Cap)
	if e != nil {
		return nil, e
	}
	v, e := w85Values(in["values"], len(a))
	if e != nil {
		return nil, e
	}
	o, e := w85Ints(in["offsets"], w85Cap+1)
	if e != nil {
		return nil, e
	}
	mode, ok := in["reducer"].(string)
	if !ok || mode != "sum" && mode != "min" && mode != "max" || len(o) == 0 || o[0] != 0 || o[len(o)-1] != int64(len(v)) {
		return nil, al.Reject(al.Invalid)
	}
	r := make([]any, len(o)-1)
	for i := range r {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		lo, hi := o[i], o[i+1]
		if lo < 0 || hi < lo || hi > int64(len(v)) {
			return nil, al.Reject(al.Invalid)
		}
		n := new(big.Int)
		if mode != "sum" {
			if lo == hi {
				continue
			}
			n.Set(v[lo])
		}
		for _, x := range v[lo:hi] {
			switch mode {
			case "sum":
				n.Add(n, x)
			case "min":
				if x.Cmp(n) < 0 {
					n.Set(x)
				}
			case "max":
				if x.Cmp(n) > 0 {
					n.Set(x)
				}
			}
		}
		r[i] = n.String()
	}
	return al.Inputs{"values": r}, nil
}
func w85Rects(ctx context.Context, in al.Inputs) (any, error) {
	s, n, e := w85Shape(in["shape"])
	if e != nil {
		return nil, e
	}
	v, e := w85Values(in["values"], n)
	if e != nil {
		return nil, e
	}
	q, e := w85Array(in["queries"], 4096)
	if e != nil {
		return nil, e
	}
	for a, d := range s {
		stride := w85Prod(s[a+1:])
		for i := 0; i < n; i++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if (i/stride)%d != 0 {
				v[i].Add(v[i], v[i-stride])
			}
		}
	}
	r := make([]any, len(q))
	for i, x := range q {
		o, e := w85Obj(x, "start", "end")
		if e != nil {
			return nil, e
		}
		lo, hi, _, e := w85Box(o, s)
		if e != nil {
			return nil, e
		}
		sum := new(big.Int)
		for mask := 0; mask < 1<<len(s); mask++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			c := make([]int, len(s))
			neg := false
			valid := true
			for j := range c {
				if mask&(1<<j) != 0 {
					c[j] = lo[j] - 1
					neg = !neg
				} else {
					c[j] = hi[j] - 1
				}
				if c[j] < 0 {
					valid = false
				}
			}
			if valid {
				if neg {
					sum.Sub(sum, v[w85ID(c, s)])
				} else {
					sum.Add(sum, v[w85ID(c, s)])
				}
			}
		}
		r[i] = sum.String()
	}
	return al.Inputs{"sums": r}, nil
}
