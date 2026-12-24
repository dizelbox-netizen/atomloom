package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

func registerWorksheetWave77(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"worksheet.translate_a1_formula_copy", al.Ports{"formula": al.String, "source": al.String, "target": al.String}, w77Copy},
		{"worksheet.rewrite_a1_formula_axis_edit", al.Ports{"formula": al.String, "axis": al.String, "kind": al.String, "index": al.Int, "count": al.Int}, w77Axis},
		{"worksheet.audit_a1_formula_dependencies", al.Ports{"cells": al.Records}, w77Audit},
		{"worksheet.evaluate_exact_a1_workbook", al.Ports{"cells": al.Records}, w77Evaluate},
		{"worksheet.plan_incremental_a1_recalculation", al.Ports{"cells": al.Records, "changed": al.Array}, w77Incremental},
		{"worksheet.discover_relative_a1_formula_families", al.Ports{"cells": al.Records}, w77Families},
		{"worksheet.audit_transitive_a1_formula_input_leaves", al.Ports{"cells": al.Records, "targets": al.Array}, w77Leaves},
		{"worksheet.audit_merged_cell_regions", al.Ports{"merges": al.Array, "occupied": al.Array}, w77Merged},
		{"worksheet.materialize_multilevel_merged_header_paths", al.Ports{"rows": al.Int, "columns": al.Int, "cells": al.Records, "merges": al.Array}, w77Headers},
		{"worksheet.discover_sparse_occupied_cell_regions", al.Ports{"occupied": al.Array}, w77Regions},
		{"worksheet.plan_vertical_row_block_pagination_int", al.Ports{"heights": al.Array, "header_rows": al.Int, "page_height": al.Int, "keep_together": al.Records}, w77Pages},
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

const w77Rows = 1048576
const w77Cols = 16384

type w77Cell struct{ row, col int }
type w77Ref struct {
	p          w77Cell
	ar, ac     bool
	start, end int
}

func w77Valid(p w77Cell) bool {
	return p.row >= 1 && p.row <= w77Rows && p.col >= 1 && p.col <= w77Cols
}
func w77Less(a, b w77Cell) bool { return a.row < b.row || a.row == b.row && a.col < b.col }
func w77Col(n int) string {
	o := ""
	for n > 0 {
		n--
		o = string(byte('A'+n%26)) + o
		n /= 26
	}
	return o
}
func w77Name(p w77Cell) string { return w77Col(p.col) + strconv.Itoa(p.row) }
func w77RefText(r w77Ref) string {
	s := ""
	if r.ac {
		s = "$"
	}
	s += w77Col(r.p.col)
	if r.ar {
		s += "$"
	}
	return s + strconv.Itoa(r.p.row)
}
func w77ScanRef(s string, i int) (w77Ref, int, bool) {
	r := w77Ref{start: i}
	if i < len(s) && s[i] == '$' {
		r.ac = true
		i++
	}
	start := i
	for i < len(s) && s[i] >= 'A' && s[i] <= 'Z' {
		if i-start >= 3 {
			return r, i, false
		}
		r.p.col = r.p.col*26 + int(s[i]-'A'+1)
		i++
	}
	if i == start {
		return r, i, false
	}
	if i < len(s) && s[i] == '$' {
		r.ar = true
		i++
	}
	start = i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		if i-start >= 7 {
			return r, i, false
		}
		r.p.row = r.p.row*10 + int(s[i]-'0')
		i++
	}
	if i == start || s[start] == '0' || !w77Valid(r.p) {
		return r, i, false
	}
	r.end = i
	return r, i, true
}
func w77CellRead(v any) (w77Cell, error) {
	s, ok := v.(string)
	if !ok {
		return w77Cell{}, al.Reject(al.Invalid)
	}
	r, i, ok := w77ScanRef(s, 0)
	if !ok || i != len(s) || r.ar || r.ac {
		return w77Cell{}, al.Reject(al.Invalid)
	}
	return r.p, nil
}
func w77Array(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}

type w77Expr struct {
	op     string
	number *big.Int
	a, b   w77Ref
	args   []*w77Expr
}
type w77Parser struct {
	s    string
	i, n int
	err  error
}

func (p *w77Parser) skip() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
}
func (p *w77Parser) take(c byte) bool {
	p.skip()
	if p.i < len(p.s) && p.s[p.i] == c {
		p.i++
		return true
	}
	return false
}
func (p *w77Parser) fail(e error) *w77Expr {
	if p.err == nil {
		p.err = e
	}
	return nil
}
func (p *w77Parser) node(x *w77Expr) *w77Expr {
	p.n++
	if p.n > 256 {
		return p.fail(al.Reject(al.Limit))
	}
	return x
}
func (p *w77Parser) expr(depth int) *w77Expr {
	if depth > 32 {
		return p.fail(al.Reject(al.Limit))
	}
	a := p.term(depth)
	for a != nil && p.err == nil {
		p.skip()
		if p.i >= len(p.s) || (p.s[p.i] != '+' && p.s[p.i] != '-') {
			break
		}
		op := string(p.s[p.i])
		p.i++
		b := p.term(depth)
		if b == nil {
			return nil
		}
		a = p.node(&w77Expr{op: op, args: []*w77Expr{a, b}})
	}
	return a
}
func (p *w77Parser) term(depth int) *w77Expr {
	a := p.unary(depth)
	for a != nil && p.err == nil {
		p.skip()
		if p.i >= len(p.s) || (p.s[p.i] != '*' && p.s[p.i] != '/') {
			break
		}
		op := string(p.s[p.i])
		p.i++
		b := p.unary(depth)
		if b == nil {
			return nil
		}
		a = p.node(&w77Expr{op: op, args: []*w77Expr{a, b}})
	}
	return a
}
func (p *w77Parser) unary(depth int) *w77Expr {
	if depth > 32 {
		return p.fail(al.Reject(al.Limit))
	}
	p.skip()
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		op := "u" + string(p.s[p.i])
		p.i++
		a := p.unary(depth + 1)
		if a == nil {
			return nil
		}
		return p.node(&w77Expr{op: op, args: []*w77Expr{a}})
	}
	return p.primary(depth)
}
func (p *w77Parser) primary(depth int) *w77Expr {
	if depth > 32 {
		return p.fail(al.Reject(al.Limit))
	}
	p.skip()
	if p.i >= len(p.s) {
		return p.fail(al.Reject(al.Invalid))
	}
	if p.take('(') {
		a := p.expr(depth + 1)
		if a == nil || !p.take(')') {
			return p.fail(al.Reject(al.Invalid))
		}
		return a
	}
	if p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		start := p.i
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
		}
		s := p.s[start:p.i]
		if len(s) > 19 || len(s) > 1 && s[0] == '0' {
			return p.fail(al.Reject(al.Invalid))
		}
		n, ok := new(big.Int).SetString(s, 10)
		if !ok {
			return p.fail(al.Reject(al.Invalid))
		}
		return p.node(&w77Expr{op: "num", number: n})
	}
	start := p.i
	for p.i < len(p.s) && p.s[p.i] >= 'A' && p.s[p.i] <= 'Z' {
		p.i++
	}
	name := p.s[start:p.i]
	if name != "" && p.take('(') {
		if name != "SUM" && name != "MIN" && name != "MAX" && name != "COUNT" {
			return p.fail(al.Reject(al.Invalid))
		}
		args := []*w77Expr{}
		for {
			a := p.expr(depth + 1)
			if a == nil {
				return nil
			}
			args = append(args, a)
			if p.take(')') {
				break
			}
			if !p.take(',') {
				return p.fail(al.Reject(al.Invalid))
			}
		}
		return p.node(&w77Expr{op: name, args: args})
	}
	p.i = start
	r, i, ok := w77ScanRef(p.s, p.i)
	if !ok {
		return p.fail(al.Reject(al.Invalid))
	}
	p.i = i
	if p.take(':') {
		p.skip()
		b, j, ok := w77ScanRef(p.s, p.i)
		if !ok || b.p.row < r.p.row || b.p.col < r.p.col {
			return p.fail(al.Reject(al.Invalid))
		}
		p.i = j
		return p.node(&w77Expr{op: "range", a: r, b: b})
	}
	return p.node(&w77Expr{op: "ref", a: r})
}
func w77Parse(v any) (string, *w77Expr, error) {
	s, ok := v.(string)
	if !ok || len(s) == 0 || s[0] != '=' || !utf8.ValidString(s) {
		return "", nil, al.Reject(al.Invalid)
	}
	if len(s) > 4096 {
		return "", nil, al.Reject(al.Limit)
	}
	p := &w77Parser{s: s, i: 1}
	x := p.expr(0)
	p.skip()
	if p.err != nil {
		return "", nil, p.err
	}
	if x == nil || p.i != len(s) {
		return "", nil, al.Reject(al.Invalid)
	}
	var check func(*w77Expr, bool, int) error
	check = func(x *w77Expr, allow bool, d int) error {
		if d > 64 {
			return al.Reject(al.Limit)
		}
		if x.op == "range" && !allow {
			return al.Reject(al.Invalid)
		}
		f := x.op == "SUM" || x.op == "MIN" || x.op == "MAX" || x.op == "COUNT"
		for _, a := range x.args {
			if e := check(a, f, d+1); e != nil {
				return e
			}
		}
		return nil
	}
	if e := check(x, false, 0); e != nil {
		return "", nil, e
	}
	return s, x, nil
}
func w77Walk(x *w77Expr, f func(*w77Expr) error) error {
	if e := f(x); e != nil {
		return e
	}
	for _, a := range x.args {
		if e := w77Walk(a, f); e != nil {
			return e
		}
	}
	return nil
}

type w77Edit struct {
	start, end int
	text       string
}

func w77Rewrite(s string, x *w77Expr, f func(w77Ref, *w77Ref) (w77Ref, w77Ref, error)) (any, error) {
	edits := []w77Edit{}
	e := w77Walk(x, func(n *w77Expr) error {
		if n.op != "ref" && n.op != "range" {
			return nil
		}
		var b *w77Ref
		if n.op == "range" {
			b = &n.b
		}
		a, c, e := f(n.a, b)
		if e != nil {
			return e
		}
		if !w77Valid(a.p) || b != nil && (!w77Valid(c.p) || a.p.row > c.p.row || a.p.col > c.p.col) {
			return al.Reject(al.Invalid)
		}
		edits = append(edits, w77Edit{n.a.start, n.a.end, w77RefText(a)})
		if b != nil {
			edits = append(edits, w77Edit{b.start, b.end, w77RefText(c)})
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var o strings.Builder
	pos := 0
	for _, v := range edits {
		o.WriteString(s[pos:v.start])
		o.WriteString(v.text)
		pos = v.end
	}
	o.WriteString(s[pos:])
	if o.Len() > 4096 {
		return nil, al.Reject(al.Limit)
	}
	return al.Inputs{"formula": o.String()}, nil
}
func w77Copy(ctx context.Context, in al.Inputs) (any, error) {
	s, x, e := w77Parse(in["formula"])
	if e != nil {
		return nil, e
	}
	a, e := w77CellRead(in["source"])
	if e != nil {
		return nil, e
	}
	b, e := w77CellRead(in["target"])
	if e != nil {
		return nil, e
	}
	shift := func(r w77Ref) w77Ref {
		if !r.ar {
			r.p.row += b.row - a.row
		}
		if !r.ac {
			r.p.col += b.col - a.col
		}
		return r
	}
	return w77Rewrite(s, x, func(a w77Ref, b *w77Ref) (w77Ref, w77Ref, error) {
		if b == nil {
			return shift(a), w77Ref{}, nil
		}
		return shift(a), shift(*b), nil
	})
}
func w77Axis(ctx context.Context, in al.Inputs) (any, error) {
	s, x, e := w77Parse(in["formula"])
	if e != nil {
		return nil, e
	}
	axis, A := in["axis"].(string)
	kind, K := in["kind"].(string)
	idx, I := in["index"].(int64)
	count, C := in["count"].(int64)
	lim := int64(w77Rows)
	if axis == "column" {
		lim = w77Cols
	}
	if !A || !K || !I || !C || axis != "row" && axis != "column" || kind != "insert" && kind != "delete" || idx < 1 || idx > lim || count < 1 || count > lim-idx+1 {
		return nil, al.Reject(al.Invalid)
	}
	get := func(r w77Ref) int64 {
		if axis == "row" {
			return int64(r.p.row)
		}
		return int64(r.p.col)
	}
	put := func(r w77Ref, v int64) w77Ref {
		if axis == "row" {
			r.p.row = int(v)
		} else {
			r.p.col = int(v)
		}
		return r
	}
	return w77Rewrite(s, x, func(a w77Ref, b *w77Ref) (w77Ref, w77Ref, error) {
		lo := get(a)
		hi := lo
		if b != nil {
			hi = get(*b)
		}
		if kind == "insert" {
			if idx <= lo {
				lo += count
				hi += count
			} else if idx <= hi {
				hi += count
			}
		} else {
			end := idx + count - 1
			if hi < idx {
			} else if lo > end {
				lo -= count
				hi -= count
			} else {
				if lo >= idx && hi <= end {
					return a, w77Ref{}, al.Reject(al.Invalid)
				}
				if lo >= idx {
					lo = idx
				}
				if hi <= end {
					hi = idx - 1
				} else {
					hi -= count
				}
			}
		}
		if lo < 1 || hi > lim || lo > hi {
			return a, w77Ref{}, al.Reject(al.Invalid)
		}
		a = put(a, lo)
		if b == nil {
			return a, w77Ref{}, nil
		}
		return a, put(*b, hi), nil
	})
}

type w77Entry struct {
	p     w77Cell
	value *big.Rat
	expr  *w77Expr
	deps  []w77Cell
}
type w77Book struct {
	cells map[w77Cell]*w77Entry
	keys  []w77Cell
}

func w77Sort(m map[w77Cell]bool) []w77Cell {
	o := []w77Cell{}
	for k := range m {
		o = append(o, k)
	}
	sort.Slice(o, func(i, j int) bool { return w77Less(o[i], o[j]) })
	return o
}
func w77Names(a []w77Cell) []any {
	o := make([]any, len(a))
	for i, p := range a {
		o[i] = w77Name(p)
	}
	return o
}
func w77Deps(x *w77Expr) ([]w77Cell, error) {
	m := map[w77Cell]bool{}
	count := 0
	e := w77Walk(x, func(n *w77Expr) error {
		if n.op == "ref" {
			count++
			m[n.a.p] = true
		} else if n.op == "range" {
			a, b := n.a.p, n.b.p
			size := int64(b.row-a.row+1) * int64(b.col-a.col+1)
			if size > 4096 {
				return al.Reject(al.Limit)
			}
			count += int(size)
			if count > 4096 {
				return al.Reject(al.Limit)
			}
			for i := a.row; i <= b.row; i++ {
				for j := a.col; j <= b.col; j++ {
					m[w77Cell{i, j}] = true
				}
			}
		}
		if count > 4096 {
			return al.Reject(al.Limit)
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return w77Sort(m), nil
}
func w77Load(ctx context.Context, in al.Inputs) (w77Book, error) {
	b := w77Book{cells: map[w77Cell]*w77Entry{}}
	a, e := w77Array(in["cells"], 256)
	if e != nil {
		return b, e
	}
	total := 0
	for _, x := range a {
		if ctx.Err() != nil {
			return b, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return b, al.Reject(al.Invalid)
		}
		p, e := w77CellRead(r["cell"])
		if e != nil {
			return b, e
		}
		if b.cells[p] != nil {
			return b, al.Reject(al.Invalid)
		}
		n := &w77Entry{p: p}
		if v, ok := r["value"].(int64); ok {
			n.value = new(big.Rat).SetInt64(v)
		} else {
			_, x, e := w77Parse(r["formula"])
			if e != nil {
				return b, e
			}
			n.expr = x
			n.deps, e = w77Deps(x)
			if e != nil {
				return b, e
			}
			total += len(n.deps)
			if total > 32768 {
				return b, al.Reject(al.Limit)
			}
		}
		b.cells[p] = n
		b.keys = append(b.keys, p)
	}
	sort.Slice(b.keys, func(i, j int) bool { return w77Less(b.keys[i], b.keys[j]) })
	return b, nil
}
func w77Graph(ctx context.Context, b w77Book) ([]any, []any, []any, []w77Cell, error) {
	direct, missing, cycles := []any{}, []any{}, []any{}
	for _, p := range b.keys {
		n := b.cells[p]
		if n.expr == nil {
			continue
		}
		direct = append(direct, al.Inputs{"cell": w77Name(p), "dependencies": w77Names(n.deps)})
		for _, q := range n.deps {
			if b.cells[q] == nil {
				missing = append(missing, al.Inputs{"cell": w77Name(p), "missing": w77Name(q)})
			}
		}
	}
	reach := map[w77Cell]map[w77Cell]bool{}
	for _, p := range b.keys {
		if ctx.Err() != nil {
			return nil, nil, nil, nil, al.Reject(al.Canceled)
		}
		m := map[w77Cell]bool{}
		q := append([]w77Cell{}, b.cells[p].deps...)
		for len(q) > 0 {
			x := q[len(q)-1]
			q = q[:len(q)-1]
			if m[x] || b.cells[x] == nil {
				continue
			}
			m[x] = true
			q = append(q, b.cells[x].deps...)
		}
		reach[p] = m
	}
	seen := map[w77Cell]bool{}
	for _, p := range b.keys {
		if seen[p] || !reach[p][p] {
			continue
		}
		group := []w77Cell{}
		for _, q := range b.keys {
			if reach[p][q] && reach[q][p] {
				group = append(group, q)
				seen[q] = true
			}
		}
		cycles = append(cycles, w77Names(group))
	}
	order := []w77Cell{}
	done := map[w77Cell]bool{}
	if len(missing) == 0 && len(cycles) == 0 {
		for len(order) < len(b.keys) {
			found := false
			for _, p := range b.keys {
				if done[p] {
					continue
				}
				ok := true
				for _, q := range b.cells[p].deps {
					if !done[q] {
						ok = false
						break
					}
				}
				if ok {
					order = append(order, p)
					done[p] = true
					found = true
					break
				}
			}
			if !found {
				return nil, nil, nil, nil, al.Reject(al.Invalid)
			}
		}
	}
	return direct, missing, cycles, order, nil
}
func w77Audit(ctx context.Context, in al.Inputs) (any, error) {
	b, e := w77Load(ctx, in)
	if e != nil {
		return nil, e
	}
	d, m, c, o, e := w77Graph(ctx, b)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"dependencies": d, "missing": m, "cycles": c, "evaluation_order": w77Names(o)}, nil
}
func w77CheckRat(r *big.Rat) (*big.Rat, error) {
	if r.Num().BitLen() > 4096 || r.Denom().BitLen() > 4096 {
		return nil, al.Reject(al.Limit)
	}
	return r, nil
}
func w77Eval(ctx context.Context, x *w77Expr, values map[w77Cell]*big.Rat) (*big.Rat, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	switch x.op {
	case "num":
		return new(big.Rat).SetInt(x.number), nil
	case "ref":
		return new(big.Rat).Set(values[x.a.p]), nil
	case "range":
		return nil, al.Reject(al.Invalid)
	}
	args := []*big.Rat{}
	for _, a := range x.args {
		if a.op == "range" {
			for i := a.a.p.row; i <= a.b.p.row; i++ {
				for j := a.a.p.col; j <= a.b.p.col; j++ {
					args = append(args, values[w77Cell{i, j}])
				}
			}
		} else {
			v, e := w77Eval(ctx, a, values)
			if e != nil {
				return nil, e
			}
			args = append(args, v)
		}
	}
	r := new(big.Rat)
	switch x.op {
	case "+":
		r.Add(args[0], args[1])
	case "-":
		r.Sub(args[0], args[1])
	case "*":
		r.Mul(args[0], args[1])
	case "/":
		if args[1].Sign() == 0 {
			return nil, al.Reject(al.Invalid)
		}
		r.Quo(args[0], args[1])
	case "u+":
		r.Set(args[0])
	case "u-":
		r.Neg(args[0])
	case "COUNT":
		r.SetInt64(int64(len(args)))
	case "SUM":
		for _, v := range args {
			r.Add(r, v)
			if _, e := w77CheckRat(r); e != nil {
				return nil, e
			}
		}
	case "MIN", "MAX":
		r.Set(args[0])
		for _, v := range args[1:] {
			if x.op == "MIN" && v.Cmp(r) < 0 || x.op == "MAX" && v.Cmp(r) > 0 {
				r.Set(v)
			}
		}
	default:
		return nil, al.Reject(al.Invalid)
	}
	return w77CheckRat(r)
}
func w77Evaluate(ctx context.Context, in al.Inputs) (any, error) {
	b, e := w77Load(ctx, in)
	if e != nil {
		return nil, e
	}
	_, m, c, o, e := w77Graph(ctx, b)
	if e != nil {
		return nil, e
	}
	if len(m) > 0 || len(c) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	v := map[w77Cell]*big.Rat{}
	for _, p := range o {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		n := b.cells[p]
		if n.expr == nil {
			v[p] = n.value
		} else {
			x, e := w77Eval(ctx, n.expr, v)
			if e != nil {
				return nil, e
			}
			v[p] = x
		}
	}
	out := []any{}
	for _, p := range b.keys {
		out = append(out, al.Inputs{"cell": w77Name(p), "value": v[p].RatString()})
	}
	return al.Inputs{"values": out, "evaluation_order": w77Names(o)}, nil
}
func w77Target(v any, b w77Book) (map[w77Cell]bool, error) {
	a, e := w77Array(v, 256)
	if e != nil {
		return nil, e
	}
	m := map[w77Cell]bool{}
	for _, x := range a {
		p, e := w77CellRead(x)
		if e != nil {
			return nil, e
		}
		if b.cells[p] == nil || m[p] {
			return nil, al.Reject(al.Invalid)
		}
		m[p] = true
	}
	return m, nil
}
func w77Incremental(ctx context.Context, in al.Inputs) (any, error) {
	b, e := w77Load(ctx, in)
	if e != nil {
		return nil, e
	}
	_, m, c, o, e := w77Graph(ctx, b)
	if e != nil {
		return nil, e
	}
	if len(m) > 0 || len(c) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	changed, e := w77Target(in["changed"], b)
	if e != nil {
		return nil, e
	}
	affected := map[w77Cell]bool{}
	for p := range changed {
		affected[p] = true
	}
	out := []w77Cell{}
	for _, p := range o {
		n := b.cells[p]
		for _, q := range n.deps {
			if affected[q] {
				affected[p] = true
			}
		}
		if affected[p] && n.expr != nil {
			out = append(out, p)
		}
	}
	return al.Inputs{"recalculate": w77Names(out)}, nil
}
func w77Pattern(x *w77Expr, p w77Cell) string {
	ref := func(r w77Ref) string {
		a, b := "r"+strconv.Itoa(r.p.row-p.row), "c"+strconv.Itoa(r.p.col-p.col)
		if r.ar {
			a = "R" + strconv.Itoa(r.p.row)
		}
		if r.ac {
			b = "C" + strconv.Itoa(r.p.col)
		}
		return a + b
	}
	switch x.op {
	case "num":
		return "n" + x.number.String()
	case "ref":
		return ref(x.a)
	case "range":
		return "range(" + ref(x.a) + "," + ref(x.b) + ")"
	}
	args := []string{}
	for _, a := range x.args {
		args = append(args, w77Pattern(a, p))
	}
	return x.op + "(" + strings.Join(args, ",") + ")"
}
func w77Families(ctx context.Context, in al.Inputs) (any, error) {
	b, e := w77Load(ctx, in)
	if e != nil {
		return nil, e
	}
	groups := map[string][]w77Cell{}
	for _, p := range b.keys {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if x := b.cells[p].expr; x != nil {
			k := w77Pattern(x, p)
			groups[k] = append(groups[k], p)
		}
	}
	keys := []string{}
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	o := []any{}
	for _, k := range keys {
		o = append(o, al.Inputs{"pattern": k, "cells": w77Names(groups[k])})
	}
	return al.Inputs{"families": o}, nil
}
func w77Leaves(ctx context.Context, in al.Inputs) (any, error) {
	b, e := w77Load(ctx, in)
	if e != nil {
		return nil, e
	}
	_, m, c, o, e := w77Graph(ctx, b)
	if e != nil {
		return nil, e
	}
	if len(m) > 0 || len(c) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	targets, e := w77Target(in["targets"], b)
	if e != nil {
		return nil, e
	}
	leaves := map[w77Cell]map[w77Cell]bool{}
	for _, p := range o {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		l := map[w77Cell]bool{}
		n := b.cells[p]
		if n.expr == nil {
			l[p] = true
		} else {
			for _, q := range n.deps {
				for x := range leaves[q] {
					l[x] = true
				}
			}
		}
		leaves[p] = l
	}
	out := []any{}
	for _, p := range w77Sort(targets) {
		out = append(out, al.Inputs{"cell": w77Name(p), "input_leaves": w77Names(w77Sort(leaves[p]))})
	}
	return al.Inputs{"targets": out}, nil
}

type w77Rect struct{ a, b w77Cell }

func w77RectRead(v any) (w77Rect, error) {
	s, ok := v.(string)
	if !ok {
		return w77Rect{}, al.Reject(al.Invalid)
	}
	a, b, ok := strings.Cut(s, ":")
	if !ok {
		return w77Rect{}, al.Reject(al.Invalid)
	}
	p, e := w77CellRead(a)
	if e != nil {
		return w77Rect{}, e
	}
	q, e := w77CellRead(b)
	if e != nil {
		return w77Rect{}, e
	}
	if p.row > q.row || p.col > q.col || p == q {
		return w77Rect{}, al.Reject(al.Invalid)
	}
	return w77Rect{p, q}, nil
}
func w77Rects(v any) ([]w77Rect, error) {
	a, e := w77Array(v, 256)
	if e != nil {
		return nil, e
	}
	out := []w77Rect{}
	seen := map[w77Rect]bool{}
	for _, x := range a {
		r, e := w77RectRead(x)
		if e != nil {
			return nil, e
		}
		if seen[r] {
			return nil, al.Reject(al.Invalid)
		}
		seen[r] = true
		out = append(out, r)
	}
	return out, nil
}
func (r w77Rect) has(p w77Cell) bool {
	return r.a.row <= p.row && p.row <= r.b.row && r.a.col <= p.col && p.col <= r.b.col
}
func (r w77Rect) overlap(s w77Rect) bool {
	return r.a.row <= s.b.row && s.a.row <= r.b.row && r.a.col <= s.b.col && s.a.col <= r.b.col
}
func w77Occupied(v any) (map[w77Cell]bool, error) {
	a, e := w77Array(v, 4096)
	if e != nil {
		return nil, e
	}
	out := map[w77Cell]bool{}
	for _, x := range a {
		p, e := w77CellRead(x)
		if e != nil {
			return nil, e
		}
		if out[p] {
			return nil, al.Reject(al.Invalid)
		}
		out[p] = true
	}
	return out, nil
}
func w77Merged(ctx context.Context, in al.Inputs) (any, error) {
	rs, e := w77Rects(in["merges"])
	if e != nil {
		return nil, e
	}
	m, e := w77Occupied(in["occupied"])
	if e != nil {
		return nil, e
	}
	over, covered := []any{}, []any{}
	keys := w77Sort(m)
	for i, r := range rs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j := i + 1; j < len(rs); j++ {
			if r.overlap(rs[j]) {
				if len(over) >= 8192 {
					return nil, al.Reject(al.Limit)
				}
				over = append(over, al.Inputs{"left": int64(i), "right": int64(j)})
			}
		}
		for _, p := range keys {
			if p != r.a && r.has(p) {
				if len(covered) >= 8192 {
					return nil, al.Reject(al.Limit)
				}
				covered = append(covered, al.Inputs{"merge": int64(i), "cell": w77Name(p)})
			}
		}
	}
	return al.Inputs{"valid": len(over) == 0 && len(covered) == 0, "overlaps": over, "covered_occupied": covered}, nil
}
func w77Headers(ctx context.Context, in al.Inputs) (any, error) {
	h, H := in["rows"].(int64)
	w, W := in["columns"].(int64)
	if !H || !W || h < 1 || w < 1 || h > 64 || w > 64 {
		return nil, al.Reject(al.Invalid)
	}
	rs, e := w77Rects(in["merges"])
	if e != nil {
		return nil, e
	}
	a, e := w77Array(in["cells"], 4096)
	if e != nil {
		return nil, e
	}
	text := map[w77Cell]string{}
	totalBytes := 0
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		p, e := w77CellRead(r["cell"])
		if e != nil {
			return nil, e
		}
		s, ok := r["text"].(string)
		if !ok || len(s) > 1024 || !utf8.ValidString(s) || p.row > int(h) || p.col > int(w) {
			return nil, al.Reject(al.Invalid)
		}
		if _, ok := text[p]; ok {
			return nil, al.Reject(al.Invalid)
		}
		totalBytes += len(s)
		if totalBytes > 262144 {
			return nil, al.Reject(al.Limit)
		}
		text[p] = s
	}
	anchor := map[w77Cell]w77Cell{}
	for _, r := range rs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if r.b.row > int(h) || r.b.col > int(w) {
			return nil, al.Reject(al.Invalid)
		}
		for y := r.a.row; y <= r.b.row; y++ {
			for x := r.a.col; x <= r.b.col; x++ {
				p := w77Cell{y, x}
				if _, ok := anchor[p]; ok {
					return nil, al.Reject(al.Invalid)
				}
				if _, ok := text[p]; ok && p != r.a {
					return nil, al.Reject(al.Invalid)
				}
				anchor[p] = r.a
			}
		}
	}
	out := []any{}
	for x := 1; x <= int(w); x++ {
		path := []any{}
		seen := map[w77Cell]bool{}
		for y := 1; y <= int(h); y++ {
			p := w77Cell{y, x}
			if q, ok := anchor[p]; ok {
				p = q
			}
			if seen[p] {
				continue
			}
			seen[p] = true
			if s := text[p]; s != "" {
				path = append(path, s)
			}
		}
		out = append(out, al.Inputs{"column": w77Col(x), "path": path})
	}
	return al.Inputs{"columns": out}, nil
}
func w77Regions(ctx context.Context, in al.Inputs) (any, error) {
	m, e := w77Occupied(in["occupied"])
	if e != nil {
		return nil, e
	}
	seen := map[w77Cell]bool{}
	out := []any{}
	for _, p := range w77Sort(m) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		q := []w77Cell{p}
		lo, hi := p, p
		for i := 0; i < len(q); i++ {
			v := q[i]
			lo.row = min(lo.row, v.row)
			lo.col = min(lo.col, v.col)
			hi.row = max(hi.row, v.row)
			hi.col = max(hi.col, v.col)
			for _, d := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
				n := w77Cell{v.row + d[0], v.col + d[1]}
				if m[n] && !seen[n] {
					seen[n] = true
					q = append(q, n)
				}
			}
		}
		area := int64(hi.row-lo.row+1) * int64(hi.col-lo.col+1)
		out = append(out, al.Inputs{"first": w77Name(p), "top_left": w77Name(lo), "bottom_right": w77Name(hi), "occupied_count": int64(len(q)), "bounding_noncomponent_count": area - int64(len(q))})
	}
	return al.Inputs{"regions": out}, nil
}
func w77Pages(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w77Array(in["heights"], 4096)
	if e != nil {
		return nil, e
	}
	h, H := in["header_rows"].(int64)
	cap, C := in["page_height"].(int64)
	if !H || !C || h < 0 || h > int64(len(a)) || cap < 1 {
		return nil, al.Reject(al.Invalid)
	}
	heights := []int64{}
	header := int64(0)
	for i, x := range a {
		v, ok := x.(int64)
		if !ok || v < 1 {
			return nil, al.Reject(al.Invalid)
		}
		heights = append(heights, v)
		if int64(i) < h {
			if v > cap-header {
				return nil, al.Reject(al.Invalid)
			}
			header += v
		}
	}
	groups, e := w77Array(in["keep_together"], 256)
	if e != nil {
		return nil, e
	}
	group := map[int]int{}
	used := map[int]bool{}
	for _, x := range groups {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		s, S := r["start"].(int64)
		t, T := r["end"].(int64)
		if !S || !T || s < h || s >= t || t > int64(len(a)) {
			return nil, al.Reject(al.Invalid)
		}
		for i := int(s); i < int(t); i++ {
			if used[i] {
				return nil, al.Reject(al.Invalid)
			}
			used[i] = true
		}
		group[int(s)] = int(t)
	}
	out := []any{}
	if int(h) == len(a) {
		if h > 0 {
			out = append(out, al.Inputs{"start": h, "end": h, "used_height": header})
		}
		return al.Inputs{"pages": out}, nil
	}
	start, pos := int(h), int(h)
	usedH := header
	for pos < len(heights) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		end := pos + 1
		if t, ok := group[pos]; ok {
			end = t
		}
		block := int64(0)
		for i := pos; i < end; i++ {
			if heights[i] > cap-header-block {
				return nil, al.Reject(al.Invalid)
			}
			block += heights[i]
		}
		if block > cap-usedH {
			out = append(out, al.Inputs{"start": int64(start), "end": int64(pos), "used_height": usedH})
			start = pos
			usedH = header
		}
		usedH += block
		pos = end
	}
	out = append(out, al.Inputs{"start": int64(start), "end": int64(pos), "used_height": usedH})
	return al.Inputs{"pages": out}, nil
}
