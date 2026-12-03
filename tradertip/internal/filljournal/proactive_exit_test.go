package filljournal

import (
	"context"
	"testing"
	"tradertip/internal/proactive"
)

func TestProactiveExitJournalBindsEveryPartialExecution(t *testing.T) {
	a, b := record(5, 5, .1, .1), record(5, 10, .1, .2)
	br := (&proactive.BranchSnapshot{Branch: proactive.Branch{ID: "branch", Ticker: "SYNTH", Kind: "breakoutHigh", Dir: 1, Exit: proactive.ExitPlan{FlatMins: 10}}, ATR: 1, MedianVolume: 100}).Restore()
	p, err := proactive.SealEntryExit(br, a.At)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*Record{&a, &b} {
		r.Order.ProactExit = proactive.CopyEntryExit(p)
		r.Order.ProactBranch = p.BranchID
		r.Order.ProactMul = .5
	}
	path, _ := writeJournal(t, a, b)
	j, err := Read(context.Background(), path)
	if err != nil || j.Orders["order"].ProactExit == nil || j.Orders["order"].ProactExit.ID != p.ID {
		t.Fatal("valid capsule lost", err)
	}
	br.Exit.FlatMins++
	changed, err := proactive.SealEntryExit(br, a.At)
	if err != nil {
		t.Fatal(err)
	}
	b.Order.ProactExit = changed
	path, _ = writeJournal(t, a, b)
	if _, err := Read(context.Background(), path); err == nil {
		t.Fatal("changed exit capsule accepted within same order")
	}
	b.Order.ProactExit = nil
	path, _ = writeJournal(t, a, b)
	if _, err := Read(context.Background(), path); err == nil {
		t.Fatal("lost exit capsule accepted within same order")
	}
}
