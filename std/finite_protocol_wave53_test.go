package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math/big"
	"reflect"
	"testing"
)

func p53TestDFA(rows [][]int, accept []bool, start int) al.Inputs {
	rs, as := []any{}, []any{}
	for _, r := range rows {
		rs = append(rs, p53Ints(r))
	}
	for _, a := range accept {
		as = append(as, a)
	}
	return al.Inputs{"transitions": rs, "accepting": as, "start": int64(start)}
}
func p53TestEdge(f, t, s int64) al.Inputs { return al.Inputs{"from": f, "to": t, "symbol": s} }
func TestFiniteProtocolWave53Exact(t *testing.T) {
	// 0*1 protocol, including an accepting terminal and absorbing reject state.
	d := p53TestDFA([][]int{{0, 1}, {2, 2}, {2, 2}}, []bool{false, true, false}, 0)
	e := p53TestDFA([][]int{{1, 2}, {2, 3}, {2, 2}, {2, 2}}, []bool{false, false, false, true}, 0)
	a := p53TestDFA([][]int{{0, 0}}, []bool{true}, 0)
	empty := p53TestDFA([][]int{{}}, []bool{false}, 0)
	cp := func(xs ...int) []any { return p53Ints(xs) }
	I := func(n int) int64 { return int64(n) }
	for _, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{p53Determinize, al.Inputs{"state_count": I(3), "alphabet_size": I(2), "start": I(0), "accepting": cp(2), "edges": []any{p53TestEdge(0, 1, -1), p53TestEdge(1, 1, 0), p53TestEdge(1, 2, 1)}}, p53TestDFA([][]int{{1, 2}, {1, 2}, {3, 3}, {3, 3}}, []bool{false, false, true, false}, 0)},
		{p53Compare, al.Inputs{"left": d, "right": e}, al.Inputs{"equivalent": false, "left_subset_of_right": false, "right_subset_of_left": true, "left_only": cp(1), "right_only": nil}},
		{p53Completion, al.Inputs{"dfa": d, "prefix": cp(0, 0)}, al.Inputs{"prefix_state": I(0), "prefix_accepted": false, "extendable": true, "suffix": cp(1), "accepting_state": I(1)}},
		{p53Completion, al.Inputs{"dfa": d, "prefix": cp(1, 1)}, al.Inputs{"prefix_state": I(2), "prefix_accepted": false, "extendable": false, "suffix": nil, "accepting_state": nil}},
		{p53Counts, al.Inputs{"dfa": d, "max_length": I(2)}, al.Inputs{"length_counts": []any{al.Inputs{"length": I(0), "count": "0"}, al.Inputs{"length": I(1), "count": "1"}, al.Inputs{"length": I(2), "count": "1"}}, "total_count": "2"}},
		{p53Finite, al.Inputs{"dfa": d}, al.Inputs{"finite": false, "count": nil, "maximum_length": nil, "pumping": al.Inputs{"state": I(0), "prefix": cp(), "loop": cp(0), "suffix": cp(1)}}},
		{p53Finite, al.Inputs{"dfa": e}, al.Inputs{"finite": true, "count": "1", "maximum_length": I(2), "pumping": nil}},
		{p53Finite, al.Inputs{"dfa": empty}, al.Inputs{"finite": true, "count": "0", "maximum_length": nil, "pumping": nil}},
		{p53Rank, al.Inputs{"dfa": a, "word": cp(1, 0, 1)}, al.Inputs{"accepted": true, "rank": "5", "length_count": "8"}},
		{p53Rank, al.Inputs{"dfa": d, "word": cp(1, 1)}, al.Inputs{"accepted": false, "rank": nil, "length_count": "1"}},
		{p53Unrank, al.Inputs{"dfa": a, "length": I(3), "rank": "5"}, al.Inputs{"exists": true, "word": cp(1, 0, 1), "length_count": "8"}},
		{p53Unrank, al.Inputs{"dfa": a, "length": I(3), "rank": "8"}, al.Inputs{"exists": false, "word": nil, "length_count": "8"}},
		{p53PrefixFree, al.Inputs{"dfa": d}, al.Inputs{"prefix_free": true, "shorter": nil, "longer": nil}},
		{p53PrefixFree, al.Inputs{"dfa": a}, al.Inputs{"prefix_free": false, "shorter": cp(), "longer": cp(0)}},
		{p53Sync, al.Inputs{"dfa": d, "states": cp(0, 1, 2)}, al.Inputs{"synchronizable": true, "word": cp(1, 0), "state": I(2)}},
		{p53Sync, al.Inputs{"dfa": p53TestDFA([][]int{{1}, {0}}, []bool{true, false}, 0), "states": cp(0, 1)}, al.Inputs{"synchronizable": false, "word": nil, "state": nil}},
	} {
		got, err := tt.fn(t.Context(), tt.in)
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("in=%#v: got %#v want %#v err=%v", tt.in, got, tt.want, err)
		}
	}
	// Exact 8^256 and rank 8^256-1, beyond machine integer precision.
	row := make([]int, 8)
	huge := p53TestDFA([][]int{row}, []bool{true}, 0)
	word := make([]int, 256)
	for i := range word {
		word[i] = 7
	}
	count := new(big.Int).Exp(big.NewInt(8), big.NewInt(256), nil)
	rank := new(big.Int).Sub(new(big.Int).Set(count), big.NewInt(1))
	got, err := p53Rank(t.Context(), al.Inputs{"dfa": huge, "word": p53Ints(word)})
	if err != nil || !reflect.DeepEqual(got, al.Inputs{"accepted": true, "rank": rank.String(), "length_count": count.String()}) {
		t.Fatal(got, err)
	}
	got, err = p53Unrank(t.Context(), al.Inputs{"dfa": huge, "length": I(256), "rank": rank.String()})
	if err != nil || !reflect.DeepEqual(got, al.Inputs{"exists": true, "word": p53Ints(word), "length_count": count.String()}) {
		t.Fatal(got, err)
	}
}
func TestFiniteProtocolWave53Refusals(t *testing.T) {
	d := p53TestDFA([][]int{{0, 0}}, []bool{true}, 0)
	bad := p53TestDFA([][]int{{1}}, []bool{true}, 0)
	ragged := p53TestDFA([][]int{{0, 1}, {1}}, []bool{true, true}, 0)
	excessive := p53TestDFA(make([][]int, 65), make([]bool, 65), 0)
	tooWide := p53TestDFA([][]int{make([]int, 9)}, []bool{true}, 0)
	for _, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{p53Determinize, al.Inputs{"state_count": int64(1), "alphabet_size": int64(0), "start": int64(0), "accepting": []any{}, "edges": []any{p53TestEdge(0, 0, -1), p53TestEdge(0, 0, -1)}}, al.Invalid},
		{p53Determinize, al.Inputs{"state_count": int64(17), "alphabet_size": int64(1), "start": int64(0), "accepting": []any{}, "edges": []any{}}, al.Limit},
		{p53Compare, al.Inputs{"left": d, "right": bad}, al.Invalid},
		{p53Compare, al.Inputs{"left": d, "right": p53TestDFA([][]int{{0}}, []bool{true}, 0)}, al.Invalid},
		{p53Completion, al.Inputs{"dfa": d, "prefix": []any{true}}, al.Invalid},
		{p53Completion, al.Inputs{"dfa": ragged, "prefix": []any{}}, al.Invalid},
		{p53Counts, al.Inputs{"dfa": d, "max_length": int64(257)}, al.Limit},
		{p53Counts, al.Inputs{"dfa": excessive, "max_length": int64(0)}, al.Limit},
		{p53Finite, al.Inputs{"dfa": tooWide}, al.Limit},
		{p53Rank, al.Inputs{"dfa": d, "word": []any{int64(-1)}}, al.Invalid},
		{p53Unrank, al.Inputs{"dfa": d, "length": int64(1), "rank": "00"}, al.Invalid},
		{p53PrefixFree, al.Inputs{"dfa": al.Inputs{"transitions": []any{[]any{}}, "accepting": []any{int64(1)}, "start": int64(0)}}, al.Invalid},
		{p53Sync, al.Inputs{"dfa": d, "states": []any{int64(0), int64(0)}}, al.Invalid},
		{p53Sync, al.Inputs{"dfa": d, "states": []any{}}, al.Invalid},
	} {
		got, err := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(err, tt.code) {
			t.Fatalf("got %#v %v want %v", got, err, tt.code)
		}
	}
	// The registry wrapper checks cancellation before parsing. Exercise the
	// graph search cancellation directly as well.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, _, _, err := p53BFS(ctx, 0, 1, 1, func(q, s int) (int, bool) { return 0, true }, func(q int) bool { return true })
	if got != nil || !al.Is(err, al.Canceled) {
		t.Fatal(got, err)
	}
}
