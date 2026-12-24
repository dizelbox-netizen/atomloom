package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"sort"
	"testing"
)

func w71A(v ...any) []any {
	if v == nil {
		return []any{}
	}
	return v
}
func w71P(lhs string, rhs ...any) al.Inputs { return al.Inputs{"lhs": lhs, "rhs": w71A(rhs...)} }
func w71E(s, e int64, t string) al.Inputs   { return al.Inputs{"start": s, "end": e, "text": t} }
func TestExactTextWave71(t *testing.T) {
	a := w71A
	g := al.Inputs{"terminals": a("a"), "nonterminals": a("S"), "start": "S", "productions": a(w71P("S", "S", "S"), w71P("S", "a")), "tokens": a("a", "a", "a")}
	ll := al.Inputs{"terminals": a("a"), "nonterminals": a("S"), "start": "S", "productions": a(w71P("S", "a", "S"), w71P("S"))}
	for _, r := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		key  string
		want any
	}{
		{w71Suffix, al.Inputs{"text": "banana"}, "suffix_array", w71Ints([]int{5, 3, 1, 0, 4, 2})},
		{w71Unique, al.Inputs{"text": "aaaa"}, "lengths", a(int64(4), nil, nil, nil)},
		{w71Multi, al.Inputs{"text": "😀😀", "patterns": a("😀", "😀😀")}, "matches", a(al.Inputs{"start": int64(0), "end": int64(1), "pattern": int64(0)}, al.Inputs{"start": int64(0), "end": int64(2), "pattern": int64(1)}, al.Inputs{"start": int64(1), "end": int64(2), "pattern": int64(0)})},
		{w71Palindrome, al.Inputs{"text": "abab"}, "end_offsets", w71Ints([]int{1, 4})},
		{w71Approx, al.Inputs{"text": "abc", "pattern": "ac", "max_distance": int64(1)}, "matches", a(al.Inputs{"start": int64(0), "end": int64(1), "distance": int64(1)}, al.Inputs{"start": int64(0), "end": int64(2), "distance": int64(1)}, al.Inputs{"start": int64(0), "end": int64(3), "distance": int64(1)}, al.Inputs{"start": int64(1), "end": int64(3), "distance": int64(1)}, al.Inputs{"start": int64(2), "end": int64(3), "distance": int64(1)})},
		{w71BWT, al.Inputs{"text": "abab"}, "last", "bbaa"},
		{w71Inverse, al.Inputs{"last": "bbaa", "primary": int64(0)}, "text", "abab"},
		{w71LL, ll, "conflict_free", true},
		{w71CYK, g, "parse_count", "2"},
		{w71Merge, al.Inputs{"base": "abcd", "left": a(w71E(0, 1, "A")), "right": a(w71E(3, 4, "D"))}, "text", "AbcD"},
		{w71MEM, al.Inputs{"left": "aba", "right": "ba", "minimum_length": int64(2)}, "matches", a(al.Inputs{"left_start": int64(1), "right_start": int64(0), "length": int64(2)})},
	} {
		got, e := r.fn(t.Context(), r.in)
		if e != nil || !reflect.DeepEqual(got.(al.Inputs)[r.key], r.want) {
			t.Fatal(r.key, got, e, r.want)
		}
	}
	// Exhaustive all binary strings through length7, direct suffix sorting and rotations;
	// inverse exact round-trip, independent palindrome cut-mask minimum and tie.
	for n := 0; n <= 7; n++ {
		for m := 0; m < 1<<n; m++ {
			p := make([]rune, n)
			for i := range p {
				p[i] = 'a' + rune(m>>i&1)
			}
			s := string(p)
			ids := make([]int, n)
			for i := range ids {
				ids[i] = i
			}
			sort.Slice(ids, func(i, j int) bool { return string(p[ids[i]:]) < string(p[ids[j]:]) })
			got, e := w71Suffix(t.Context(), al.Inputs{"text": s})
			if e != nil || !reflect.DeepEqual(got.(al.Inputs)["suffix_array"], w71Ints(ids)) {
				t.Fatal(s, got, e)
			}
			rotation := func(i int) string { return string(p[i:]) + string(p[:i]) }
			sort.Slice(ids, func(i, j int) bool {
				a, b := rotation(ids[i]), rotation(ids[j])
				if a == b {
					return ids[i] < ids[j]
				}
				return a < b
			})
			last := []rune{}
			primary := int64(0)
			for j, i := range ids {
				last = append(last, p[(i+n-1)%n])
				if i == 0 {
					primary = int64(j)
				}
			}
			got, e = w71BWT(t.Context(), al.Inputs{"text": s})
			if e != nil || !reflect.DeepEqual(got, al.Inputs{"last": string(last), "primary": primary}) {
				t.Fatal(s, got, e)
			}
			inv, e := w71Inverse(t.Context(), got.(al.Inputs))
			if e != nil || inv.(al.Inputs)["text"] != s {
				t.Fatal(s, inv, e)
			}
			best := []int{}
			if n > 0 {
				best = nil
				for mask := 0; mask < 1<<(n-1); mask++ {
					ends := []int{}
					for i := 1; i < n; i++ {
						if mask>>(i-1)&1 != 0 {
							ends = append(ends, i)
						}
					}
					ends = append(ends, n)
					old := 0
					ok := true
					for _, end := range ends {
						for a, b := old, end-1; a < b; a, b = a+1, b-1 {
							if p[a] != p[b] {
								ok = false
							}
						}
						old = end
					}
					if !ok {
						continue
					}
					better := best == nil || len(ends) < len(best)
					if len(ends) == len(best) {
						for i := range ends {
							if ends[i] != best[i] {
								better = ends[i] < best[i]
								break
							}
						}
					}
					if better {
						best = ends
					}
				}
			}
			got, e = w71Palindrome(t.Context(), al.Inputs{"text": s})
			if e != nil || !reflect.DeepEqual(got.(al.Inputs)["end_offsets"], w71Ints(best)) {
				t.Fatal(s, got, e, best)
			}
		}
	}
	got, e := w71Merge(t.Context(), al.Inputs{"base": "abcd", "left": a(w71E(1, 2, "L")), "right": a(w71E(2, 2, "R"))})
	if e != nil || got.(al.Inputs)["merged"] != false {
		t.Fatal(got, e)
	}
	for _, r := range []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{w71Inverse, al.Inputs{"last": "bbaa", "primary": int64(1)}},
		{w71Multi, al.Inputs{"text": "a", "patterns": a("")}},
		{w71Approx, al.Inputs{"text": "a", "pattern": "a", "max_distance": int64(1)}},
		{w71Merge, al.Inputs{"base": "abc", "left": a(w71E(0, 1, "x"), w71E(1, 1, "y")), "right": a()}},
	} {
		if _, e := r.fn(t.Context(), r.in); e == nil {
			t.Fatal("invalid admitted", r.in)
		}
	}
}
