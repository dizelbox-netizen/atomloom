package main

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestExamples(t *testing.T) {
	for _, n := range scenarios {
		t.Run(n, func(t *testing.T) {
			if _, e := demo(n); e != nil {
				t.Fatal(e)
			}
		})
	}
}

func TestTrip(t *testing.T) {
	p, i, e := compile("ticket-watch")
	if e != nil {
		t.Fatal(e)
	}
	h := newHost()
	h.ledger.loseResponse = true
	run := func() error { _, e := p.Execute(context.Background(), i, h.limits()); return e }
	if !al.Is(run(), al.Pending) {
		t.Fatal("decision")
	}
	if e = al.Approve(h.guard.Store, h.request, time.Now().Add(time.Minute)); e != nil {
		t.Fatal(e)
	}
	cur := i["current"].(al.Inputs)
	for _, field := range []string{"minor", "bags", "available"} {
		old := cur[field]
		cur[field] = int64(1)
		if !al.Is(run(), al.Conflict) {
			t.Fatal(field)
		}
		cur[field] = old
	}
	if !al.Is(run(), al.Unknown) || run() != nil || h.ledger.charge != 1 {
		t.Fatal("lookup")
	}
}

func TestAutoApproval(t *testing.T) {
	p, in, err := compile("approval-inbox")
	if err != nil {
		t.Fatal(err)
	}
	h := newHost()
	for range 2 {
		if _, err = p.Execute(context.Background(), in, h.limits()); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.ledger.results) != 1 {
		t.Fatal("duplicate or forbidden approval")
	}
	row := in["rows"].([]any)[0].(al.Inputs)
	row["minor"] = int64(20)
	if _, err = p.Execute(context.Background(), in, h.limits()); !al.Is(err, al.Conflict) {
		t.Fatal("amount changed", err)
	}
	row["actor"] = "owner"
	out, err := p.Execute(context.Background(), in, h.limits())
	if err != nil || len(out["accepted"].([]any)) != 0 || len(h.ledger.results) != 1 {
		t.Fatal("forged authority", err)
	}
}

func TestCivilTextMatchesJSON(t *testing.T) {
	jsonPlan, inputs, err := compile("civil-sla")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("civil-sla/flow.loom")
	if err != nil {
		t.Fatal(err)
	}
	f, err := textdsl.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	textPlan, err := al.Compile(std.Registry().Snapshot(), f)
	if err != nil {
		t.Fatal(err)
	}
	if textPlan.Hash() != jsonPlan.Hash() {
		t.Fatalf("plan hash differs: %v != %v", textPlan.Hash(), jsonPlan.Hash())
	}
	got, err := textPlan.Run(context.Background(), inputs)
	if err != nil {
		t.Fatal(err)
	}
	want, err := jsonPlan.Run(context.Background(), inputs)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("result differs: %v, %v (%v)", got, want, err)
	}
}
