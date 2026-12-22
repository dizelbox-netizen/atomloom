package std

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestGraphStrongComponentsAtom(t *testing.T) {
	var r al.Registry
	if e := registerGraphComponents(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(nodes, edges []any) (any, error) {
		return c.Invoke(context.Background(), "graph.strong_components@1.0.0", al.Inputs{"nodes": nodes, "edges": edges}, al.Limits{Bytes: 4 << 20})
	}
	n := func(id string) al.Inputs { return al.Inputs{"id": id, "duration": int64(0)} }
	e := func(a, b string) al.Inputs { return al.Inputs{"from": a, "to": b} }
	group := func(cyclic, self bool, ids ...any) al.Inputs {
		return al.Inputs{"nodes": ids, "cyclic": cyclic, "self_loop": self}
	}
	nodes := []any{n("D"), n("C"), n("B"), n("A")}
	edges := []any{e("B", "D"), e("C", "C"), e("A", "B"), e("B", "A")}
	want := []any{group(true, false, "A", "B"), group(true, true, "C"), group(false, false, "D")}
	got, err := call(nodes, edges)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	flipNodes, flipEdges := slices.Clone(nodes), slices.Clone(edges)
	slices.Reverse(flipNodes)
	slices.Reverse(flipEdges)
	if got, err = call(flipNodes, flipEdges); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	got, err = call(nodes, append(slices.Clone(edges), e("B", "B")))
	if err != nil || !reflect.DeepEqual(got, []any{group(true, true, "A", "B"), want[1], want[2]}) {
		t.Fatal(got, err)
	}
	if got, err = call([]any{}, []any{}); err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, err)
	}
	for _, tc := range []struct {
		nodes, edges []any
		code         al.Code
	}{
		{nodes, append(slices.Clone(edges), e("D", "missing")), al.Invalid},
		{nodes, append(slices.Clone(edges), e("C", "C")), al.Invalid},
		{nodes, []any{al.Inputs{"from": "A", "to": "B", "extra": true}}, al.Invalid},
		{append(slices.Clone(nodes), n("A")), edges, al.Invalid},
		{[]any{n("bad.id")}, []any{}, al.Invalid},
		{[]any{al.Inputs{"id": "bad", "duration": int64(-1)}}, []any{}, al.Invalid},
		{[]any{al.Inputs{"id": "bad"}}, []any{}, al.Invalid},
		{slices.Repeat([]any{n("A")}, dependencyNodeLimit+1), []any{}, al.Limit},
		{nodes, slices.Repeat([]any{e("A", "A")}, dependencyEdgeLimit+1), al.Limit},
	} {
		if got, err = call(tc.nodes, tc.edges); got != nil || !al.Is(err, tc.code) {
			t.Fatal(got, err)
		}
	}
	deepNodes, deepEdges := make([]any, 0, dependencyNodeLimit), make([]any, 0, dependencyNodeLimit)
	for i := 0; i < dependencyNodeLimit; i++ {
		id := fmt.Sprintf("n%04d", i)
		deepNodes = append(deepNodes, n(id))
		deepEdges = append(deepEdges, e(id, fmt.Sprintf("n%04d", (i+1)%dependencyNodeLimit)))
	}
	got, err = call(deepNodes, deepEdges)
	if err != nil {
		t.Fatal(err)
	}
	parts := got.([]any)
	if len(parts) != 1 {
		t.Fatal("expected one component", len(parts))
	}
	part := parts[0].(al.Inputs)
	names := part["nodes"].([]any)
	if len(names) != dependencyNodeLimit || names[0] != "n0000" || names[len(names)-1] != "n4095" || part["cyclic"] != true || part["self_loop"] != false {
		t.Fatal("incorrect extremal component")
	}
}

func TestGraphStrongComponentsAgainstReachability(t *testing.T) {
	// All 512 directed graphs on three named nodes, including self-loops.
	// Independent expected groups use transitive closure rather than DFS.
	nodes := []any{al.Inputs{"id": "a", "duration": int64(1)}, al.Inputs{"id": "b", "duration": int64(2)}, al.Inputs{"id": "c", "duration": int64(3)}}
	ids := []string{"a", "b", "c"}
	for mask := 0; mask < 512; mask++ {
		edges := make([]any, 0)
		var reach [3][3]bool
		var self [3]bool
		for i := range ids {
			reach[i][i] = true
			for j := range ids {
				if mask&(1<<uint(i*3+j)) != 0 {
					edges = append(edges, al.Inputs{"from": ids[i], "to": ids[j]})
					reach[i][j] = true
					if i == j {
						self[i] = true
					}
				}
			}
		}
		for k := range ids {
			for i := range ids {
				for j := range ids {
					reach[i][j] = reach[i][j] || reach[i][k] && reach[k][j]
				}
			}
		}
		var emitted [3]bool
		want := make([]any, 0)
		for i := range ids {
			if emitted[i] {
				continue
			}
			members := make([]any, 0)
			hasSelf := false
			for j := range ids {
				if reach[i][j] && reach[j][i] {
					emitted[j] = true
					members = append(members, ids[j])
					hasSelf = hasSelf || self[j]
				}
			}
			want = append(want, al.Inputs{"nodes": members, "cyclic": len(members) > 1 || hasSelf, "self_loop": hasSelf})
		}
		got, e := graphStrongComponents(al.Inputs{"nodes": nodes, "edges": edges})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("graph mask %09b: got %v (%v), want %v", mask, got, e, want)
		}
	}
}
