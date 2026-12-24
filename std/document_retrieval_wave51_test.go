package std

import (
	"context"
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func doc51TestTokens(xs ...string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}
func doc51TestPos(xs ...int) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = int64(x)
	}
	return out
}
func doc51TestDoc(id string, xs ...string) al.Inputs {
	return al.Inputs{"id": id, "tokens": doc51TestTokens(xs...)}
}
func doc51TestIndex() al.Inputs {
	p := func(id string, xs ...int) al.Inputs { return al.Inputs{"id": id, "positions": doc51TestPos(xs...)} }
	t := func(token string, rows ...any) al.Inputs { return al.Inputs{"token": token, "postings": rows} }
	return al.Inputs{
		"documents": []any{al.Inputs{"id": "A", "length": int64(4)}, al.Inputs{"id": "B", "length": int64(3)}, al.Inputs{"id": "empty", "length": int64(0)}},
		"postings":  []any{t("oak", p("A", 1), p("B", 0, 2)), t("pine", p("A", 3)), t("red", p("A", 0, 2), p("B", 1))},
	}
}
func TestDocumentRetrievalWave51Exact(t *testing.T) {
	i := func(n int) int64 { return int64(n) }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	idx := doc51TestIndex()
	docs := []any{doc51TestDoc("empty"), doc51TestDoc("B", "oak", "red", "oak"), doc51TestDoc("A", "red", "oak", "red", "pine")}
	q := func(ts ...string) al.Inputs { return al.Inputs{"index": idx, "query": doc51TestTokens(ts...)} }
	window := func(id string, span, start, end int) al.Inputs {
		return al.Inputs{"id": id, "span": i(span), "windows": []any{al.Inputs{"start": i(start), "end": i(end)}}}
	}
	weight := func(token string, n, d int) al.Inputs {
		return al.Inputs{"token": token, "numerator": i(n), "denominator": i(d)}
	}
	contribution := func(token string, frequency int, n, d string) al.Inputs {
		return al.Inputs{"token": token, "frequency": i(frequency), "contribution": rat(n, d)}
	}
	row := func(id string, l int, n, d string, cs ...any) al.Inputs {
		if cs == nil {
			cs = []any{}
		}
		return al.Inputs{"id": id, "length": i(l), "score": rat(n, d), "contributions": cs}
	}
	rank := func(source string, n int) al.Inputs { return al.Inputs{"source": source, "rank": i(n)} }
	ranking := func(id string, xs ...string) al.Inputs {
		return al.Inputs{"id": id, "documents": doc51TestTokens(xs...)}
	}
	rr := func(id, n, d string, p ...any) al.Inputs {
		return al.Inputs{"id": id, "score": rat(n, d), "source_count": i(len(p)), "positions": p}
	}
	ap := func(n, d string, ps ...int) al.Inputs {
		return al.Inputs{"score": rat(n, d), "unjudged_positive_positions": doc51TestPos(ps...)}
	}
	sh := func(a, b string, x, y int, j any) al.Inputs {
		return al.Inputs{"left": a, "right": b, "intersection": i(x), "union": i(y), "jaccard": j}
	}
	passage := func(a, b string, l int, sa, sb any) al.Inputs {
		return al.Inputs{"left": a, "right": b, "length": i(l), "left_start": sa, "right_start": sb}
	}
	for _, tt := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.build_positional_token_index", al.Inputs{"documents": docs}, idx},
		{"records.query_exact_phrase_positions", q("red", "oak"), []any{al.Inputs{"id": "A", "starts": doc51TestPos(0)}, al.Inputs{"id": "B", "starts": doc51TestPos(1)}}},
		{"records.query_exact_phrase_positions", q("red"), []any{al.Inputs{"id": "A", "starts": doc51TestPos(0, 2)}, al.Inputs{"id": "B", "starts": doc51TestPos(1)}}},
		{"records.query_ordered_token_minimum_windows", q("oak", "pine"), []any{window("A", 3, 1, 4)}},
		{"records.query_ordered_token_minimum_windows", q("oak", "red", "oak"), []any{window("B", 3, 0, 3)}},
		{"records.query_unordered_token_minimum_windows", q("red", "red", "oak"), []any{window("A", 3, 0, 3)}},
		{"records.query_unordered_token_minimum_windows", q("red", "oak"), []any{
			al.Inputs{"id": "A", "span": i(2), "windows": []any{al.Inputs{"start": i(0), "end": i(2)}, al.Inputs{"start": i(1), "end": i(3)}}},
			al.Inputs{"id": "B", "span": i(2), "windows": []any{al.Inputs{"start": i(0), "end": i(2)}, al.Inputs{"start": i(1), "end": i(3)}}},
		}},
		{"records.rank_bm25_explicit_idf_int", al.Inputs{"index": idx, "weights": []any{weight("red", 2, 1), weight("oak", 1, 1)}, "k1_num": i(1), "k1_den": i(1), "b_num": i(0), "b_den": i(1)}, []any{
			row("A", 4, "11", "3", contribution("oak", 1, "1", "1"), contribution("red", 2, "8", "3")),
			row("B", 3, "10", "3", contribution("oak", 2, "4", "3"), contribution("red", 1, "2", "1")), row("empty", 0, "0", "1")}},
		{"records.fuse_partial_reciprocal_ranks_int", al.Inputs{"rankings": []any{ranking("s2", "B", "C"), ranking("s1", "A", "B")}, "rank_constant": i(1)}, []any{
			rr("B", "5", "6", rank("s1", 2), rank("s2", 1)), rr("A", "1", "2", rank("s1", 1)), rr("C", "1", "3", rank("s2", 2))}},
		{"metrics.rank_biased_precision_int", al.Inputs{"relevance": []any{true, false, true}, "p_num": i(1), "p_den": i(2)}, al.Inputs{"observed": rat("5", "8"), "unobserved_tail_mass": rat("1", "8")}},
		{"metrics.rank_biased_precision_int", al.Inputs{"relevance": []any{}, "p_num": i(0), "p_den": i(1)}, al.Inputs{"observed": rat("0", "1"), "unobserved_tail_mass": rat("1", "1")}},
		{"metrics.expected_reciprocal_rank_int", al.Inputs{"grades": doc51TestPos(2, 1, 0), "max_grade": i(2)}, al.Inputs{"err": rat("25", "32"), "continuation_probability": rat("3", "16")}},
		{"metrics.average_precision_unjudged_bounds_int", al.Inputs{"labels": doc51TestTokens("unjudged", "nonrelevant", "relevant", "unjudged")}, al.Inputs{"minimum": ap("1", "3"), "maximum": ap("5", "6", 0), "possible_no_relevant": false}},
		{"metrics.average_precision_unjudged_bounds_int", al.Inputs{"labels": doc51TestTokens("nonrelevant")}, al.Inputs{"minimum": nil, "maximum": nil, "possible_no_relevant": true}},
		{"records.compare_document_shingle_jaccard_int", al.Inputs{"documents": docs, "shingle_size": i(2)}, []any{sh("A", "B", 2, 3, rat("2", "3")), sh("A", "empty", 0, 3, rat("0", "1")), sh("B", "empty", 0, 2, rat("0", "1"))}},
		{"records.find_document_shared_contiguous_passage_int", al.Inputs{"documents": docs}, []any{passage("A", "B", 2, i(0), i(1)), passage("A", "empty", 0, nil, nil), passage("B", "empty", 0, nil, nil)}},
		{"records.compare_document_shingle_jaccard_int", al.Inputs{"documents": []any{doc51TestDoc("a"), doc51TestDoc("b")}, "shingle_size": i(1)}, []any{sh("a", "b", 0, 0, nil)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := al.Compiler{Atoms: Registry().Snapshot()}
			got, e := c.Invoke(t.Context(), tt.name+"@1.0.0", tt.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, error %v; want %#v", got, e, tt.want)
			}
		})
	}
}
func TestDocumentRetrievalWave51Refusals(t *testing.T) {
	i := func(n int) int64 { return int64(n) }
	idx := doc51TestIndex()
	badCoverage := doc51TestIndex()
	badCoverage["postings"] = badCoverage["postings"].([]any)[:2]
	dupPos := doc51TestIndex()
	dupPos["postings"].([]any)[0].(al.Inputs)["postings"].([]any)[0].(al.Inputs)["positions"] = doc51TestPos(0, 1)
	unknown := doc51TestIndex()
	unknown["postings"].([]any)[0].(al.Inputs)["postings"].([]any)[0].(al.Inputs)["id"] = "ghost"
	badRange := doc51TestIndex()
	badRange["postings"].([]any)[0].(al.Inputs)["postings"].([]any)[0].(al.Inputs)["positions"] = doc51TestPos(4)
	extra := doc51TestIndex()
	extra["unexpected"] = true
	duplicateTerm := doc51TestIndex()
	terms := duplicateTerm["postings"].([]any)
	duplicateTerm["postings"] = append(terms, terms[0])
	duplicatePosting := doc51TestIndex()
	term := duplicatePosting["postings"].([]any)[0].(al.Inputs)
	ps := term["postings"].([]any)
	term["postings"] = append(ps, ps[0])
	tooManyUnique := []any{}
	for j := 0; j < 5; j++ {
		ds := make([]any, 128)
		for k := range ds {
			ds[k] = fmt.Sprintf("%d/%d", j, k)
		}
		tooManyUnique = append(tooManyUnique, al.Inputs{"id": fmt.Sprintf("s%d", j), "documents": ds})
	}
	escaped := strings.Repeat("\x01", 128)
	tokens := make([]any, 512)
	for k := range tokens {
		tokens[k] = escaped
	}
	document := func(id string) al.Inputs { return al.Inputs{"id": id, "tokens": tokens} }
	if got, e := doc51BuildIndex(t.Context(), al.Inputs{"documents": []any{document("a"), document("b")}}); e != nil || got == nil {
		t.Fatalf("under encoded byte cap: %v", e)
	}

	bm := al.Inputs{"index": idx, "weights": []any{al.Inputs{"token": "red", "numerator": i(1), "denominator": i(1)}}, "k1_num": i(1), "k1_den": i(1), "b_num": i(2), "b_den": i(1)}
	noCorpus := al.Inputs{"documents": []any{al.Inputs{"id": "a", "length": i(0)}}, "postings": []any{}}
	bmEmpty := al.Inputs{"index": noCorpus, "weights": bm["weights"], "k1_num": i(1), "k1_den": i(1), "b_num": i(0), "b_den": i(1)}
	for _, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{doc51BuildIndex, al.Inputs{"documents": []any{doc51TestDoc("D"), doc51TestDoc("D")}}, al.Conflict},
		{doc51BuildIndex, al.Inputs{"documents": []any{doc51TestDoc("D", strings.Repeat("x", 129))}}, al.Limit},
		{doc51BuildIndex, al.Inputs{"documents": []any{doc51TestDoc("D", "")}}, al.Invalid},
		{doc51BuildIndex, al.Inputs{"documents": []any{doc51TestDoc("D", "\uFFFD")}}, al.Invalid},
		{doc51BuildIndex, al.Inputs{"documents": make([]any, 129)}, al.Limit},
		{doc51Phrase, al.Inputs{"index": idx, "query": []any{}}, al.Invalid},
		{doc51Phrase, al.Inputs{"index": badCoverage, "query": []any{"red"}}, al.Invalid},
		{doc51Ordered, al.Inputs{"index": dupPos, "query": []any{"red"}}, al.Conflict},
		{doc51Unordered, al.Inputs{"index": unknown, "query": []any{"red"}}, al.Invalid},
		{doc51Ordered, al.Inputs{"index": badRange, "query": []any{"red"}}, al.Invalid},
		{doc51Phrase, al.Inputs{"index": extra, "query": []any{"red"}}, al.Invalid},
		{doc51Phrase, al.Inputs{"index": duplicateTerm, "query": []any{"red"}}, al.Conflict},
		{doc51Unordered, al.Inputs{"index": duplicatePosting, "query": []any{"red"}}, al.Conflict},
		{doc51RRF, al.Inputs{"rankings": tooManyUnique, "rank_constant": i(1)}, al.Limit},
		{doc51BuildIndex, al.Inputs{"documents": []any{document("a"), document("b"), document("c")}}, al.Limit},

		{doc51BM25, bm, al.Invalid}, {doc51BM25, bmEmpty, al.Invalid},
		{doc51RRF, al.Inputs{"rankings": []any{al.Inputs{"id": "s", "documents": []any{"x", "x"}}}, "rank_constant": i(1)}, al.Conflict},
		{doc51RRF, al.Inputs{"rankings": []any{}, "rank_constant": i(-1)}, al.Invalid},
		{doc51RBP, al.Inputs{"relevance": []any{true}, "p_num": i(1), "p_den": i(1)}, al.Invalid},
		{doc51RBP, al.Inputs{"relevance": []any{i(1)}, "p_num": i(1), "p_den": i(2)}, al.Invalid},
		{doc51ERR, al.Inputs{"grades": doc51TestPos(3), "max_grade": i(2)}, al.Invalid},
		{doc51APBounds, al.Inputs{"labels": doc51TestTokens("missing")}, al.Invalid},
		{doc51Passage, al.Inputs{"documents": make([]any, 65)}, al.Limit},
		{doc51Shingles, al.Inputs{"documents": []any{}, "shingle_size": i(0)}, al.Invalid},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("expected %v got %#v %v", tt.code, got, e)
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, fn := range []func(context.Context, al.Inputs) (any, error){doc51BuildIndex, doc51Phrase, doc51Ordered, doc51Unordered, doc51BM25, doc51RRF, doc51RBP, doc51ERR, doc51APBounds, doc51Shingles, doc51Passage} {
		if got, e := fn(cancelled, al.Inputs{}); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel %#v %v", got, e)
		}
	}
}

// Exhaustive native-method oracle over every assignment for all 3^5 label
// strings, independent of the implementation's convex placement argument.
func TestDocumentRetrievalWave51APExhaustive(t *testing.T) {
	words := []string{"relevant", "nonrelevant", "unjudged"}
	for code := 0; code < 243; code++ {
		raw := make([]any, 5)
		unknown := []int{}
		known := []int{}
		x := code
		for i := range raw {
			s := words[x%3]
			x /= 3
			raw[i] = s
			if s == "unjudged" {
				unknown = append(unknown, i)
			}
			if s == "relevant" {
				known = append(known, i)
			}
		}
		var lo, hi *big.Rat
		var lp, hp []int
		for mask := 0; mask < 1<<len(unknown); mask++ {
			pos := append([]int{}, known...)
			chosen := []int{}
			for j, v := range unknown {
				if mask&(1<<j) != 0 {
					chosen = append(chosen, v)
					pos = append(pos, v)
				}
			}
			if len(pos) == 0 {
				continue
			}
			slices.Sort(pos)
			score := new(big.Rat)
			for k, v := range pos {
				score.Add(score, big.NewRat(int64(k+1), int64(v+1)))
			}
			score.Quo(score, big.NewRat(int64(len(pos)), 1))
			if lo == nil || score.Cmp(lo) < 0 || score.Cmp(lo) == 0 && (len(chosen) < len(lp) || len(chosen) == len(lp) && slices.Compare(chosen, lp) > 0) {
				lo = score
				lp = chosen
			}
			if hi == nil || score.Cmp(hi) > 0 || score.Cmp(hi) == 0 && (len(chosen) < len(hp) || len(chosen) == len(hp) && slices.Compare(chosen, hp) < 0) {
				hi = score
				hp = chosen
			}
		}
		result := func(r *big.Rat, pos []int) any {
			if r == nil {
				return nil
			}
			ps := make([]any, len(pos))
			for i, v := range pos {
				ps[i] = int64(v)
			}
			return al.Inputs{"score": al.Inputs{"numerator": r.Num().String(), "denominator": r.Denom().String()}, "unjudged_positive_positions": ps}
		}
		expected := al.Inputs{"minimum": result(lo, lp), "maximum": result(hi, hp), "possible_no_relevant": len(known) == 0}
		got, e := doc51APBounds(t.Context(), al.Inputs{"labels": raw})
		if e != nil || !reflect.DeepEqual(got, expected) {
			t.Fatalf("labels %v got %#v %v expected %#v", raw, got, e, expected)
		}
	}
}
