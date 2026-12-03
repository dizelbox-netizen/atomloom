package backtest

import (
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/intraday"
	"tradertip/internal/moex"
)

func basketVWAPWindowFixture() ([]BasketStock, BasketParams) {
	at := time.Date(2023, 2, 28, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at.Add(-24*time.Hour), 200, 200), entryCausalCandle(at, 100, 100),
		entryCausalCandle(at.Add(5*time.Minute), 110, 110), entryCausalCandle(at.Add(10*time.Minute), 110, 110)}
	cs[0].Volume = 1000
	for i := 1; i < len(cs); i++ {
		cs[i].Volume = 100
	}
	p := entryCausalParams()
	p.VWAPFilter = true
	p.EntryJournal = true
	return []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 5, Candles: cs}}, p
}

func TestBasketVWAPWindowResetsPriorDayAndMatchesSharedSource(t *testing.T) {
	stocks, p := basketVWAPWindowFixture()
	r := RunBasket(&clockControl{Buy: map[int]bool{3: true}}, stocks, p)
	if r.Full.InputError != "" || r.Admission.Scheduled != 1 || r.EntryExecution.Filled != 1 || len(r.Admission.Events) != 1 {
		t.Fatal(r.Full.InputError, r.Admission, r.EntryExecution)
	}
	e := r.Admission.Events[0]
	want := intraday.ProgramVWAP(stocks[0].Candles[:3], intraday.VWAPContext{IntervalMinutes: 5, AsOf: stocks[0].Candles[3].Begin, Ticker: "A"})
	if e.VWAP == nil || !reflect.DeepEqual(*e.VWAP, want) || e.VWAP.Value != 105 || !e.DecisionAt.Equal(stocks[0].Candles[3].Begin) {
		t.Fatal("replay/live feature boundary differs", e, want)
	}
	for _, entry := range r.EntryEvents {
		if entry.Reason == "filled" && entry.ExecutionBarBegin.Before(e.DecisionAt) {
			t.Fatal("fill preceded closed VWAP", entry)
		}
	}
	if math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 {
		t.Fatal("money did not reconcile", r.Accounting)
	}
}

func TestBasketVWAPWindowIncompleteUnknownClockAndNoVolumeRefuse(t *testing.T) {
	for _, name := range []string{"missing_start", "clock", "zero_volume"} {
		t.Run(name, func(t *testing.T) {
			stocks, p := basketVWAPWindowFixture()
			count := 3
			switch name {
			case "missing_start":
				stocks[0].Candles = append(stocks[0].Candles[:1:1], stocks[0].Candles[2:]...)
				count = 2
			case "clock":
				stocks[0].IntervalMinutes = 0
			case "zero_volume":
				for i := 1; i < len(stocks[0].Candles); i++ {
					stocks[0].Candles[i].Volume = 0
				}
			}
			r := RunBasket(&clockControl{Buy: map[int]bool{count: true}}, stocks, p)
			if r.Full.InputError != "" || r.Admission.Rejected["vwap_unavailable"] != 1 || len(r.Admission.Events) != 1 || r.Admission.Events[0].VWAP == nil || r.Admission.Events[0].Detail == "" || r.EntryExecution.Filled != 0 || r.Cash != p.Initial || r.Accounting.Turnover != 0 {
				t.Fatal("missing reference reached execution", r.Full.InputError, r.Admission, r.EntryExecution, r.Cash)
			}
		})
	}
}

func TestBasketVWAPWindowSignalClockSurvivesMinuteExecutionAndCache(t *testing.T) {
	fine := clockTape(15)
	for i := 5; i < len(fine); i++ {
		fine[i] = entryCausalCandle(fine[i].Begin, 110, 110)
		fine[i].Volume = 100
	}
	stocks := []BasketStock{clockStock("A", fine)}
	p := clockParams()
	p.VWAPFilter = true
	direct := RunBasket(&clockControl{Buy: map[int]bool{2: true}}, stocks, p)
	p.Signals = PrecomputeSignals(&clockControl{Buy: map[int]bool{2: true}}, stocks, p)
	cached := RunBasket(&clockControl{Buy: map[int]bool{2: true}}, stocks, p)
	if direct.Full.InputError != "" || cached.Full.InputError != "" || direct.Admission.Scheduled != 1 || direct.EntryExecution.Filled != 1 || !reflect.DeepEqual(direct.Admission, cached.Admission) {
		t.Fatal("clock/cache changed VWAP admission", direct.Full.InputError, cached.Full.InputError, direct.Admission, cached.Admission)
	}
	e := direct.Admission.Events[0]
	if e.VWAP == nil || e.VWAP.Bars != 2 || e.VWAP.Value != 105 || e.VWAP.IntervalMinutes != 5 || e.VWAP.Through != fine[10].Begin.UTC() {
		t.Fatal("physical minute windows leaked into source feature", e)
	}
}

func TestBasketVWAPWindowExistingShortPathCannotBypassMissingReference(t *testing.T) {
	// Exercising the inherited diagnostic branch does not enable shorts in any
	// research protocol, runtime account or approved strategy.
	stocks, p := basketVWAPWindowFixture()
	stocks[0].Candles = append(stocks[0].Candles[:1:1], stocks[0].Candles[2:]...)
	p.Short = true
	r := RunBasket(&clockControl{Sell: map[int]bool{2: true}}, stocks, p)
	if r.Full.InputError != "" || r.Admission.Rejected["vwap_unavailable"] != 1 || len(r.Admission.Events) != 1 ||
		r.Admission.Events[0].Side != "short" || r.Admission.Events[0].Detail != "vwap_window_incomplete" || r.EntryExecution.Filled != 0 || r.Cash != p.Initial {
		t.Fatal("existing branch bypassed missing VWAP", r.Full.InputError, r.Admission, r.EntryExecution)
	}
}
