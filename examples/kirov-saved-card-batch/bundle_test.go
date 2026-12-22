package kirovsavedcardbatch

import (
	"maps"
	"slices"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	reconcile "github.com/dizelbox-netizen/atomloom/examples/kirov-observation-reconcile"
	twocard "github.com/dizelbox-netizen/atomloom/examples/kirov-two-card-replay"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestSavedCardBatchPureExactBodies(t *testing.T) {
	source, err := Bundle()
	if err != nil {
		t.Fatal(err)
	}
	authored := func(s, key string) string {
		t.Helper()
		p, err := textdsl.ParseBundle([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range p.Declarations {
			if d.Key == key {
				return s[d.Start:d.End]
			}
		}
		t.Fatal("missing authored definition", key)
		return ""
	}
	orig, _ := twocard.Fixture()
	for _, key := range []string{"local.m2_card@1.0.0", "local.mir_card@1.0.0"} {
		if authored(source, key) != authored(orig, key) {
			t.Fatal("detached parser bytes changed", key)
		}
	}
	previous, _ := reconcile.Fixture()
	const checker = "local.kirov_validate_record@1.0.0"
	if authored(source, checker) != authored(previous, checker) {
		t.Fatal("prior validator differs")
	}
	doc, err := textdsl.ParseBundle([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	var guarded bool
	for _, step := range doc.Entry.Steps {
		if step.ID == "parsed" {
			guarded = slices.Contains(step.Depends, "preflight") && slices.Contains(step.Depends, "validated_prior")
		}
	}
	if !guarded {
		t.Fatal("HTML parsing is not fenced by metadata and prior validation")
	}
	reg := std.Registry()
	if err := webdata.Register(reg); err != nil {
		t.Fatal(err)
	}
	p, err := textdsl.CompileWorkflowDocument([]byte(source), al.Compiler{Atoms: reg.Snapshot()})
	if err != nil || p.RequirePure() != nil || len(p.Capabilities()) != 0 {
		t.Fatal("batch is not a stock pure plan", err)
	}
	if !maps.Equal(p.Inputs(), al.Ports{"cards": al.Records, "previous": al.Records, "polygon": al.Array}) ||
		!maps.Equal(p.Outputs(), al.Ports{"coverage": al.String, "card_outcomes": al.Records, "new": al.Records,
			"price_changes": al.Records, "unobserved": al.Records, "next_snapshot": al.Records}) {
		t.Fatal("batch does not have the closed typed contract")
	}
}
