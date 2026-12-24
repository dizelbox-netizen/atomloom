package std

import (
	"context"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	doc51Documents     = 128
	doc51PerDocument   = 512
	doc51Tokens        = 4096
	doc51TokenBytes    = 128
	doc51QueryTokens   = 64
	doc51PairDocuments = 64
	doc51PairTokens    = 2048
	doc51RankingLength = 128
	doc51RationalCap   = 1000000
)

func registerDocumentRetrievalWave51(r *al.Registry) error {
	corpus := al.Ports{"documents": al.Records}
	query := al.Ports{"index": al.Object, "query": al.Array}
	for _, a := range []al.Func{
		{Descriptor: al.Spec{Name: "records.build_positional_token_index", Version: "1.0.0", Inputs: corpus, Output: al.Object, Effect: al.Pure}, Apply: doc51BuildIndex},
		{Descriptor: al.Spec{Name: "records.query_exact_phrase_positions", Version: "1.0.0", Inputs: query, Output: al.Records, Effect: al.Pure}, Apply: doc51Phrase},
		{Descriptor: al.Spec{Name: "records.query_ordered_token_minimum_windows", Version: "1.0.0", Inputs: query, Output: al.Records, Effect: al.Pure}, Apply: doc51Ordered},
		{Descriptor: al.Spec{Name: "records.query_unordered_token_minimum_windows", Version: "1.0.0", Inputs: query, Output: al.Records, Effect: al.Pure}, Apply: doc51Unordered},
		{Descriptor: al.Spec{Name: "records.rank_bm25_explicit_idf_int", Version: "1.0.0", Inputs: al.Ports{"index": al.Object, "weights": al.Records, "k1_num": al.Int, "k1_den": al.Int, "b_num": al.Int, "b_den": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: doc51BM25},
		{Descriptor: al.Spec{Name: "records.fuse_partial_reciprocal_ranks_int", Version: "1.0.0", Inputs: al.Ports{"rankings": al.Records, "rank_constant": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: doc51RRF},
		{Descriptor: al.Spec{Name: "metrics.rank_biased_precision_int", Version: "1.0.0", Inputs: al.Ports{"relevance": al.Array, "p_num": al.Int, "p_den": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: doc51RBP},
		{Descriptor: al.Spec{Name: "metrics.expected_reciprocal_rank_int", Version: "1.0.0", Inputs: al.Ports{"grades": al.Array, "max_grade": al.Int}, Output: al.Object, Effect: al.Pure}, Apply: doc51ERR},
		{Descriptor: al.Spec{Name: "metrics.average_precision_unjudged_bounds_int", Version: "1.0.0", Inputs: al.Ports{"labels": al.Array}, Output: al.Object, Effect: al.Pure}, Apply: doc51APBounds},
		{Descriptor: al.Spec{Name: "records.compare_document_shingle_jaccard_int", Version: "1.0.0", Inputs: al.Ports{"documents": al.Records, "shingle_size": al.Int}, Output: al.Records, Effect: al.Pure}, Apply: doc51Shingles},
		{Descriptor: al.Spec{Name: "records.find_document_shared_contiguous_passage_int", Version: "1.0.0", Inputs: corpus, Output: al.Records, Effect: al.Pure}, Apply: doc51Passage},
	} {
		if e := r.Register(a); e != nil {
			return e
		}
	}
	return nil
}

func doc51Start(ctx context.Context, in al.Inputs, ports int) error {
	if ctx.Err() != nil {
		return al.Reject(al.Canceled)
	}
	if len(in) != ports {
		return al.Reject(al.Invalid)
	}
	return wave12Cap(in)
}
func doc51Text(raw any) (string, error) {
	s, e := wave12Text(raw)
	if e != nil {
		return "", e
	}
	if len(s) > doc51TokenBytes {
		return "", al.Reject(al.Limit)
	}
	return s, nil
}
func doc51Array(raw any, cap int, nonempty bool) ([]any, error) {
	xs, ok := raw.([]any)
	if !ok || nonempty && len(xs) == 0 {
		return nil, al.Reject(al.Invalid)
	}
	if len(xs) > cap {
		return nil, al.Reject(al.Limit)
	}
	return xs, nil
}
func doc51Strings(raw any, cap int, nonempty bool) ([]string, error) {
	xs, e := doc51Array(raw, cap, nonempty)
	if e != nil {
		return nil, e
	}
	out := make([]string, len(xs))
	for i, v := range xs {
		s, e := doc51Text(v)
		if e != nil {
			return nil, e
		}
		out[i] = s
	}
	return out, nil
}
func doc51Row(raw any, fields int) (al.Inputs, error) {
	row, ok := raw.(al.Inputs)
	if !ok || len(row) != fields {
		return nil, al.Reject(al.Invalid)
	}
	return row, nil
}
func doc51Int(raw any, min, max int64) (int64, error) {
	v, ok := raw.(int64)
	if !ok || v < min {
		return 0, al.Reject(al.Invalid)
	}
	if v > max {
		return 0, al.Reject(al.Limit)
	}
	return v, nil
}

type doc51Doc struct {
	id     string
	tokens []string
}

func doc51SortDocs(ds []doc51Doc) {
	slices.SortFunc(ds, func(a, b doc51Doc) int { return strings.Compare(a.id, b.id) })
}
func doc51Corpus(ctx context.Context, raw any, pairwise bool) ([]doc51Doc, error) {
	docCap, tokenCap := doc51Documents, doc51Tokens
	if pairwise {
		docCap, tokenCap = doc51PairDocuments, doc51PairTokens
	}
	rows, e := doc51Array(raw, docCap, false)
	if e != nil {
		return nil, e
	}
	ds := make([]doc51Doc, 0, len(rows))
	seen := map[string]bool{}
	total := 0
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, e := doc51Row(r, 2)
		if e != nil {
			return nil, e
		}
		id, e := doc51Text(row["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		tokens, e := doc51Strings(row["tokens"], doc51PerDocument, false)
		if e != nil {
			return nil, e
		}
		total += len(tokens)
		if total > tokenCap {
			return nil, al.Reject(al.Limit)
		}
		ds = append(ds, doc51Doc{id, tokens})
	}
	doc51SortDocs(ds)
	return ds, nil
}
func doc51BuildIndex(ctx context.Context, in al.Inputs) (any, error) {
	if e := doc51Start(ctx, in, 1); e != nil {
		return nil, e
	}
	ds, e := doc51Corpus(ctx, in["documents"], false)
	if e != nil {
		return nil, e
	}
	docs := make([]any, 0, len(ds))
	positions := map[string]map[string][]any{}
	for _, d := range ds {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		docs = append(docs, al.Inputs{"id": d.id, "length": int64(len(d.tokens))})
		for i, t := range d.tokens {
			if positions[t] == nil {
				positions[t] = map[string][]any{}
			}
			positions[t][d.id] = append(positions[t][d.id], int64(i))
		}
	}
	terms := make([]string, 0, len(positions))
	for t := range positions {
		terms = append(terms, t)
	}
	slices.Sort(terms)
	postings := make([]any, 0, len(terms))
	for _, t := range terms {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		rows := []any{}
		for _, d := range ds {
			if pos, ok := positions[t][d.id]; ok {
				rows = append(rows, al.Inputs{"id": d.id, "positions": pos})
			}
		}
		postings = append(postings, al.Inputs{"token": t, "postings": rows})
	}
	return wave12Finish(ctx, al.Inputs{"documents": docs, "postings": postings})
}

// Validate a complete positional partition, not just a bag of posting rows.
// Every declared position in every document must have exactly one token.
func doc51ReadIndex(ctx context.Context, raw any) ([]doc51Doc, error) {
	m, e := doc51Row(raw, 2)
	if e != nil {
		return nil, e
	}
	rows, e := doc51Array(m["documents"], doc51Documents, false)
	if e != nil {
		return nil, e
	}
	ds := make([]doc51Doc, 0, len(rows))
	by := map[string]int{}
	total := 0
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, e := doc51Row(r, 2)
		if e != nil {
			return nil, e
		}
		id, e := doc51Text(row["id"])
		if e != nil {
			return nil, e
		}
		if _, ok := by[id]; ok {
			return nil, al.Reject(al.Conflict)
		}
		length, e := doc51Int(row["length"], 0, doc51PerDocument)
		if e != nil {
			return nil, e
		}
		total += int(length)
		if total > doc51Tokens {
			return nil, al.Reject(al.Limit)
		}
		by[id] = len(ds)
		ds = append(ds, doc51Doc{id, make([]string, int(length))})
	}
	terms, e := doc51Array(m["postings"], doc51Tokens, false)
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	filled := 0
	for _, v := range terms {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		row, e := doc51Row(v, 2)
		if e != nil {
			return nil, e
		}
		t, e := doc51Text(row["token"])
		if e != nil {
			return nil, e
		}
		if seen[t] {
			return nil, al.Reject(al.Conflict)
		}
		seen[t] = true
		ps, e := doc51Array(row["postings"], doc51Documents, true)
		if e != nil {
			return nil, e
		}
		termDocs := map[string]bool{}
		for _, v := range ps {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			p, e := doc51Row(v, 2)
			if e != nil {
				return nil, e
			}
			id, e := doc51Text(p["id"])
			if e != nil {
				return nil, e
			}
			i, ok := by[id]
			if !ok {
				return nil, al.Reject(al.Invalid)
			}
			if termDocs[id] {
				return nil, al.Reject(al.Conflict)
			}
			termDocs[id] = true
			pos, e := doc51Array(p["positions"], doc51PerDocument, true)
			if e != nil {
				return nil, e
			}
			for _, v := range pos {
				n, ok := v.(int64)
				if !ok || n < 0 || n >= int64(len(ds[i].tokens)) {
					return nil, al.Reject(al.Invalid)
				}
				if ds[i].tokens[n] != "" {
					return nil, al.Reject(al.Conflict)
				}
				ds[i].tokens[n] = t
				filled++
			}
		}
	}
	if filled != total {
		return nil, al.Reject(al.Invalid)
	}
	doc51SortDocs(ds)
	return ds, nil
}
func doc51Query(ctx context.Context, in al.Inputs) ([]doc51Doc, []string, error) {
	if e := doc51Start(ctx, in, 2); e != nil {
		return nil, nil, e
	}
	ds, e := doc51ReadIndex(ctx, in["index"])
	if e != nil {
		return nil, nil, e
	}
	query, e := doc51Strings(in["query"], doc51QueryTokens, true)
	if e != nil {
		return nil, nil, e
	}
	return ds, query, nil
}
func doc51Phrase(ctx context.Context, in al.Inputs) (any, error) {
	ds, q, e := doc51Query(ctx, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, d := range ds {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		starts := []any{}
		for i := 0; i+len(q) <= len(d.tokens); i++ {
			if slices.Equal(q, d.tokens[i:i+len(q)]) {
				starts = append(starts, int64(i))
			}
		}
		if len(starts) > 0 {
			out = append(out, al.Inputs{"id": d.id, "starts": starts})
		}
	}
	return wave12Finish(ctx, out)
}

type doc51Window struct {
	best int
	rows []any
}

func (w *doc51Window) add(start, end int) {
	n := end - start
	if w.best == 0 || n < w.best {
		w.best = n
		w.rows = w.rows[:0]
	}
	if n == w.best {
		w.rows = append(w.rows, al.Inputs{"start": int64(start), "end": int64(end)})
	}
}
func (w doc51Window) result(id string) al.Inputs {
	return al.Inputs{"id": id, "span": int64(w.best), "windows": w.rows}
}
func doc51Ordered(ctx context.Context, in al.Inputs) (any, error) {
	ds, q, e := doc51Query(ctx, in)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, d := range ds {
		w := doc51Window{rows: []any{}}
		// Every ordered occurrence has a first matching index. Greedy earliest
		// subsequent indices minimize the end for that fixed first index.
		for start, token := range d.tokens {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if token != q[0] {
				continue
			}
			j := 1
			end := start + 1
			for j < len(q) && end < len(d.tokens) {
				if d.tokens[end] == q[j] {
					j++
				}
				end++
			}
			if j == len(q) {
				w.add(start, end)
			}
		}
		if w.best > 0 {
			out = append(out, w.result(d.id))
		}
	}
	return wave12Finish(ctx, out)
}
func doc51Unordered(ctx context.Context, in al.Inputs) (any, error) {
	ds, q, e := doc51Query(ctx, in)
	if e != nil {
		return nil, e
	}
	need := map[string]int{}
	for _, t := range q {
		need[t]++
	}
	out := []any{}
	for _, d := range ds {
		w := doc51Window{rows: []any{}}
		have := map[string]int{}
		missing := len(q)
		left := 0
		for right, t := range d.tokens {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			if required := need[t]; required > 0 {
				have[t]++
				if have[t] <= required {
					missing--
				}
			}
			for missing == 0 {
				w.add(left, right+1)
				x := d.tokens[left]
				left++
				if required := need[x]; required > 0 {
					have[x]--
					if have[x] < required {
						missing++
					}
				}
			}
		}
		if w.best > 0 {
			out = append(out, w.result(d.id))
		}
	}
	return wave12Finish(ctx, out)
}

func doc51Rat(n, d int64) *big.Rat    { return new(big.Rat).SetFrac64(n, d) }
func doc51Add(a, b *big.Rat) *big.Rat { return new(big.Rat).Add(a, b) }
func doc51Sub(a, b *big.Rat) *big.Rat { return new(big.Rat).Sub(a, b) }
func doc51Mul(a, b *big.Rat) *big.Rat { return new(big.Rat).Mul(a, b) }
func doc51Div(a, b *big.Rat) *big.Rat { return new(big.Rat).Quo(a, b) }
func doc51Ratio(n, d any, min int64, max int64) (*big.Rat, error) {
	num, e := doc51Int(n, min, max)
	if e != nil {
		return nil, e
	}
	den, e := doc51Int(d, 1, max)
	if e != nil {
		return nil, e
	}
	return doc51Rat(num, den), nil
}

type doc51BMScore struct {
	row   al.Inputs
	id    string
	score *big.Rat
}

func doc51BM25(ctx context.Context, in al.Inputs) (any, error) {
	if e := doc51Start(ctx, in, 6); e != nil {
		return nil, e
	}
	ds, e := doc51ReadIndex(ctx, in["index"])
	if e != nil {
		return nil, e
	}
	k, e := doc51Ratio(in["k1_num"], in["k1_den"], 1, doc51RationalCap)
	if e != nil {
		return nil, e
	}
	b, e := doc51Ratio(in["b_num"], in["b_den"], 0, doc51RationalCap)
	if e != nil {
		return nil, e
	}
	one := doc51Rat(1, 1)
	if k.Cmp(doc51Rat(100, 1)) > 0 || b.Cmp(one) > 0 {
		return nil, al.Reject(al.Invalid)
	}
	weights, e := doc51Array(in["weights"], 32, true)
	if e != nil {
		return nil, e
	}
	idf := map[string]*big.Rat{}
	terms := []string{}
	for _, v := range weights {
		r, e := doc51Row(v, 3)
		if e != nil {
			return nil, e
		}
		t, e := doc51Text(r["token"])
		if e != nil {
			return nil, e
		}
		if _, exists := idf[t]; exists {
			return nil, al.Reject(al.Conflict)
		}
		q, e := doc51Ratio(r["numerator"], r["denominator"], 0, doc51RationalCap)
		if e != nil {
			return nil, e
		}
		idf[t] = q
		terms = append(terms, t)
	}
	slices.Sort(terms)
	total := 0
	for _, d := range ds {
		total += len(d.tokens)
	}
	if total == 0 {
		return nil, al.Reject(al.Invalid)
	}
	avg := doc51Rat(int64(total), int64(len(ds)))
	ranked := make([]doc51BMScore, 0, len(ds))
	for _, d := range ds {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		tf := map[string]int64{}
		for _, t := range d.tokens {
			tf[t]++
		}
		norm := doc51Add(doc51Sub(one, b), doc51Mul(b, doc51Div(doc51Rat(int64(len(d.tokens)), 1), avg)))
		sum := doc51Rat(0, 1)
		cs := []any{}
		for _, t := range terms {
			f := tf[t]
			if f == 0 {
				continue
			}
			freq := doc51Rat(f, 1)
			sat := doc51Div(doc51Mul(freq, doc51Add(k, one)), doc51Add(freq, doc51Mul(k, norm)))
			c := doc51Mul(idf[t], sat)
			sum.Add(sum, c)
			cs = append(cs, al.Inputs{"token": t, "frequency": f, "contribution": wave11Ratio(c)})
		}
		ranked = append(ranked, doc51BMScore{al.Inputs{"id": d.id, "length": int64(len(d.tokens)), "score": wave11Ratio(sum), "contributions": cs}, d.id, sum})
	}
	sort.Slice(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		c := a.score.Cmp(b.score)
		if c != 0 {
			return c > 0
		}
		return a.id < b.id
	})
	out := make([]any, 0, len(ranked))
	for _, r := range ranked {
		out = append(out, r.row)
	}
	return wave12Finish(ctx, out)
}

type doc51RRFRow struct {
	id        string
	score     *big.Rat
	positions []any
}

func doc51RRF(ctx context.Context, in al.Inputs) (any, error) {
	if e := doc51Start(ctx, in, 2); e != nil {
		return nil, e
	}
	k, e := doc51Int(in["rank_constant"], 0, doc51RationalCap)
	if e != nil {
		return nil, e
	}
	raw, e := doc51Array(in["rankings"], 64, false)
	if e != nil {
		return nil, e
	}
	type ranking struct {
		id   string
		docs []string
	}
	rs := make([]ranking, 0, len(raw))
	seen := map[string]bool{}
	total := 0
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		r, e := doc51Row(v, 2)
		if e != nil {
			return nil, e
		}
		id, e := doc51Text(r["id"])
		if e != nil {
			return nil, e
		}
		if seen[id] {
			return nil, al.Reject(al.Conflict)
		}
		seen[id] = true
		docs, e := doc51Strings(r["documents"], doc51RankingLength, false)
		if e != nil {
			return nil, e
		}
		sub := map[string]bool{}
		for _, d := range docs {
			if sub[d] {
				return nil, al.Reject(al.Conflict)
			}
			sub[d] = true
		}
		total += len(docs)
		if total > doc51Tokens {
			return nil, al.Reject(al.Limit)
		}
		rs = append(rs, ranking{id, docs})
	}
	slices.SortFunc(rs, func(a, b ranking) int { return strings.Compare(a.id, b.id) })
	by := map[string]*doc51RRFRow{}
	for _, r := range rs {
		for i, id := range r.docs {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			row := by[id]
			if row == nil {
				if len(by) >= 512 {
					return nil, al.Reject(al.Limit)
				}
				row = &doc51RRFRow{id, doc51Rat(0, 1), []any{}}
				by[id] = row
			}
			rank := int64(i + 1)
			row.score.Add(row.score, doc51Rat(1, k+rank))
			row.positions = append(row.positions, al.Inputs{"source": r.id, "rank": rank})
		}
	}
	order := make([]*doc51RRFRow, 0, len(by))
	for _, v := range by {
		order = append(order, v)
	}
	sort.Slice(order, func(i, j int) bool {
		c := order[i].score.Cmp(order[j].score)
		if c != 0 {
			return c > 0
		}
		return order[i].id < order[j].id
	})
	out := make([]any, 0, len(order))
	for _, r := range order {
		out = append(out, al.Inputs{"id": r.id, "score": wave11Ratio(r.score), "source_count": int64(len(r.positions)), "positions": r.positions})
	}
	return wave12Finish(ctx, out)
}
func doc51RBP(ctx context.Context, in al.Inputs) (any, error) {
	if e := doc51Start(ctx, in, 3); e != nil {
		return nil, e
	}
	raw, e := doc51Array(in["relevance"], doc51RankingLength, false)
	if e != nil {
		return nil, e
	}
	p, e := doc51Ratio(in["p_num"], in["p_den"], 0, doc51RationalCap)
	if e != nil {
		return nil, e
	}
	one := doc51Rat(1, 1)
	if p.Cmp(one) >= 0 {
		return nil, al.Reject(al.Invalid)
	}
	pow, sum := doc51Rat(1, 1), doc51Rat(0, 1)
	for _, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		b, ok := v.(bool)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		if b {
			sum.Add(sum, pow)
		}
		pow.Mul(pow, p)
	}
	return wave12Finish(ctx, al.Inputs{"observed": wave11Ratio(doc51Mul(doc51Sub(one, p), sum)), "unobserved_tail_mass": wave11Ratio(pow)})
}
func doc51ERR(ctx context.Context, in al.Inputs) (any, error) {
	if e := doc51Start(ctx, in, 2); e != nil {
		return nil, e
	}
	raw, e := doc51Array(in["grades"], doc51RankingLength, false)
	if e != nil {
		return nil, e
	}
	maxGrade, e := doc51Int(in["max_grade"], 1, 16)
	if e != nil {
		return nil, e
	}
	one := doc51Rat(1, 1)
	survive, score := doc51Rat(1, 1), doc51Rat(0, 1)
	for i, v := range raw {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		grade, ok := v.(int64)
		if !ok || grade < 0 || grade > maxGrade {
			return nil, al.Reject(al.Invalid)
		}
		satisfy := doc51Rat((int64(1)<<grade)-1, int64(1)<<maxGrade)
		score.Add(score, doc51Div(doc51Mul(survive, satisfy), doc51Rat(int64(i+1), 1)))
		survive.Mul(survive, doc51Sub(one, satisfy))
	}
	return wave12Finish(ctx, al.Inputs{"err": wave11Ratio(score), "continuation_probability": wave11Ratio(survive)})
}
func doc51AveragePrecision(labels []string, positive map[int]bool, total int) *big.Rat {
	n := int64(0)
	s := doc51Rat(0, 1)
	for i, label := range labels {
		if label == "relevant" || positive[i] {
			n++
			s.Add(s, doc51Rat(n, int64(i+1)))
		}
	}
	return s.Quo(s, doc51Rat(int64(total), 1))
}
func doc51APBounds(ctx context.Context, in al.Inputs) (any, error) {
	if e := doc51Start(ctx, in, 1); e != nil {
		return nil, e
	}
	raw, e := doc51Array(in["labels"], doc51RankingLength, false)
	if e != nil {
		return nil, e
	}
	labels := make([]string, len(raw))
	known := 0
	unknown := []int{}
	for i, v := range raw {
		label, ok := v.(string)
		if !ok {
			return nil, al.Reject(al.Invalid)
		}
		switch label {
		case "relevant":
			known++
		case "unjudged":
			unknown = append(unknown, i)
		case "nonrelevant":
		default:
			return nil, al.Reject(al.Invalid)
		}
		labels[i] = label
	}
	var minAP, maxAP *big.Rat
	var minPos, maxPos []int
	// For any fixed number k of unjudged positives, moving a positive earlier
	// in the rank cannot decrease AP (it also improves or preserves precision
	// at every intervening known positive). Enumerate k; earliest/latest
	// placements therefore attain the sharp bounds among all assignments.
	for k := 0; k <= len(unknown); k++ {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		total := known + k
		if total == 0 {
			continue
		}
		first, last := map[int]bool{}, map[int]bool{}
		for _, i := range unknown[:k] {
			first[i] = true
		}
		for _, i := range unknown[len(unknown)-k:] {
			last[i] = true
		}
		lo := doc51AveragePrecision(labels, last, total)
		hi := doc51AveragePrecision(labels, first, total)
		if minAP == nil || lo.Cmp(minAP) < 0 {
			minAP = lo
			minPos = append([]int{}, unknown[len(unknown)-k:]...)
		}
		if maxAP == nil || hi.Cmp(maxAP) > 0 {
			maxAP = hi
			maxPos = append([]int{}, unknown[:k]...)
		}
	}
	bound := func(r *big.Rat, pos []int) any {
		if r == nil {
			return nil
		}
		ps := make([]any, 0, len(pos))
		for _, i := range pos {
			ps = append(ps, int64(i))
		}
		return al.Inputs{"score": wave11Ratio(r), "unjudged_positive_positions": ps}
	}
	return wave12Finish(ctx, al.Inputs{"minimum": bound(minAP, minPos), "maximum": bound(maxAP, maxPos), "possible_no_relevant": known == 0})
}

func doc51ShingleSet(tokens []string, k int) map[string]bool {
	s := map[string]bool{}
	for i := 0; i+k <= len(tokens); i++ {
		var b strings.Builder
		for _, t := range tokens[i : i+k] {
			b.WriteString(strconv.Itoa(len(t)))
			b.WriteByte(':')
			b.WriteString(t)
		}
		s[b.String()] = true
	}
	return s
}
func doc51Shingles(ctx context.Context, in al.Inputs) (any, error) {
	if e := doc51Start(ctx, in, 2); e != nil {
		return nil, e
	}
	ds, e := doc51Corpus(ctx, in["documents"], true)
	if e != nil {
		return nil, e
	}
	k, e := doc51Int(in["shingle_size"], 1, 32)
	if e != nil {
		return nil, e
	}
	sets := make([]map[string]bool, len(ds))
	for i, d := range ds {
		if ctx.Err() != nil {
			return nil, al.Reject(al.Canceled)
		}
		sets[i] = doc51ShingleSet(d.tokens, int(k))
	}
	out := []any{}
	for i := range ds {
		for j := i + 1; j < len(ds); j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			inter := 0
			for t := range sets[i] {
				if sets[j][t] {
					inter++
				}
			}
			union := len(sets[i]) + len(sets[j]) - inter
			var q any
			if union > 0 {
				q = wave11Ratio(doc51Rat(int64(inter), int64(union)))
			}
			out = append(out, al.Inputs{"left": ds[i].id, "right": ds[j].id, "intersection": int64(inter), "union": int64(union), "jaccard": q})
		}
	}
	return wave12Finish(ctx, out)
}
func doc51Passage(ctx context.Context, in al.Inputs) (any, error) {
	if e := doc51Start(ctx, in, 1); e != nil {
		return nil, e
	}
	ds, e := doc51Corpus(ctx, in["documents"], true)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for i, a := range ds {
		for j := i + 1; j < len(ds); j++ {
			if ctx.Err() != nil {
				return nil, al.Reject(al.Canceled)
			}
			b := ds[j]
			prev := make([]int, len(b.tokens)+1)
			best, ia, ib := 0, 0, 0
			for x, u := range a.tokens {
				if ctx.Err() != nil {
					return nil, al.Reject(al.Canceled)
				}
				// Reverse scan preserves the previous row's y-1 entry, avoiding
				// aliasing updates within this row of the suffix-length DP.
				for y := len(b.tokens) - 1; y >= 0; y-- {
					if u != b.tokens[y] {
						prev[y+1] = 0
						continue
					}
					l := prev[y] + 1
					prev[y+1] = l
					startA, startB := x-l+1, y-l+1
					if l > best || l == best && (startA < ia || startA == ia && startB < ib) {
						best, ia, ib = l, startA, startB
					}
				}
			}
			var sa, sb any
			if best > 0 {
				sa, sb = int64(ia), int64(ib)
			}
			out = append(out, al.Inputs{"left": a.id, "right": b.id, "length": int64(best), "left_start": sa, "right_start": sb})
		}
	}
	return wave12Finish(ctx, out)
}
