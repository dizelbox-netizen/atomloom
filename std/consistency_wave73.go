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

func registerConsistencyWave73(r *al.Registry) error {
	for _, a := range []struct {
		name  string
		ports al.Ports
		fn    func(context.Context, al.Inputs) (any, error)
	}{
		{"records.audit_view_serializability_int", al.Ports{"transaction_count": al.Int, "observations": al.Records}, w73View},
		{"records.audit_transaction_recovery_properties_int", al.Ports{"transaction_count": al.Int, "events": al.Records}, w73Recover},
		{"records.audit_committed_snapshot_isolation_int", al.Ports{"transactions": al.Records}, w73SI},
		{"records.check_finite_history_linearizability_int", al.Ports{"model": al.String, "initial": al.Array, "operations": al.Records}, w73Linear},
		{"records.merge_observed_remove_set_states_int", al.Ports{"states": al.Records}, w73ORSet},
		{"records.merge_pn_counter_states_int", al.Ports{"states": al.Records}, w73PN},
		{"records.plan_consistent_ring_reassignment_int", al.Ports{"modulus": al.Int, "old": al.Records, "new": al.Records, "replicas": al.Int}, w73Ring},
		{"records.audit_cross_configuration_quorum_intersections_int", al.Ports{"node_count": al.Int, "old": al.Object, "new": al.Object}, w73Quorum},
		{"records.audit_message_consistent_cut_int", al.Ports{"process_lengths": al.Array, "cut": al.Array, "links": al.Records}, w73Cut},
		{"records.audit_saved_raft_log_invariants_int", al.Ports{"servers": al.Records}, w73Raft},
		{"records.audit_session_read_guarantees_int", al.Ports{"events": al.Records}, w73Session},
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
func w73Array(v any, cap int) ([]any, error) {
	a, ok := v.([]any)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > cap {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func w73Count(v any, cap int) (int, error) {
	n, ok := v.(int64)
	if !ok || n < 1 {
		return 0, al.Reject(al.Invalid)
	}
	if n > int64(cap) {
		return 0, al.Reject(al.Limit)
	}
	return int(n), nil
}
func w73Index(v any, n int) (int, bool) {
	i, ok := v.(int64)
	return int(i), ok && i >= 0 && i < int64(n)
}
func w73Name(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && len(s) > 0 && len(s) <= 64 && utf8.ValidString(s)
}
func w73IDs(v []int) []any {
	o := make([]any, len(v))
	for i, x := range v {
		o[i] = int64(x)
	}
	return o
}
func w73Strings(m map[string]bool) []any {
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	o := []any{}
	for _, k := range keys {
		o = append(o, k)
	}
	return o
}

type w73Obs struct {
	tx        int
	key, kind string
	source    int
}

func w73View(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w73Count(in["transaction_count"], 8)
	if e != nil {
		return nil, e
	}
	a, e := w73Array(in["observations"], 128)
	if e != nil {
		return nil, e
	}
	obs := []w73Obs{}
	by := make([][]int, n)
	last := map[string]int{}
	reads := map[int]int{}
	unique := map[struct {
		tx  int
		key string
	}]bool{}
	for i, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		tx, T := w73Index(r["transaction"], n)
		k, K := w73Name(r["key"])
		kind, O := r["kind"].(string)
		if !T || !K || !O || kind != "read" && kind != "write" {
			return nil, al.Reject(al.Invalid)
		}
		if kind == "write" {
			u := struct {
				tx  int
				key string
			}{tx, k}
			if unique[u] {
				return nil, al.Reject(al.Invalid)
			}
			unique[u] = true
			last[k] = i
		} else {
			j, ok := last[k]
			if !ok {
				j = -1
			}
			reads[i] = j
		}
		obs = append(obs, w73Obs{tx, k, kind, -1})
		by[tx] = append(by[tx], i)
	}
	order := []int{}
	var search func(uint64) bool
	search = func(mask uint64) bool {
		if ctx.Err() != nil {
			return false
		}
		if len(order) == n {
			m := map[string]int{}
			for _, tx := range order {
				for _, i := range by[tx] {
					o := obs[i]
					if o.kind == "write" {
						m[o.key] = i
					} else {
						j, ok := m[o.key]
						if !ok {
							j = -1
						}
						if reads[i] != j {
							return false
						}
					}
				}
			}
			for k, j := range last {
				if m[k] != j {
					return false
				}
			}
			return true
		}
		for i := 0; i < n; i++ {
			b := uint64(1) << i
			if mask&b == 0 {
				order = append(order, i)
				if search(mask | b) {
					return true
				}
				order = order[:len(order)-1]
			}
		}
		return false
	}
	ok := search(0)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	rr := []any{}
	for i := range obs {
		if j, ok := reads[i]; ok {
			rr = append(rr, al.Inputs{"read": int64(i), "write": int64(j)})
		}
	}
	keys := []string{}
	for k := range last {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fw := []any{}
	for _, k := range keys {
		fw = append(fw, al.Inputs{"key": k, "write": int64(last[k])})
	}
	return al.Inputs{"view_serializable": ok, "serial_order": w73IDs(order), "read_sources": rr, "final_writes": fw}, nil
}
func w73Recover(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w73Count(in["transaction_count"], 32)
	if e != nil {
		return nil, e
	}
	a, e := w73Array(in["events"], 256)
	if e != nil {
		return nil, e
	}
	obs := []w73Obs{}
	terminal := make([]int, n)
	committed := make([]bool, n)
	for i := range terminal {
		terminal[i] = -1
	}
	for i, x := range a {
		r, ok := x.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		tx, T := w73Index(r["transaction"], n)
		kind, K := r["kind"].(string)
		if !T || !K || terminal[tx] >= 0 {
			return nil, al.Reject(al.Invalid)
		}
		o := w73Obs{tx: tx, kind: kind, source: -1}
		switch kind {
		case "commit", "abort":
			if len(r) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			terminal[tx] = i
			committed[tx] = kind == "commit"
		case "read", "write":
			key, ok := w73Name(r["key"])
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			o.key = key
			if kind == "write" {
				if len(r) != 3 {
					return nil, al.Reject(al.Invalid)
				}
			} else {
				v, ok := r["source"].(int64)
				if len(r) != 4 || !ok || v < -1 || v >= int64(i) {
					return nil, al.Reject(al.Invalid)
				}
				o.source = int(v)
				if v >= 0 && (obs[v].kind != "write" || obs[v].key != key) {
					return nil, al.Reject(al.Invalid)
				}
			}
		default:
			return nil, al.Reject(al.Invalid)
		}
		obs = append(obs, o)
	}
	for _, t := range terminal {
		if t < 0 {
			return nil, al.Reject(al.Invalid)
		}
	}
	rv, cv, sv := []any{}, []any{}, []any{}
	for i, o := range obs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if o.kind == "read" && o.source >= 0 {
			w := obs[o.source]
			if w.tx != o.tx {
				if !committed[w.tx] || terminal[w.tx] >= i {
					cv = append(cv, al.Inputs{"read": int64(i), "write": int64(o.source)})
				}
				if committed[o.tx] && (!committed[w.tx] || terminal[w.tx] >= terminal[o.tx]) {
					rv = append(rv, al.Inputs{"read": int64(i), "write": int64(o.source)})
				}
			}
		}
		if o.kind == "read" || o.kind == "write" {
			for j := 0; j < i; j++ {
				w := obs[j]
				if w.kind == "write" && w.key == o.key && w.tx != o.tx && terminal[w.tx] > i {
					sv = append(sv, al.Inputs{"access": int64(i), "write": int64(j)})
					break
				}
			}
		}
	}
	return al.Inputs{"recoverable": len(rv) == 0, "cascadeless": len(cv) == 0, "strict": len(sv) == 0, "recovery_violations": rv, "cascadeless_violations": cv, "strict_violations": sv}, nil
}

type w73Read struct {
	key    string
	writer int
}
type w73Tx struct {
	start, commit int64
	writes        map[string]bool
	reads         []w73Read
}

func w73SI(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w73Array(in["transactions"], 64)
	if e != nil {
		return nil, e
	}
	txs := []w73Tx{}
	commits := map[int64]bool{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		s, S := r["start"].(int64)
		c, C := r["commit"].(int64)
		if !S || !C || s >= c || commits[c] {
			return nil, al.Reject(al.Invalid)
		}
		commits[c] = true
		ws, e := w73Array(r["writes"], 64)
		if e != nil {
			return nil, e
		}
		writes := map[string]bool{}
		for _, v := range ws {
			k, ok := w73Name(v)
			if !ok || writes[k] {
				return nil, al.Reject(al.Invalid)
			}
			writes[k] = true
		}
		rs, e := w73Array(r["reads"], 64)
		if e != nil {
			return nil, e
		}
		reads := []w73Read{}
		for _, v := range rs {
			p, ok := v.(al.Inputs)
			if !ok || len(p) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			k, K := w73Name(p["key"])
			w, W := p["writer"].(int64)
			if !K || !W || w < -1 || w >= int64(len(a)) {
				return nil, al.Reject(al.Invalid)
			}
			reads = append(reads, w73Read{k, int(w)})
		}
		txs = append(txs, w73Tx{s, c, writes, reads})
	}
	rv, wv := []any{}, []any{}
	for i, t := range txs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for j, r := range t.reads {
			if r.writer >= 0 && !txs[r.writer].writes[r.key] {
				return nil, al.Reject(al.Invalid)
			}
			want := -1
			for k, x := range txs {
				if x.writes[r.key] && x.commit <= t.start && (want < 0 || x.commit > txs[want].commit) {
					want = k
				}
			}
			if want != r.writer {
				rv = append(rv, al.Inputs{"transaction": int64(i), "read": int64(j), "expected_writer": int64(want), "observed_writer": int64(r.writer)})
			}
		}
		for j := i + 1; j < len(txs); j++ {
			u := txs[j]
			if max(t.start, u.start) >= min(t.commit, u.commit) {
				continue
			}
			keys := map[string]bool{}
			for k := range t.writes {
				if u.writes[k] {
					keys[k] = true
				}
			}
			for _, k := range w73Strings(keys) {
				if len(wv) >= 8192 {
					return nil, al.Reject(al.Limit)
				}
				wv = append(wv, al.Inputs{"left": int64(i), "right": int64(j), "key": k})
			}
		}
	}
	return al.Inputs{"consistent_with_snapshot_isolation": len(rv) == 0 && len(wv) == 0, "read_violations": rv, "concurrent_write_conflicts": wv}, nil
}

type w73Op struct {
	start, end      int64
	kind            string
	value, expected int64
	result          any
}

func w73Linear(ctx context.Context, in al.Inputs) (any, error) {
	model, ok := in["model"].(string)
	if !ok || model != "register" && model != "fifo" {
		return nil, al.Reject(al.Invalid)
	}
	initial, e := w73Array(in["initial"], 16)
	if e != nil {
		return nil, e
	}
	if model == "register" && len(initial) != 1 {
		return nil, al.Reject(al.Invalid)
	}
	state := []int64{}
	for _, v := range initial {
		x, ok := v.(int64)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		state = append(state, x)
	}
	a, e := w73Array(in["operations"], 12)
	if e != nil {
		return nil, e
	}
	ops := []w73Op{}
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		s, S := r["start"].(int64)
		t, T := r["end"].(int64)
		kind, K := r["kind"].(string)
		if !S || !T || !K || s > t {
			return nil, al.Reject(al.Invalid)
		}
		o := w73Op{start: s, end: t, kind: kind}
		var V bool
		switch kind {
		case "put", "enqueue":
			if len(r) != 4 || kind == "put" && model != "register" || kind == "enqueue" && model != "fifo" {
				return nil, al.Reject(al.Invalid)
			}
			o.value, V = r["value"].(int64)
			if !V {
				return nil, al.Reject(al.Invalid)
			}
		case "read", "dequeue":
			if len(r) != 4 || kind == "read" && model != "register" || kind == "dequeue" && model != "fifo" {
				return nil, al.Reject(al.Invalid)
			}
			v, exists := r["result"]
			_, V = v.(int64)
			if !exists || !V && (kind != "dequeue" || v != nil) {
				return nil, al.Reject(al.Invalid)
			}
			o.result = v
		case "cas":
			if len(r) != 6 || model != "register" {
				return nil, al.Reject(al.Invalid)
			}
			o.value, V = r["value"].(int64)
			z, Z := r["expected"].(int64)
			b, B := r["result"].(bool)
			if !V || !Z || !B {
				return nil, al.Reject(al.Invalid)
			}
			o.expected = z
			o.result = b
		default:
			return nil, al.Reject(al.Invalid)
		}
		ops = append(ops, o)
	}
	n := len(ops)
	pre := make([]uint64, n)
	for i, o := range ops {
		for j, p := range ops {
			if i != j && p.end < o.start {
				pre[i] |= uint64(1) << j
			}
		}
	}
	all := uint64(1)<<n - 1
	order := []int{}
	memo := map[string]bool{}
	limit := false
	step := func(o w73Op, s []int64) ([]int64, bool) {
		switch o.kind {
		case "put":
			return []int64{o.value}, true
		case "read":
			return s, o.result == s[0]
		case "cas":
			match := s[0] == o.expected
			if o.result != match {
				return nil, false
			}
			if match {
				return []int64{o.value}, true
			}
			return s, true
		case "enqueue":
			v := append([]int64(nil), s...)
			return append(v, o.value), true
		case "dequeue":
			if len(s) == 0 {
				return s, o.result == nil
			}
			if o.result != s[0] {
				return nil, false
			}
			return s[1:], true
		}
		return nil, false
	}
	var visit func(uint64, []int64) bool
	visit = func(mask uint64, s []int64) bool {
		if ctx.Err() != nil || limit {
			return false
		}
		if mask == all {
			return true
		}
		var b strings.Builder
		b.WriteString(strconv.FormatUint(mask, 10))
		for _, v := range s {
			b.WriteByte(',')
			b.WriteString(strconv.FormatInt(v, 10))
		}
		key := b.String()
		if memo[key] {
			return false
		}
		if len(memo) >= 200000 {
			limit = true
			return false
		}
		memo[key] = true
		for i, o := range ops {
			bit := uint64(1) << i
			if mask&bit != 0 || pre[i]&^mask != 0 {
				continue
			}
			next, ok := step(o, s)
			if !ok {
				continue
			}
			order = append(order, i)
			if visit(mask|bit, next) {
				return true
			}
			order = order[:len(order)-1]
		}
		return false
	}
	ok = visit(0, state)
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	if limit {
		return nil, al.Reject(al.Limit)
	}
	return al.Inputs{"linearizable": ok, "order": w73IDs(order)}, nil
}

type w73Dot struct {
	replica string
	counter int64
}

func w73DotRead(r al.Inputs) (w73Dot, bool) {
	s, S := w73Name(r["replica"])
	c, C := r["counter"].(int64)
	return w73Dot{s, c}, S && C && c > 0
}
func w73SortedDots(m map[w73Dot]bool) []w73Dot {
	o := []w73Dot{}
	for k := range m {
		o = append(o, k)
	}
	sort.Slice(o, func(i, j int) bool {
		if o[i].replica != o[j].replica {
			return o[i].replica < o[j].replica
		}
		return o[i].counter < o[j].counter
	})
	return o
}
func w73ORSet(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w73Array(in["states"], 64)
	if e != nil {
		return nil, e
	}
	adds := map[w73Dot]string{}
	tombs := map[w73Dot]bool{}
	all := map[w73Dot]bool{}
	count := 0
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		aa, e := w73Array(r["adds"], 256)
		if e != nil {
			return nil, e
		}
		tt, e := w73Array(r["tombstones"], 256)
		if e != nil {
			return nil, e
		}
		count += len(aa) + len(tt)
		if count > 4096 {
			return nil, al.Reject(al.Limit)
		}
		seen := map[w73Dot]bool{}
		for _, v := range aa {
			p, ok := v.(al.Inputs)
			if !ok || len(p) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			d, D := w73DotRead(p)
			value, V := w73Name(p["value"])
			if !D || !V || seen[d] {
				return nil, al.Reject(al.Invalid)
			}
			seen[d] = true
			if old, ok := adds[d]; ok && old != value {
				return nil, al.Reject(al.Invalid)
			}
			adds[d] = value
			all[d] = true
		}
		seen = map[w73Dot]bool{}
		for _, v := range tt {
			p, ok := v.(al.Inputs)
			if !ok || len(p) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			d, D := w73DotRead(p)
			if !D || seen[d] {
				return nil, al.Reject(al.Invalid)
			}
			seen[d] = true
			tombs[d] = true
			all[d] = true
		}
	}
	ao, to := []any{}, []any{}
	visible := map[string]bool{}
	for _, d := range w73SortedDots(all) {
		if v, ok := adds[d]; ok {
			ao = append(ao, al.Inputs{"replica": d.replica, "counter": d.counter, "value": v})
			if !tombs[d] {
				visible[v] = true
			}
		}
		if tombs[d] {
			to = append(to, al.Inputs{"replica": d.replica, "counter": d.counter})
		}
	}
	return al.Inputs{"adds": ao, "tombstones": to, "visible": w73Strings(visible)}, nil
}
func w73PN(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w73Array(in["states"], 64)
	if e != nil {
		return nil, e
	}
	type comp struct{ p, n int64 }
	m := map[string]comp{}
	count := 0
	for _, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 1 {
			return nil, al.Reject(al.Invalid)
		}
		cs, e := w73Array(r["components"], 256)
		if e != nil {
			return nil, e
		}
		count += len(cs)
		if count > 4096 {
			return nil, al.Reject(al.Limit)
		}
		seen := map[string]bool{}
		for _, v := range cs {
			c, ok := v.(al.Inputs)
			if !ok || len(c) != 3 {
				return nil, al.Reject(al.Invalid)
			}
			s, S := w73Name(c["replica"])
			p, P := c["positive"].(int64)
			n, N := c["negative"].(int64)
			if !S || !P || !N || p < 0 || n < 0 || seen[s] {
				return nil, al.Reject(al.Invalid)
			}
			seen[s] = true
			x := m[s]
			m[s] = comp{max(x.p, p), max(x.n, n)}
		}
	}
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []any{}
	total := new(big.Int)
	for _, k := range keys {
		v := m[k]
		out = append(out, al.Inputs{"replica": k, "positive": v.p, "negative": v.n})
		total.Add(total, big.NewInt(v.p))
		total.Sub(total, big.NewInt(v.n))
	}
	return al.Inputs{"components": out, "value": total.String()}, nil
}

type w73Token struct {
	pos  int64
	node string
}

func w73RingLoad(v any, mod int64, r int) ([]w73Token, error) {
	a, e := w73Array(v, 128)
	if e != nil {
		return nil, e
	}
	out := []w73Token{}
	pos := map[int64]bool{}
	nodes := map[string]bool{}
	for _, x := range a {
		p, ok := x.(al.Inputs)
		if !ok || len(p) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		t, T := p["token"].(int64)
		n, N := w73Name(p["node"])
		if !T || !N || t < 0 || t >= mod || pos[t] {
			return nil, al.Reject(al.Invalid)
		}
		pos[t] = true
		nodes[n] = true
		out = append(out, w73Token{t, n})
	}
	if len(nodes) < r {
		return nil, al.Reject(al.Invalid)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].pos < out[j].pos })
	return out, nil
}
func w73Replicas(p []w73Token, key int64, r int) []any {
	j := sort.Search(len(p), func(i int) bool { return p[i].pos >= key })
	out := []any{}
	seen := map[string]bool{}
	for i := 0; i < len(p) && len(out) < r; i++ {
		n := p[(i+j)%len(p)].node
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}
func w73Eq(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
func w73Ring(ctx context.Context, in al.Inputs) (any, error) {
	mod, M := in["modulus"].(int64)
	r, R := in["replicas"].(int64)
	if !M || !R || mod < 1 || r < 1 || r > 16 {
		return nil, al.Reject(al.Invalid)
	}
	a, e := w73RingLoad(in["old"], mod, int(r))
	if e != nil {
		return nil, e
	}
	b, e := w73RingLoad(in["new"], mod, int(r))
	if e != nil {
		return nil, e
	}
	bounds := []int64{0, mod}
	for _, ts := range [][]w73Token{a, b} {
		for _, t := range ts {
			bounds = append(bounds, t.pos+1)
		}
	}
	sort.Slice(bounds, func(i, j int) bool { return bounds[i] < bounds[j] })
	out := []any{}
	var changed, primary int64
	lo := bounds[0]
	for _, hi := range bounds[1:] {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		if hi == lo {
			continue
		}
		x, y := w73Replicas(a, lo, int(r)), w73Replicas(b, lo, int(r))
		if !w73Eq(x, y) {
			changed += hi - lo
			if x[0] != y[0] {
				primary += hi - lo
			}
			out = append(out, al.Inputs{"start": lo, "end": hi, "old": x, "new": y})
		}
		lo = hi
	}
	return al.Inputs{"changed_width": changed, "primary_changed_width": primary, "ranges": out}, nil
}

type w73Config struct {
	members     []int
	read, write int
}

func w73ConfigLoad(v any, n int) (w73Config, error) {
	c := w73Config{}
	r, ok := v.(al.Inputs)
	if !ok || len(r) != 3 {
		return c, al.Reject(al.Invalid)
	}
	a, e := w73Array(r["members"], n)
	if e != nil {
		return c, e
	}
	seen := map[int]bool{}
	for _, x := range a {
		i, ok := w73Index(x, n)
		if !ok || seen[i] {
			return c, al.Reject(al.Invalid)
		}
		seen[i] = true
		c.members = append(c.members, i)
	}
	sort.Ints(c.members)
	R, RO := r["read"].(int64)
	W, WO := r["write"].(int64)
	if !RO || !WO || R < 1 || W < 1 || R > int64(len(a)) || W > int64(len(a)) {
		return c, al.Reject(al.Invalid)
	}
	c.read, c.write = int(R), int(W)
	return c, nil
}
func w73Disjoint(ctx context.Context, a, b []int, k, l int) ([]int, []int, bool, error) {
	chosen := []int{}
	var right []int
	var find func(int, uint64) bool
	find = func(start int, mask uint64) bool {
		if ctx.Err() != nil {
			return false
		}
		if len(chosen) == k {
			right = []int{}
			for _, x := range b {
				if mask&(uint64(1)<<x) == 0 {
					right = append(right, x)
					if len(right) == l {
						return true
					}
				}
			}
			return false
		}
		for j := start; j <= len(a)-(k-len(chosen)); j++ {
			chosen = append(chosen, a[j])
			if find(j+1, mask|uint64(1)<<a[j]) {
				return true
			}
			chosen = chosen[:len(chosen)-1]
		}
		return false
	}
	ok := find(0, 0)
	if ctx.Err() != nil {
		return nil, nil, false, al.Reject(al.Canceled)
	}
	if !ok {
		return []int{}, []int{}, false, nil
	}
	return chosen, right, true, nil
}
func w73Quorum(ctx context.Context, in al.Inputs) (any, error) {
	n, e := w73Count(in["node_count"], 16)
	if e != nil {
		return nil, e
	}
	a, e := w73ConfigLoad(in["old"], n)
	if e != nil {
		return nil, e
	}
	b, e := w73ConfigLoad(in["new"], n)
	if e != nil {
		return nil, e
	}
	out := []any{}
	safe := true
	for _, p := range []struct {
		label string
		k, l  int
	}{{"old_read_new_write", a.read, b.write}, {"old_write_new_read", a.write, b.read}, {"old_write_new_write", a.write, b.write}} {
		x, y, ok, e := w73Disjoint(ctx, a.members, b.members, p.k, p.l)
		if e != nil {
			return nil, e
		}
		if ok {
			safe = false
		}
		out = append(out, al.Inputs{"pair": p.label, "all_intersect": !ok, "old_witness": w73IDs(x), "new_witness": w73IDs(y)})
	}
	return al.Inputs{"cross_intersection_safe": safe, "pairs": out}, nil
}
func w73Cut(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w73Array(in["process_lengths"], 32)
	if e != nil {
		return nil, e
	}
	if len(a) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	b, e := w73Array(in["cut"], 32)
	if e != nil {
		return nil, e
	}
	if len(b) != len(a) {
		return nil, al.Reject(al.Invalid)
	}
	lens, cut, offset := []int{}, []int{}, []int{}
	total := 0
	for i, v := range a {
		n, N := v.(int64)
		c, C := b[i].(int64)
		if !N || !C || n < 0 || n > 512 || c < 0 || c > n {
			return nil, al.Reject(al.Invalid)
		}
		offset = append(offset, total)
		total += int(n)
		if total > 512 {
			return nil, al.Reject(al.Limit)
		}
		lens = append(lens, int(n))
		cut = append(cut, int(c))
	}
	g := make([][]int, total)
	degree := make([]int, total)
	edge := func(x, y int) { g[x] = append(g[x], y); degree[y]++ }
	for i, n := range lens {
		for j := 1; j < n; j++ {
			edge(offset[i]+j-1, offset[i]+j)
		}
	}
	ps, e := w73Array(in["links"], 1024)
	if e != nil {
		return nil, e
	}
	seen := map[[2]int]bool{}
	received := map[int]bool{}
	bad, flight := []any{}, []any{}
	for i, v := range ps {
		r, ok := v.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		s, S := w73Index(r["send_process"], len(lens))
		t, T := w73Index(r["receive_process"], len(lens))
		if !S || !T || s == t {
			return nil, al.Reject(al.Invalid)
		}
		si, SI := w73Index(r["send_index"], lens[s])
		ti, TI := w73Index(r["receive_index"], lens[t])
		if !SI || !TI {
			return nil, al.Reject(al.Invalid)
		}
		x, y := offset[s]+si, offset[t]+ti
		if seen[[2]int{x, y}] || received[y] {
			return nil, al.Reject(al.Invalid)
		}
		seen[[2]int{x, y}] = true
		received[y] = true
		edge(x, y)
		if ti < cut[t] && si >= cut[s] {
			bad = append(bad, int64(i))
		}
		if si < cut[s] && ti >= cut[t] {
			flight = append(flight, int64(i))
		}
	}
	q := []int{}
	for i, n := range degree {
		if n == 0 {
			q = append(q, i)
		}
	}
	for j := 0; j < len(q); j++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, v := range g[q[j]] {
			degree[v]--
			if degree[v] == 0 {
				q = append(q, v)
			}
		}
	}
	if len(q) != total {
		return nil, al.Reject(al.Invalid)
	}
	return al.Inputs{"consistent": len(bad) == 0, "orphan_receive_links": bad, "in_flight_links": flight}, nil
}

type w73LogEntry struct {
	term    int64
	command string
}
type w73Server struct {
	id        string
	committed int
	entries   []w73LogEntry
}

func w73Raft(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w73Array(in["servers"], 32)
	if e != nil {
		return nil, e
	}
	servers := []w73Server{}
	seen := map[string]bool{}
	count := 0
	for _, x := range a {
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, I := w73Name(r["id"])
		c, C := r["committed"].(int64)
		es, e := w73Array(r["entries"], 256)
		if e != nil {
			return nil, e
		}
		if !I || !C || c < 0 || c > int64(len(es)) || seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		count += len(es)
		if count > 4096 {
			return nil, al.Reject(al.Limit)
		}
		out := []w73LogEntry{}
		var prior int64
		for _, v := range es {
			p, ok := v.(al.Inputs)
			if !ok || len(p) != 2 {
				return nil, al.Reject(al.Invalid)
			}
			t, T := p["term"].(int64)
			cmd, K := w73Name(p["command"])
			if !T || !K || t < 1 || t < prior {
				return nil, al.Reject(al.Invalid)
			}
			prior = t
			out = append(out, w73LogEntry{t, cmd})
		}
		servers = append(servers, w73Server{id, int(c), out})
	}
	sort.Slice(servers, func(i, j int) bool { return servers[i].id < servers[j].id })
	matching, committed := []any{}, []any{}
	for i, a := range servers {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		for _, b := range servers[i+1:] {
			first := -1
			commitReported, matchReported := false, false
			for j := 0; j < min(len(a.entries), len(b.entries)); j++ {
				x, y := a.entries[j], b.entries[j]
				if x != y && first < 0 {
					first = j
				}
				if first >= 0 && x.term == y.term && !matchReported {
					matching = append(matching, al.Inputs{"left": a.id, "right": b.id, "matching_term_index": int64(j + 1), "first_difference": int64(first + 1)})
					matchReported = true
				}
				if x != y && j < min(a.committed, b.committed) && !commitReported {
					committed = append(committed, al.Inputs{"left": a.id, "right": b.id, "index": int64(j + 1)})
					commitReported = true
				}
			}
		}
	}
	return al.Inputs{"log_matching": len(matching) == 0, "committed_prefix_agreement": len(committed) == 0, "log_matching_violations": matching, "committed_prefix_violations": committed}, nil
}
func w73Session(ctx context.Context, in al.Inputs) (any, error) {
	a, e := w73Array(in["events"], 4096)
	if e != nil {
		return nil, e
	}
	type key struct{ s, k string }
	type mark struct {
		version int64
		index   int
	}
	reads, writes := map[key]mark{}, map[key]mark{}
	mr, ryw := []any{}, []any{}
	for i, x := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := x.(al.Inputs)
		if !ok || len(r) != 4 {
			return nil, al.Reject(al.Invalid)
		}
		s, S := w73Name(r["session"])
		k, K := w73Name(r["key"])
		v, V := r["version"].(int64)
		kind, O := r["kind"].(string)
		if !S || !K || !V || !O || v < 0 || kind != "read" && kind != "write" {
			return nil, al.Reject(al.Invalid)
		}
		p := key{s, k}
		if kind == "read" {
			if x, ok := reads[p]; ok && v < x.version {
				mr = append(mr, al.Inputs{"read": int64(i), "prior_read": int64(x.index)})
			}
			if x, ok := writes[p]; ok && v < x.version {
				ryw = append(ryw, al.Inputs{"read": int64(i), "prior_write": int64(x.index)})
			}
			if x, ok := reads[p]; !ok || v > x.version {
				reads[p] = mark{v, i}
			}
		} else {
			if x, ok := writes[p]; !ok || v > x.version {
				writes[p] = mark{v, i}
			}
		}
	}
	return al.Inputs{"monotonic_reads": len(mr) == 0, "read_your_writes": len(ryw) == 0, "monotonic_read_violations": mr, "read_your_write_violations": ryw}, nil
}
