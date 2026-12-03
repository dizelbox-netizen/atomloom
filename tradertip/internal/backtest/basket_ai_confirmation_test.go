package backtest

import "testing"

func TestBasketAIConfirmationOnlyScreensTechnicalEntries(t *testing.T) {
	for _, tc := range []struct {
		name, refusal string
		buy, admitted bool
		scores        []float64
	}{
		{name: "missing score", buy: true, refusal: "ai_confirmation_unavailable"},
		{name: "zero score", buy: true, scores: []float64{0, .9, .9}, refusal: "ai_confirmation_unavailable"},
		{name: "below threshold", buy: true, scores: []float64{.64, .9, .9}, refusal: "ai_confirmation_below_minimum"},
		{name: "confirmed", buy: true, scores: []float64{.65, 0, 0}, admitted: true},
		{name: "no technical signal", scores: []float64{.9, .9, .9}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := clockParams()
			p.AIConfirmationMin = .65
			s := clockStock("A", clockTape(15))
			s.AI = tc.scores
			ind := &clockControl{Buy: map[int]bool{1: tc.buy}, Sell: map[int]bool{2: true}}
			r := clockRun(t, ind, []BasketStock{s}, p)
			if (r.EntryExecution.Filled == 1) != tc.admitted || (len(r.Clock.Orders) == 1) != tc.admitted {
				t.Fatal("unexpected entry admission", r.Admission, r.Clock.Orders)
			}
			if tc.refusal != "" && r.Admission.Rejected[tc.refusal] != 1 {
				t.Fatal("missing refusal reason", r.Admission.Rejected)
			}
			if tc.admitted && (len(r.Trades) != 1 || len(r.Positions) != 0) {
				t.Fatal("a missing later score disabled the technical exit", r.ExitExecution)
			}
		})
	}
	p := clockParams()
	p.AIConfirmationMin, p.AIScoreMin = .65, .7
	if r := RunBasket(&clockControl{}, []BasketStock{clockStock("A", clockTape(15))}, p); r.InputAudit.FailureCodes["invalid_ai_confirmation"] != 1 {
		t.Fatal("confirmation combined with standalone AI entries", r.InputAudit)
	}
}
