package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDependencyGraphAtoms(t *testing.T) {
	var r al.Registry
	if e := registerDependencyGraph(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	node := func(id string, d int64) al.Inputs { return al.Inputs{"id": id, "duration": d} }
	edge := func(a, b string) al.Inputs { return al.Inputs{"from": a, "to": b} }
	batch := func(n int64, ids ...any) al.Inputs { return al.Inputs{"batch": n, "nodes": ids} }
	path := func(n int64, ids ...any) al.Inputs {
		if ids == nil {
			ids = []any{}
		}
		return al.Inputs{"duration": n, "nodes": ids}
	}
	call := func(op string, nodes, edges []any, start string) (any, error) {
		in := al.Inputs{"nodes": nodes, "edges": edges}
		if op == "reachable" {
			in["start"] = start
		}
		return c.Invoke(context.Background(), "graph."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	nodes := []any{node("zeta", 0), node("done", 2), node("beta", 5), node("aSink", 0), node("parse", 0), node("alpha", 5)}
	edges := []any{edge("parse", "beta"), edge("parse", "alpha"), edge("beta", "done"), edge("alpha", "done"), edge("done", "zeta"), edge("done", "aSink")}
	empty := []any{}
	for _, p := range []struct {
		op           string
		nodes, edges []any
		start        string
		want         any
		code         al.Code
	}{
		{"ready_batches", nodes, edges, "", []any{batch(1, "parse"), batch(2, "alpha", "beta"), batch(3, "done"), batch(4, "aSink", "zeta")}, ""},
		{"critical_path_int", nodes, edges, "", path(7, "parse", "alpha", "done", "aSink"), ""},
		{"reachable", nodes, edges, "parse", []any{"aSink", "alpha", "beta", "done", "zeta"}, ""},
		{"reachable", nodes, edges, "beta", []any{"aSink", "done", "zeta"}, ""},
		{"reachable", nodes, edges, "zeta", empty, ""},
		{"critical_path_int", []any{node("x", math.MaxInt64)}, empty, "", path(math.MaxInt64, "x"), ""},
		{"critical_path_int", []any{node("x", math.MaxInt64), node("y", 1)}, []any{edge("x", "y")}, "", nil, al.Invalid},
		{"ready_batches", empty, empty, "", empty, ""},
		{"critical_path_int", empty, empty, "", path(0), ""},
		{"reachable", empty, empty, "x", nil, al.Invalid},
		{"reachable", nodes, edges, "missing", nil, al.Invalid},
		{"ready_batches", nodes, append(slices.Clone(edges), edge("parse", "missing")), "", nil, al.Invalid},
		{"ready_batches", nodes, append(slices.Clone(edges), edges[0]), "", nil, al.Invalid},
		{"ready_batches", nodes, append(slices.Clone(edges), edge("parse", "parse")), "", nil, al.Invalid},
		{"critical_path_int", nodes, append(slices.Clone(edges), edge("zeta", "alpha")), "", nil, al.Invalid},
		{"reachable", []any{node("x", 0), node("y", 1), node("z", 1)}, []any{edge("y", "z"), edge("z", "y")}, "x", nil, al.Invalid},
		{"ready_batches", append(slices.Clone(nodes), nodes[0]), edges, "", nil, al.Invalid},
		{"ready_batches", []any{node("9bad", 1)}, empty, "", nil, al.Invalid},
		{"ready_batches", []any{node("x", -1)}, empty, "", nil, al.Invalid},
		{"ready_batches", []any{al.Inputs{"id": "x", "duration": int64(1), "extra": true}}, empty, "", nil, al.Invalid},
		{"ready_batches", []any{al.Inputs{"id": "x", "duration": "1"}}, empty, "", nil, al.Invalid},
		{"ready_batches", slices.Repeat([]any{node("valid", 1)}, dependencyNodeLimit+1), empty, "", nil, al.Limit},
		{"ready_batches", empty, slices.Repeat([]any{edge("a", "b")}, dependencyEdgeLimit+1), "", nil, al.Limit},
	} {
		got, e := call(p.op, p.nodes, p.edges, p.start)
		if p.code != "" {
			if got != nil || !al.Is(e, p.code) {
				t.Fatalf("%s want %s, got %T (%v)", p.op, p.code, got, e)
			}
		} else if e != nil || !reflect.DeepEqual(got, p.want) {
			t.Fatalf("%s want %v, got %v (%v)", p.op, p.want, got, e)
		}
	}
	nCopy, eCopy := slices.Clone(nodes), slices.Clone(edges)
	slices.Reverse(nCopy)
	slices.Reverse(eCopy)
	a, e := call("critical_path_int", nCopy, eCopy, "")
	if e != nil || !reflect.DeepEqual(a, path(7, "parse", "alpha", "done", "aSink")) {
		t.Fatal(a, e)
	}
	deepNodes, deepEdges := make([]any, 0, dependencyNodeLimit), make([]any, 0, dependencyNodeLimit-1)
	for i := 0; i < dependencyNodeLimit; i++ {
		id := fmt.Sprintf("x%d", i)
		deepNodes = append(deepNodes, node(id, 1))
		if i > 0 {
			deepEdges = append(deepEdges, edge(fmt.Sprintf("x%d", i-1), id))
		}
	}
	got, e := call("critical_path_int", deepNodes, deepEdges, "")
	if e != nil || got.(al.Inputs)["duration"] != int64(dependencyNodeLimit) || len(got.(al.Inputs)["nodes"].([]any)) != dependencyNodeLimit {
		t.Fatal(e)
	}
}
