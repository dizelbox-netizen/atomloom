package main

import (
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/moex"
)

func behaviorFixturePassport(at time.Time) *behavior.StockBehavior {
	return &behavior.StockBehavior{Ticker: "SBER", Days: 300, First: at.AddDate(-2, 0, 0), Last: at.AddDate(0, 0, -1), Gaps: make([]behavior.GapStat, 7)}
}

func behaviorFixtureBars(at time.Time, days int, last float64) []moex.Candle {
	out := make([]moex.Candle, 0, days)
	for i := days - 1; i >= 0; i-- {
		begin := at.AddDate(0, 0, -i).Add(-5 * time.Minute)
		close := 100.0
		if i == 0 {
			close = last
		}
		out = append(out, moex.Candle{Begin: begin, Open: 100, High: math.Max(100, close) + 1, Low: math.Min(100, close) - 1, Close: close, Volume: 1000})
	}
	return out
}

func TestBehaviorRegressionNewDayClearsNeutralPrior(t *testing.T) {
	at := behNow()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(at)})
	e.behDay = at.AddDate(0, 0, -1).Format("2006-01-02")
	e.behPriors["SBER"] = behavior.Prior{VetoLong: true}
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 100)}, at)
	if p := e.behPriors["SBER"]; p.VetoLong || p.VetoShort || p.MinScoreAdd != 0 {
		t.Fatal("a neutral new day retained a previous prior")
	}
}

func TestBehaviorRegressionRetriesAfterMissingFirstObservation(t *testing.T) {
	at := behNow()
	sb := behaviorFixturePassport(at)
	sb.Drawdowns = []behavior.DDStat{{Bucket: 1, N: 100, Stable: true, Up5: .2}}
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": sb})
	e.behaviorUpdate(nil, at)
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 21, 90)}, at.Add(time.Second))
	if !e.behPriors["SBER"].VetoLong {
		t.Fatal("missing early data suppressed all subsequent updates today")
	}
}

func TestBehaviorRegressionReevaluatesChangedIntradayContext(t *testing.T) {
	at := behNow()
	sb := behaviorFixturePassport(at)
	sb.Drawdowns = []behavior.DDStat{{Bucket: 1, N: 100, Stable: true, Up5: .2}}
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": sb})
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 21, 100)}, at)
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 21, 90)}, at.Add(time.Second))
	if !e.behPriors["SBER"].VetoLong {
		t.Fatal("a changing context was frozen at the first observation")
	}
}

func TestBehaviorRegressionFutureSuffixCannotChangeContext(t *testing.T) {
	at := behNow()
	bars := behaviorFixtureBars(at, 2, 100)
	before, ok := behaviorDayCtx(bars, at)
	if !ok {
		t.Fatal("invalid fixture")
	}
	future := behaviorFixtureBars(at.AddDate(0, 0, 1), 1, 10)[0]
	after, ok := behaviorDayCtx(append(bars, future), at)
	if !ok || !reflect.DeepEqual(before, after) {
		t.Fatal("future candle changed the historical context")
	}
}

func TestBehaviorRegressionFormingCandleCannotChangeContext(t *testing.T) {
	at := behNow()
	bars := behaviorFixtureBars(at, 2, 100)
	before, ok := behaviorDayCtx(bars, at)
	if !ok {
		t.Fatal("invalid fixture")
	}
	forming := moex.Candle{Begin: at.Add(-time.Minute), Open: 100, High: 101, Low: 49, Close: 50, Volume: 100}
	after, ok := behaviorDayCtx(append(bars, forming), at)
	if !ok || !reflect.DeepEqual(before, after) {
		t.Fatal("unknown final close of a forming candle changed the context")
	}
}

func TestBehaviorRegressionNilPassportDoesNotPanic(t *testing.T) {
	defer func() {
		if recover() != nil {
			t.Fatal("nil passport crashed the trading cycle")
		}
	}()
	at := behNow()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": nil})
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 90)}, at)
	if p := e.behPriors["SBER"]; !p.VetoLong || !p.VetoShort {
		t.Fatal("invalid passport silently removed the entry constraint")
	}
}

func TestBehaviorRegressionLaterPassportCannotAuthorizeHistoricalContext(t *testing.T) {
	at := behNow()
	sb := behaviorFixturePassport(at)
	sb.Last = at.AddDate(0, 0, 1)
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": sb})
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 100)}, at)
	if p := e.behPriors["SBER"]; !p.VetoLong || !p.VetoShort {
		t.Fatal("a passport fitted on later data was accepted historically")
	}
}

func TestBehaviorRegressionInvalidOHLCVDoesNotProduceContext(t *testing.T) {
	at := behNow()
	bars := behaviorFixtureBars(at, 2, 100)
	bars[1].Open = math.NaN()
	if _, ok := behaviorDayCtx(bars, at); ok {
		t.Fatal("invalid source numbers produced a context")
	}
}

func TestBehaviorRegressionResearchRulesRequireIndependentBrokerRelease(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(behNow())})
	if e.checkEntryRelease(time.Now(), Action{Ticker: "SBER", IsBuy: true}) == nil {
		t.Fatal("learned behavior rules bypassed independent release")
	}
}
