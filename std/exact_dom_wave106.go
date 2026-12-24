package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/bits"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

func registerDOMWave106(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "html.bind_saved_dom_fields_to_nearest_owner", Version: "1.0.0", Inputs: al.Ports{"nodes": al.Records, "owners": al.Array, "candidates": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: d106Bind},
		{Descriptor: al.Spec{Name: "html.group_repeated_sibling_subtree_shapes", Version: "1.0.0", Inputs: al.Ports{"nodes": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: d106Repeated},
		{Descriptor: al.Spec{Name: "html.minimum_labeled_dom_predicate_conjunction", Version: "1.0.0", Inputs: al.Ports{"nodes": al.Records, "positive": al.Array, "negative": al.Array, "predicates": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: d106Conjunction},
		{Descriptor: al.Spec{Name: "html.build_unique_anchor_relative_dom_address", Version: "1.0.0", Inputs: al.Ports{"nodes": al.Records, "target": al.Int, "anchor_attribute": al.String}, Output: al.Object, Effect: al.Pure}, Apply: d106Address},
		{Descriptor: al.Spec{Name: "html.audit_stable_identity_dom_changes", Version: "1.0.0", Inputs: al.Ports{"before": al.Records, "after": al.Records, "identity_attribute": al.String}, Output: al.Object, Effect: al.Pure}, Apply: d106Changes},
		{Descriptor: al.Spec{Name: "html.audit_owned_field_cardinality_and_uniqueness", Version: "1.0.0", Inputs: al.Ports{"owners": al.Array, "bindings": al.Records, "rules": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: d106Cardinality},
		{Descriptor: al.Spec{Name: "html.choose_declared_responsive_image_candidate_int", Version: "1.0.0", Inputs: al.Ports{"candidates": al.Records, "slot_width": al.Int, "dpr_milli": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: d106ImageChoice},
		{Descriptor: al.Spec{Name: "html.audit_saved_image_descriptor_dimensions_int", Version: "1.0.0", Inputs: al.Ports{"observations": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: d106ImageAudit},
		{Descriptor: al.Spec{Name: "html.audit_saved_pagination_link_graph", Version: "1.0.0", Inputs: al.Ports{"start": al.String, "pages": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: d106Pages},
		{Descriptor: al.Spec{Name: "html.align_saved_hierarchical_header_rows", Version: "1.0.0", Inputs: al.Ports{"before": al.Array, "after": al.Array, "rows": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: d106Headers},
		{Descriptor: al.Spec{Name: "html.normalize_saved_text_runs_with_source_spans", Version: "1.0.0", Inputs: al.Ports{"runs": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: d106Text},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func d106Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func d106String(v any, limit int, empty bool) (string, error) {
	s, ok := v.(string)
	if !ok || !empty && s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\ufffd') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > limit {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func d106Arr(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func d106Name(v any, attr bool) (string, error) {
	s, e := d106String(v, 128, false)
	if e != nil {
		return "", e
	}
	for i, c := range s {
		if c >= 'a' && c <= 'z' || i > 0 && (c >= '0' && c <= '9' || c == '-') || attr && (c == '_' || c == ':' || c == '.') {
			continue
		}
		return "", al.Reject(al.Invalid)
	}
	return s, nil
}
func d106Keys[T any](m map[string]T) []string {
	o := make([]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}
func d106Wire(v any, cap int) (string, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > cap {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}

type d106Node struct {
	parent    int
	tag, text string
	attrs     map[string]string
	children  []int
}

func d106DOM(ctx context.Context, v any) ([]d106Node, error) {
	raw, e := d106Arr(v, 1, 128)
	if e != nil {
		return nil, e
	}
	if _, e = d106Wire(raw, 65536); e != nil {
		return nil, e
	}
	o := make([]d106Node, len(raw))
	for i, z := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		p, k := r["parent"].(int64)
		if !k || i == 0 && p != -1 || i > 0 && (p < 0 || p >= int64(i)) {
			return nil, al.Reject(al.Invalid)
		}
		tag, e := d106Name(r["tag"], false)
		if e != nil {
			return nil, e
		}
		text, e := d106String(r["text"], 4096, true)
		if e != nil {
			return nil, e
		}
		attrs, ok := r["attributes"].(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if len(attrs) > 32 {
			return nil, al.Reject(al.Limit)
		}
		a := map[string]string{}
		for _, k := range d106Keys(attrs) {
			if _, e = d106Name(k, true); e != nil {
				return nil, e
			}
			x, e := d106String(attrs[k], 2048, true)
			if e != nil {
				return nil, e
			}
			a[k] = x
		}
		o[i] = d106Node{int(p), tag, text, a, nil}
		if i > 0 {
			o[p].children = append(o[p].children, i)
		}
	}
	return o, nil
}
func d106Ord(v any, n int) (int, error) {
	x, ok := v.(int64)
	if !ok || x < 0 || x >= int64(n) {
		return 0, al.Reject(al.Invalid)
	}
	return int(x), nil
}
func d106Set(ctx context.Context, v any, n int, nonempty bool) (map[int]bool, error) {
	a, e := r80Ints(ctx, v, 0, n)
	if e != nil {
		return nil, e
	}
	if nonempty && len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	o := map[int]bool{}
	for _, x := range a {
		if x < 0 || x >= int64(n) || o[int(x)] {
			return nil, al.Reject(al.Invalid)
		}
		o[int(x)] = true
	}
	return o, nil
}
func d106Sorted(m map[int]bool, n int) []int {
	o := []int{}
	for i := 0; i < n; i++ {
		if m[i] {
			o = append(o, i)
		}
	}
	return o
}
func d106Bind(ctx context.Context, in al.Inputs) (any, error) {
	if e := d106Start(ctx, in, 3); e != nil {
		return nil, e
	}
	nodes, e := d106DOM(ctx, in["nodes"])
	if e != nil {
		return nil, e
	}
	owners, e := d106Set(ctx, in["owners"], len(nodes), false)
	if e != nil {
		return nil, e
	}
	raw, e := d106Arr(in["candidates"], 0, 128)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, z := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		n, e := d106Ord(r["node"], len(nodes))
		if e != nil {
			return nil, e
		}
		f, e := d106String(r["field"], 128, false)
		if e != nil {
			return nil, e
		}
		v, ok := r["value"]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if _, e = d106Wire(v, 2048); e != nil {
			return nil, e
		}
		var owner, dist any
		for x, d := n, int64(0); x >= 0; x, d = nodes[x].parent, d+1 {
			if owners[x] {
				owner = int64(x)
				dist = d
				break
			}
		}
		out = append(out, al.Inputs{"candidate": int64(i), "node": int64(n), "field": f, "value": v, "owner": owner, "distance": dist})
	}
	return wave12Finish(ctx, al.Inputs{"bindings": out})
}
func d106Repeated(ctx context.Context, in al.Inputs) (any, error) {
	if e := d106Start(ctx, in, 1); e != nil {
		return nil, e
	}
	nodes, e := d106DOM(ctx, in["nodes"])
	if e != nil {
		return nil, e
	}
	shape := make([]string, len(nodes))
	for i := len(nodes) - 1; i >= 0; i-- {
		var b strings.Builder
		b.WriteString(nodes[i].tag)
		b.WriteByte('(')
		for _, j := range nodes[i].children {
			b.WriteString(shape[j])
		}
		b.WriteByte(')')
		shape[i] = b.String()
	}
	out := []any{}
	for i, n := range nodes {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		m := map[string][]int{}
		for _, j := range n.children {
			m[shape[j]] = append(m[shape[j]], j)
		}
		for _, k := range d106Keys(m) {
			if len(m[k]) > 1 {
				out = append(out, al.Inputs{"parent": int64(i), "shape": k, "roots": m[k]})
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"groups": out})
}
func d106Conjunction(ctx context.Context, in al.Inputs) (any, error) {
	if e := d106Start(ctx, in, 4); e != nil {
		return nil, e
	}
	nodes, e := d106DOM(ctx, in["nodes"])
	if e != nil {
		return nil, e
	}
	p, e := d106Set(ctx, in["positive"], len(nodes), true)
	if e != nil {
		return nil, e
	}
	n, e := d106Set(ctx, in["negative"], len(nodes), false)
	if e != nil {
		return nil, e
	}
	for i := range p {
		if n[i] {
			return nil, al.Reject(al.Invalid)
		}
	}
	raw, e := d106Arr(in["predicates"], 0, 12)
	if e != nil {
		return nil, e
	}
	matches := make([]uint16, len(nodes))
	seen := map[[3]string]bool{}
	for i, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		kind, ok := r["kind"].(string)
		if !ok || kind != "tag" && kind != "attribute_present" && kind != "attribute_equals" {
			return nil, al.Reject(al.Invalid)
		}
		name, e := d106Name(r["name"], kind != "tag")
		if e != nil {
			return nil, e
		}
		val, e := d106String(r["value"], 2048, true)
		if e != nil {
			return nil, e
		}
		if kind != "attribute_equals" && val != "" {
			return nil, al.Reject(al.Invalid)
		}
		key := [3]string{kind, name, val}
		if seen[key] {
			return nil, al.Reject(al.Invalid)
		}
		seen[key] = true
		for j, x := range nodes {
			v, ok := x.attrs[name]
			if kind == "tag" && x.tag == name || kind == "attribute_present" && ok || kind == "attribute_equals" && ok && v == val {
				matches[j] |= 1 << i
			}
		}
	}
	best := -1
	for k := 0; k <= len(raw) && best < 0; k++ {
		for b := 0; b < 1<<len(raw); b++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if bits.OnesCount(uint(b)) != k {
				continue
			}
			mask := uint16(b)
			ok := true
			for j := range p {
				if matches[j]&mask != mask {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			for j := range n {
				if matches[j]&mask == mask {
					ok = false
					break
				}
			}
			if ok {
				best = b
				break
			}
		}
	}
	if best < 0 {
		return wave12Finish(ctx, al.Inputs{"found": false, "predicates": nil, "matched_nodes": nil})
	}
	sel, matched := []any{}, []any{}
	for i := range raw {
		if best&(1<<i) != 0 {
			sel = append(sel, int64(i))
		}
	}
	for j, x := range matches {
		if x&uint16(best) == uint16(best) {
			matched = append(matched, int64(j))
		}
	}
	return wave12Finish(ctx, al.Inputs{"found": true, "predicates": sel, "matched_nodes": matched})
}
func d106Address(ctx context.Context, in al.Inputs) (any, error) {
	if e := d106Start(ctx, in, 3); e != nil {
		return nil, e
	}
	nodes, e := d106DOM(ctx, in["nodes"])
	if e != nil {
		return nil, e
	}
	target, e := d106Ord(in["target"], len(nodes))
	if e != nil {
		return nil, e
	}
	a, e := d106Name(in["anchor_attribute"], true)
	if e != nil {
		return nil, e
	}
	counts := map[string]int{}
	for _, n := range nodes {
		if s := n.attrs[a]; s != "" {
			counts[s]++
		}
	}
	anchor := 0
	var val any
	for i := target; i >= 0; i = nodes[i].parent {
		if s := nodes[i].attrs[a]; s != "" && counts[s] == 1 {
			anchor = i
			val = s
			break
		}
	}
	path := []any{}
	for i := target; i != anchor; i = nodes[i].parent {
		rank := int64(0)
		for _, j := range nodes[nodes[i].parent].children {
			if i == j {
				break
			}
			if nodes[j].tag == nodes[i].tag {
				rank++
			}
		}
		path = append(path, al.Inputs{"tag": nodes[i].tag, "same_tag_index": rank})
	}
	for i := 0; i < len(path)/2; i++ {
		path[i], path[len(path)-1-i] = path[len(path)-1-i], path[i]
	}
	return wave12Finish(ctx, al.Inputs{"anchor": int64(anchor), "attribute": a, "value": val, "path": path})
}
func d106Identity(nodes []d106Node, a string) (map[string]int, error) {
	o := map[string]int{}
	for i, n := range nodes {
		s := n.attrs[a]
		if s == "" {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok := o[s]; ok {
			return nil, al.Reject(al.Conflict)
		}
		o[s] = i
	}
	return o, nil
}
func d106Changes(ctx context.Context, in al.Inputs) (any, error) {
	if e := d106Start(ctx, in, 3); e != nil {
		return nil, e
	}
	b, e := d106DOM(ctx, in["before"])
	if e != nil {
		return nil, e
	}
	a, e := d106DOM(ctx, in["after"])
	if e != nil {
		return nil, e
	}
	key, e := d106Name(in["identity_attribute"], true)
	if e != nil {
		return nil, e
	}
	bi, e := d106Identity(b, key)
	if e != nil {
		return nil, e
	}
	ai, e := d106Identity(a, key)
	if e != nil {
		return nil, e
	}
	parent := func(nodes []d106Node, i int) any {
		if nodes[i].parent < 0 {
			return nil
		}
		return nodes[nodes[i].parent].attrs[key]
	}
	added, removed, changes, inversions := []any{}, []any{}, []any{}, []any{}
	common := []string{}
	for _, id := range d106Keys(bi) {
		if _, ok := ai[id]; !ok {
			removed = append(removed, id)
		} else {
			common = append(common, id)
		}
	}
	for _, id := range d106Keys(ai) {
		if _, ok := bi[id]; !ok {
			added = append(added, id)
		}
	}
	for _, id := range common {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		i, j := bi[id], ai[id]
		x, y := b[i], a[j]
		p, q := parent(b, i), parent(a, j)
		ak := map[string]bool{}
		for k := range x.attrs {
			ak[k] = true
		}
		for k := range y.attrs {
			ak[k] = true
		}
		diff := []any{}
		for _, k := range d106Keys(ak) {
			v, ok := x.attrs[k]
			w, valid := y.attrs[k]
			if ok != valid || v != w {
				diff = append(diff, k)
			}
		}
		if p != q || x.tag != y.tag || x.text != y.text || len(diff) > 0 {
			changes = append(changes, al.Inputs{"id": id, "before_parent": p, "after_parent": q, "tag_changed": x.tag != y.tag, "text_changed": x.text != y.text, "attribute_changes": diff})
		}
	}
	for i, id := range common {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, other := range common[i+1:] {
			x, y := bi[id], bi[other]
			u, v := ai[id], ai[other]
			p, q := parent(b, x), parent(a, u)
			if p == nil || p != q || parent(b, y) != p || parent(a, v) != q {
				continue
			}
			if (x < y) != (u < v) {
				inversions = append(inversions, al.Inputs{"parent": p, "first": id, "second": other})
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"added": added, "removed": removed, "changed": changes, "sibling_order_inversions": inversions})
}
func d106Cardinality(ctx context.Context, in al.Inputs) (any, error) {
	if e := d106Start(ctx, in, 3); e != nil {
		return nil, e
	}
	owners, e := d106Set(ctx, in["owners"], 128, false)
	if e != nil {
		return nil, e
	}
	rs, e := d106Arr(in["rules"], 1, 32)
	if e != nil {
		return nil, e
	}
	raw, e := d106Arr(in["bindings"], 0, 128)
	if e != nil {
		return nil, e
	}
	type rule struct {
		min, max int64
		unique   bool
	}
	rules := map[string]rule{}
	for _, z := range rs {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		f, e := d106String(r["field"], 128, false)
		if e != nil {
			return nil, e
		}
		a, p := r["min"].(int64)
		b, q := r["max"].(int64)
		u, x := r["unique_across_owners"].(bool)
		if !p || !q || !x || a < 0 || b < a || b > 128 {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok = rules[f]; ok {
			return nil, al.Reject(al.Invalid)
		}
		rules[f] = rule{a, b, u}
	}
	counts := map[int]map[string]int64{}
	for i := range owners {
		counts[i] = map[string]int64{}
	}
	type evidence struct {
		value  any
		owners map[int]bool
	}
	dups := map[string]map[string]*evidence{}
	seen := map[int]bool{}
	unowned := int64(0)
	for _, z := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 6 {
			return nil, al.Reject(al.Invalid)
		}
		c, e := d106Ord(r["candidate"], 128)
		if e != nil {
			return nil, e
		}
		if seen[c] {
			return nil, al.Reject(al.Invalid)
		}
		seen[c] = true
		if _, e = d106Ord(r["node"], 128); e != nil {
			return nil, e
		}
		f, e := d106String(r["field"], 128, false)
		if e != nil {
			return nil, e
		}
		ru, ok := rules[f]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		v, p := r["value"]
		own, q := r["owner"]
		dist, w := r["distance"]
		if !p || !q || !w {
			return nil, al.Reject(al.Invalid)
		}
		key, e := d106Wire(v, 2048)
		if e != nil {
			return nil, e
		}
		if own == nil {
			if dist != nil {
				return nil, al.Reject(al.Invalid)
			}
			unowned++
			continue
		}
		i, e := d106Ord(own, 128)
		if e != nil {
			return nil, e
		}
		if !owners[i] {
			return nil, al.Reject(al.Invalid)
		}
		if _, e = d106Ord(dist, 128); e != nil {
			return nil, e
		}
		counts[i][f]++
		if ru.unique {
			if dups[f] == nil {
				dups[f] = map[string]*evidence{}
			}
			if dups[f][key] == nil {
				dups[f][key] = &evidence{v, map[int]bool{}}
			}
			dups[f][key].owners[i] = true
		}
	}
	out, duplicates := []any{}, []any{}
	valid := unowned == 0
	for _, i := range d106Sorted(owners, 128) {
		for _, f := range d106Keys(rules) {
			n := counts[i][f]
			r := rules[f]
			ok := n >= r.min && n <= r.max
			if !ok {
				valid = false
			}
			out = append(out, al.Inputs{"owner": int64(i), "field": f, "count": n, "valid": ok})
		}
	}
	for _, f := range d106Keys(dups) {
		for _, k := range d106Keys(dups[f]) {
			v := dups[f][k]
			if len(v.owners) > 1 {
				valid = false
				duplicates = append(duplicates, al.Inputs{"field": f, "value": v.value, "owners": d106Sorted(v.owners, 128)})
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"valid": valid, "unowned_count": unowned, "cardinalities": out, "cross_owner_duplicates": duplicates})
}

type d106Image struct {
	url, mode string
	value     int64
}

func d106ImageFields(r al.Inputs) (d106Image, error) {
	var x d106Image
	var e error
	x.url, e = d106String(r["url"], 2048, false)
	if e != nil {
		return x, e
	}
	mode, ok := r["mode"].(string)
	n, p := r["value"].(int64)
	if !ok || !p || mode != "w" && mode != "x" || n < 1 {
		return x, al.Reject(al.Invalid)
	}
	if n > 1000000 {
		return x, al.Reject(al.Limit)
	}
	x.mode, x.value = mode, n
	return x, nil
}
func d106ImageChoice(ctx context.Context, in al.Inputs) (any, error) {
	if e := d106Start(ctx, in, 3); e != nil {
		return nil, e
	}
	raw, e := d106Arr(in["candidates"], 1, 64)
	if e != nil {
		return nil, e
	}
	slot, p := in["slot_width"].(int64)
	dpr, q := in["dpr_milli"].(int64)
	if !p || !q || slot < 1 || dpr < 1 {
		return nil, al.Reject(al.Invalid)
	}
	if slot > 10000 || dpr > 10000 {
		return nil, al.Reject(al.Limit)
	}
	a := []d106Image{}
	seen := map[int64]bool{}
	mode := ""
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		x, e := d106ImageFields(r)
		if e != nil {
			return nil, e
		}
		if mode == "" {
			mode = x.mode
		}
		if mode != x.mode || seen[x.value] {
			return nil, al.Reject(al.Invalid)
		}
		seen[x.value] = true
		a = append(a, x)
	}
	target := dpr
	if mode == "w" {
		target = slot * dpr
	}
	scale := int64(1)
	if mode == "w" {
		scale = 1000
	}
	best := -1
	for i, x := range a {
		if best < 0 {
			best = i
			continue
		}
		y := a[best]
		meet, bm := x.value*scale >= target, y.value*scale >= target
		if meet && !bm || meet && bm && x.value < y.value || !meet && !bm && x.value > y.value {
			best = i
		}
	}
	x := a[best]
	return wave12Finish(ctx, al.Inputs{"index": int64(best), "url": x.url, "mode": mode, "value": x.value, "meets_target": x.value*scale >= target})
}
func d106GCD(a, b int64) int64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
func d106ImageAudit(ctx context.Context, in al.Inputs) (any, error) {
	if e := d106Start(ctx, in, 1); e != nil {
		return nil, e
	}
	raw, e := d106Arr(in["observations"], 0, 64)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	descriptors := map[int64][]int{}
	mode := ""
	type dim struct{ w, h int64 }
	byURL := map[string]map[dim]bool{}
	byAspect := map[dim][]int{}
	mismatch, unknown := []any{}, []any{}
	for i, z := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		x, e := d106ImageFields(r)
		if e != nil {
			return nil, e
		}
		if mode == "" {
			mode = x.mode
		}
		if mode != x.mode {
			return nil, al.Reject(al.Invalid)
		}
		descriptors[x.value] = append(descriptors[x.value], i)
		w, p := r["intrinsic_width"]
		h, q := r["intrinsic_height"]
		if !p || !q {
			return nil, al.Reject(al.Invalid)
		}
		state := "not_comparable"
		if w == nil && h == nil {
			state = "unknown"
			unknown = append(unknown, int64(i))
		} else {
			a, p := w.(int64)
			b, q := h.(int64)
			if !p || !q || a < 1 || b < 1 {
				return nil, al.Reject(al.Invalid)
			}
			if a > 1000000 || b > 1000000 {
				return nil, al.Reject(al.Limit)
			}
			if byURL[x.url] == nil {
				byURL[x.url] = map[dim]bool{}
			}
			byURL[x.url][dim{a, b}] = true
			g := d106GCD(a, b)
			ratio := dim{a / g, b / g}
			byAspect[ratio] = append(byAspect[ratio], i)
			if mode == "w" {
				state = "match"
				if a != x.value {
					state = "mismatch"
					mismatch = append(mismatch, int64(i))
				}
			}
		}
		rows = append(rows, al.Inputs{"ordinal": int64(i), "state": state})
	}
	values := []int64{}
	for v := range descriptors {
		values = append(values, v)
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	dups := []any{}
	for _, v := range values {
		if len(descriptors[v]) > 1 {
			dups = append(dups, al.Inputs{"value": v, "ordinals": descriptors[v]})
		}
	}
	urls := []any{}
	for _, url := range d106Keys(byURL) {
		if len(byURL[url]) > 1 {
			urls = append(urls, url)
		}
	}
	ratios := []dim{}
	for v := range byAspect {
		ratios = append(ratios, v)
	}
	sort.Slice(ratios, func(i, j int) bool {
		return ratios[i].w < ratios[j].w || ratios[i].w == ratios[j].w && ratios[i].h < ratios[j].h
	})
	aspects := []any{}
	for _, v := range ratios {
		aspects = append(aspects, al.Inputs{"width": v.w, "height": v.h, "ordinals": byAspect[v]})
	}
	return wave12Finish(ctx, al.Inputs{"rows": rows, "width_mismatches": mismatch, "unknown_dimensions": unknown, "duplicate_descriptors": dups, "conflicting_dimension_urls": urls, "aspect_groups": aspects})
}
func d106Strings(v any, max, limit int, distinct bool) ([]string, error) {
	a, e := d106Arr(v, 0, max)
	if e != nil {
		return nil, e
	}
	o := []string{}
	seen := map[string]bool{}
	for _, z := range a {
		s, e := d106String(z, limit, false)
		if e != nil {
			return nil, e
		}
		if distinct && seen[s] {
			return nil, al.Reject(al.Invalid)
		}
		seen[s] = true
		o = append(o, s)
	}
	return o, nil
}

type d106Page struct{ next, cards []string }

func d106Pages(ctx context.Context, in al.Inputs) (any, error) {
	if e := d106Start(ctx, in, 2); e != nil {
		return nil, e
	}
	start, e := d106String(in["start"], 512, false)
	if e != nil {
		return nil, e
	}
	raw, e := d106Arr(in["pages"], 1, 64)
	if e != nil {
		return nil, e
	}
	pages := map[string]d106Page{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := d106String(r["id"], 512, false)
		if e != nil {
			return nil, e
		}
		if _, ok = pages[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		n, e := d106Strings(r["next"], 16, 512, true)
		if e != nil {
			return nil, e
		}
		c, e := d106Strings(r["card_ids"], 128, 512, false)
		if e != nil {
			return nil, e
		}
		pages[id] = d106Page{n, c}
	}
	if _, ok := pages[start]; !ok {
		return nil, al.Reject(al.Invalid)
	}
	seen := map[string]bool{start: true}
	q := []string{start}
	missing := []any{}
	branches, terminals, unreachable, cycles := []any{}, []any{}, []any{}, []any{}
	cards := map[string]map[string]int64{}
	for i := 0; i < len(q); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, n := range pages[q[i]].next {
			if _, ok := pages[n]; ok && !seen[n] {
				seen[n] = true
				q = append(q, n)
			}
		}
	}
	for _, id := range d106Keys(pages) {
		if !seen[id] {
			unreachable = append(unreachable, id)
			continue
		}
		p := pages[id]
		if len(p.next) == 0 {
			terminals = append(terminals, id)
		}
		if len(p.next) > 1 {
			branches = append(branches, id)
		}
		ns := append([]string{}, p.next...)
		sort.Strings(ns)
		for _, n := range ns {
			if _, ok := pages[n]; !ok {
				missing = append(missing, al.Inputs{"from": id, "to": n})
			}
		}
		for _, c := range p.cards {
			if cards[c] == nil {
				cards[c] = map[string]int64{}
			}
			cards[c][id]++
		}
		// A reachable node is on a cycle iff a nonempty path returns to it.
		queue := append([]string{}, p.next...)
		visited := map[string]bool{}
		found := false
		for j := 0; j < len(queue); j++ {
			x := queue[j]
			if x == id {
				found = true
				break
			}
			if visited[x] {
				continue
			}
			visited[x] = true
			if other, ok := pages[x]; ok {
				queue = append(queue, other.next...)
			}
		}
		if found {
			cycles = append(cycles, id)
		}
	}
	repeated := []any{}
	for _, c := range d106Keys(cards) {
		m := cards[c]
		total := int64(0)
		rows := []any{}
		for _, id := range d106Keys(m) {
			total += m[id]
			rows = append(rows, al.Inputs{"page": id, "count": m[id]})
		}
		if total > 1 {
			repeated = append(repeated, al.Inputs{"card_id": c, "occurrences": rows})
		}
	}
	return wave12Finish(ctx, al.Inputs{"complete_linear_chain": len(missing)+len(branches)+len(cycles)+len(unreachable) == 0 && len(terminals) == 1, "reachable": d106Keys(seen), "unreachable": unreachable, "missing_targets": missing, "branches": branches, "cycle_nodes": cycles, "terminal_pages": terminals, "repeated_cards": repeated})
}
func d106Paths(v any) ([][]string, map[string]int, error) {
	raw, e := d106Arr(v, 1, 64)
	if e != nil {
		return nil, nil, e
	}
	o := [][]string{}
	m := map[string]int{}
	for i, z := range raw {
		p, e := d106Strings(z, 8, 128, false)
		if e != nil {
			return nil, nil, e
		}
		if len(p) == 0 {
			return nil, nil, al.Reject(al.Invalid)
		}
		k, e := d106Wire(p, 2048)
		if e != nil {
			return nil, nil, e
		}
		if _, ok := m[k]; ok {
			return nil, nil, al.Reject(al.Conflict)
		}
		m[k] = i
		o = append(o, p)
	}
	return o, m, nil
}
func d106Headers(ctx context.Context, in al.Inputs) (any, error) {
	if e := d106Start(ctx, in, 3); e != nil {
		return nil, e
	}
	b, bi, e := d106Paths(in["before"])
	if e != nil {
		return nil, e
	}
	a, ai, e := d106Paths(in["after"])
	if e != nil {
		return nil, e
	}
	raw, e := d106Arr(in["rows"], 0, 128)
	if e != nil {
		return nil, e
	}
	removed, added, matches := []any{}, []any{}, []any{}
	source := make([]int, len(a))
	present := make([]bool, len(a))
	for i, p := range b {
		k, _ := d106Wire(p, 2048)
		j, ok := ai[k]
		if !ok {
			removed = append(removed, al.Inputs{"before": int64(i), "path": p})
		} else {
			matches = append(matches, al.Inputs{"before": int64(i), "after": int64(j), "path": p})
		}
	}
	for j, p := range a {
		k, _ := d106Wire(p, 2048)
		i, ok := bi[k]
		source[j] = i
		present[j] = ok
		if !ok {
			added = append(added, al.Inputs{"after": int64(j), "path": p})
		}
	}
	out := []any{}
	for _, z := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := d106Arr(z, len(b), len(b))
		if e != nil {
			return nil, e
		}
		if _, e = d106Wire(r, 8192); e != nil {
			return nil, e
		}
		x := make([]any, len(a))
		for j, i := range source {
			if present[j] {
				x[j] = r[i]
			}
		}
		out = append(out, x)
	}
	return wave12Finish(ctx, al.Inputs{"matches": matches, "added": added, "removed": removed, "present_columns": present, "rows": out})
}
func d106Text(ctx context.Context, in al.Inputs) (any, error) {
	if e := d106Start(ctx, in, 1); e != nil {
		return nil, e
	}
	raw, e := d106Arr(in["runs"], 0, 128)
	if e != nil {
		return nil, e
	}
	if _, e = d106Wire(raw, 32768); e != nil {
		return nil, e
	}
	var full, token strings.Builder
	tokens, spans := []any{}, []any{}
	pos, tokenLen := int64(0), int64(0)
	flush := func() {
		if tokenLen == 0 {
			return
		}
		if pos > 0 {
			full.WriteByte(' ')
			pos++
		}
		s := token.String()
		full.WriteString(s)
		tokens = append(tokens, al.Inputs{"text": s, "start": pos, "end": pos + tokenLen, "spans": spans})
		pos += tokenLen
		token.Reset()
		tokenLen = 0
		spans = []any{}
	}
	for i, z := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		node, p := r["node"].(int64)
		br, q := r["break_before"].(bool)
		if !p || !q || node < 0 || node >= 128 {
			return nil, al.Reject(al.Invalid)
		}
		s, e := d106String(r["text"], 4096, true)
		if e != nil {
			return nil, e
		}
		if br {
			flush()
		}
		runes := []rune(s)
		for j := 0; j < len(runes); {
			if unicode.IsSpace(runes[j]) {
				flush()
				j++
				continue
			}
			k := j + 1
			for k < len(runes) && !unicode.IsSpace(runes[k]) {
				k++
			}
			token.WriteString(string(runes[j:k]))
			tokenLen += int64(k - j)
			spans = append(spans, al.Inputs{"run": int64(i), "node": node, "source_start": int64(j), "source_end": int64(k)})
			j = k
		}
	}
	flush()
	return wave12Finish(ctx, al.Inputs{"text": full.String(), "tokens": tokens})
}
