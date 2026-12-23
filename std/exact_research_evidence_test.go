package std

import (
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"os"
	"testing"
)

func TestExactResearchEvidence(t *testing.T) {
	read := func(name string) al.Inputs {
		t.Helper()
		b, e := os.ReadFile("../examples/exact-research-evidence/" + name)
		if e != nil {
			t.Fatal(e)
		}
		v, e := al.Decode(b)
		if e != nil {
			t.Fatal(e)
		}
		return v.(al.Inputs)
	}
	x, y := read("input.json"), read("expected.json")
	c := al.Compiler{Atoms: Registry().Snapshot()}
	for _, v := range []struct {
		name, op string
		in       al.Inputs
	}{
		{"influence", "leave_one_group_weighted_mean_int", al.Inputs{"groups": x["influence"]}},
		{"sse", "decompose_replicate_sse_int", al.Inputs{"groups": x["replicates"]}},
		{"bounds", "missing_stratum_standardized_rate_bounds_int", al.Inputs{"strata": x["strata"]}},
		{"margins", "audit_sparse_contingency_margins_int", al.Inputs{"cells": x["cells"], "row_totals": x["row_totals"], "column_totals": x["column_totals"]}},
		{"median", "paired_interval_median_bounds_int", al.Inputs{"pairs": x["pairs"]}},
		{"consensus", "leave_one_source_consensus_int", al.Inputs{"votes": x["votes"]}},
	} {
		t.Run(v.op, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), "metrics."+v.op+"@1.0.0", v.in, al.Limits{Steps: 2, Bytes: 2 << 20})
			a, ae := json.Marshal(got)
			b, be := json.Marshal(y[v.name])
			if e != nil || ae != nil || be != nil || string(a) != string(b) {
				t.Fatalf("got %s want %s: %v", a, b, e)
			}
		})
	}
}
