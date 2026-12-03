package backtest

import (
	"reflect"
	"testing"

	"tradertip/internal/sessionstrategy"
)

func TestBasketCompatibilityVW2WarnsBeforeSimulationWithoutChangingRisk(t *testing.T) {
	s, err := sessionstrategy.NewVWAPReversion(sessionstrategy.DefaultVWAPReversionConfig())
	if err != nil {
		t.Fatal(err)
	}
	p := entryCausalParams()
	p.MaxHoldBars, p.TrendBars, p.RVOLMin = 12, 20, .7
	before := p
	a := AssessBasketCompatibility(s, p)
	if a.Blocked || !a.ReviewRequired || a.Profile == nil || len(a.Issues) != 2 || a.Issues[0].Code != "countertrend_long_with_sma_direction_gate" || a.Issues[1].Code != "strategy_and_engine_rvol_definitions_differ" || !reflect.DeepEqual(before, p) {
		t.Fatal("VW2 preset conflict hidden or parameters changed", a, p)
	}
	if p.TrendBars != 20 || p.RVOLMin != .7 || !reflect.DeepEqual(p.Risk, before.Risk) {
		t.Fatal("review changed filters or financial limits")
	}
}

func TestBasketCompatibilityAllReversionInteractionsAreReviewOnly(t *testing.T) {
	s, _ := sessionstrategy.NewVWAPReversion(sessionstrategy.DefaultVWAPReversionConfig())
	p := entryCausalParams()
	p.MaxHoldBars, p.TrendBars, p.RVOLMin, p.MarketRegimeGate = 12, 20, .7, 1
	p.MomentumGate, p.VWAPFilter, p.AvoidSideways = true, true, true
	a := AssessBasketCompatibility(s, p)
	if a.Blocked || !a.ReviewRequired || len(a.Issues) != 6 {
		t.Fatal("missing interactions", a)
	}
	for _, issue := range a.Issues {
		if issue.Severity != "review" || len(issue.Fields) != 1 {
			t.Fatal("warning was treated as proof of universal contradiction", issue)
		}
	}
}

func TestBasketCompatibilityExistingExecutionContractStillBlocks(t *testing.T) {
	for _, name := range []string{"short", "leverage", "profit_floor", "holding_limit"} {
		t.Run(name, func(t *testing.T) {
			s, stocks, p := basketVWAPFixture(t)
			switch name {
			case "short":
				p.Short = true
			case "leverage":
				p.Leverage = 1
			case "profit_floor":
				p.MinExitProfit = .01
			case "holding_limit":
				p.MaxHoldBars = 0
			}
			a := AssessBasketCompatibility(s, p)
			r := RunBasket(s, stocks, p)
			if !a.Blocked || len(a.Issues) == 0 || a.Issues[0].Severity != "block" || !reflect.DeepEqual(a, r.Compatibility) || r.Full.InputError == "" || r.EntryExecution.Filled != 0 || r.Cash != p.Initial {
				t.Fatal("hard contract bypassed", a, r.Full.InputError)
			}
		})
	}
}

func TestBasketCompatibilityProfilesAndLegacyParametersStayDetached(t *testing.T) {
	s, _ := sessionstrategy.NewVWAPReversion(sessionstrategy.DefaultVWAPReversionConfig())
	p := entryCausalParams()
	p.MaxHoldBars = 12
	a := AssessBasketCompatibility(s, p)
	a.Profile.CountertrendLong = false
	a.Profile.RelativeVolume = "mutated returned copy"
	b := AssessBasketCompatibility(s, p)
	if b.Blocked || b.ReviewRequired || !b.Profile.CountertrendLong || b.Profile.RelativeVolume == a.Profile.RelativeVolume {
		t.Fatal("returned review can mutate strategy semantics", b)
	}
	legacy := AssessBasketCompatibility(entryOnceCausal{}, p)
	if legacy.Blocked || legacy.ReviewRequired || legacy.Profile != nil || len(legacy.Issues) != 0 {
		t.Fatal("legacy strategy acquired invented semantics", legacy)
	}
}
