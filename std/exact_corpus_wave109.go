package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"
)

func registerCorpusWave109(r *al.Registry) error {
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.query_ordered_slop_phrase_alignments_int", Version: "1.0.0", Inputs: al.Ports{"documents": al.Records, "query": al.Array, "max_slop": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: c109Slop},
		{Descriptor: al.Spec{Name: "records.align_weighted_ordered_query_units_int", Version: "1.0.0", Inputs: al.Ports{"documents": al.Records, "units": al.Records, "max_span": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: c109Align},
		{Descriptor: al.Spec{Name: "records.evaluate_partial_boolean_term_query", Version: "1.0.0", Inputs: al.Ports{"documents": al.Records, "query": al.Object}, Output: al.Object, Effect: al.Pure}, Apply: c109Boolean},
		{Descriptor: al.Spec{Name: "records.rank_bm25f_explicit_field_idf_int", Version: "1.0.0", Inputs: al.Ports{"documents": al.Records, "fields": al.Records, "weights": al.Records, "k1_num": al.Int, "k1_den": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: c109BM25F},
		{Descriptor: al.Spec{Name: "records.rank_dirichlet_query_likelihood_int", Version: "1.0.0", Inputs: al.Ports{"documents": al.Records, "query": al.Array, "mu": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: c109Dirichlet},
		{Descriptor: al.Spec{Name: "records.rerank_maximal_marginal_relevance_int", Version: "1.0.0", Inputs: al.Ports{"documents": al.Records, "relevance": al.Records, "lambda_num": al.Int, "lambda_den": al.Int, "count": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: c109MMR},
		{Descriptor: al.Spec{Name: "records.cluster_document_shingles_complete_link_int", Version: "1.0.0", Inputs: al.Ports{"documents": al.Records, "shingle_size": al.Int, "threshold_num": al.Int, "threshold_den": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: c109Cluster},
		{Descriptor: al.Spec{Name: "text.audit_all_optimal_token_lcs_alignment_support", Version: "1.0.0", Inputs: al.Ports{"left": al.Array, "right": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: c109LCS},
		{Descriptor: al.Spec{Name: "records.find_shortest_corpus_unique_token_anchors", Version: "1.0.0", Inputs: al.Ports{"documents": al.Records, "max_length": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: c109Anchors},
		{Descriptor: al.Spec{Name: "records.audit_saved_token_citation_offsets", Version: "1.0.0", Inputs: al.Ports{"documents": al.Records, "citations": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: c109Citations},
		{Descriptor: al.Spec{Name: "records.audit_declared_claim_evidence_family_coverage", Version: "1.0.0", Inputs: al.Ports{"claims": al.Records, "evidence": al.Records}, Output: al.Object, Effect: al.Pure}, Apply: c109Evidence},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}
func c109Start(ctx context.Context, in al.Inputs, n int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != n {
		return al.Reject(al.Invalid)
	}
	return nil
}
func c109Text(v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" || !utf8.ValidString(s) || strings.ContainsRune(s, '\ufffd') {
		return "", al.Reject(al.Invalid)
	}
	if len(s) > 128 {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func c109Arr(v any, min, max int) ([]any, error) {
	a, ok := v.([]any)
	if !ok || len(a) < min {
		return nil, al.Reject(al.Invalid)
	}
	if len(a) > max {
		return nil, al.Reject(al.Limit)
	}
	return a, nil
}
func c109Num(v any, min, max int64) (int, error) {
	x, ok := v.(int64)
	if !ok || x < min {
		return 0, al.Reject(al.Invalid)
	}
	if x > max {
		return 0, al.Reject(al.Limit)
	}
	return int(x), nil
}
func c109Tokens(v any, min, max int, distinct bool) ([]string, error) {
	a, e := c109Arr(v, min, max)
	if e != nil {
		return nil, e
	}
	o := []string{}
	seen := map[string]bool{}
	for _, z := range a {
		s, e := c109Text(z)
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
func c109Keys[T any](m map[string]T) []string {
	o := make([]string, 0, len(m))
	for k := range m {
		o = append(o, k)
	}
	sort.Strings(o)
	return o
}
func c109Wire(v any) string { b, _ := json.Marshal(v); return string(b) }

type c109Doc struct {
	id     string
	tokens []string
}

func c109Docs(ctx context.Context, v any) ([]c109Doc, error) {
	a, e := c109Arr(v, 1, 16)
	if e != nil {
		return nil, e
	}
	o := []c109Doc{}
	seen := map[string]bool{}
	for _, z := range a {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := c109Text(r["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		t, e := c109Tokens(r["tokens"], 0, 64, false)
		if e != nil {
			return nil, e
		}
		o = append(o, c109Doc{id, t})
	}
	sort.Slice(o, func(i, j int) bool { return o[i].id < o[j].id })
	return o, nil
}
func c109Lex(a, b []int) bool {
	if b == nil {
		return true
	}
	for i, x := range a {
		if i == len(b) {
			return false
		}
		if x != b[i] {
			return x < b[i]
		}
	}
	return len(a) < len(b)
}
func c109Slop(ctx context.Context, in al.Inputs) (any, error) {
	if e := c109Start(ctx, in, 3); e != nil {
		return nil, e
	}
	docs, e := c109Docs(ctx, in["documents"])
	if e != nil {
		return nil, e
	}
	q, e := c109Tokens(in["query"], 1, 8, false)
	if e != nil {
		return nil, e
	}
	slop, e := c109Num(in["max_slop"], 0, 16)
	if e != nil {
		return nil, e
	}
	out := []any{}
	type state struct {
		count int64
		w     []int
	}
	for _, d := range docs {
		for start, t := range d.tokens {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if t != q[0] {
				continue
			}
			endMax := start + len(q) + slop
			if endMax > len(d.tokens) {
				endMax = len(d.tokens)
			}
			dp := map[int]state{start: {1, []int{start}}}
			for _, term := range q[1:] {
				next := map[int]state{}
				for j := start + 1; j < endMax; j++ {
					if d.tokens[j] != term {
						continue
					}
					v := state{}
					for i, x := range dp {
						if i >= j {
							continue
						}
						v.count += x.count
						w := append(append([]int{}, x.w...), j)
						if c109Lex(w, v.w) {
							v.w = w
						}
					}
					if v.count > 0 {
						next[j] = v
					}
				}
				dp = next
			}
			for j := start; j < endMax; j++ {
				if v, ok := dp[j]; ok {
					out = append(out, al.Inputs{"document_id": d.id, "start": int64(start), "end": int64(j + 1), "alignment_count": big.NewInt(v.count).String(), "positions": v.w})
					if len(out) > 4096 {
						return nil, al.Reject(al.Limit)
					}
				}
			}
		}
	}
	return wave12Finish(ctx, al.Inputs{"spans": out})
}
func c109Align(ctx context.Context, in al.Inputs) (any, error) {
	if e := c109Start(ctx, in, 3); e != nil {
		return nil, e
	}
	docs, e := c109Docs(ctx, in["documents"])
	if e != nil {
		return nil, e
	}
	raw, e := c109Arr(in["units"], 1, 8)
	if e != nil {
		return nil, e
	}
	span, e := c109Num(in["max_span"], 1, 64)
	if e != nil {
		return nil, e
	}
	type unit struct {
		alts     map[string]bool
		required bool
		weight   int64
	}
	units := []unit{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		a, e := c109Tokens(r["alternatives"], 1, 16, true)
		if e != nil {
			return nil, e
		}
		req, ok := r["required"].(bool)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		w, e := c109Num(r["weight"], 0, 1000000)
		if e != nil {
			return nil, e
		}
		m := map[string]bool{}
		for _, x := range a {
			m[x] = true
		}
		units = append(units, unit{m, req, int64(w)})
	}
	out := []any{}
	budget := 0
	for _, d := range docs {
		var best []int
		score := int64(0)
		bestWidth := 0
		bestStart, bestEnd := -1, -1
		positions := make([]int, len(units))
		var dfs func(int, int, int, int64) error
		dfs = func(i, first, last int, w int64) error {
			if ctx.Err() != nil {
				return al.Reject(al.Canceled)
			}
			budget++
			if budget > 250000 {
				return al.Reject(al.Limit)
			}
			if i == len(units) {
				width := 0
				if first >= 0 {
					width = last - first + 1
				}
				if best == nil || w > score || w == score && (width < bestWidth || width == bestWidth && c109Lex(positions, best)) {
					best = append([]int{}, positions...)
					score = w
					bestWidth = width
					bestStart, bestEnd = first, last
				}
				return nil
			}
			u := units[i]
			if !u.required {
				positions[i] = -1
				if e := dfs(i+1, first, last, w); e != nil {
					return e
				}
			}
			for j := last + 1; j < len(d.tokens); j++ {
				if first >= 0 && j-first+1 > span {
					break
				}
				if !u.alts[d.tokens[j]] {
					continue
				}
				f := first
				if f < 0 {
					f = j
				}
				positions[i] = j
				if e := dfs(i+1, f, j, w+u.weight); e != nil {
					return e
				}
			}
			return nil
		}
		if e = dfs(0, -1, -1, 0); e != nil {
			return nil, e
		}
		var a, b, s any
		if best != nil {
			s = score
			if bestStart >= 0 {
				a = int64(bestStart)
				b = int64(bestEnd + 1)
			}
		}
		out = append(out, al.Inputs{"document_id": d.id, "found": best != nil, "score": s, "positions": best, "start": a, "end": b})
	}
	return wave12Finish(ctx, al.Inputs{"documents": out})
}

type c109Query struct {
	term, op string
	args     []*c109Query
}

func c109ParseQuery(ctx context.Context, v any, depth int, budget *int, terms map[string]bool) (*c109Query, error) {
	if ctx.Err() != nil {
		return nil, al.Reject(al.Canceled)
	}
	*budget++
	if *budget > 128 || depth > 12 {
		return nil, al.Reject(al.Limit)
	}
	r, ok := v.(al.Inputs)
	if !ok {
		return nil, al.Reject(al.Invalid)
	}
	if len(r) == 1 {
		t, e := c109Text(r["term"])
		if e != nil {
			return nil, e
		}
		terms[t] = true
		return &c109Query{term: t}, nil
	}
	if len(r) != 2 {
		return nil, al.Reject(al.Invalid)
	}
	op, ok := r["op"].(string)
	if !ok || op != "and" && op != "or" && op != "not" {
		return nil, al.Reject(al.Invalid)
	}
	lo, hi := 1, 8
	if op == "not" {
		hi = 1
	}
	a, e := c109Arr(r["args"], lo, hi)
	if e != nil {
		return nil, e
	}
	q := &c109Query{op: op}
	for _, z := range a {
		x, e := c109ParseQuery(ctx, z, depth+1, budget, terms)
		if e != nil {
			return nil, e
		}
		q.args = append(q.args, x)
	}
	return q, nil
}
func c109Truth(v int) string {
	if v == 1 {
		return "true"
	}
	if v == -1 {
		return "false"
	}
	return "unknown"
}
func c109Boolean(ctx context.Context, in al.Inputs) (any, error) {
	if e := c109Start(ctx, in, 2); e != nil {
		return nil, e
	}
	budget := 0
	terms := map[string]bool{}
	q, e := c109ParseQuery(ctx, in["query"], 0, &budget, terms)
	if e != nil {
		return nil, e
	}
	raw, e := c109Arr(in["documents"], 1, 16)
	if e != nil {
		return nil, e
	}
	m := map[string]map[string]int{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := c109Text(r["id"])
		if e != nil {
			return nil, e
		}
		if _, ok = m[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		p, e := c109Tokens(r["present"], 0, 64, true)
		if e != nil {
			return nil, e
		}
		a, e := c109Tokens(r["absent"], 0, 64, true)
		if e != nil {
			return nil, e
		}
		v := map[string]int{}
		for _, s := range p {
			v[s] = 1
		}
		for _, s := range a {
			if v[s] == 1 {
				return nil, al.Reject(al.Invalid)
			}
			v[s] = -1
		}
		m[id] = v
	}
	out := []any{}
	for _, id := range c109Keys(m) {
		v := m[id]
		var eval func(*c109Query) int
		eval = func(x *c109Query) int {
			if x.op == "" {
				return v[x.term]
			}
			if x.op == "not" {
				return -eval(x.args[0])
			}
			a := eval(x.args[0])
			for _, z := range x.args[1:] {
				b := eval(z)
				if x.op == "and" && b < a || x.op == "or" && b > a {
					a = b
				}
			}
			return a
		}
		rows := []any{}
		for _, t := range c109Keys(terms) {
			rows = append(rows, al.Inputs{"term": t, "truth": c109Truth(v[t])})
		}
		out = append(out, al.Inputs{"document_id": id, "truth": c109Truth(eval(q)), "terms": rows})
	}
	return wave12Finish(ctx, al.Inputs{"documents": out})
}
func c109Rat(a, b int64) *big.Rat { return new(big.Rat).SetFrac64(a, b) }
func c109Fraction(r al.Inputs, n, d string, unit bool) (*big.Rat, error) {
	a, p := r[n].(int64)
	b, q := r[d].(int64)
	if !p || !q || a < 0 || b <= 0 || unit && a > b {
		return nil, al.Reject(al.Invalid)
	}
	if a > 1000000 || b > 1000000 {
		return nil, al.Reject(al.Limit)
	}
	return c109Rat(a, b), nil
}
func c109Freq(a []string, t string) int64 {
	n := int64(0)
	for _, x := range a {
		if x == t {
			n++
		}
	}
	return n
}

type c109Scored struct {
	id    string
	score *big.Rat
	extra al.Inputs
}

func c109Rank(rows []c109Scored) []any {
	sort.Slice(rows, func(i, j int) bool {
		v := rows[i].score.Cmp(rows[j].score)
		return v > 0 || v == 0 && rows[i].id < rows[j].id
	})
	o := []any{}
	for _, x := range rows {
		r := al.Inputs{"document_id": x.id, "score": x.score.RatString()}
		for k, v := range x.extra {
			r[k] = v
		}
		o = append(o, r)
	}
	return o
}
func c109BM25F(ctx context.Context, in al.Inputs) (any, error) {
	if e := c109Start(ctx, in, 5); e != nil {
		return nil, e
	}
	k1, e := c109Fraction(in, "k1_num", "k1_den", false)
	if e != nil {
		return nil, e
	}
	if k1.Sign() == 0 {
		return nil, al.Reject(al.Invalid)
	}
	rs, e := c109Arr(in["fields"], 1, 8)
	if e != nil {
		return nil, e
	}
	ws, e := c109Arr(in["weights"], 1, 16)
	if e != nil {
		return nil, e
	}
	ds, e := c109Arr(in["documents"], 1, 16)
	if e != nil {
		return nil, e
	}
	type field struct{ weight, b *big.Rat }
	fields := map[string]field{}
	for _, z := range rs {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		f, e := c109Text(r["field"])
		if e != nil {
			return nil, e
		}
		w, e := c109Fraction(r, "weight_num", "weight_den", false)
		if e != nil {
			return nil, e
		}
		b, e := c109Fraction(r, "b_num", "b_den", true)
		if e != nil {
			return nil, e
		}
		if _, ok = fields[f]; ok {
			return nil, al.Reject(al.Invalid)
		}
		fields[f] = field{w, b}
	}
	weights := map[string]*big.Rat{}
	for _, z := range ws {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		t, e := c109Text(r["term"])
		if e != nil {
			return nil, e
		}
		w, e := c109Fraction(r, "numerator", "denominator", false)
		if e != nil {
			return nil, e
		}
		if _, ok = weights[t]; ok {
			return nil, al.Reject(al.Invalid)
		}
		weights[t] = w
	}
	docs := map[string]map[string][]string{}
	lens := map[string]int64{}
	for _, z := range ds {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := c109Text(r["id"])
		if e != nil {
			return nil, e
		}
		if _, ok = docs[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		m, p := r["fields"].(al.Inputs)
		if !p || len(m) != len(fields) {
			return nil, al.Reject(al.Invalid)
		}
		o := map[string][]string{}
		for _, f := range c109Keys(fields) {
			t, e := c109Tokens(m[f], 0, 64, false)
			if e != nil {
				return nil, e
			}
			o[f] = t
			lens[f] += int64(len(t))
		}
		docs[id] = o
	}
	scored := []c109Scored{}
	one := big.NewRat(1, 1)
	for _, id := range c109Keys(docs) {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		d := docs[id]
		total := new(big.Rat)
		terms := []any{}
		for _, t := range c109Keys(weights) {
			combined := new(big.Rat)
			for _, f := range c109Keys(fields) {
				x := fields[f]
				tf := c109Freq(d[f], t)
				if tf == 0 {
					continue
				}
				ratio := c109Rat(int64(len(d[f])*len(docs)), lens[f])
				norm := new(big.Rat).Add(new(big.Rat).Sub(one, x.b), new(big.Rat).Mul(x.b, ratio))
				combined.Add(combined, new(big.Rat).Quo(new(big.Rat).Mul(x.weight, big.NewRat(tf, 1)), norm))
			}
			contribution := new(big.Rat)
			if combined.Sign() > 0 {
				num := new(big.Rat).Mul(new(big.Rat).Add(k1, one), combined)
				den := new(big.Rat).Add(k1, combined)
				contribution.Mul(weights[t], new(big.Rat).Quo(num, den))
			}
			total.Add(total, contribution)
			terms = append(terms, al.Inputs{"term": t, "normalized_tf": combined.RatString(), "contribution": contribution.RatString()})
		}
		scored = append(scored, c109Scored{id, total, al.Inputs{"terms": terms}})
	}
	return wave12Finish(ctx, al.Inputs{"ranking": c109Rank(scored)})
}
func c109Dirichlet(ctx context.Context, in al.Inputs) (any, error) {
	if e := c109Start(ctx, in, 3); e != nil {
		return nil, e
	}
	docs, e := c109Docs(ctx, in["documents"])
	if e != nil {
		return nil, e
	}
	q, e := c109Tokens(in["query"], 1, 32, false)
	if e != nil {
		return nil, e
	}
	mu, e := c109Num(in["mu"], 1, 1000000)
	if e != nil {
		return nil, e
	}
	total := int64(0)
	counts := map[string]int64{}
	for _, d := range docs {
		total += int64(len(d.tokens))
		for _, t := range d.tokens {
			counts[t]++
		}
	}
	if total == 0 {
		return nil, al.Reject(al.Invalid)
	}
	rows := []c109Scored{}
	for _, d := range docs {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		v := big.NewRat(1, 1)
		for _, t := range q {
			num := c109Freq(d.tokens, t)*total + int64(mu)*counts[t]
			den := total * int64(len(d.tokens)+mu)
			v.Mul(v, c109Rat(num, den))
		}
		rows = append(rows, c109Scored{d.id, v, nil})
	}
	return wave12Finish(ctx, al.Inputs{"ranking": c109Rank(rows)})
}
func c109Set(a []string) map[string]bool {
	o := map[string]bool{}
	for _, t := range a {
		o[t] = true
	}
	return o
}
func c109J(a, b map[string]bool) *big.Rat {
	n := int64(0)
	for t := range a {
		if b[t] {
			n++
		}
	}
	d := int64(len(a)+len(b)) - n
	if d == 0 {
		return new(big.Rat)
	}
	return c109Rat(n, d)
}
func c109MMR(ctx context.Context, in al.Inputs) (any, error) {
	if e := c109Start(ctx, in, 5); e != nil {
		return nil, e
	}
	docs, e := c109Docs(ctx, in["documents"])
	if e != nil {
		return nil, e
	}
	lambda, e := c109Fraction(in, "lambda_num", "lambda_den", true)
	if e != nil {
		return nil, e
	}
	k, e := c109Num(in["count"], 1, int64(len(docs)))
	if e != nil {
		return nil, e
	}
	raw, e := c109Arr(in["relevance"], len(docs), len(docs))
	if e != nil {
		return nil, e
	}
	rel := map[string]*big.Rat{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 3 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := c109Text(r["id"])
		if e != nil {
			return nil, e
		}
		v, e := c109Fraction(r, "numerator", "denominator", true)
		if e != nil {
			return nil, e
		}
		if _, ok = rel[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		rel[id] = v
	}
	sets := []map[string]bool{}
	for _, d := range docs {
		if rel[d.id] == nil {
			return nil, al.Reject(al.Invalid)
		}
		sets = append(sets, c109Set(d.tokens))
	}
	selected := []int{}
	used := map[int]bool{}
	out := []any{}
	comp := new(big.Rat).Sub(big.NewRat(1, 1), lambda)
	for len(selected) < k {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		best := -1
		var value, red *big.Rat
		for i, d := range docs {
			if used[i] {
				continue
			}
			max := new(big.Rat)
			for _, j := range selected {
				v := c109J(sets[i], sets[j])
				if v.Cmp(max) > 0 {
					max = v
				}
			}
			score := new(big.Rat).Sub(new(big.Rat).Mul(lambda, rel[d.id]), new(big.Rat).Mul(comp, max))
			if best < 0 || score.Cmp(value) > 0 {
				best = i
				value = score
				red = max
			}
		}
		selected = append(selected, best)
		used[best] = true
		out = append(out, al.Inputs{"document_id": docs[best].id, "score": value.RatString(), "max_redundancy": red.RatString()})
	}
	return wave12Finish(ctx, al.Inputs{"ranking": out})
}
func c109Shingles(t []string, k int) map[string]bool {
	o := map[string]bool{}
	for i := 0; i+k <= len(t); i++ {
		o[c109Wire(t[i:i+k])] = true
	}
	return o
}
func c109Cluster(ctx context.Context, in al.Inputs) (any, error) {
	if e := c109Start(ctx, in, 4); e != nil {
		return nil, e
	}
	docs, e := c109Docs(ctx, in["documents"])
	if e != nil {
		return nil, e
	}
	k, e := c109Num(in["shingle_size"], 1, 8)
	if e != nil {
		return nil, e
	}
	threshold, e := c109Fraction(in, "threshold_num", "threshold_den", true)
	if e != nil {
		return nil, e
	}
	n := len(docs)
	sets := []map[string]bool{}
	clusters := [][]int{}
	for i, d := range docs {
		sets = append(sets, c109Shingles(d.tokens, k))
		clusters = append(clusters, []int{i})
	}
	sim := make([][]*big.Rat, n)
	for i := range sim {
		sim[i] = make([]*big.Rat, n)
		for j := range sim[i] {
			sim[i][j] = c109J(sets[i], sets[j])
		}
	}
	names := func(a []int) []string {
		o := []string{}
		for _, i := range a {
			o = append(o, docs[i].id)
		}
		return o
	}
	history := []any{}
	for {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		a, b := -1, -1
		var best *big.Rat
		for i, x := range clusters {
			for j := i + 1; j < len(clusters); j++ {
				v := big.NewRat(1, 1)
				for _, u := range x {
					for _, w := range clusters[j] {
						if sim[u][w].Cmp(v) < 0 {
							v = sim[u][w]
						}
					}
				}
				if v.Cmp(threshold) < 0 {
					continue
				}
				if a < 0 || v.Cmp(best) > 0 {
					a, b, best = i, j, v
				}
			}
		}
		if a < 0 {
			break
		}
		history = append(history, al.Inputs{"left": names(clusters[a]), "right": names(clusters[b]), "similarity": best.RatString()})
		merged := append(append([]int{}, clusters[a]...), clusters[b]...)
		sort.Ints(merged)
		clusters[a] = merged
		clusters = append(clusters[:b], clusters[b+1:]...)
		sort.Slice(clusters, func(i, j int) bool { return c109Lex(clusters[i], clusters[j]) })
	}
	out := []any{}
	for _, a := range clusters {
		out = append(out, names(a))
	}
	return wave12Finish(ctx, al.Inputs{"clusters": out, "merges": history})
}
func c109LCS(ctx context.Context, in al.Inputs) (any, error) {
	if e := c109Start(ctx, in, 2); e != nil {
		return nil, e
	}
	a, e := c109Tokens(in["left"], 0, 32, false)
	if e != nil {
		return nil, e
	}
	b, e := c109Tokens(in["right"], 0, 32, false)
	if e != nil {
		return nil, e
	}
	type pair struct {
		i, j, fl, bl int
		fc, bc       *big.Int
	}
	p := []pair{}
	for i, x := range a {
		for j, y := range b {
			if x == y {
				p = append(p, pair{i, j, 1, 1, big.NewInt(1), big.NewInt(1)})
			}
		}
	}
	best := 0
	total := new(big.Int)
	for i := range p {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := &p[i]
		for j := 0; j < i; j++ {
			y := p[j]
			if y.i >= x.i || y.j >= x.j {
				continue
			}
			v := y.fl + 1
			if v > x.fl {
				x.fl = v
				x.fc.Set(y.fc)
			} else if v == x.fl {
				x.fc.Add(x.fc, y.fc)
			}
		}
		if x.fl > best {
			best = x.fl
			total.Set(x.fc)
		} else if x.fl == best {
			total.Add(total, x.fc)
		}
	}
	if best == 0 {
		total.SetInt64(1)
	}
	for i := len(p) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		x := &p[i]
		for j := i + 1; j < len(p); j++ {
			y := p[j]
			if y.i <= x.i || y.j <= x.j {
				continue
			}
			v := y.bl + 1
			if v > x.bl {
				x.bl = v
				x.bc.Set(y.bc)
			} else if v == x.bl {
				x.bc.Add(x.bc, y.bc)
			}
		}
	}
	rows := []any{}
	for _, x := range p {
		if x.fl+x.bl-1 == best {
			n := new(big.Int).Mul(x.fc, x.bc)
			rows = append(rows, al.Inputs{"left": int64(x.i), "right": int64(x.j), "alignment_count": n.String(), "mandatory": n.Cmp(total) == 0})
		}
	}
	return wave12Finish(ctx, al.Inputs{"length": int64(best), "alignment_count": total.String(), "possible_pairs": rows})
}
func c109Anchors(ctx context.Context, in al.Inputs) (any, error) {
	if e := c109Start(ctx, in, 2); e != nil {
		return nil, e
	}
	docs, e := c109Docs(ctx, in["documents"])
	if e != nil {
		return nil, e
	}
	max, e := c109Num(in["max_length"], 1, 16)
	if e != nil {
		return nil, e
	}
	counts := map[string]int{}
	for _, d := range docs {
		for i := range d.tokens {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			for k := 1; k <= max && i+k <= len(d.tokens); k++ {
				counts[c109Wire(d.tokens[i:i+k])]++
			}
		}
	}
	rows := []any{}
	for _, d := range docs {
		for i := range d.tokens {
			var end, tokens any
			for k := 1; k <= max && i+k <= len(d.tokens); k++ {
				if counts[c109Wire(d.tokens[i:i+k])] == 1 {
					end = int64(i + k)
					tokens = d.tokens[i : i+k]
					break
				}
			}
			rows = append(rows, al.Inputs{"document_id": d.id, "start": int64(i), "end": end, "tokens": tokens})
		}
	}
	return wave12Finish(ctx, al.Inputs{"anchors": rows})
}
func c109Equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i, v := range a {
		if v != b[i] {
			return false
		}
	}
	return true
}
func c109Citations(ctx context.Context, in al.Inputs) (any, error) {
	if e := c109Start(ctx, in, 2); e != nil {
		return nil, e
	}
	docs, e := c109Docs(ctx, in["documents"])
	if e != nil {
		return nil, e
	}
	raw, e := c109Arr(in["citations"], 0, 128)
	if e != nil {
		return nil, e
	}
	m := map[string][]string{}
	for _, d := range docs {
		m[d.id] = d.tokens
	}
	seen := map[string]bool{}
	out := []any{}
	for _, z := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := c109Text(r["id"])
		if e != nil {
			return nil, e
		}
		doc, e := c109Text(r["document"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Invalid)
		}
		seen[id] = true
		a, p := r["start"].(int64)
		b, q := r["end"].(int64)
		if !p || !q || a < 0 || b < a {
			return nil, al.Reject(al.Invalid)
		}
		tokens, e := c109Tokens(r["tokens"], 1, 32, false)
		if e != nil {
			return nil, e
		}
		d, ok := m[doc]
		matches := []any{}
		offset, state := "missing_document", "missing_document"
		if ok {
			for i := 0; i+len(tokens) <= len(d); i++ {
				if c109Equal(d[i:i+len(tokens)], tokens) {
					matches = append(matches, int64(i))
				}
			}
			offset = "mismatch"
			if a > int64(len(d)) || b > int64(len(d)) {
				offset = "out_of_range"
			} else if c109Equal(d[a:b], tokens) {
				offset = "exact"
			}
			if offset == "exact" {
				state = "verified"
			} else if len(matches) == 1 {
				state = "relocated_unique"
			} else if len(matches) > 1 {
				state = "ambiguous"
			} else {
				state = "not_found"
			}
		}
		out = append(out, al.Inputs{"id": id, "document": doc, "offset_status": offset, "state": state, "match_starts": matches})
	}
	return wave12Finish(ctx, al.Inputs{"citations": out})
}
func c109Evidence(ctx context.Context, in al.Inputs) (any, error) {
	if e := c109Start(ctx, in, 2); e != nil {
		return nil, e
	}
	raw, e := c109Arr(in["claims"], 1, 32)
	if e != nil {
		return nil, e
	}
	ev, e := c109Arr(in["evidence"], 0, 256)
	if e != nil {
		return nil, e
	}
	claims := map[string]map[string]bool{}
	for _, z := range raw {
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 2 {
			return nil, al.Reject(al.Invalid)
		}
		id, e := c109Text(r["id"])
		if e != nil {
			return nil, e
		}
		if _, ok = claims[id]; ok {
			return nil, al.Reject(al.Invalid)
		}
		req, e := c109Tokens(r["requirements"], 1, 16, true)
		if e != nil {
			return nil, e
		}
		claims[id] = c109Set(req)
	}
	type family struct {
		states, docs map[string]bool
		pairs        map[[2]string]bool
	}
	type key struct{ claim, requirement string }
	m := map[key]map[string]*family{}
	docFamily := map[string]string{}
	for _, z := range ev {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, ok := z.(al.Inputs)
		if !ok || len(r) != 5 {
			return nil, al.Reject(al.Invalid)
		}
		c, e := c109Text(r["claim"])
		if e != nil {
			return nil, e
		}
		q, e := c109Text(r["requirement"])
		if e != nil {
			return nil, e
		}
		doc, e := c109Text(r["document"])
		if e != nil {
			return nil, e
		}
		f, e := c109Text(r["family"])
		if e != nil {
			return nil, e
		}
		status, ok := r["status"].(string)
		if !ok || status != "support" && status != "contradict" && status != "unknown" || !claims[c][q] {
			return nil, al.Reject(al.Invalid)
		}
		if old, ok := docFamily[doc]; ok && old != f {
			return nil, al.Reject(al.Conflict)
		}
		docFamily[doc] = f
		k := key{c, q}
		if m[k] == nil {
			m[k] = map[string]*family{}
		}
		if m[k][f] == nil {
			m[k][f] = &family{map[string]bool{}, map[string]bool{}, map[[2]string]bool{}}
		}
		m[k][f].states[status] = true
		m[k][f].docs[doc] = true
		m[k][f].pairs[[2]string{doc, status}] = true
	}
	out := []any{}
	for _, c := range c109Keys(claims) {
		rows, missing := []any{}, []any{}
		contradiction := false
		for _, q := range c109Keys(claims[c]) {
			fam := m[key{c, q}]
			support, contradict, unknown, conflicts, details := []any{}, []any{}, []any{}, []any{}, []any{}
			for _, f := range c109Keys(fam) {
				v := fam[f]
				if v.states["support"] {
					support = append(support, f)
				}
				if v.states["contradict"] {
					contradict = append(contradict, f)
				}
				if v.states["unknown"] {
					unknown = append(unknown, f)
				}
				if v.states["support"] && v.states["contradict"] {
					conflicts = append(conflicts, f)
				}
				observations := []any{}
				for _, doc := range c109Keys(v.docs) {
					for _, status := range c109Keys(v.states) {
						if v.pairs[[2]string{doc, status}] {
							observations = append(observations, al.Inputs{"document": doc, "status": status})
						}
					}
				}
				details = append(details, al.Inputs{"family": f, "documents": c109Keys(v.docs), "states": c109Keys(v.states), "observations": observations})
			}
			if len(support) == 0 {
				missing = append(missing, q)
			}
			if len(contradict) > 0 {
				contradiction = true
			}
			rows = append(rows, al.Inputs{"requirement": q, "support_families": support, "contradict_families": contradict, "unknown_families": unknown, "conflicting_families": conflicts, "families": details})
		}
		out = append(out, al.Inputs{"claim": c, "all_requirements_have_declared_support": len(missing) == 0, "has_declared_contradiction": contradiction, "requirements_without_support": missing, "requirements": rows})
	}
	return wave12Finish(ctx, al.Inputs{"claims": out})
}
