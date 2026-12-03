package model

import (
	"testing"
	"tradertip/internal/trades"
)

func TestModelFinancialAdmissionRejectsImpossibleClosedTrades(t *testing.T) {
	for _, kind := range []string{"zero quantity", "zero entry price", "zero exit price"} {
		t.Run(kind, func(t *testing.T) {
			tr := mkWin("A")
			tr.Qty = 10
			tr.EntryPrice = 100
			tr.ExitPrice = 110
			switch kind {
			case "zero quantity":
				tr.Qty = 0
			case "zero entry price":
				tr.EntryPrice = 0
			case "zero exit price":
				tr.ExitPrice = 0
			}
			a, err := NewAnalyzer("")
			if err != nil {
				t.Fatal(err)
			}
			a.Rebuild([]trades.Trade{tr})
			if a.nTr != 0 {
				t.Fatal("impossible closed trade entered batch training")
			}
		})
	}
}
