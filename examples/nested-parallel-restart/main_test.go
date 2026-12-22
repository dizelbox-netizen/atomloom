package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func fixture(t *testing.T) (*al.Plan, al.Inputs) {
	t.Helper()
	plan, in, err := example()
	if err != nil {
		t.Fatal(err)
	}
	return plan, in
}

func TestNestedParallelQuotes(t *testing.T) {
	plan, in := fixture(t)
	nodes := plan.Explain().Nodes
	if len(nodes) != 4 || nodes[0].ID != "count" || nodes[1].ID != "quotes" {
		t.Fatalf("unexpected top-level steps: %+v", nodes)
	}
	join := nodes[1]
	if join.Control == nil || join.Control.Op != "parallel" || join.Control.Workers != 2 ||
		len(join.Plans) != 2 || join.Plans["main"] == "" || join.Plans["express"] == "" ||
		join.Plans["main"] == join.Plans["express"] {
		t.Fatalf("missing nested branches: %+v", join)
	}
	b, err := textdsl.ParseBundle(source)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(b.JSONDocument(plan))
	if err != nil {
		t.Fatal(err)
	}
	remote, err := textdsl.CompileDocumentJSON(wire, al.Compiler{Atoms: std.Registry().Snapshot()})
	if err != nil || remote.Hash() != plan.Hash() {
		t.Fatalf("bundle changed in transit: %v", err)
	}
	want := al.Inputs{"ground": al.Inputs{"cents": int64(525)}, "express": al.Inputs{"cents": int64(750)}}
	for _, p := range []*al.Plan{plan, remote} {
		for _, workers := range []int{1, 2} {
			out, err := p.Execute(t.Context(), in, al.Limits{Workers: workers})
			if err != nil || !reflect.DeepEqual(out, want) {
				t.Fatalf("workers=%d got %#v, %v", workers, out, err)
			}
		}
	}
}

func TestBranchFailureCannotCommitHalfAQuote(t *testing.T) {
	for _, branch := range []string{"ground", "express"} {
		t.Run(branch, func(t *testing.T) {
			plan, in := fixture(t)
			in["rates"].(al.Inputs)[branch] = "unknown"
			cp := new(al.Checkpoint)
			var steps []string
			out, err := plan.Execute(t.Context(), in, al.Limits{
				Workers: 2, Checkpoint: cp,
				OnStep: func(id string, _, _ int) { steps = append(steps, id) },
			})
			if out != nil || !al.Is(err, al.Invalid) || !reflect.DeepEqual(steps, []string{"count"}) ||
				len(cp.Results) != 1 || string(cp.Results[0]) != "3" {
				t.Fatalf("got output=%v error=%v committed=%v steps=%v", out, err, cp.Results, steps)
			}
			_, fresh := fixture(t)
			if out, err = plan.Execute(t.Context(), fresh, al.Limits{Workers: 2, Checkpoint: cp}); !al.Is(err, al.Conflict) || out != nil {
				t.Fatalf("changed inputs reused a checkpoint: %v %v", out, err)
			}
		})
	}
}

// Each level makes a real, statically resolved child call. A terminal
// integer operation ensures the depth check still permits native leaves.
func chain(depth int, cycle bool) []byte {
	var s strings.Builder
	s.WriteString("loom bundle 1;\n")
	for i := 0; i < depth; i++ {
		fmt.Fprintf(&s, "def local.level%d@1.0.0 { loom 1; formula level%d; ", i, i)
		if i+1 == depth && !cycle {
			s.WriteString("let result = integer.add@1.0.0(left = 1, right = 2); ")
		} else {
			fmt.Fprintf(&s, "let result = local.level%d@1.0.0(); ", (i+1)%depth)
		}
		s.WriteString("output value = $steps.result; }\n")
	}
	s.WriteString("entry { loom 1; formula root; let result = local.level0@1.0.0(); output value = $steps.result; }")
	return []byte(s.String())
}

func TestCallDepthAndRecursion(t *testing.T) {
	plan, err := compile(chain(12, false))
	if err != nil {
		t.Fatal(err)
	}
	out, err := plan.Run(t.Context(), al.Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	var value any = out["value"]
	for range 12 {
		obj, ok := value.(al.Inputs)
		if !ok {
			t.Fatalf("missing child output: %v", value)
		}
		value = obj["value"]
	}
	if value != int64(3) {
		t.Fatalf("terminal value: %v", value)
	}
	for name, raw := range map[string][]byte{
		"depth13": chain(13, false), "direct": chain(1, true), "indirect": chain(2, true),
	} {
		t.Run(name, func(t *testing.T) {
			p, err := compile(raw)
			if p != nil || !al.Is(err, al.Limit) {
				t.Fatalf("accepted invalid graph: %v %v", p, err)
			}
		})
	}
}
