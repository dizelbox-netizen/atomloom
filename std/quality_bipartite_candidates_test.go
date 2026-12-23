package std

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func candidateAuditEdge(left, right string) al.Inputs {
	return al.Inputs{"left": left, "right": right}
}

func candidateAuditInput(left, right, edges []any, k int64) al.Inputs {
	return al.Inputs{"left": left, "right": right, "edges": edges, "witness_limit": k}
}

func candidateAuditRun(t *testing.T, c al.Compiler, in al.Inputs) al.Inputs {
	t.Helper()
	out, err := c.Invoke(t.Context(), "quality.audit_bipartite_candidates@1.0.0", in, al.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return out.(al.Inputs)
}

func TestBipartiteCandidateAuditExample(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	l, r := []any{"A", "B", "C", "D"}, []any{"X", "Y", "Z", "W"}
	edges := []any{candidateAuditEdge("A", "X"), candidateAuditEdge("A", "Y"),
		candidateAuditEdge("B", "Y"), candidateAuditEdge("C", "Z")}
	got := candidateAuditRun(t, c, candidateAuditInput(l, r, edges, 2))
	witness := func(status string, edge, left, right int64) al.Inputs {
		return al.Inputs{"status": status, "edge": edge, "left": left, "right": right}
	}
	degrees := al.Inputs{"zero": int64(1), "one": int64(2), "many": int64(1)}
	want := al.Inputs{
		"left_degrees": degrees, "right_degrees": degrees,
		"edges": al.Inputs{"total": int64(4), "reciprocal_unique": int64(1), "left_contested": int64(1),
			"right_contested": int64(1), "both_contested": int64(1)},
		"witness_total": int64(3), "truncated": true,
		"witnesses": []any{witness("left_contested", 1, 1, 1), witness("both_contested", 2, 1, 2)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
	permuted := []any{edges[3], edges[2], edges[0], edges[1]}
	want["witnesses"] = []any{witness("right_contested", 2, 2, 2), witness("left_contested", 3, 1, 1)}
	if got := candidateAuditRun(t, c, candidateAuditInput(l, r, permuted, 2)); !reflect.DeepEqual(got, want) {
		t.Fatalf("permutation altered count or ordinal semantics: %#v", got)
	}
}

func TestBipartiteCandidateAuditExhaustive(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	left, right := []any{"a", "b"}, []any{"a", "y", "z"}
	for mask := 0; mask < 1<<6; mask++ {
		edges := []any{}
		occupied := func(i, j int) bool { return mask&(1<<(3*i+j)) != 0 }
		lc, rc := [2]int{}, [3]int{}
		for i, lid := range left {
			for j, rid := range right {
				if occupied(i, j) {
					edges = append(edges, candidateAuditEdge(lid.(string), rid.(string)))
					lc[i]++
					rc[j]++
				}
			}
		}
		counts := al.Inputs{"total": int64(len(edges)), "reciprocal_unique": int64(0),
			"left_contested": int64(0), "right_contested": int64(0), "both_contested": int64(0)}
		var contested, ordinal int64
		witnesses := []any{}
		for i := range left {
			for j := range right {
				if !occupied(i, j) {
					continue
				}
				ordinal++
				flags := 0
				for k := range right {
					if k != j && occupied(i, k) {
						flags |= 1
					}
				}
				for k := range left {
					if k != i && occupied(k, j) {
						flags |= 2
					}
				}
				status := [4]string{"reciprocal_unique", "left_contested", "right_contested", "both_contested"}[flags]
				counts[status] = counts[status].(int64) + 1
				if flags != 0 {
					contested++
					witnesses = append(witnesses, al.Inputs{"status": status, "edge": ordinal,
						"left": int64(i + 1), "right": int64(j + 1)})
				}
			}
		}
		distribution := func(degrees []int) al.Inputs {
			out := al.Inputs{"zero": int64(0), "one": int64(0), "many": int64(0)}
			for _, n := range degrees {
				key := [3]string{"zero", "one", "many"}[min(2, n)]
				out[key] = out[key].(int64) + 1
			}
			return out
		}
		want := al.Inputs{"left_degrees": distribution(lc[:]), "right_degrees": distribution(rc[:]),
			"edges": counts, "witness_total": contested, "truncated": false, "witnesses": witnesses}
		if got := candidateAuditRun(t, c, candidateAuditInput(left, right, edges, 64)); !reflect.DeepEqual(got, want) {
			t.Fatalf("mask %06b: %#v != %#v", mask, got, want)
		}
	}
}

func TestBipartiteCandidateAuditRejectionsAndCaps(t *testing.T) {
	left, right := []any{"private-left"}, []any{"private-right"}
	edge := candidateAuditEdge("private-left", "private-right")
	check := func(ctx context.Context, in al.Inputs, code al.Code) {
		t.Helper()
		out, err := auditBipartiteCandidates(ctx, in)
		if out != nil || err == nil || !al.Is(err, code) || strings.Contains(err.Error(), "private-") {
			t.Fatalf("expected an opaque %s with no output", code)
		}
	}
	ctx := t.Context()
	for _, bad := range []al.Inputs{
		candidateAuditInput([]any{1}, right, nil, 0),
		candidateAuditInput([]any{string([]byte{0xff})}, right, nil, 0),
		candidateAuditInput([]any{"private-left", "private-left"}, right, nil, 0),
		candidateAuditInput(left, right, []any{edge, edge}, 0),
		candidateAuditInput(left, right, []any{candidateAuditEdge("private-unknown", "private-right")}, 0),
		candidateAuditInput(left, right, []any{al.Inputs{"left": "private-left", "extra": "private-right"}}, 0),
		candidateAuditInput(left, right, []any{al.Inputs{"left": "private-left", "right": int64(1)}}, 0),
		candidateAuditInput(left, right, make([]any, 8193), -1),
	} {
		check(ctx, bad, al.Invalid)
	}
	check(ctx, candidateAuditInput(make([]any, 513), right, nil, 0), al.Limit)
	check(ctx, candidateAuditInput(left, make([]any, 513), nil, 0), al.Limit)
	check(ctx, candidateAuditInput(left, right, make([]any, 8193), 0), al.Limit)
	check(ctx, candidateAuditInput(left, right, nil, 65), al.Limit)
	check(ctx, candidateAuditInput([]any{strings.Repeat("b", 129)}, right, nil, 0), al.Limit)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	check(canceled, candidateAuditInput(left, right, make([]any, 8193), -1), al.Canceled)

	l, r := make([]any, 512), make([]any, 512)
	edges := make([]any, 0, 8192)
	for i := range l {
		l[i], r[i] = strconv.Itoa(i), strconv.Itoa(i)
	}
	for i := 0; i < 16; i++ {
		for j := range r {
			edges = append(edges, candidateAuditEdge(l[i].(string), r[j].(string)))
		}
	}
	c := al.Compiler{Atoms: Registry().Snapshot()}
	got := candidateAuditRun(t, c, candidateAuditInput(l, r, edges, 64))
	w := got["witnesses"].([]any)
	if got["witness_total"] != int64(8192) || got["truncated"] != true ||
		len(w) != 64 || w[63].(al.Inputs)["edge"] != int64(64) {
		t.Fatalf("wrong exact cap summary: %d", len(w))
	}
	empty := candidateAuditRun(t, c, candidateAuditInput([]any{}, []any{}, []any{}, 0))
	if empty["witness_total"] != int64(0) || empty["truncated"] != false || !reflect.DeepEqual(empty["witnesses"], []any{}) {
		t.Fatal("empty explicit graph must return an empty witness list")
	}
}
