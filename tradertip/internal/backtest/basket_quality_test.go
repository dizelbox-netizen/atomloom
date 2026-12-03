package backtest

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

func qualityHandCandles() []moex.Candle {
	at := time.Date(2026, 1, 12, 11, 0, 0, 0, time.FixedZone("MSK", 10800))
	var result []moex.Candle
	for i, price := range []float64{100, 110, 100} {
		result = append(result, moex.Candle{Begin: at.Add(time.Duration(i) * 5 * time.Minute), Open: price, High: price, Low: price, Close: price, Volume: 10000})
	}
	return result
}

func TestBasketQualityRoundTripFloorHandCalculation(t *testing.T) {
	cost := execution.CostModel{CommissionPct: .01}
	v, ok := BasketRoundTripCostFloor(cost, 0, 0)
	if !ok || math.Abs(v-(101.0/99-1)) > 1e-14 {
		t.Fatal("100 reference requires 101/99 gross price ratio", v)
	}
	for _, bias := range []float64{0, .002} {
		cost := execution.Default()
		floor, valid := BasketRoundTripCostFloor(cost, bias, bias)
		buy := cost.FillPrice(100*(1+bias), true)
		sell := cost.FillPrice(100*(1+floor)*(1-bias), false)
		if !valid || math.Abs(sell-cost.Commission(sell)-buy-cost.Commission(buy)) > 1e-10 {
			t.Fatal("two sided fees/bias did not reconcile", floor)
		}
	}
	if _, ok := BasketRoundTripCostFloor(execution.CostModel{SpreadPct: .6, SlippagePct: .4}, 0, 0); ok {
		t.Fatal("nonpositive sale proceeds accepted")
	}
	if _, ok := BasketRoundTripCostFloor(execution.CostModel{CommissionPct: math.NaN()}, 0, 0); ok {
		t.Fatal("NaN accepted")
	}
}

func TestBasketQualityRMSHandCalculationAndFlatNoTrade(t *testing.T) {
	cs := qualityHandCandles()
	at := cs[2].Begin.Add(5 * time.Minute)
	cfg := BasketQualityConfig{Rule: "cost_coverage", LookbackBars: 2, HorizonBars: 12, MinCoverage: 2}
	e := AssessBasketEntryQuality(cfg, "A", at, 5, cs, execution.Default(), 0, 0)
	if !e.Allowed || !e.Measured || e.Reason != "" || math.Abs(e.ReturnScale-math.Log(1.1)*math.Sqrt(12)) > 1e-14 || !e.ObservationThrough.Equal(at) {
		t.Fatal("manual RMS does not match", e)
	}
	for i := range cs {
		cs[i].Close = 100
	}
	e = AssessBasketEntryQuality(cfg, "A", at, 5, cs, execution.Default(), 0, 0)
	if e.Allowed || !e.Measured || e.ReturnScale != 0 || e.Reason != "insufficient_cost_coverage" {
		t.Fatal("flat prices passed the cost screen", e)
	}
	e = AssessBasketEntryQuality(cfg, "A", at, 5, cs, execution.CostModel{}, 0, 0)
	if e.Allowed || e.Reason != "positive_cost_floor_required" {
		t.Fatal("missing model cost became free trading", e)
	}
}

func TestBasketQualityRejectsFutureGapsAndSessionChanges(t *testing.T) {
	cfg := BasketQualityConfig{Rule: "cost_coverage", LookbackBars: 2, HorizonBars: 12, MinCoverage: 2}
	for _, mutate := range []func([]moex.Candle){
		func(c []moex.Candle) { c[2].Begin = c[2].Begin.Add(time.Minute) },
		func(c []moex.Candle) { c[1].Begin = c[1].Begin.Add(-time.Minute) },
		func(c []moex.Candle) { c[0].Begin = c[0].Begin.Add(-24 * time.Hour) },
		func(c []moex.Candle) { c[1].Close = math.NaN() },
		func(c []moex.Candle) { c[1].Close = 0 },
	} {
		cs := qualityHandCandles()
		at := cs[2].Begin.Add(5 * time.Minute)
		mutate(cs)
		e := AssessBasketEntryQuality(cfg, "A", at, 5, cs, execution.Default(), 0, 0)
		if e.Allowed || e.Measured || e.Reason == "" {
			t.Fatal("invalid or unclosed data generated a measured opportunity", e)
		}
	}
}

func TestBasketQualityControlsAreDeterministicAndOutcomeFree(t *testing.T) {
	cfg := BasketQualityConfig{Rule: "thin_control", KeepPermille: 500, Seed: 20261104}
	at := qualityHandCandles()[0].Begin
	allowed := 0
	for i := 0; i < 1000; i++ {
		time := at.Add(time.Duration(i) * time.Minute)
		a := AssessBasketEntryQuality(cfg, "A", time, 0, nil, execution.CostModel{}, 0, 0)
		b := AssessBasketEntryQuality(cfg, "A", time, 5, qualityHandCandles(), execution.Default(), .1, .2)
		if !reflect.DeepEqual(a, b) {
			t.Fatal("thinning depended on prices/outcomes", a, b)
		}
		if a.Allowed {
			allowed++
		}
	}
	if allowed < 400 || allowed > 600 {
		t.Fatal("fixed seed thinning unexpectedly unbalanced", allowed)
	}
	e := AssessBasketEntryQuality(BasketQualityConfig{Rule: "no_trade"}, "A", at, 0, nil, execution.CostModel{}, 0, 0)
	if e.Allowed || e.Reason != "no_trade_control" {
		t.Fatal(e)
	}
}

func TestBasketQualityInvalidConfigRejectsBeforeStrategy(t *testing.T) {
	for _, cfg := range []BasketQualityConfig{
		{Rule: "future_profit"},
		{Rule: "cost_coverage", LookbackBars: 1, HorizonBars: 12, MinCoverage: 2},
		{Rule: "cost_coverage", LookbackBars: 24, HorizonBars: 12, MinCoverage: math.NaN()},
		{Rule: "thin_control", KeepPermille: 1000},
		{Rule: "no_trade", MinCoverage: 2},
	} {
		p := entryCausalParams()
		p.EntryQuality = &cfg
		called := 0
		r := RunBasket(dataCountingStrategy{called: &called}, dataContractStocks(), p)
		if r.Full.InputError == "" || called != 0 || r.InputAudit.FailureCodes["invalid_long_only_entry_quality"] == 0 {
			t.Fatal("malformed gate reached strategy", cfg, r.InputAudit)
		}
	}
	p := entryCausalParams()
	p.EntryQuality = &BasketQualityConfig{Rule: "no_trade"}
	p.Short = true
	if ValidateBasketInputs(dataContractStocks(), p).FatalCount == 0 {
		t.Fatal("shorts bypassed the long-only screen")
	}
}

func TestBasketQualityPhysicalClockAndFuturePriceIsolation(t *testing.T) {
	var events []BasketQualityEvent
	for _, later := range []float64{100, 200} {
		fine := clockTape(20)
		for i := 5; i < 10; i++ {
			fine[i].Open, fine[i].High, fine[i].Low, fine[i].Close = 101, 101, 101, 101
		}
		for i := 15; i < 20; i++ {
			fine[i].Open, fine[i].High, fine[i].Low, fine[i].Close = later, later, later, later
		}
		p := clockParams()
		p.Cost = execution.Default()
		p.EntryQuality = &BasketQualityConfig{Rule: "cost_coverage", LookbackBars: 2, HorizonBars: 12, MinCoverage: 2}
		before, _ := json.Marshal(p)
		r := RunBasket(&clockControl{Buy: map[int]bool{3: true}}, []BasketStock{clockStock("A", fine)}, p)
		after, _ := json.Marshal(p)
		if r.Full.InputError != "" || r.EntryQuality == nil || len(r.EntryQuality.Events) != 1 || !r.EntryQuality.Events[0].Allowed || string(before) != string(after) {
			t.Fatal("clock or caller configuration changed", r.Full.InputError, r.EntryQuality)
		}
		e := r.EntryQuality.Events[0]
		if !e.At.Equal(fine[15].Begin) || e.HistoryBars != 3 {
			t.Fatal("minute data entered the source estimator", e)
		}
		events = append(events, e)
	}
	if !reflect.DeepEqual(events[0], events[1]) {
		t.Fatal("future physical price changed the gate", events)
	}
}

func TestBasketQualityCashControlAndProfileBinding(t *testing.T) {
	stocks, p := policyHandFixture(t)
	p.EntryQuality = &BasketQualityConfig{Rule: "no_trade"}
	profile, err := RegisterBasketResearch(policyHandControl{}, stocks, p)
	if err != nil {
		t.Fatal(err)
	}
	p.ResearchProfile = profile
	r := RunBasket(policyHandControl{}, stocks, p)
	if r.Full.InputError != "" || r.Cash != p.Initial || len(r.Trades) != 0 || len(r.Positions) != 0 || r.EntryQuality == nil || r.EntryQuality.Evaluated == 0 || r.EntryQuality.Allowed != 0 {
		t.Fatal("cash control traded or lost audit", r.Full.InputError, r.EntryQuality)
	}
	p.EntryQuality = &BasketQualityConfig{Rule: "thin_control", KeepPermille: 500, Seed: 1}
	if RunBasket(policyHandControl{}, stocks, p).Full.InputError == "" {
		t.Fatal("changed gate reused a research profile")
	}
	p.EntryQuality = nil
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "EntryQuality") {
		t.Fatal("disabled gate changed legacy JSON identity")
	}
}
