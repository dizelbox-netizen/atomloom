package std

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

// For these tiny graphs enumerate every simple path. The production operation
// instead removes one candidate and tests reachability.
func requiredPathOracle(edges [][2]string, from, to string) al.Inputs {
	found := false
	required := map[string]bool{}
	seen := map[string]bool{}
	var visit func(string)
	visit = func(u string) {
		seen[u] = true
		defer delete(seen, u)
		if u == to {
			if !found {
				found = true
				for id := range seen {
					if id != from && id != to {
						required[id] = true
					}
				}
			} else {
				for id := range required {
					if !seen[id] {
						delete(required, id)
					}
				}
			}
			return
		}
		for _, e := range edges {
			if e[0] == u && !seen[e[1]] {
				visit(e[1])
			}
		}
	}
	visit(from)
	sorted := make([]string, 0, len(required))
	for id := range required {
		sorted = append(sorted, id)
	}
	slices.Sort(sorted)
	out := make([]any, 0, len(sorted))
	for _, id := range sorted {
		out = append(out, id)
	}
	return al.Inputs{"reachable": found, "required": out}
}

func TestRequiredPathNodes(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	node := func(id string) al.Inputs { return al.Inputs{"id": id, "duration": int64(0)} }
	link := func(from, to string) al.Inputs { return al.Inputs{"from": from, "to": to} }
	call := func(nodes, edges []any, start, target string) (any, error) {
		return c.Invoke(t.Context(), "graph.required_path_nodes@1.0.0",
			al.Inputs{"nodes": nodes, "edges": edges, "start": start, "target": target}, al.Limits{})
	}
	nodes := []any{node("s"), node("X"), node("Y"), node("Z"), node("R"), node("Q"), node("t"), node("dead")}
	wires := [][2]string{{"s", "X"}, {"X", "R"}, {"s", "Y"}, {"Y", "Z"}, {"Z", "R"},
		{"R", "Q"}, {"Q", "t"}, {"R", "Y"}, {"X", "dead"}, {"s", "s"}}
	edges := make([]any, 0, len(wires))
	for _, edge := range wires {
		edges = append(edges, link(edge[0], edge[1]))
	}
	exact := al.Inputs{"reachable": true, "required": []any{"Q", "R"}}
	if !reflect.DeepEqual(requiredPathOracle(wires, "s", "t"), exact) {
		t.Fatal("reference paths should agree only on Q and R")
	}
	for _, goal := range []string{"t", "dead", "s"} {
		want := requiredPathOracle(wires, "s", goal)
		for i := 0; i < 2; i++ {
			got, err := call(nodes, edges, "s", goal)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("goal %s: got %v (%v), want %v", goal, got, err, want)
			}
			slices.Reverse(nodes)
			slices.Reverse(edges)
		}
	}
	for _, tc := range []struct {
		start, target string
		edges         []any
		want          al.Inputs
	}{
		{"t", "s", edges, al.Inputs{"reachable": false, "required": []any{}}},
		{"s", "t", append(slices.Clone(edges), link("s", "t")), al.Inputs{"reachable": true, "required": []any{}}},
	} {
		got, err := call(nodes, tc.edges, tc.start, tc.target)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("got %v (%v), want %v", got, err, tc.want)
		}
	}

	full := make([]any, 0, requiredPathNodeLimit)
	chain := make([]any, 0, requiredPathNodeLimit-1)
	for i := 0; i < requiredPathNodeLimit; i++ {
		full = append(full, node(fmt.Sprintf("n%03d", i)))
		if i > 0 {
			chain = append(chain, link(fmt.Sprintf("n%03d", i-1), fmt.Sprintf("n%03d", i)))
		}
	}
	got, err := call(full, chain, "n000", "n127")
	if err != nil || len(got.(al.Inputs)["required"].([]any)) != 126 {
		t.Fatalf("maximum node chain: %v", err)
	}

	overEdges := make([]any, requiredPathEdgeLimit+1)
	for i := range overEdges {
		overEdges[i] = link("s", "X")
	}

	for _, tc := range []struct {
		nodes, edges  []any
		start, target string
		code          al.Code
	}{
		{nodes, edges, "s", "absent", al.Invalid},
		{nodes, append(slices.Clone(edges), link("t", "absent")), "s", "s", al.Invalid},
		{nodes, append(slices.Clone(edges), edges[0]), "s", "s", al.Invalid},
		{append(slices.Clone(full), node("extra")), chain, "n000", "n127", al.Limit},
		{nodes, overEdges, "s", "s", al.Limit},
	} {
		got, err := call(tc.nodes, tc.edges, tc.start, tc.target)
		if got != nil || !al.Is(err, tc.code) {
			t.Fatalf("want %s and no result, got %v (%v)", tc.code, got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := graphRequiredPathNodes(ctx, nil); got != nil || !al.Is(err, al.Canceled) {
		t.Fatal("canceled graph did not fail closed")
	}
}
