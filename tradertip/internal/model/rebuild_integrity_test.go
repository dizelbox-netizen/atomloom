package model

import (
	"testing"
	"tradertip/internal/trades"
)

func TestRebuildIsIdempotentAndCountsEligibleRecords(t *testing.T) {
	a, _ := NewAnalyzer("")
	good := mkWin("SBER")
	good.ID = "one"
	bad := mkLoss("SBER")
	bad.ID = "disputed"
	bad.AccountingIssue = "unreconciled execution"
	history := []trades.Trade{good, good, bad}
	a.Rebuild(history)
	first, _ := a.net.marshal()
	a.Rebuild(history)
	second, _ := a.net.marshal()
	if string(first) != string(second) {
		t.Fatal("rebuild changed weights for identical history")
	}
	if a.nTr != 1 {
		t.Fatalf("count includes duplicate or disputed trade: %d", a.nTr)
	}
	reference, _ := NewAnalyzer("")
	reference.Rebuild([]trades.Trade{good})
	want, _ := reference.net.marshal()
	if string(first) != string(want) {
		t.Fatal("disputed trade affected training")
	}
	if a.Info(history).AccuracyKind != "retrospective_leave_one_out_statistics" {
		t.Fatal("accuracy lacks evaluation scope")
	}
	if a.Info(history).AccuracySampleCount != 0 {
		t.Fatal("a single eligible record cannot produce leave-one-out accuracy")
	}
}
