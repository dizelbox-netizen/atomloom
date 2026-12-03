package backtest

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func TestBasketDataRejectsMalformedObservationsBeforeEvaluation(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		change     func(*BasketStock)
	}{
		{"empty ticker", "invalid_ticker", func(s *BasketStock) { s.Ticker = "" }},
		{"whitespace ticker", "invalid_ticker", func(s *BasketStock) { s.Ticker = " A" }},
		{"negative lot", "missing_or_invalid_lot", func(s *BasketStock) { s.Lot = -1 }},
		{"negative warmup", "negative_warmup", func(s *BasketStock) { s.WarmupBars = -1 }},
		{"partial AI", "ai_length_mismatch", func(s *BasketStock) { s.AI = []float64{0} }},
		{"negative interval", "unsupported_interval", func(s *BasketStock) { s.IntervalMinutes = -1 }},
		{"zero time", "zero_timestamp", func(s *BasketStock) { s.Candles[0].Begin = time.Time{} }},
		{"NaN close", "invalid_hlc", func(s *BasketStock) { s.Candles[1].Close = math.NaN() }},
		{"infinite high", "invalid_hlc", func(s *BasketStock) { s.Candles[1].High = math.Inf(1) }},
		{"zero low", "invalid_hlc", func(s *BasketStock) { s.Candles[1].Low = 0 }},
		{"negative open", "invalid_open", func(s *BasketStock) { s.Candles[1].Open = -1 }},
		{"NaN open", "invalid_open", func(s *BasketStock) { s.Candles[1].Open = math.NaN() }},
		{"open outside range", "invalid_open", func(s *BasketStock) { s.Candles[1].Open = 120 }},
		{"overlap", "overlapping_bars", func(s *BasketStock) { s.IntervalMinutes = 5 }},
		{"subminute", "unaligned_minute_timestamp", func(s *BasketStock) { s.Candles[2].Begin = s.Candles[2].Begin.Add(time.Second) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := dataContractStocks()
			tc.change(&s[0])
			called := 0
			r := RunBasket(dataCountingStrategy{called: &called}, s, entryCausalParams())
			if r.InputAudit.Status != "REJECTED" || r.InputAudit.FailureCodes[tc.code] == 0 || r.Full.InputError == "" || called != 0 || r.Cash != 10000 || r.Dates != 0 {
				t.Fatalf("invalid inputs reached strategy or lost reason: calls=%d audit=%+v report=%+v", called, r.InputAudit, r.Full)
			}
		})
	}
}

type dataCountingStrategy struct{ called *int }

func (s dataCountingStrategy) Signal([]float64) (strategy.Signal, string) {
	*s.called++
	return strategy.Buy, ""
}

func TestBasketDataRejectsInvalidEconomicsAndInitialCapital(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		change     func(*BasketParams)
	}{
		{"NaN capital", "invalid_initial_capital", func(p *BasketParams) { p.Initial = math.NaN() }},
		{"negative capital", "invalid_initial_capital", func(p *BasketParams) { p.Initial = -1 }},
		{"infinite fee", "invalid_cost_model", func(p *BasketParams) { p.Cost.CommissionPct = math.Inf(1) }},
		{"negative spread", "invalid_cost_model", func(p *BasketParams) { p.Cost.SpreadPct = -.1 }},
		{"negative slippage", "invalid_cost_model", func(p *BasketParams) { p.Cost.SlippagePct = -.1 }},
		{"excess spread", "invalid_cost_model", func(p *BasketParams) { p.Cost.SpreadPct, p.Cost.SlippagePct = .6, .4 }},
		{"NaN bias", "invalid_price_bias", func(p *BasketParams) { p.BuyBias = math.NaN() }},
		{"negative sell bias", "invalid_price_bias", func(p *BasketParams) { p.SellBias = -.01 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := entryCausalParams()
			tc.change(&p)
			r := RunBasket(entryOnceCausal{}, dataContractStocks(), p)
			if r.InputAudit.FailureCodes[tc.code] != 1 || r.EntryExecution.Filled != 0 || !finiteBasketValue(r.Cash) {
				t.Fatalf("invalid model passed: %+v", r)
			}
		})
	}
}

func TestBasketDataValidTapePreservesHandCalculatedCapitalAndSourceOrder(t *testing.T) {
	s := dataContractStocks()
	before := append([]moex.Candle(nil), s[0].Candles...)
	r := RunBasket(entryOnceCausal{}, s, entryCausalParams())
	if r.InputAudit.FatalCount != 0 || r.InputAudit.Rows != 3 || r.InputAudit.EconomicsValidated || r.Full.InputError != "" || r.Cash != 9000 || r.Full.Capital != 10100 || !reflect.DeepEqual(before, s[0].Candles) {
		t.Fatalf("valid arithmetic/order changed or was overclaimed: %+v", r)
	}
}

func TestBasketDataUnknownIntervalNeverBecomesInferredMetadata(t *testing.T) {
	s := dataContractStocks()
	s[0].IntervalMinutes = 0
	a := ValidateBasketInputs(s, entryCausalParams())
	if a.FatalCount != 0 || a.ObservationCodes["unknown_interval"] != 1 || a.EconomicsValidated || s[0].IntervalMinutes != 0 || len(a.Unverified) < 5 {
		t.Fatalf("unknown observations were repaired/attested: %+v", a)
	}
}

func TestBasketDataGapCountsAreObservationsWithoutInventingCalendar(t *testing.T) {
	s := dataContractStocks()
	s[0].Candles[2].Begin = s[0].Candles[2].Begin.Add(5 * time.Minute)
	a := ValidateBasketInputs(s, entryCausalParams())
	if a.FatalCount != 0 || a.ObservationCodes["observed_time_gap"] != 1 || a.MissingMinuteSlots["A"] != 5 || a.EconomicsValidated {
		t.Fatalf("observed gaps were misclassified: %+v", a)
	}
}

func TestBasketDataMissingOpenRetainsExplicitUnavailableObservation(t *testing.T) {
	s := dataContractStocks()
	s[0].Candles[1].Open = 0
	r := RunBasket(entryOnceCausal{}, s, entryCausalParams())
	if r.InputAudit.FatalCount != 0 || r.InputAudit.ObservationCodes["missing_open"] != 1 || r.EntryExecution.Filled != 0 || r.Cash != 10000 {
		t.Fatalf("missing open became invalid fill or disappeared: %+v", r)
	}
}

func TestBasketDataFinalVolumeCannotBecomeOpeningHindsightFilter(t *testing.T) {
	a, b := dataContractStocks(), dataContractStocks()
	b[0].Candles[1].Volume = 0
	p := entryCausalParams()
	p.EntryJournal = true
	ra, rb := RunBasket(entryOnceCausal{}, a, p), RunBasket(entryOnceCausal{}, b, p)
	if !reflect.DeepEqual(ra.EntryEvents, rb.EntryEvents) || rb.InputAudit.ObservationCodes["zero_observed_volume"] != 1 || rb.InputAudit.EconomicsValidated {
		t.Fatalf("unavailable opening volume changed opening execution: %+v %+v", ra, rb)
	}
}

func TestBasketDataMixedClocksCannotExposeFutureClose(t *testing.T) {
	for _, minutes := range []int{1, 5} {
		s := dataContractStocks()
		s[0].IntervalMinutes = 5
		for i := range s[0].Candles {
			s[0].Candles[i].Begin = s[0].Candles[0].Begin.Add(time.Duration(i) * 5 * time.Minute)
		}
		other := dataContractStocks()[0]
		other.Ticker, other.IntervalMinutes = "B", minutes
		for i := range other.Candles {
			other.Candles[i].Begin = s[0].Candles[0].Begin.Add(time.Duration(1+i*minutes) * time.Minute)
		}
		s = append(s, other)
		r := RunBasket(entryOnceCausal{}, s, entryCausalParams())
		if r.InputAudit.FailureCodes["incompatible_candle_clocks"] == 0 || r.EntryExecution.Filled != 0 {
			t.Fatalf("mixed/asynchronous candle clock was accepted: %+v", r)
		}
	}
}

func TestBasketDataClockUsesInstantsAcrossEquivalentTimeZones(t *testing.T) {
	s := dataContractStocks()
	b := dataContractStocks()[0]
	b.Ticker = "B"
	for i := range b.Candles {
		b.Candles[i].Begin = b.Candles[i].Begin.UTC()
	}
	a := ValidateBasketInputs(append(s, b), entryCausalParams())
	if a.FatalCount != 0 {
		t.Fatalf("equivalent instants were treated as incompatible clocks: %+v", a)
	}
}

func TestBasketDataRejectedJSONHasReasonsAndNullFinancialMetrics(t *testing.T) {
	s := dataContractStocks()
	s[0].Lot = 0
	r := RunBasket(entryOnceCausal{}, s, entryCausalParams())
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Full map[string]interface{}
		Cash float64
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"Capital", "TotalRetPct", "BuyHoldPct", "WinRate", "MaxDrawdown", "ProfitFactor", "Sharpe", "Calmar"} {
		value, exists := v.Full[key]
		if !exists || value != nil {
			t.Fatalf("rejected simulation invented metric %s: %s", key, raw)
		}
	}
	if v.Full["InputError"] == "" || v.Full["InputError"] == nil || v.Cash != 10000 {
		t.Fatalf("rejection/cash absent: %s", raw)
	}
}

func TestBasketDataIssueExamplesAreBoundedWithoutLosingCounts(t *testing.T) {
	s := dataContractStocks()
	at := s[0].Candles[0].Begin
	s[0].Candles = nil
	for i := 0; i < 100; i++ {
		c := entryCausalCandle(at.Add(time.Duration(i)*time.Minute), 100, 100)
		c.Volume = -1
		s[0].Candles = append(s[0].Candles, c)
	}
	a := ValidateBasketInputs(s, entryCausalParams())
	if a.FatalCount != 100 || a.FailureCodes["negative_volume"] != 100 || len(a.Examples) != 64 || !a.ExamplesTruncated {
		t.Fatalf("bounded examples lost issue counts: %+v", a)
	}
}

func TestBasketDataSignalCacheCannotEvaluateRejectedInput(t *testing.T) {
	s := dataContractStocks()
	s[0].Candles[0].Volume = -1
	p := entryCausalParams()
	c := PrecomputeSignals(strategy.NewSet(strategy.SetConfig{}), s, p)
	if c == nil || c.InputError == "" || len(c.ByTk) != 0 {
		t.Fatalf("invalid tape reached signal precomputation: %+v", c)
	}
	p.Signals = c
	r := RunBasket(entryOnceCausal{}, dataContractStocks(), p)
	if r.Full.InputError == "" || r.InputAudit.FailureCodes["rejected_signal_cache"] != 1 {
		t.Fatalf("rejected cache was silently used: %+v", r)
	}
}

func TestBasketDataPartialSignalCacheCannotMixWithRecomputation(t *testing.T) {
	p := entryCausalParams()
	p.Signals = &SignalCache{ByTk: map[string][]CachedBar{"A": {{Sig: 1}}}}
	r := RunBasket(entryOnceCausal{}, dataContractStocks(), p)
	if r.InputAudit.FailureCodes["cache_length_mismatch"] != 1 || r.EntryExecution.Filled != 0 {
		t.Fatalf("partial cache mixed old and new decisions: %+v", r)
	}
}

func TestBasketDataRejectedSignalDiagnosisPreservesCauseAndHasNoCandidates(t *testing.T) {
	s := dataContractStocks()
	s[0].Lot = 0
	r, pts := DiagnoseFull(strategy.NewSet(strategy.SetConfig{}), s, entryCausalParams(), 1)
	if len(pts) != 0 || len(r.Warn) != 1 || !strings.Contains(r.Warn[0], "missing_or_invalid_lot") {
		t.Fatalf("rejected input generated diagnostic candidates or lost cause: %+v", r)
	}
}
