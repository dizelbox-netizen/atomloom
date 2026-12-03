package backtest

import (
	"strings"
	"testing"
	"tradertip/internal/strategy"
)

type legacySingleProbe struct{ calls *int }

func (s legacySingleProbe) Signal([]float64) (strategy.Signal, string) {
	*s.calls++
	return strategy.Buy, "probe"
}

func TestLegacySingleRunCannotBypassInstrumentAndResearchDeclaration(t *testing.T) {
	calls := 0
	r := Run(legacySingleProbe{&calls}, dailyCandles(100, 1, 8), Params{Initial: 100000, OOSFrac: .25})
	if r.Full.InputError == "" || !strings.Contains(r.Full.InputError, "RunBasket") || calls != 0 || len(r.Trades) != 0 || r.Full.Trades != 0 {
		t.Fatalf("unbound legacy simulator still evaluates/executes or appears valid: full=%+v calls=%d trades=%d", r.Full, calls, len(r.Trades))
	}
	if r.OOS.InputError == "" {
		t.Fatal("invalid legacy input produced an apparently valid OOS")
	}
}
