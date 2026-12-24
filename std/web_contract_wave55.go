package std

import (
	"context"
	"encoding/base64"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
)

func registerWebContractWave55(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		out   al.Kind
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"json.apply_saved_merge_patch", al.Ports{"document": al.String, "patch": al.String}, al.Object, w55Merge},
		{"json.build_representable_merge_patch", al.Ports{"before": al.String, "after": al.String}, al.Object, w55BuildMerge},
		{"json.apply_ordered_saved_patch", al.Ports{"document": al.String, "patch": al.String}, al.Object, w55ApplyPatch},
		{"json.invert_ordered_saved_patch", al.Ports{"document": al.String, "patch": al.String}, al.Object, w55InvertPatch},
		{"api.audit_route_table_intersections", al.Ports{"routes": al.Records}, al.Records, w55Intersect},
		{"api.dispatch_decoded_route_table", al.Ports{"routes": al.Records, "method": al.String, "segments": al.Array}, al.Object, w55Dispatch},
		{"api.synthesize_exclusive_route_paths", al.Ports{"routes": al.Records}, al.Records, w55Exclusive},
		{"http.reassemble_saved_byte_fragments", al.Ports{"total_bytes": al.Int, "fragments": al.Records}, al.Object, w55Fragments},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: a.out, Effect: al.Pure}, Apply: func(ctx context.Context, in al.Inputs) (any, error) {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			v, e := a.fn(ctx, in)
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			return v, e
		}}); e != nil {
			return e
		}
	}
	return nil
}

const w55JSONBytes = 128 << 10

func w55BoundJSON(ctx context.Context, v any) (string, error) {
	n := 0
	var check func(any, int) error
	check = func(v any, depth int) error {
		if ctx.Err() != nil {
			return al.Reject(al.Canceled)
		}
		n++
		if n > 8192 || depth > 32 {
			return al.Reject(al.Limit)
		}
		switch x := v.(type) {
		case al.Inputs:
			for k, c := range x {
				if len(k) > 1024 {
					return al.Reject(al.Limit)
				}
				if e := check(c, depth+1); e != nil {
					return e
				}
			}
		case []any:
			for _, c := range x {
				if e := check(c, depth+1); e != nil {
					return e
				}
			}
		case nil, string, bool, int64:
		default:
			return al.Reject(al.Invalid)
		}
		return nil
	}
	if e := check(v, 0); e != nil {
		return "", e
	}
	b, e := json.Marshal(v)
	if e != nil {
		return "", al.Reject(al.Invalid)
	}
	if len(b) > w55JSONBytes {
		return "", al.Reject(al.Limit)
	}
	return string(b), nil
}
func w55Read(ctx context.Context, v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(s) > w55JSONBytes {
		return nil, al.Reject(al.Limit)
	}
	x, e := al.Decode([]byte(s))
	if e != nil {
		return nil, e
	}
	_, e = w55BoundJSON(ctx, x)
	return x, e
}
func w55Clone(v any) any {
	switch x := v.(type) {
	case al.Inputs:
		o := al.Inputs{}
		for k, c := range x {
			o[k] = w55Clone(c)
		}
		return o
	case []any:
		o := make([]any, len(x))
		for i, c := range x {
			o[i] = w55Clone(c)
		}
		return o
	default:
		return x
	}
}
func w55Pointer(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	x := make([]string, len(parts))
	for i, p := range parts {
		x[i] = strings.ReplaceAll(strings.ReplaceAll(p, "~", "~0"), "/", "~1")
	}
	return "/" + strings.Join(x, "/")
}
func w55MergeValue(ctx context.Context, b, p any) (any, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	pm, ok := p.(al.Inputs)
	if !ok {
		return w55Clone(p), nil
	}
	m, ok := b.(al.Inputs)
	if !ok {
		m = al.Inputs{}
	}
	for k, v := range pm {
		if v == nil {
			delete(m, k)
			continue
		}
		x, e := w55MergeValue(ctx, m[k], v)
		if e != nil {
			return nil, e
		}
		m[k] = x
	}
	return m, nil
}
func w55Merge(ctx context.Context, in al.Inputs) (any, error) {
	b, e := w55Read(ctx, in["document"])
	if e != nil {
		return nil, e
	}
	p, e := w55Read(ctx, in["patch"])
	if e != nil {
		return nil, e
	}
	v, e := w55MergeValue(ctx, b, p)
	if e != nil {
		return nil, e
	}
	s, e := w55BoundJSON(ctx, v)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"document": v, "document_json": s}, nil
}
func w55BuildMerge(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w55Read(ctx, in["before"])
	if e != nil {
		return nil, e
	}
	b, e := w55Read(ctx, in["after"])
	if e != nil {
		return nil, e
	}
	impossible := []any{}
	var build func(any, any, []string) (any, error)
	build = func(before, after any, path []string) (any, error) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		target, ok := after.(al.Inputs)
		if !ok {
			return w55Clone(after), nil
		}
		prior, ok := before.(al.Inputs)
		if !ok {
			prior = al.Inputs{}
		}
		patch := al.Inputs{}
		for k := range prior {
			if _, ok := target[k]; !ok {
				patch[k] = nil
			}
		}
		keys := make([]string, 0, len(target))
		for k := range target {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := target[k]
			old, exists := prior[k]
			if exists && reflect.DeepEqual(old, v) {
				continue
			}
			next := append(append([]string{}, path...), k)
			if v == nil {
				impossible = append(impossible, w55Pointer(next))
				continue
			}
			p, e := build(old, v, next)
			if e != nil {
				return nil, e
			}
			patch[k] = p
		}
		return patch, nil
	}
	p, e := build(a, b, nil)
	if e != nil {
		return nil, e
	}
	if len(impossible) > 0 {
		if _, e := w55BoundJSON(ctx, impossible); e != nil {
			return nil, e
		}
		return al.Inputs{"representable": false, "patch": nil, "patch_json": nil, "unrepresentable_paths": impossible}, nil
	}
	s, e := w55BoundJSON(ctx, p)
	if e != nil {
		return nil, e
	}
	// Independent application verifies exact decoded-value round trip.
	got, e := w55MergeValue(ctx, w55Clone(a), p)
	if e != nil {
		return nil, e
	}
	if !reflect.DeepEqual(got, b) {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"representable": true, "patch": p, "patch_json": s, "unrepresentable_paths": impossible}, nil
}
func w55Index(s string, n int, appendOK bool) (int, error) {
	if s == "-" && appendOK {
		return n, nil
	}
	i, e := jsonPointerIndex(s, n+1)
	if e != nil {
		return 0, e
	}
	if i > n || i == n && !appendOK {
		return 0, al.Reject(al.Invalid)
	}
	return i, nil
}
func w55Get(root any, parts []string) (any, error) {
	v := root
	for _, p := range parts {
		switch x := v.(type) {
		case al.Inputs:
			var ok bool
			v, ok = x[p]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
		case []any:
			i, e := w55Index(p, len(x), false)
			if e != nil {
				return nil, e
			}
			v = x[i]
		default:
			return nil, al.Reject(al.Invalid)
		}
	}
	return v, nil
}
func w55Inverse(op, path string, v any) al.Inputs {
	m := al.Inputs{"op": op, "path": path}
	if op != "remove" {
		m["value"] = w55Clone(v)
	}
	return m
}

// Return a private updated root and precise inverse primitive. Array insert
// resolves '-' to the actual index; parent recursion returns updated slices.
func w55Edit(root any, parts []string, op string, val any) (any, al.Inputs, error) {
	if len(parts) == 0 {
		if op == "remove" {
			return nil, nil, al.Reject(al.Invalid)
		}
		return w55Clone(val), w55Inverse("replace", "", root), nil
	}
	full := w55Pointer(parts)
	var edit func(any, int) (any, al.Inputs, error)
	edit = func(node any, i int) (any, al.Inputs, error) {
		k := parts[i]
		last := i == len(parts)-1
		switch x := node.(type) {
		case al.Inputs:
			old, exists := x[k]
			if !last {
				if !exists {
					return nil, nil, al.Reject(al.Invalid)
				}
				v, inv, e := edit(old, i+1)
				if e != nil {
					return nil, nil, e
				}
				x[k] = v
				return x, inv, nil
			}
			switch op {
			case "add":
				if exists {
					x[k] = w55Clone(val)
					return x, w55Inverse("replace", full, old), nil
				}
				x[k] = w55Clone(val)
				return x, w55Inverse("remove", full, nil), nil
			case "replace":
				if !exists {
					return nil, nil, al.Reject(al.Invalid)
				}
				x[k] = w55Clone(val)
				return x, w55Inverse("replace", full, old), nil
			case "remove":
				if !exists {
					return nil, nil, al.Reject(al.Invalid)
				}
				delete(x, k)
				return x, w55Inverse("add", full, old), nil
			}
		case []any:
			idx, e := w55Index(k, len(x), last && op == "add")
			if e != nil {
				return nil, nil, e
			}
			if !last {
				v, inv, e := edit(x[idx], i+1)
				if e != nil {
					return nil, nil, e
				}
				x[idx] = v
				return x, inv, nil
			}
			path := w55Pointer(append(append([]string{}, parts[:i]...), strconv.Itoa(idx)))
			switch op {
			case "add":
				x = append(x, nil)
				copy(x[idx+1:], x[idx:])
				x[idx] = w55Clone(val)
				return x, w55Inverse("remove", path, nil), nil
			case "replace":
				old := x[idx]
				x[idx] = w55Clone(val)
				return x, w55Inverse("replace", path, old), nil
			case "remove":
				old := x[idx]
				copy(x[idx:], x[idx+1:])
				x[len(x)-1] = nil
				x = x[:len(x)-1]
				return x, w55Inverse("add", path, old), nil
			}
		}
		return nil, nil, al.Reject(al.Invalid)
	}
	return edit(root, 0)
}
func w55Patch(ctx context.Context, in al.Inputs, wantInverse bool) (any, error) {
	root, e := w55Read(ctx, in["document"])
	if e != nil {
		return nil, e
	}
	raw, e := w55Read(ctx, in["patch"])
	if e != nil {
		return nil, e
	}
	ops, ok := raw.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(ops) > 128 {
		return nil, al.Reject(al.Limit)
	}
	inverse := []any{}
	record := func(x al.Inputs) error {
		if !wantInverse {
			return nil
		}
		// The actual numeric index for an append can be longer than the
		// supplied dash. Never publish an inverse that its own parser refuses.
		for _, key := range []string{"path", "from"} {
			raw, present := x[key]
			if !present && key == "from" {
				continue
			}
			path, ok := raw.(string)
			if !ok {
				return al.Reject(al.Invalid)
			}
			if _, e := jsonPointerParts(path); e != nil {
				return e
			}
		}
		inverse = append(inverse, x)
		if len(inverse) > 128 {
			return al.Reject(al.Limit)
		}
		_, e := w55BoundJSON(ctx, inverse)
		return e
	}
	for _, raw := range ops {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, ok := raw.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		op, a := row["op"].(string)
		path, b := row["path"].(string)
		if !a || !b {
			return nil, al.Reject(al.Invalid)
		}
		parts, e := jsonPointerParts(path)
		if e != nil {
			return nil, e
		}
		var inv al.Inputs
		switch op {
		case "add", "replace", "test":
			val, present := row["value"]
			if len(row) != 3 || !present {
				return nil, al.Reject(al.Invalid)
			}
			if op == "test" {
				old, e := w55Get(root, parts)
				if e != nil {
					return nil, e
				}
				if !reflect.DeepEqual(old, val) {
					return nil, al.Reject(al.Conflict)
				}
				continue
			}
			root, inv, e = w55Edit(root, parts, op, val)
			if e != nil {
				return nil, e
			}
			if e = record(inv); e != nil {
				return nil, e
			}
		case "remove":
			if len(row) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			root, inv, e = w55Edit(root, parts, op, nil)
			if e != nil {
				return nil, e
			}
			if e = record(inv); e != nil {
				return nil, e
			}
		case "copy", "move":
			from, ok := row["from"].(string)
			if len(row) != 3 || !ok {
				return nil, al.Reject(al.Invalid)
			}
			source, e := jsonPointerParts(from)
			if e != nil {
				return nil, e
			}
			v, e := w55Get(root, source)
			if e != nil {
				return nil, e
			}
			v = w55Clone(v)
			if op == "move" {
				if slices.Equal(source, parts) {
					continue
				}
				if len(source) < len(parts) && slices.Equal(source, parts[:len(source)]) {
					return nil, al.Reject(al.Invalid)
				}
				root, inv, e = w55Edit(root, source, "remove", nil)
				if e != nil {
					return nil, e
				}
				if e = record(inv); e != nil {
					return nil, e
				}
			}
			root, inv, e = w55Edit(root, parts, "add", v)
			if e != nil {
				return nil, e
			}
			if e = record(inv); e != nil {
				return nil, e
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		if _, e = w55BoundJSON(ctx, root); e != nil {
			return nil, e
		}
	}
	s, e := w55BoundJSON(ctx, root)
	if e != nil {
		return nil, e
	}
	result := al.Inputs{"document": root, "document_json": s, "operation_count": int64(len(ops))}
	if wantInverse {
		slices.Reverse(inverse)
		is, e := w55BoundJSON(ctx, inverse)
		if e != nil {
			return nil, e
		}
		result["inverse"] = inverse
		result["inverse_json"] = is
	}
	// Encoded wrapper can contain both decoded documents and strings.
	b, e := json.Marshal(result)
	if e != nil || len(b) > 512<<10 {
		return nil, al.Reject(al.Limit)
	}
	return result, nil
}
func w55ApplyPatch(ctx context.Context, in al.Inputs) (any, error)  { return w55Patch(ctx, in, false) }
func w55InvertPatch(ctx context.Context, in al.Inputs) (any, error) { return w55Patch(ctx, in, true) }

type w55Segment struct {
	name   string
	values []string
}
type w55Route struct {
	id, method string
	segments   []w55Segment
	tail       bool
	priority   int64
}

func w55Token(s string) bool {
	if len(s) == 0 || len(s) > 64 || s == "." || s == ".." {
		return false
	}
	for i := range s {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~') {
			return false
		}
	}
	return true
}
func w55Method(s string) bool {
	if len(s) == 0 || len(s) > 16 {
		return false
	}
	for _, c := range s {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}
func w55Routes(ctx context.Context, v any) ([]w55Route, error) {
	rows, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(rows) > 12 {
		return nil, al.Reject(al.Limit)
	}
	out := []w55Route{}
	ids := map[string]bool{}
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		id, a := r["id"].(string)
		method, b := r["method"].(string)
		segs, c := r["segments"].([]any)
		tail, d := r["tail"].(bool)
		priority, e := r["priority"].(int64)
		if !a || !b || !c || !d || !e || !w55Token(id) || !w55Method(method) || ids[id] {
			return nil, al.Reject(al.Invalid)
		}
		if len(segs) > 8 {
			return nil, al.Reject(al.Limit)
		}
		ids[id] = true
		route := w55Route{id: id, method: method, tail: tail, priority: priority}
		names := map[string]bool{}
		for _, s := range segs {
			switch x := s.(type) {
			case string:
				if !w55Token(x) {
					return nil, al.Reject(al.Invalid)
				}
				route.segments = append(route.segments, w55Segment{values: []string{x}})
			case al.Inputs:
				if len(x) != 2 {
					return nil, al.Reject(al.Invalid)
				}
				name, a := x["name"].(string)
				values, b := x["values"].([]any)
				if !a || !b || !w55Token(name) || names[name] {
					return nil, al.Reject(al.Invalid)
				}
				if len(values) > 8 {
					return nil, al.Reject(al.Limit)
				}
				names[name] = true
				vs := []string{}
				for _, v := range values {
					str, ok := v.(string)
					if !ok || !w55Token(str) || slices.Contains(vs, str) {
						return nil, al.Reject(al.Invalid)
					}
					vs = append(vs, str)
				}
				sort.Strings(vs)
				route.segments = append(route.segments, w55Segment{name, vs})
			default:
				return nil, al.Reject(al.Invalid)
			}
		}
		out = append(out, route)
	}
	return out, nil
}
func (r w55Route) length(n int) bool { return n == len(r.segments) || r.tail && n >= len(r.segments) }
func (r w55Route) domain(i int) []string {
	if i < len(r.segments) {
		return r.segments[i].values
	}
	return nil
}
func w55Accept(d []string, s string) bool { return len(d) == 0 || slices.Contains(d, s) }
func w55Subset(a, b w55Route) bool {
	if a.method != b.method || !b.length(len(a.segments)) || a.tail && !b.tail {
		return false
	}
	for i, s := range b.segments {
		if len(s.values) == 0 {
			continue
		}
		d := a.domain(i)
		if len(d) == 0 {
			return false
		}
		for _, v := range d {
			if !w55Accept(s.values, v) {
				return false
			}
		}
	}
	return true
}
func w55Strings(xs []string) []any {
	o := make([]any, len(xs))
	for i, s := range xs {
		o[i] = s
	}
	return o
}
func w55Overlap(a, b w55Route) ([]string, bool) {
	if a.method != b.method {
		return nil, false
	}
	n := max(len(a.segments), len(b.segments))
	if !a.length(n) || !b.length(n) {
		return nil, false
	}
	out := []string{}
	for i := 0; i < n; i++ {
		x, y := a.domain(i), b.domain(i)
		if len(x) == 0 && len(y) == 0 {
			out = append(out, "0")
			continue
		}
		if len(x) == 0 {
			x = y
		}
		ok := false
		for _, v := range x {
			if w55Accept(y, v) {
				out = append(out, v)
				ok = true
				break
			}
		}
		if !ok {
			return nil, false
		}
	}
	return out, true
}
func w55Intersect(ctx context.Context, in al.Inputs) (any, error) {
	rs, e := w55Routes(ctx, in["routes"])
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, a := range rs {
		for _, b := range rs[i+1:] {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if a.method != b.method {
				continue
			}
			w, ok := w55Overlap(a, b)
			var witness any
			if ok {
				witness = w55Strings(w)
			}
			out = append(out, al.Inputs{"left": a.id, "right": b.id, "method": a.method, "overlap": ok, "witness": witness, "left_subset_of_right": w55Subset(a, b), "right_subset_of_left": w55Subset(b, a)})
		}
	}
	return out, nil
}
func w55Dispatch(ctx context.Context, in al.Inputs) (any, error) {
	rs, e := w55Routes(ctx, in["routes"])
	if e != nil {
		return nil, e
	}
	method, ok := in["method"].(string)
	if !ok || !w55Method(method) {
		return nil, al.Reject(al.Invalid)
	}
	raw, ok := in["segments"].([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(raw) > 32 {
		return nil, al.Reject(al.Limit)
	}
	path := []string{}
	for _, v := range raw {
		s, ok := v.(string)
		if !ok || !w55Token(s) {
			return nil, al.Reject(al.Invalid)
		}
		path = append(path, s)
	}
	matches, winners := []any{}, []any{}
	var best int64
	found := false
	for _, r := range rs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if r.method != method || !r.length(len(path)) {
			continue
		}
		captures := al.Inputs{}
		yes := true
		for i, s := range r.segments {
			if !w55Accept(s.values, path[i]) {
				yes = false
				break
			}
			if s.name != "" {
				captures[s.name] = path[i]
			}
		}
		if !yes {
			continue
		}
		matches = append(matches, al.Inputs{"id": r.id, "priority": r.priority, "captures": captures, "tail": w55Strings(path[len(r.segments):])})
		if !found || r.priority > best {
			found = true
			best = r.priority
			winners = []any{r.id}
		} else if r.priority == best {
			winners = append(winners, r.id)
		}
	}
	var winner any
	if len(winners) == 1 {
		winner = winners[0]
	}
	return al.Inputs{"matches": matches, "top_priority_ids": winners, "winner": winner, "ambiguous": len(winners) > 1}, nil
}
func w55Exclusive(ctx context.Context, in al.Inputs) (any, error) {
	rs, e := w55Routes(ctx, in["routes"])
	if e != nil {
		return nil, e
	}
	out := []any{}
	work := 0
	for i, r := range rs {
		// Beyond maximum declared prefix+1, all still-length-admissible
		// routes have only unconstrained tails. Thus no new distinction.
		upper := len(r.segments)
		if r.tail {
			for _, other := range rs {
				if other.method == r.method {
					upper = max(upper, len(other.segments))
				}
			}
			upper++
		}
		var witness []string
		found := false
		for n := len(r.segments); n <= upper && !found; n++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			mask := 0
			for j, s := range rs {
				if j != i && s.method == r.method && s.length(n) {
					mask |= 1 << j
				}
			}
			cand := make([][]string, n)
			for pos := 0; pos < n; pos++ {
				if d := r.domain(pos); len(d) > 0 {
					cand[pos] = d
					continue
				}
				set := map[string]bool{}
				for j, s := range rs {
					if mask&(1<<j) == 0 {
						continue
					}
					for _, v := range s.domain(pos) {
						set[v] = true
					}
				}
				// One fresh valid segment represents all words outside finite listed
				// values. Different candidates cannot be distinguished by any rule.
				for k := 0; ; k++ {
					v := "~" + strconv.Itoa(k)
					if !set[v] {
						set[v] = true
						break
					}
				}
				for s := range set {
					cand[pos] = append(cand[pos], s)
				}
				sort.Strings(cand[pos])
			}
			failed := map[[2]int]bool{}
			path := []string{}
			var search func(int, int) (bool, error)
			search = func(pos, alive int) (bool, error) {
				if ctx.Err() != nil {
					return false, al.Reject(al.Canceled)
				}
				if pos == n {
					return alive == 0, nil
				}
				key := [2]int{pos, alive}
				if failed[key] {
					return false, nil
				}
				for _, s := range cand[pos] {
					work++
					if work > 2_000_000 {
						return false, al.Reject(al.Limit)
					}
					z := alive
					for j, t := range rs {
						if z&(1<<j) != 0 && !w55Accept(t.domain(pos), s) {
							z &^= 1 << j
						}
					}
					path = append(path, s)
					ok, e := search(pos+1, z)
					if e != nil {
						return false, e
					}
					if ok {
						return true, nil
					}
					path = path[:len(path)-1]
				}
				failed[key] = true
				return false, nil
			}
			yes, e := search(0, mask)
			if e != nil {
				return nil, e
			}
			if yes {
				found = true
				witness = append([]string{}, path...)
			}
		}
		var v any
		if found {
			v = w55Strings(witness)
		}
		out = append(out, al.Inputs{"id": r.id, "method": r.method, "exclusive": found, "segments": v})
	}
	return out, nil
}
func w55Fragments(ctx context.Context, in al.Inputs) (any, error) {
	total, ok := in["total_bytes"].(int64)
	rows, a := in["fragments"].([]any)
	if !ok || !a || total < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if total > 256<<10 || len(rows) > 256 {
		return nil, al.Reject(al.Limit)
	}
	data, state := make([]byte, int(total)), make([]byte, int(total))
	decoded := 0
	for _, v := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		offset, a := r["offset"].(int64)
		raw, b := r["data_base64"].(string)
		if !a || !b || offset < 0 || offset > total || raw == "" {
			return nil, al.Reject(al.Invalid)
		}
		if len(raw) > base64.StdEncoding.EncodedLen(256<<10) {
			return nil, al.Reject(al.Limit)
		}
		bytes, e := base64.StdEncoding.Strict().DecodeString(raw)
		if e != nil || base64.StdEncoding.EncodeToString(bytes) != raw || len(bytes) == 0 || int64(len(bytes)) > total-offset {
			return nil, al.Reject(al.Invalid)
		}
		decoded += len(bytes)
		if decoded > 1<<20 {
			return nil, al.Reject(al.Limit)
		}
		for j, x := range bytes {
			if j%4096 == 0 && ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			i := int(offset) + j
			if state[i] == 0 {
				data[i] = x
				state[i] = 1
			} else if data[i] != x {
				state[i] = 2
			}
		}
	}
	missing, conflicts := []any{}, []any{}
	covered := int64(0)
	for i := 0; i < len(state); {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := state[i]
		j := i + 1
		for j < len(state) && state[j] == v {
			j++
		}
		if v != 0 {
			covered += int64(j - i)
		}
		if v != 1 {
			r := al.Inputs{"start": int64(i), "end": int64(j)}
			if v == 0 {
				missing = append(missing, r)
			} else {
				conflicts = append(conflicts, r)
			}
			if len(missing)+len(conflicts) > 4096 {
				return nil, al.Reject(al.Limit)
			}
		}
		i = j
	}
	complete := len(missing) == 0 && len(conflicts) == 0
	var b64 any
	if complete {
		b64 = base64.StdEncoding.EncodeToString(data)
	}
	return al.Inputs{"complete": complete, "total_bytes": total, "covered_bytes": covered, "missing_ranges": missing, "conflict_ranges": conflicts, "data_base64": b64}, nil
}
