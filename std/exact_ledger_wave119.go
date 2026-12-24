package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"
)

func registerLedgerWave119(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"accounting.audit_multicurrency_double_entry_int", al.Ports{"opening": al.Records, "postings": al.Records}, a119Journal},
		{"accounting.audit_referenced_journal_reversals_int", al.Ports{"original": al.Records, "reversals": al.Records}, a119Reverse},
		{"accounting.allocate_dated_receivable_payments_int", al.Ports{"invoices": al.Records, "payments": al.Records}, a119Allocate},
		{"accounting.match_disjoint_statement_line_subsets_int", al.Ports{"statements": al.Records, "lines": al.Records, "maximum_lag": al.Int}, a119Match},
		{"accounting.receivable_aging_asof_int", al.Ports{"invoices": al.Records, "allocations": al.Records, "as_of": al.Int, "overdue_boundaries": al.Array}, a119Aging},
		{"accounting.invoice_tax_rounding_components_int", al.Ports{"lines": al.Records, "rounding": al.String}, a119Tax},
		{"accounting.perpetual_fifo_inventory_cost_int", al.Ports{"events": al.Records}, a119FIFO},
		{"accounting.perpetual_weighted_average_cost_int", al.Ports{"events": al.Records}, a119Average},
		{"accounting.partial_foreign_settlement_difference_int", al.Ports{"quantity": al.Int, "book_numerator": al.Int, "book_denominator": al.Int, "side": al.String, "settlements": al.Records}, a119FX},
		{"accounting.allocate_service_period_accrual_int", al.Ports{"amount": al.Int, "boundaries": al.Array, "observed": al.Records}, a119Accrual},
		{"accounting.audit_declared_three_way_purchase_match_int", al.Ports{"orders": al.Records, "receipts": al.Records, "invoices": al.Records}, a119Three},
	} {
		if e := r.Register(al.Func{Descriptor: al.Spec{Name: a.name, Version: "1.0.0", Inputs: a.ports, Output: al.Object, Effect: al.Pure}, Apply: a.fn}); e != nil {
			return e
		}
	}
	return nil
}
func a119Err(c al.Code) (any, error) { return nil, al.Reject(c) }
func a119Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func a119N(v any, lo, hi int64) (int64, error) {
	x, ok := v.(int64)
	if !ok || x < lo {
		return 0, al.Reject(al.Invalid)
	}
	if x > hi {
		return 0, al.Reject(al.Limit)
	}
	return x, nil
}
func a119Label(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, 0) || strings.ContainsRune(s, '\uFFFD') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func a119Currency(v any) (string, error) {
	s, e := a119Label(v)
	if e != nil {
		return "", e
	}
	if len(s) != 3 {
		return "", al.Reject(al.Invalid)
	}
	for _, x := range s {
		if x < 'A' || x > 'Z' {
			return "", al.Reject(al.Invalid)
		}
	}
	return s, nil
}
func a119Arr(v any, lo, hi int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < lo {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > hi {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func a119Keys[T any](m map[string]T) []string {
	o := make([]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}
func a119Pairs[T any](m map[[2]string]T) [][2]string {
	o := make([][2]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Slice(o, func(i, j int) bool { return o[i][0] < o[j][0] || o[i][0] == o[j][0] && o[i][1] < o[j][1] })
	return o
}
func a119Abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
func a119Min(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
func a119Rat(n, d int64) *big.Rat { return new(big.Rat).SetFrac64(n, d) }
func a119Journal(ctx context.Context, in al.Inputs) (any, error) {
	if e := a119Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := a119Arr(in["opening"], 0, 128)
	if e != nil {
		return nil, e
	}
	type bal struct{ open, debit, credit int64 }
	accounts := map[[2]string]bal{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return a119Err(al.Invalid)
		}
		id, e := a119Label(m["account"])
		if e != nil {
			return nil, e
		}
		c, e := a119Currency(m["currency"])
		if e != nil {
			return nil, e
		}
		b, e := a119N(m["balance"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		k := [2]string{id, c}
		if _, ok := accounts[k]; ok {
			return a119Err(al.Invalid)
		}
		accounts[k] = bal{open: b}
	}
	p, e := a119Arr(in["postings"], 0, 256)
	if e != nil {
		return nil, e
	}
	entry := map[[2]string]bal{}
	for _, x := range p {
		if ctx.Err() != nil {
			return a119Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 5 {
			return a119Err(al.Invalid)
		}
		id, e := a119Label(m["entry"])
		if e != nil {
			return nil, e
		}
		ac, e := a119Label(m["account"])
		if e != nil {
			return nil, e
		}
		c, e := a119Currency(m["currency"])
		if e != nil {
			return nil, e
		}
		d, e := a119N(m["debit"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		z, e := a119N(m["credit"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		if (d == 0) == (z == 0) {
			return a119Err(al.Invalid)
		}
		for _, pair := range []struct {
			m map[[2]string]bal
			k [2]string
		}{{accounts, [2]string{ac, c}}, {entry, [2]string{id, c}}} {
			v := pair.m[pair.k]
			v.debit += d
			v.credit += z
			pair.m[pair.k] = v
		}
	}
	rows := []any{}
	valid := true
	for _, k := range a119Pairs(entry) {
		v := entry[k]
		d := v.debit - v.credit
		if d != 0 {
			valid = false
		}
		rows = append(rows, al.Inputs{"entry": k[0], "currency": k[1], "debits": v.debit, "credits": v.credit, "difference": d})
	}
	ac := []any{}
	tot := map[string]bal{}
	for _, k := range a119Pairs(accounts) {
		v := accounts[k]
		ac = append(ac, al.Inputs{"account": k[0], "currency": k[1], "opening": v.open, "debits": v.debit, "credits": v.credit, "closing": v.open + v.debit - v.credit})
		g := tot[k[1]]
		g.open += v.open
		g.debit += v.debit
		g.credit += v.credit
		tot[k[1]] = g
	}
	trial := []any{}
	for _, k := range a119Keys(tot) {
		v := tot[k]
		trial = append(trial, al.Inputs{"currency": k, "opening": v.open, "debits": v.debit, "credits": v.credit, "closing": v.open + v.debit - v.credit})
	}
	return wave12Finish(ctx, al.Inputs{"entries_balanced": valid, "entries": rows, "accounts": ac, "trial": trial})
}
func a119Reverse(ctx context.Context, in al.Inputs) (any, error) {
	if e := a119Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := a119Arr(in["original"], 0, 256)
	if e != nil {
		return nil, e
	}
	o := map[string]map[[2]string]int64{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 4 {
			return a119Err(al.Invalid)
		}
		id, e := a119Label(m["entry"])
		if e != nil {
			return nil, e
		}
		ac, e := a119Label(m["account"])
		if e != nil {
			return nil, e
		}
		c, e := a119Currency(m["currency"])
		if e != nil {
			return nil, e
		}
		v, e := a119N(m["amount"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		if v == 0 {
			return a119Err(al.Invalid)
		}
		if o[id] == nil {
			o[id] = map[[2]string]int64{}
		}
		o[id][[2]string{ac, c}] += v
	}
	b, e := a119Arr(in["reversals"], 0, 256)
	if e != nil {
		return nil, e
	}
	r := map[string]map[[2]string]int64{}
	refs := map[string]string{}
	for _, x := range b {
		if ctx.Err() != nil {
			return a119Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 5 {
			return a119Err(al.Invalid)
		}
		id, e := a119Label(m["entry"])
		if e != nil {
			return nil, e
		}
		orig, e := a119Label(m["original"])
		if e != nil {
			return nil, e
		}
		if o[id] != nil || o[orig] == nil || refs[id] != "" && refs[id] != orig {
			return a119Err(al.Invalid)
		}
		refs[id] = orig
		ac, e := a119Label(m["account"])
		if e != nil {
			return nil, e
		}
		c, e := a119Currency(m["currency"])
		if e != nil {
			return nil, e
		}
		v, e := a119N(m["amount"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		if v == 0 {
			return a119Err(al.Invalid)
		}
		if r[orig] == nil {
			r[orig] = map[[2]string]int64{}
		}
		r[orig][[2]string{ac, c}] += v
	}
	rows := []any{}
	for _, id := range a119Keys(o) {
		keys := map[[2]string]bool{}
		for k := range o[id] {
			keys[k] = true
		}
		for k := range r[id] {
			keys[k] = true
		}
		for _, k := range a119Pairs(keys) {
			v, z := o[id][k], r[id][k]
			s := "partial"
			if v+z == 0 {
				s = "full"
			} else if v == 0 {
				s = "unexpected"
			} else if z != 0 && (v > 0) == (z > 0) {
				s = "same_direction"
			} else if a119Abs(z) > a119Abs(v) {
				s = "over_reversed"
			}
			rows = append(rows, al.Inputs{"original": id, "account": k[0], "currency": k[1], "original_amount": v, "reversal_amount": z, "residual": v + z, "status": s})
		}
	}
	return wave12Finish(ctx, al.Inputs{"rows": rows})
}

type a119Invoice struct {
	id, customer, currency string
	issued, due, amount    int64
}

func a119Invoices(v any) ([]a119Invoice, error) {
	a, e := a119Arr(v, 0, 128)
	if e != nil {
		return nil, e
	}
	o := []a119Invoice{}
	seen := map[string]bool{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 6 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := a119Label(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		c, e := a119Label(m["customer"])
		if e != nil {
			return nil, e
		}
		u, e := a119Currency(m["currency"])
		if e != nil {
			return nil, e
		}
		i, e := a119N(m["issued"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		d, e := a119N(m["due"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		if i > d {
			return nil, al.Reject(al.Invalid)
		}
		n, e := a119N(m["amount"], 1, 1000000000)
		if e != nil {
			return nil, e
		}
		o = append(o, a119Invoice{id, c, u, i, d, n})
	}
	return o, nil
}
func a119Allocate(ctx context.Context, in al.Inputs) (any, error) {
	if e := a119Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := a119Invoices(in["invoices"])
	if e != nil {
		return nil, e
	}
	b, e := a119Arr(in["payments"], 0, 128)
	if e != nil {
		return nil, e
	}
	type pay struct {
		id, customer, currency string
		t, v                   int64
	}
	ps := []pay{}
	seen := map[string]bool{}
	ord := []int{}
	for i, x := range b {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 5 {
			return a119Err(al.Invalid)
		}
		id, e := a119Label(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return a119Err(al.Invalid)
		}
		seen[id] = true
		c, e := a119Label(m["customer"])
		if e != nil {
			return nil, e
		}
		u, e := a119Currency(m["currency"])
		if e != nil {
			return nil, e
		}
		t, e := a119N(m["tick"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		v, e := a119N(m["amount"], 1, 1000000000)
		if e != nil {
			return nil, e
		}
		ps = append(ps, pay{id, c, u, t, v})
		ord = append(ord, i)
	}
	sort.SliceStable(ord, func(i, j int) bool { return ps[ord[i]].t < ps[ord[j]].t })
	io := []int{}
	left := make([]int64, len(a))
	for i, x := range a {
		io = append(io, i)
		left[i] = x.amount
	}
	sort.SliceStable(io, func(i, j int) bool {
		x, y := a[io[i]], a[io[j]]
		return x.due < y.due || x.due == y.due && x.issued < y.issued
	})
	alloc, un := []any{}, []any{}
	for _, i := range ord {
		if ctx.Err() != nil {
			return a119Err(al.Canceled)
		}
		p := ps[i]
		v := p.v
		for _, j := range io {
			x := a[j]
			if v == 0 {
				break
			}
			if left[j] > 0 && x.customer == p.customer && x.currency == p.currency && x.issued <= p.t {
				z := a119Min(v, left[j])
				v -= z
				left[j] -= z
				alloc = append(alloc, al.Inputs{"payment": p.id, "invoice": x.id, "amount": z, "tick": p.t})
			}
		}
		un = append(un, al.Inputs{"payment": p.id, "unapplied": v})
	}
	rows := []any{}
	for i, x := range a {
		rows = append(rows, al.Inputs{"invoice": x.id, "outstanding": left[i]})
	}
	return wave12Finish(ctx, al.Inputs{"allocations": alloc, "payments": un, "invoices": rows})
}

type a119Line struct {
	id, currency string
	tick, amount int64
}

func a119Lines(v any, max int) ([]a119Line, error) {
	a, e := a119Arr(v, 0, max)
	if e != nil {
		return nil, e
	}
	o := []a119Line{}
	seen := map[string]bool{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := a119Label(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		c, e := a119Currency(m["currency"])
		if e != nil {
			return nil, e
		}
		t, e := a119N(m["tick"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		v, e := a119N(m["amount"], 1, 1000000000)
		if e != nil {
			return nil, e
		}
		o = append(o, a119Line{id, c, t, v})
	}
	return o, nil
}
func a119Match(ctx context.Context, in al.Inputs) (any, error) {
	if e := a119Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, e := a119Lines(in["statements"], 8)
	if e != nil {
		return nil, e
	}
	b, e := a119Lines(in["lines"], 12)
	if e != nil {
		return nil, e
	}
	lag, e := a119N(in["maximum_lag"], 0, 1000000)
	if e != nil {
		return nil, e
	}
	type option struct {
		m, n int
		lag  int64
	}
	opts := make([][]option, len(a))
	for i, s := range a {
		for m := 1; m < 1<<len(b); m++ {
			if ctx.Err() != nil {
				return a119Err(al.Canceled)
			}
			sum, l := int64(0), int64(0)
			n := 0
			ok := true
			for j, x := range b {
				if m&(1<<j) != 0 {
					d := a119Abs(x.tick - s.tick)
					if x.currency != s.currency || d > lag {
						ok = false
						break
					}
					sum += x.amount
					l += d
					n++
				}
			}
			if ok && sum == s.amount {
				opts[i] = append(opts[i], option{m, n, l})
			}
		}
	}
	type result struct {
		statements, lines int
		lag               int64
		count             *big.Int
		path              []int
	}
	memo := map[[2]int]result{}
	work := 0
	better := func(x, y result) int {
		if x.statements != y.statements {
			if x.statements > y.statements {
				return 1
			}
			return -1
		}
		if x.lines != y.lines {
			if x.lines > y.lines {
				return 1
			}
			return -1
		}
		if x.lag < y.lag {
			return 1
		}
		if x.lag > y.lag {
			return -1
		}
		return 0
	}
	var solve func(int, int) (result, error)
	solve = func(i, used int) (result, error) {
		if ctx.Err() != nil {
			return result{}, al.Reject(al.Canceled)
		}
		if i == len(a) {
			return result{count: big.NewInt(1), path: []int{}}, nil
		}
		key := [2]int{i, used}
		if v, ok := memo[key]; ok {
			return v, nil
		}
		var best result
		take := func(x option, matched bool) error {
			work++
			if work > 2000000 {
				return al.Reject(al.Limit)
			}
			v, e := solve(i+1, used|x.m)
			if e != nil {
				return e
			}
			if matched {
				v.statements++
				v.lines += x.n
				v.lag += x.lag
			}
			v.path = append([]int{x.m}, v.path...)
			if best.count == nil || better(v, best) > 0 {
				v.count = new(big.Int).Set(v.count)
				best = v
			} else if better(v, best) == 0 {
				best.count.Add(best.count, v.count)
			}
			return nil
		}
		for _, x := range opts[i] {
			if x.m&used == 0 {
				if e := take(x, true); e != nil {
					return result{}, e
				}
			}
		}
		if e := take(option{}, false); e != nil {
			return result{}, e
		}
		memo[key] = best
		return best, nil
	}
	v, e := solve(0, 0)
	if e != nil {
		return nil, e
	}
	rows := []any{}
	for i, m := range v.path {
		ids := []string{}
		for j, x := range b {
			if m&(1<<j) != 0 {
				ids = append(ids, x.id)
			}
		}
		rows = append(rows, al.Inputs{"statement": a[i].id, "lines": ids})
	}
	return wave12Finish(ctx, al.Inputs{"matched_statements": v.statements, "matched_lines": v.lines, "total_lag": v.lag, "optimal_count": v.count.String(), "assignment": rows})
}
func a119Aging(ctx context.Context, in al.Inputs) (any, error) {
	if e := a119Start(ctx, in, 4); e != nil {
		return nil, e
	}
	a, e := a119Invoices(in["invoices"])
	if e != nil {
		return nil, e
	}
	as, e := a119N(in["as_of"], -1000000, 1000000)
	if e != nil {
		return nil, e
	}
	bd, e := r80Ints(ctx, in["overdue_boundaries"], 0, 32)
	if e != nil {
		return nil, e
	}
	for i, v := range bd {
		if v < 1 || v > 2000000 || i > 0 && bd[i-1] >= v {
			return a119Err(al.Invalid)
		}
	}
	ids := map[string]int{}
	for i, x := range a {
		ids[x.id] = i
	}
	alcs, e := a119Arr(in["allocations"], 0, 256)
	if e != nil {
		return nil, e
	}
	paid, all := make([]int64, len(a)), make([]int64, len(a))
	for _, x := range alcs {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return a119Err(al.Invalid)
		}
		id, e := a119Label(m["invoice"])
		if e != nil {
			return nil, e
		}
		i, ok := ids[id]
		if !ok {
			return a119Err(al.Invalid)
		}
		t, e := a119N(m["tick"], -1000000, 1000000)
		if e != nil {
			return nil, e
		}
		v, e := a119N(m["amount"], 1, 1000000000)
		if e != nil {
			return nil, e
		}
		if t < a[i].issued {
			return a119Err(al.Invalid)
		}
		all[i] += v
		if all[i] > a[i].amount {
			return a119Err(al.Conflict)
		}
		if t <= as {
			paid[i] += v
		}
	}
	rows := []any{}
	groups := map[string][]int64{}
	for i, x := range a {
		if ctx.Err() != nil {
			return a119Err(al.Canceled)
		}
		if x.issued > as {
			continue
		}
		v := x.amount - paid[i]
		age := as - x.due
		k := 0
		if age > 0 {
			k = len(bd) + 1
			for j, z := range bd {
				if age <= z {
					k = j + 1
					break
				}
			}
		}
		if groups[x.currency] == nil {
			groups[x.currency] = make([]int64, len(bd)+2)
		}
		groups[x.currency][k] += v
		rows = append(rows, al.Inputs{"invoice": x.id, "age": age, "bucket": k, "outstanding": v})
	}
	out := []any{}
	for _, c := range a119Keys(groups) {
		out = append(out, al.Inputs{"currency": c, "buckets": groups[c]})
	}
	return wave12Finish(ctx, al.Inputs{"invoices": rows, "currency_totals": out})
}
func a119Round(v *big.Rat, mode string) string {
	num, den := v.Num(), v.Denom()
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(num, den, r)
	if mode == "half_up" && new(big.Int).Lsh(r, 1).Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	return q.String()
}
func a119Tax(ctx context.Context, in al.Inputs) (any, error) {
	if e := a119Start(ctx, in, 2); e != nil {
		return nil, e
	}
	mode, ok := in["rounding"].(string)
	if !ok || mode != "floor" && mode != "half_up" {
		return a119Err(al.Invalid)
	}
	a, e := a119Arr(in["lines"], 0, 128)
	if e != nil {
		return nil, e
	}
	sumN, sumT := new(big.Rat), new(big.Rat)
	lineN, lineT := new(big.Int), new(big.Int)
	rows := []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return a119Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 7 {
			return a119Err(al.Invalid)
		}
		q, e := a119N(m["quantity"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		u, e := a119N(m["unit_minor"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		dd, e := a119N(m["discount_denominator"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		dn, e := a119N(m["discount_numerator"], 0, dd)
		if e != nil {
			return nil, e
		}
		td, e := a119N(m["tax_denominator"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		tn, e := a119N(m["tax_numerator"], 0, 1000000)
		if e != nil {
			return nil, e
		}
		inc, ok := m["inclusive"].(bool)
		if !ok {
			return a119Err(al.Invalid)
		}
		discounted := new(big.Rat).Mul(a119Rat(q*u, 1), a119Rat(dd-dn, dd))
		net := new(big.Rat).Set(discounted)
		if inc {
			net.Mul(net, a119Rat(td, td+tn))
		}
		tax := new(big.Rat).Mul(net, a119Rat(tn, td))
		gross := new(big.Rat).Add(net, tax)
		sumN.Add(sumN, net)
		sumT.Add(sumT, tax)
		rn, rt := a119Round(net, mode), a119Round(tax, mode)
		ni, _ := new(big.Int).SetString(rn, 10)
		ti, _ := new(big.Int).SetString(rt, 10)
		lineN.Add(lineN, ni)
		lineT.Add(lineT, ti)
		rows = append(rows, al.Inputs{"ordinal": i, "net": net.RatString(), "tax": tax.RatString(), "gross": gross.RatString(), "rounded_net": rn, "rounded_tax": rt, "rounded_gross": new(big.Int).Add(ni, ti).String()})
	}
	an, _ := new(big.Int).SetString(a119Round(sumN, mode), 10)
	at, _ := new(big.Int).SetString(a119Round(sumT, mode), 10)
	total := new(big.Int).Add(an, at)
	line := new(big.Int).Add(lineN, lineT)
	return wave12Finish(ctx, al.Inputs{"lines": rows, "exact_net": sumN.RatString(), "exact_tax": sumT.RatString(), "line_rounded_gross": line.String(), "aggregate_rounded_gross": total.String(), "line_minus_aggregate": new(big.Int).Sub(line, total).String()})
}

type a119Event struct {
	kind string
	q, u int64
}

func a119Events(v any) ([]a119Event, error) {
	a, e := a119Arr(v, 0, 128)
	if e != nil {
		return nil, e
	}
	o := []a119Event{}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		k, ok := m["kind"].(string)
		if !ok || k != "receipt" && k != "sale" {
			return nil, al.Reject(al.Invalid)
		}
		q, e := a119N(m["quantity"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		u := int64(0)
		if k == "receipt" {
			u, e = a119N(m["unit_cost"], 0, 1000000000)
			if e != nil {
				return nil, e
			}
		} else if _, ok := m["unit_cost"]; !ok || m["unit_cost"] != nil {
			return nil, al.Reject(al.Invalid)
		}
		o = append(o, a119Event{k, q, u})
	}
	return o, nil
}
func a119FIFO(ctx context.Context, in al.Inputs) (any, error) {
	if e := a119Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := a119Events(in["events"])
	if e != nil {
		return nil, e
	}
	type lot struct {
		i    int
		q, u int64
	}
	lots := []lot{}
	qty, value, total := int64(0), int64(0), int64(0)
	rows := []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return a119Err(al.Canceled)
		}
		c := int64(0)
		used := []any{}
		if x.kind == "receipt" {
			lots = append(lots, lot{i, x.q, x.u})
			qty += x.q
			value += x.q * x.u
		} else {
			if x.q > qty {
				return a119Err(al.Conflict)
			}
			q := x.q
			for q > 0 {
				p := &lots[0]
				n := a119Min(q, p.q)
				cost := n * p.u
				c += cost
				used = append(used, al.Inputs{"receipt": p.i, "quantity": n, "cost": cost})
				p.q -= n
				q -= n
				if p.q == 0 {
					lots = lots[1:]
				}
			}
			qty -= x.q
			value -= c
			total += c
		}
		rows = append(rows, al.Inputs{"ordinal": i, "cogs": c, "remaining_quantity": qty, "remaining_value": value, "lots_used": used})
	}
	left := []any{}
	for _, l := range lots {
		left = append(left, al.Inputs{"receipt": l.i, "quantity": l.q, "unit_cost": l.u})
	}
	return wave12Finish(ctx, al.Inputs{"events": rows, "remaining_lots": left, "total_cogs": total})
}
func a119Average(ctx context.Context, in al.Inputs) (any, error) {
	if e := a119Start(ctx, in, 1); e != nil {
		return nil, e
	}
	a, e := a119Events(in["events"])
	if e != nil {
		return nil, e
	}
	qty := int64(0)
	v, total := new(big.Rat), new(big.Rat)
	rows := []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return a119Err(al.Canceled)
		}
		c := new(big.Rat)
		if x.kind == "receipt" {
			qty += x.q
			v.Add(v, a119Rat(x.q*x.u, 1))
		} else {
			if x.q > qty {
				return a119Err(al.Conflict)
			}
			c.Mul(v, a119Rat(x.q, qty))
			v.Sub(v, c)
			qty -= x.q
			total.Add(total, c)
		}
		var average any
		if qty > 0 {
			average = new(big.Rat).Mul(v, a119Rat(1, qty)).RatString()
		}
		rows = append(rows, al.Inputs{"ordinal": i, "cogs": c.RatString(), "remaining_quantity": qty, "remaining_value": v.RatString(), "average_unit_cost": average})
	}
	return wave12Finish(ctx, al.Inputs{"events": rows, "total_cogs": total.RatString()})
}
func a119FX(ctx context.Context, in al.Inputs) (any, error) {
	if e := a119Start(ctx, in, 5); e != nil {
		return nil, e
	}
	q, e := a119N(in["quantity"], 1, 1000000000)
	if e != nil {
		return nil, e
	}
	n, e := a119N(in["book_numerator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	d, e := a119N(in["book_denominator"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	side, ok := in["side"].(string)
	if !ok || side != "receivable" && side != "payable" {
		return a119Err(al.Invalid)
	}
	a, e := a119Arr(in["settlements"], 0, 128)
	if e != nil {
		return nil, e
	}
	left := q
	sum := new(big.Rat)
	rows := []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return a119Err(al.Canceled)
		}
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return a119Err(al.Invalid)
		}
		v, e := a119N(m["quantity"], 1, 1000000000)
		if e != nil {
			return nil, e
		}
		rn, e := a119N(m["numerator"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		rd, e := a119N(m["denominator"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		if v > left {
			return a119Err(al.Conflict)
		}
		left -= v
		book := a119Rat(v*n, d)
		settled := a119Rat(v*rn, rd)
		gain := new(big.Rat).Sub(settled, book)
		if side == "payable" {
			gain.Neg(gain)
		}
		sum.Add(sum, gain)
		rows = append(rows, al.Inputs{"ordinal": i, "booked_base": book.RatString(), "settled_base": settled.RatString(), "difference": gain.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"settlements": rows, "remaining_foreign": left, "remaining_booked_base": a119Rat(left*n, d).RatString(), "total_difference": sum.RatString()})
}
func a119Accrual(ctx context.Context, in al.Inputs) (any, error) {
	if e := a119Start(ctx, in, 3); e != nil {
		return nil, e
	}
	amt, e := a119N(in["amount"], 0, 1000000000)
	if e != nil {
		return nil, e
	}
	b, e := r80Ints(ctx, in["boundaries"], 2, 65)
	if e != nil {
		return nil, e
	}
	for i, x := range b {
		if x < -1000000 || x > 1000000 || i > 0 && b[i-1] >= x {
			return a119Err(al.Invalid)
		}
	}
	den := b[len(b)-1] - b[0]
	n := len(b) - 1
	alloc, rem, obs := make([]int64, n), make([]int64, n), make([]int64, n)
	counts := make([]int, n)
	ord := []int{}
	left := amt
	for i := 0; i < n; i++ {
		num := amt * (b[i+1] - b[i])
		alloc[i] = num / den
		rem[i] = num % den
		left -= alloc[i]
		ord = append(ord, i)
	}
	sort.SliceStable(ord, func(i, j int) bool { return rem[ord[i]] > rem[ord[j]] })
	for i := int64(0); i < left; i++ {
		alloc[ord[i]]++
	}
	a, e := a119Arr(in["observed"], 0, 256)
	if e != nil {
		return nil, e
	}
	for _, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 2 {
			return a119Err(al.Invalid)
		}
		i, e := a119N(m["index"], 0, int64(n-1))
		if e != nil {
			return nil, e
		}
		v, e := a119N(m["amount"], -1000000000, 1000000000)
		if e != nil {
			return nil, e
		}
		obs[i] += v
		counts[i]++
	}
	rows := []any{}
	sum := int64(0)
	complete := true
	for i, v := range alloc {
		if ctx.Err() != nil {
			return a119Err(al.Canceled)
		}
		sum += obs[i]
		var actual, delta any
		if counts[i] > 0 {
			actual, delta = obs[i], obs[i]-v
		} else {
			complete = false
		}
		rows = append(rows, al.Inputs{"index": i, "start": b[i], "end": b[i+1], "expected": v, "observed": actual, "observation_count": counts[i], "difference": delta})
	}
	var delta any
	if complete {
		delta = sum - amt
	}
	return wave12Finish(ctx, al.Inputs{"periods": rows, "observed_total": sum, "complete": complete, "total_difference": delta})
}
func a119Three(ctx context.Context, in al.Inputs) (any, error) {
	if e := a119Start(ctx, in, 3); e != nil {
		return nil, e
	}
	a, e := a119Arr(in["orders"], 0, 128)
	if e != nil {
		return nil, e
	}
	type order struct {
		id, c string
		q, p  int64
	}
	orders := []order{}
	ids := map[string]int{}
	for i, x := range a {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 4 {
			return a119Err(al.Invalid)
		}
		id, e := a119Label(m["id"])
		if e != nil {
			return nil, e
		}
		if _, ok := ids[id]; ok {
			return a119Err(al.Invalid)
		}
		ids[id] = i
		c, e := a119Currency(m["currency"])
		if e != nil {
			return nil, e
		}
		q, e := a119N(m["quantity"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		p, e := a119N(m["unit_price"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		orders = append(orders, order{id, c, q, p})
	}
	receipts, e := a119Arr(in["receipts"], 0, 256)
	if e != nil {
		return nil, e
	}
	received, invoiced := make([]int64, len(a)), make([]int64, len(a))
	unknownR, unknownI, price, currency := []string{}, []string{}, []string{}, []string{}
	seen := map[string]bool{}
	for _, x := range receipts {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 3 {
			return a119Err(al.Invalid)
		}
		id, e := a119Label(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return a119Err(al.Invalid)
		}
		seen[id] = true
		o, e := a119Label(m["order"])
		if e != nil {
			return nil, e
		}
		q, e := a119N(m["quantity"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		i, ok := ids[o]
		if !ok {
			unknownR = append(unknownR, id)
		} else {
			received[i] += q
		}
	}
	b, e := a119Arr(in["invoices"], 0, 256)
	if e != nil {
		return nil, e
	}
	seen = map[string]bool{}
	for _, x := range b {
		m, ok := x.(al.Inputs)
		if !ok || len(m) != 5 {
			return a119Err(al.Invalid)
		}
		id, e := a119Label(m["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return a119Err(al.Invalid)
		}
		seen[id] = true
		o, e := a119Label(m["order"])
		if e != nil {
			return nil, e
		}
		c, e := a119Currency(m["currency"])
		if e != nil {
			return nil, e
		}
		q, e := a119N(m["quantity"], 1, 1000000)
		if e != nil {
			return nil, e
		}
		p, e := a119N(m["unit_price"], 0, 1000000000)
		if e != nil {
			return nil, e
		}
		i, ok := ids[o]
		if !ok {
			unknownI = append(unknownI, id)
			continue
		}
		invoiced[i] += q
		if c != orders[i].c {
			currency = append(currency, id)
		} else if p != orders[i].p {
			price = append(price, id)
		}
	}
	rows := []any{}
	for i, x := range orders {
		if ctx.Err() != nil {
			return a119Err(al.Canceled)
		}
		rows = append(rows, al.Inputs{"order": x.id, "ordered": x.q, "received": received[i], "invoiced": invoiced[i], "receipt_minus_order": received[i] - x.q, "invoice_minus_receipt": invoiced[i] - received[i], "invoice_minus_order": invoiced[i] - x.q})
	}
	return wave12Finish(ctx, al.Inputs{"orders": rows, "unknown_receipts": unknownR, "unknown_invoices": unknownI, "price_mismatches": price, "currency_mismatches": currency})
}
