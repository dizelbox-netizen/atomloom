package std

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"sort"
	"strings"
	"unicode/utf8"
)

func registerPackageWave81(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"version.filter_saved_semver_constraints", al.Ports{"versions": al.Array, "constraint": al.Object}, w81Filter},
		{"package.resolve_saved_single_version_dependencies", al.Ports{"repository": al.Records, "roots": al.Records}, w81Resolve},
		{"package.audit_saved_dependency_lock", al.Ports{"repository": al.Records, "roots": al.Records, "lock": al.Records}, w81Audit},
		{"package.minimum_churn_saved_dependency_resolution", al.Ports{"repository": al.Records, "roots": al.Records, "prior": al.Records}, w81Churn},
		{"package.find_deletion_minimal_root_conflict", al.Ports{"repository": al.Records, "roots": al.Records}, w81Core},
		{"package.explain_locked_dependency_path", al.Ports{"repository": al.Records, "roots": al.Records, "lock": al.Records, "target": al.String}, w81Explain},
		{"package.plan_prune_unreachable_locked_packages", al.Ports{"repository": al.Records, "roots": al.Records, "lock": al.Records}, w81Prune},
		{"package.compare_saved_dependency_locks", al.Ports{"before": al.Records, "after": al.Records}, w81Diff},
		{"build.plan_saved_content_addressed_rebuild", al.Ports{"tasks": al.Records}, w81Build},
		{"package.audit_saved_file_ownership_conflicts", al.Ports{"entries": al.Records}, w81Files},
		{"package.select_saved_platform_artifact_variant", al.Ports{"os": al.String, "arch": al.String, "features": al.Array, "variants": al.Records}, w81Variant},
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
			raw, err := json.Marshal(v)
			if err != nil {
				return nil, al.Reject(al.Invalid)
			}
			if len(raw) > 1<<20 {
				return nil, al.Reject(al.Limit)
			}
			return v, nil
		}}); e != nil {
			return e
		}
	}
	return nil
}
func w81Array(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w81Name(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && len(s) > 0 && len(s) <= 128 && utf8.ValidString(s) && !strings.ContainsAny(s, "\x00\r\n")
}
func w81Digest(v any) (string, bool) {
	s, ok := v.(string)
	if !ok || len(s) != 64 {
		return "", false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return "", false
		}
	}
	return s, true
}
func w81Version(v any) (string, dtVersion, error) {
	s, ok := v.(string)
	x := dtVersion{}
	if !ok || len(s) > 256 {
		return "", x, al.Reject(al.Invalid)
	}
	m := dtSemver.FindStringSubmatch(s)
	if m == nil {
		return "", x, al.Reject(al.Invalid)
	}
	x.core = [3]string{m[1], m[2], m[3]}
	if m[4] != "" {
		x.pre = strings.Split(m[4], ".")
		for _, p := range x.pre {
			if len(p) > 1 && p[0] == '0' && dtDigits.MatchString(p) {
				return "", x, al.Reject(al.Invalid)
			}
		}
	}
	return s, x, nil
}

type w81Cmp struct {
	op string
	v  dtVersion
}
type w81Constraint struct {
	pre bool
	any [][]w81Cmp
	raw al.Inputs
}

func w81ConstraintLoad(v any) (w81Constraint, error) {
	c := w81Constraint{}
	r, ok := v.(al.Inputs)
	if !ok || len(r) != 2 {
		return c, al.Reject(al.Invalid)
	}
	p, P := r["allow_prerelease"].(bool)
	if !P {
		return c, al.Reject(al.Invalid)
	}
	a, e := w81Array(r["any"], 8)
	if e != nil {
		return c, e
	}
	c.pre, c.raw = p, r
	for _, x := range a {
		b, e := w81Array(x, 8)
		if e != nil {
			return c, e
		}
		cs := []w81Cmp{}
		for _, v := range b {
			q, ok := v.(al.Inputs)
			if !ok || len(q) != 2 {
				return c, al.Reject(al.Invalid)
			}
			op, O := q["op"].(string)
			if !O || op != "=" && op != "!=" && op != "<" && op != "<=" && op != ">" && op != ">=" {
				return c, al.Reject(al.Invalid)
			}
			_, z, e := w81Version(q["version"])
			if e != nil {
				return c, e
			}
			cs = append(cs, w81Cmp{op, z})
		}
		c.any = append(c.any, cs)
	}
	return c, nil
}
func (c w81Constraint) match(v dtVersion) bool {
	if !c.pre && len(v.pre) > 0 {
		return false
	}
	for _, a := range c.any {
		ok := true
		for _, q := range a {
			d := dtSemverCmp(v, q.v)
			switch q.op {
			case "=":
				ok = ok && d == 0
			case "!=":
				ok = ok && d != 0
			case "<":
				ok = ok && d < 0
			case "<=":
				ok = ok && d <= 0
			case ">":
				ok = ok && d > 0
			case ">=":
				ok = ok && d >= 0
			}
		}
		if ok {
			return true
		}
	}
	return false
}
func w81Filter(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w81Array(in["versions"], 512)
	if e != nil {
		return nil, e
	}
	c, e := w81ConstraintLoad(in["constraint"])
	if e != nil {
		return nil, e
	}
	type row struct {
		i int
		s string
		v dtVersion
	}
	m := []row{}
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		s, v, e := w81Version(x)
		if e != nil {
			return nil, e
		}
		if c.match(v) {
			m = append(m, row{i, s, v})
		}
	}
	sort.Slice(m, func(i, j int) bool {
		a, b := m[i], m[j]
		if d := dtSemverCmp(a.v, b.v); d != 0 {
			return d > 0
		}
		if a.s != b.s {
			return a.s < b.s
		}
		return a.i < b.i
	})
	out := []any{}
	for _, r := range m {
		out = append(out, al.Inputs{"ordinal": int64(r.i), "version": r.s})
	}
	return al.Inputs{"matches": out}, nil
}

type w81Req struct {
	name string
	c    w81Constraint
}

func w81Reqs(v any, cap int) ([]w81Req, error) {
	a, e := w81Array(v, cap)
	if e != nil {
		return nil, e
	}
	o := []w81Req{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		n, N := w81Name(r["name"])
		if !N {
			return nil, al.Reject(al.Invalid)
		}
		c, e := w81ConstraintLoad(r["constraint"])
		if e != nil {
			return nil, e
		}
		o = append(o, w81Req{n, c})
	}
	return o, nil
}

type w81Pin struct {
	name, version, digest string
	v                     dtVersion
}
type w81Pkg struct {
	pin w81Pin
	req []w81Req
}

func w81PinLoad(r al.Inputs) (w81Pin, error) {
	p := w81Pin{}
	n, N := w81Name(r["name"])
	d, D := w81Digest(r["digest"])
	if !N || !D {
		return p, al.Reject(al.Invalid)
	}
	s, v, e := w81Version(r["version"])
	if e != nil {
		return p, e
	}
	return w81Pin{n, s, d, v}, nil
}
func w81PinObj(p w81Pin) al.Inputs {
	return al.Inputs{"name": p.name, "version": p.version, "digest": p.digest}
}
func w81Pins(v any) (map[string]w81Pin, error) {
	a, e := w81Array(v, 32)
	if e != nil {
		return nil, e
	}
	o := map[string]w81Pin{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		p, e := w81PinLoad(r)
		if e != nil {
			return nil, e
		}
		if _, ok := o[p.name]; ok {
			return nil, al.Reject(al.Invalid)
		}
		o[p.name] = p
	}
	return o, nil
}
func w81Repo(v any) (map[string][]w81Pkg, error) {
	a, e := w81Array(v, 128)
	if e != nil {
		return nil, e
	}
	o := map[string][]w81Pkg{}
	seen := map[[2]string]bool{}
	total := 0
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		p, e := w81PinLoad(r)
		if e != nil {
			return nil, e
		}
		k := [2]string{p.name, p.version}
		if seen[k] {
			return nil, al.Reject(al.Invalid)
		}
		seen[k] = true
		req, e := w81Reqs(r["requires"], 16)
		if e != nil {
			return nil, e
		}
		total += len(req)
		if total > 1024 {
			return nil, al.Reject(al.Limit)
		}
		o[p.name] = append(o[p.name], w81Pkg{p, req})
	}
	if len(o) > 32 {
		return nil, al.Reject(al.Limit)
	}
	for _, a := range o {
		sort.Slice(a, func(i, j int) bool {
			x, y := a[i].pin, a[j].pin
			if c := dtSemverCmp(x.v, y.v); c != 0 {
				return c > 0
			}
			return x.version < y.version
		})
	}
	return o, nil
}
func w81Keys[V any](m map[string]V) []string {
	o := []string{}
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}
func w81LockObj(m map[string]w81Pin) []any {
	o := []any{}
	for _, k := range w81Keys(m) {
		o = append(o, w81PinObj(m[k]))
	}
	return o
}
func w81Eq(a, b w81Pin) bool { return a.version == b.version && a.digest == b.digest }
func w81Cost(a, b map[string]w81Pin) int {
	cost := 0
	for k, p := range a {
		if q, ok := b[k]; !ok || !w81Eq(p, q) {
			cost++
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			cost++
		}
	}
	return cost
}
func w81Lex(a, b map[string]w81Pin) bool {
	aa, bb := w81Keys(a), w81Keys(b)
	for i := 0; i < min(len(aa), len(bb)); i++ {
		if aa[i] != bb[i] {
			return aa[i] < bb[i]
		}
		x, y := a[aa[i]], b[bb[i]]
		if x.version != y.version {
			return x.version < y.version
		}
		if x.digest != y.digest {
			return x.digest < y.digest
		}
	}
	return len(aa) < len(bb)
}
func w81Search(ctx context.Context, repo map[string][]w81Pkg, roots []w81Req, prior map[string]w81Pin, opt bool, budget *int) (map[string]w81Pin, error) {
	selected := map[string]w81Pkg{}
	var best map[string]w81Pin
	bestCost := 0
	limit := false
	var visit func() bool
	visit = func() bool {
		if ctx.Err() != nil || limit {
			return false
		}
		*budget--
		if *budget < 0 {
			limit = true
			return false
		}
		reqs := map[string][]w81Constraint{}
		for _, r := range roots {
			reqs[r.name] = append(reqs[r.name], r.c)
		}
		for _, p := range selected {
			for _, r := range p.req {
				reqs[r.name] = append(reqs[r.name], r.c)
			}
		}
		keys := w81Keys(reqs)
		name := ""
		for _, k := range keys {
			if p, ok := selected[k]; ok {
				for _, c := range reqs[k] {
					if !c.match(p.pin.v) {
						return false
					}
				}
			} else if name == "" {
				name = k
			}
		}
		if name == "" {
			m := map[string]w81Pin{}
			for k, p := range selected {
				m[k] = p.pin
			}
			cost := w81Cost(prior, m)
			if best == nil || opt && (cost < bestCost || cost == bestCost && w81Lex(m, best)) {
				best, bestCost = m, cost
			}
			return !opt
		}
		for _, p := range repo[name] {
			ok := true
			for _, c := range reqs[name] {
				if !c.match(p.pin.v) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			selected[name] = p
			if visit() {
				return true
			}
			delete(selected, name)
			if limit || ctx.Err() != nil {
				return false
			}
		}
		return false
	}
	visit()
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if limit {
		return nil, al.Reject(al.Limit)
	}
	return best, nil
}
func w81LoadSearch(in al.Inputs) (map[string][]w81Pkg, []w81Req, error) {
	r, e := w81Repo(in["repository"])
	if e != nil {
		return nil, nil, e
	}
	roots, e := w81Reqs(in["roots"], 32)
	return r, roots, e
}
func w81Resolve(ctx context.Context, in al.Inputs) (any, error) {
	r, roots, e := w81LoadSearch(in)
	if e != nil {
		return nil, e
	}
	budget := 100000
	m, e := w81Search(ctx, r, roots, nil, false, &budget)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"satisfiable": m != nil, "lock": w81LockObj(m)}, nil
}
func w81Churn(ctx context.Context, in al.Inputs) (any, error) {
	r, roots, e := w81LoadSearch(in)
	if e != nil {
		return nil, e
	}
	p, e := w81Pins(in["prior"])
	if e != nil {
		return nil, e
	}
	budget := 100000
	m, e := w81Search(ctx, r, roots, p, true, &budget)
	if e != nil {
		return nil, e
	}
	var cost any
	if m != nil {
		cost = int64(w81Cost(p, m))
	}
	return al.Inputs{"satisfiable": m != nil, "churn": cost, "lock": w81LockObj(m)}, nil
}
func w81Core(ctx context.Context, in al.Inputs) (any, error) {
	r, roots, e := w81LoadSearch(in)
	if e != nil {
		return nil, e
	}
	budget := 100000
	m, e := w81Search(ctx, r, roots, nil, false, &budget)
	if e != nil {
		return nil, e
	}
	ids := []any{}
	if m != nil {
		return al.Inputs{"unsatisfiable": false, "root_indices": ids}, nil
	}
	keep := make([]bool, len(roots))
	for i := range keep {
		keep[i] = true
	}
	for i := range roots {
		keep[i] = false
		trial := []w81Req{}
		for j, r := range roots {
			if keep[j] {
				trial = append(trial, r)
			}
		}
		m, e = w81Search(ctx, r, trial, nil, false, &budget)
		if e != nil {
			return nil, e
		}
		if m != nil {
			keep[i] = true
		}
	}
	for i, v := range keep {
		if v {
			ids = append(ids, int64(i))
		}
	}
	return al.Inputs{"unsatisfiable": true, "root_indices": ids}, nil
}

type w81LockCheck struct {
	pins                        map[string]w81Pin
	pkgs                        map[string]w81Pkg
	reached                     map[string]bool
	pinIssues, reqIssues, extra []any
}

func w81Check(ctx context.Context, in al.Inputs) (w81LockCheck, []w81Req, error) {
	o := w81LockCheck{pkgs: map[string]w81Pkg{}, reached: map[string]bool{}, pinIssues: []any{}, reqIssues: []any{}, extra: []any{}}
	r, roots, e := w81LoadSearch(in)
	if e != nil {
		return o, nil, e
	}
	pins, e := w81Pins(in["lock"])
	if e != nil {
		return o, nil, e
	}
	o.pins = pins
	for _, k := range w81Keys(pins) {
		p := pins[k]
		found := false
		for _, q := range r[k] {
			if q.pin.version == p.version {
				found = true
				if q.pin.digest == p.digest {
					o.pkgs[k] = q
				} else {
					o.pinIssues = append(o.pinIssues, al.Inputs{"name": k, "kind": "digest_mismatch"})
				}
				break
			}
		}
		if !found {
			o.pinIssues = append(o.pinIssues, al.Inputs{"name": k, "kind": "version_missing"})
		}
	}
	type item struct {
		from any
		req  w81Req
	}
	queue := []item{}
	for i, r := range roots {
		queue = append(queue, item{int64(i), r})
	}
	for i := 0; i < len(queue); i++ {
		if ctx.Err() != nil {
			return o, nil, al.Reject(al.Canceled)
		}
		x := queue[i]
		k := x.req.name
		p, ok := pins[k]
		kind := ""
		if !ok {
			kind = "missing"
		} else if !x.req.c.match(p.v) {
			kind = "constraint_mismatch"
		}
		if kind != "" {
			o.reqIssues = append(o.reqIssues, al.Inputs{"from": x.from, "name": k, "kind": kind})
		}
		if o.reached[k] {
			continue
		}
		o.reached[k] = true
		if q, ok := o.pkgs[k]; ok {
			for _, req := range q.req {
				queue = append(queue, item{k, req})
			}
		}
	}
	for _, k := range w81Keys(pins) {
		if !o.reached[k] {
			o.extra = append(o.extra, k)
		}
	}
	return o, roots, nil
}
func w81Audit(ctx context.Context, in al.Inputs) (any, error) {
	x, _, e := w81Check(ctx, in)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"valid": len(x.pinIssues) == 0 && len(x.reqIssues) == 0 && len(x.extra) == 0, "pin_issues": x.pinIssues, "requirement_issues": x.reqIssues, "unreachable": x.extra}, nil
}
func w81Explain(ctx context.Context, in al.Inputs) (any, error) {
	x, roots, e := w81Check(ctx, in)
	if e != nil {
		return nil, e
	}
	if len(x.pinIssues) > 0 || len(x.reqIssues) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	target, T := w81Name(in["target"])
	if !T {
		return nil, al.Reject(al.Invalid)
	}
	type edge struct {
		from any
		r    w81Req
	}
	type path struct {
		name  string
		edges []edge
	}
	q := []path{}
	seen := map[string]bool{}
	ord := make([]int, len(roots))
	for i := range ord {
		ord[i] = i
	}
	sort.SliceStable(ord, func(i, j int) bool { return roots[ord[i]].name < roots[ord[j]].name })
	for _, i := range ord {
		r := roots[i]
		if !seen[r.name] {
			seen[r.name] = true
			q = append(q, path{r.name, []edge{{int64(i), r}}})
		}
	}
	for i := 0; i < len(q); i++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		p := q[i]
		if p.name == target {
			out := []any{}
			for _, a := range p.edges {
				out = append(out, al.Inputs{"from": a.from, "name": a.r.name, "constraint": a.r.c.raw, "version": x.pins[a.r.name].version, "digest": x.pins[a.r.name].digest})
			}
			return al.Inputs{"found": true, "path": out}, nil
		}
		rs := append([]w81Req{}, x.pkgs[p.name].req...)
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].name < rs[j].name })
		for _, r := range rs {
			if !seen[r.name] {
				seen[r.name] = true
				q = append(q, path{r.name, append(append([]edge{}, p.edges...), edge{p.name, r})})
			}
		}
	}
	return al.Inputs{"found": false, "path": []any{}}, nil
}
func w81Prune(ctx context.Context, in al.Inputs) (any, error) {
	x, _, e := w81Check(ctx, in)
	if e != nil {
		return nil, e
	}
	if len(x.pinIssues) > 0 || len(x.reqIssues) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	keep := map[string]w81Pin{}
	drop := []any{}
	for _, k := range w81Keys(x.pins) {
		if x.reached[k] {
			keep[k] = x.pins[k]
		} else {
			drop = append(drop, w81PinObj(x.pins[k]))
		}
	}
	return al.Inputs{"retained": w81LockObj(keep), "removed": drop}, nil
}
func w81Diff(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w81Pins(in["before"])
	if e != nil {
		return nil, e
	}
	b, e := w81Pins(in["after"])
	if e != nil {
		return nil, e
	}
	names := map[string]bool{}
	for k := range a {
		names[k] = true
	}
	for k := range b {
		names[k] = true
	}
	out := []any{}
	for _, k := range w81Keys(names) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x, X := a[k]
		y, Y := b[k]
		if X && Y && w81Eq(x, y) {
			continue
		}
		var before, after any
		if X {
			before = w81PinObj(x)
		}
		if Y {
			after = w81PinObj(y)
		}
		kind := ""
		switch {
		case !X:
			kind = "added"
		case !Y:
			kind = "removed"
		case dtSemverCmp(y.v, x.v) > 0:
			kind = "upgrade"
		case dtSemverCmp(y.v, x.v) < 0:
			kind = "downgrade"
		case x.version != y.version:
			kind = "equal_precedence_version_changed"
		default:
			kind = "digest_changed"
		}
		out = append(out, al.Inputs{"name": k, "kind": kind, "before": before, "after": after})
	}
	return al.Inputs{"changes": out}, nil
}

type w81Task struct {
	name, recipe string
	inputs, deps []string
	cached       string
}

func w81Strings(v any, cap int, unique bool, validate func(any) (string, bool)) ([]string, error) {
	a, e := w81Array(v, cap)
	if e != nil {
		return nil, e
	}
	o := []string{}
	seen := map[string]bool{}
	for _, x := range a {
		s, ok := validate(x)
		if !ok || unique && seen[s] {
			return nil, al.Reject(al.Invalid)
		}
		seen[s] = true
		o = append(o, s)
	}
	return o, nil
}
func w81Key(t w81Task, keys map[string]string) string {
	h := sha256.New()
	frame := func(s string) {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(len(s)))
		h.Write(b[:])
		h.Write([]byte(s))
	}
	frame("atomloom-build-key-v1")
	frame(t.name)
	frame(t.recipe)
	frame("inputs")
	for _, x := range t.inputs {
		frame(x)
	}
	frame("dependencies")
	for _, d := range t.deps {
		frame(d)
		frame(keys[d])
	}
	return hex.EncodeToString(h.Sum(nil))
}
func w81Build(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w81Array(in["tasks"], 128)
	if e != nil {
		return nil, e
	}
	tasks := map[string]w81Task{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		n, N := w81Name(r["name"])
		recipe, R := w81Digest(r["recipe_sha256"])
		if !N || !R {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok := tasks[n]; ok {
			return nil, al.Reject(al.Invalid)
		}
		ins, e := w81Strings(r["input_digests"], 64, false, w81Digest)
		if e != nil {
			return nil, e
		}
		ds, e := w81Strings(r["dependencies"], 64, true, w81Name)
		if e != nil {
			return nil, e
		}
		sort.Strings(ds)
		c, ok := r["cached_key"]
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		cached := ""
		if c != nil {
			cached, ok = w81Digest(c)
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
		tasks[n] = w81Task{n, recipe, ins, ds, cached}
	}
	names := w81Keys(tasks)
	for _, t := range tasks {
		for _, d := range t.deps {
			if _, ok := tasks[d]; !ok {
				return nil, al.Reject(al.Invalid)
			}
		}
	}
	keys := map[string]string{}
	out := []any{}
	rebuild := []any{}
	for len(keys) < len(tasks) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		found := false
		for _, n := range names {
			if keys[n] != "" {
				continue
			}
			t := tasks[n]
			ready := true
			for _, d := range t.deps {
				if keys[d] == "" {
					ready = false
					break
				}
			}
			if !ready {
				continue
			}
			key := w81Key(t, keys)
			keys[n] = key
			match := key == t.cached
			out = append(out, al.Inputs{"name": n, "key": key, "cached_key_matches": match})
			if !match {
				rebuild = append(rebuild, n)
			}
			found = true
			break
		}
		if !found {
			return nil, al.Reject(al.Invalid)
		}
	}
	return al.Inputs{"tasks": out, "rebuild": rebuild}, nil
}
func w81Path(v any) (string, bool) {
	s, ok := v.(string)
	if !ok || len(s) == 0 || len(s) > 512 || !utf8.ValidString(s) || strings.ContainsAny(s, "\\\x00\r\n") || strings.HasPrefix(s, "/") {
		return "", false
	}
	for _, p := range strings.Split(s, "/") {
		if p == "" || p == "." || p == ".." || strings.Contains(p, ":") {
			return "", false
		}
		for _, c := range p {
			if c < 32 || c == 127 {
				return "", false
			}
		}
	}
	return s, true
}

type w81File struct{ pkg, path, kind, digest string }

func w81Files(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w81Array(in["entries"], 1024)
	if e != nil {
		return nil, e
	}
	entries := []w81File{}
	seen := map[[2]string]bool{}
	groups := map[string][]int{}
	for i, x := range a {
		r, ok := x.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		p, P := w81Name(r["package"])
		path, S := w81Path(r["path"])
		kind, K := r["kind"].(string)
		if !P || !S || !K || kind != "file" && kind != "directory" || seen[[2]string{p, path}] {
			return nil, al.Reject(al.Invalid)
		}
		seen[[2]string{p, path}] = true
		d := ""
		if kind == "file" {
			var ok bool
			d, ok = w81Digest(r["digest"])
			if !ok || len(r) != 4 {
				return nil, al.Reject(al.Invalid)
			}
		} else if len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		entries = append(entries, w81File{p, path, kind, d})
		groups[path] = append(groups[path], i)
	}
	conflicts := []any{}
	for i, a := range entries {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := i + 1; j < len(entries); j++ {
			b := entries[j]
			kind := ""
			if a.path == b.path {
				if a.kind != b.kind {
					kind = "kind_mismatch"
				} else if a.kind == "file" && a.digest != b.digest {
					kind = "content_mismatch"
				}
			} else if a.kind == "file" && strings.HasPrefix(b.path, a.path+"/") || b.kind == "file" && strings.HasPrefix(a.path, b.path+"/") {
				kind = "file_ancestor"
			}
			if kind != "" {
				if len(conflicts) >= 8192 {
					return nil, al.Reject(al.Limit)
				}
				conflicts = append(conflicts, al.Inputs{"left": int64(i), "right": int64(j), "kind": kind})
			}
		}
	}
	shared := []any{}
	for _, path := range w81Keys(groups) {
		ids := groups[path]
		if len(ids) < 2 {
			continue
		}
		x := entries[ids[0]]
		if x.kind != "file" {
			continue
		}
		owners := []string{}
		ok := true
		for _, i := range ids {
			v := entries[i]
			if v.kind != "file" || v.digest != x.digest {
				ok = false
				break
			}
			owners = append(owners, v.pkg)
		}
		if ok {
			sort.Strings(owners)
			o := []any{}
			for _, p := range owners {
				o = append(o, p)
			}
			shared = append(shared, al.Inputs{"path": path, "digest": x.digest, "packages": o})
		}
	}
	return al.Inputs{"conflict_free": len(conflicts) == 0, "conflicts": conflicts, "identical_shared_files": shared}, nil
}
func w81Platform(v any) (string, bool) {
	s, ok := w81Name(v)
	if !ok || len(s) > 32 {
		return "", false
	}
	if s == "*" {
		return s, true
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return "", false
		}
	}
	return s, true
}
func w81Variant(ctx context.Context, in al.Inputs) (any, error) {
	os, O := w81Platform(in["os"])
	arch, A := w81Platform(in["arch"])
	if !O || !A || os == "*" || arch == "*" {
		return nil, al.Reject(al.Invalid)
	}
	fs, e := w81Strings(in["features"], 64, true, w81Platform)
	if e != nil {
		return nil, e
	}
	features := map[string]bool{}
	for _, s := range fs {
		if s == "*" {
			return nil, al.Reject(al.Invalid)
		}
		features[s] = true
	}
	a, e := w81Array(in["variants"], 128)
	if e != nil {
		return nil, e
	}
	type variant struct {
		id, digest         string
		priority           int64
		specific, features int
	}
	eligible := []variant{}
	seen := map[string]bool{}
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 6 {
			return nil, al.Reject(al.Invalid)
		}
		id, I := w81Name(r["id"])
		o, O := w81Platform(r["os"])
		ar, A := w81Platform(r["arch"])
		d, D := w81Digest(r["digest"])
		p, P := r["priority"].(int64)
		if !I || !O || !A || !D || !P || seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		fs, e := w81Strings(r["features"], 64, true, w81Platform)
		if e != nil {
			return nil, e
		}
		ok = o == os || o == "*"
		ok = ok && (ar == arch || ar == "*")
		for _, f := range fs {
			if f == "*" {
				return nil, al.Reject(al.Invalid)
			}
			ok = ok && features[f]
		}
		if ok {
			s := 0
			if o != "*" {
				s++
			}
			if ar != "*" {
				s++
			}
			eligible = append(eligible, variant{id, d, p, s, len(fs)})
		}
	}
	sort.Slice(eligible, func(i, j int) bool {
		a, b := eligible[i], eligible[j]
		if a.priority != b.priority {
			return a.priority > b.priority
		}
		if a.specific != b.specific {
			return a.specific > b.specific
		}
		if a.features != b.features {
			return a.features > b.features
		}
		return a.id < b.id
	})
	out, tied := []any{}, []any{}
	var selected any
	status := "no_match"
	if len(eligible) > 0 {
		top := eligible[0]
		for _, a := range eligible {
			out = append(out, a.id)
			if a.priority == top.priority && a.specific == top.specific && a.features == top.features {
				tied = append(tied, a.id)
			}
		}
		if len(tied) == 1 {
			status = "selected"
			selected = al.Inputs{"id": top.id, "digest": top.digest}
		} else {
			status = "ambiguous"
		}
	}
	return al.Inputs{"status": status, "eligible": out, "top_ties": tied, "selected": selected}, nil
}
