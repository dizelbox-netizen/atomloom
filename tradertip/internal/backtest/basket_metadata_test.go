package backtest

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/strategy"
)

func metadataDeclaredFixture(t *testing.T, change func(*marketmeta.Declaration)) *marketmeta.Snapshot {
	t.Helper()
	at := dataContractStocks()[0].Candles[0].Begin
	d := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 1, Tick: "0.01",
		KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.Add(time.Hour)}
	if change != nil {
		change(&d)
	}
	raw, _ := json.Marshal(d)
	s, err := marketmeta.Declared(raw, at.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBasketMetadataDeclaredCoverageKeepsArithmeticWithoutAuthority(t *testing.T) {
	s := dataContractStocks()
	p := entryCausalParams()
	base := RunBasket(entryOnceCausal{}, s, p)
	s[0].Metadata = []*marketmeta.Snapshot{metadataDeclaredFixture(t, nil)}
	p.RequireMetadataCoverage = true
	r := RunBasket(entryOnceCausal{}, s, p)
	m := r.InputAudit.Metadata
	if r.Full.InputError != "" || r.Cash != base.Cash || r.Full.Capital != base.Full.Capital || !reflect.DeepEqual(r.Positions, base.Positions) || m == nil || m.CoveredBars != 3 || m.UncoveredBars != 0 || !m.DeclaredCoverageOnly || m.SourceIndependentlyAttested || r.InputAudit.EconomicsValidated {
		t.Fatalf("declared coverage failed or overclaimed: %+v", r)
	}
}

func TestBasketMetadataCurrentCannotBecomeHistoricalOrFutureRule(t *testing.T) {
	at := dataContractStocks()[0].Candles[0].Begin
	raw := []byte(`{"securities":{"columns":["SECID","LOTSIZE","MINSTEP"],"data":[["A",1,0.01]]}}`)
	current, err := marketmeta.Current(raw, "A", at, at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, future := range []bool{false, true} {
		s := dataContractStocks()
		if future {
			for i := range s[0].Candles {
				s[0].Candles[i].Begin = s[0].Candles[i].Begin.Add(24 * time.Hour)
			}
		}
		s[0].Metadata = []*marketmeta.Snapshot{current}
		r := RunBasket(entryOnceCausal{}, s, entryCausalParams())
		code := "metadata_not_known_at_bar"
		if future {
			code = "metadata_current_has_no_period"
		}
		if r.InputAudit.FailureCodes[code] != 3 || r.Dates != 0 || r.EntryExecution.Filled != 0 {
			t.Fatalf("current observation extrapolated: %+v", r)
		}
	}
}

func TestBasketMetadataRequiresDeclaredKnownWholeIntervals(t *testing.T) {
	for _, tc := range []struct {
		code   string
		change func(*marketmeta.Declaration)
	}{
		{"metadata_not_known_at_bar", func(d *marketmeta.Declaration) { d.KnownAt = d.EffectiveFrom.Add(time.Hour) }},
		{"metadata_period_uncovered", func(d *marketmeta.Declaration) { d.EffectiveUntil = d.EffectiveFrom.Add(30 * time.Second) }},
		{"metadata_lot_mismatch", func(d *marketmeta.Declaration) { d.Lot = 10 }},
		{"metadata_price_off_tick_grid", func(d *marketmeta.Declaration) { d.Tick = "0.3" }},
	} {
		t.Run(tc.code, func(t *testing.T) {
			s := dataContractStocks()
			s[0].Metadata = []*marketmeta.Snapshot{metadataDeclaredFixture(t, tc.change)}
			r := RunBasket(entryOnceCausal{}, s, metadataRequiredLegacyParams())
			if r.InputAudit.FailureCodes[tc.code] == 0 || r.Dates != 0 || r.Cash != 10000 {
				t.Fatalf("invalid period reached execution: %+v", r)
			}
		})
	}
	s := dataContractStocks()
	s[0].IntervalMinutes = 0
	s[0].Metadata = []*marketmeta.Snapshot{metadataDeclaredFixture(t, nil)}
	r := RunBasket(entryOnceCausal{}, s, metadataRequiredLegacyParams())
	if r.InputAudit.FailureCodes["metadata_interval_unknown"] != 1 {
		t.Fatalf("candle interval inferred despite strict coverage: %+v", r.InputAudit)
	}
}

func TestBasketMetadataRejectsDuplicateAmbiguousAndWrongInstrumentRecords(t *testing.T) {
	a := metadataDeclaredFixture(t, nil)
	b := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) { d.Tick = "0.1" })
	other := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) { d.Ticker = "B" })
	for _, tc := range []struct {
		code string
		list []*marketmeta.Snapshot
	}{
		{"metadata_duplicate_record", []*marketmeta.Snapshot{a, a}},
		{"metadata_ambiguous_period", []*marketmeta.Snapshot{a, b}},
		{"metadata_instrument_mismatch", []*marketmeta.Snapshot{other}},
		{"metadata_instrument_mismatch", []*marketmeta.Snapshot{nil}},
	} {
		s := dataContractStocks()
		s[0].Metadata = tc.list
		r := RunBasket(entryOnceCausal{}, s, entryCausalParams())
		if r.InputAudit.FailureCodes[tc.code] == 0 || r.Dates != 0 {
			t.Fatalf("ambiguous/wrong evidence accepted: %+v", r.InputAudit)
		}
	}
}

func TestBasketMetadataAdjacentPeriodsAndFutureDeclarationsStayCausal(t *testing.T) {
	at := dataContractStocks()[0].Candles[0].Begin
	a := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) { d.EffectiveUntil = at.Add(time.Minute) })
	b := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) { d.EffectiveFrom = at.Add(time.Minute) })
	future := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) { d.KnownAt = at.Add(time.Hour); d.Tick = "0.3" })
	s := dataContractStocks()
	s[0].Metadata = []*marketmeta.Snapshot{b, a, future}
	r := RunBasket(entryOnceCausal{}, s, metadataRequiredLegacyParams())
	if r.Full.InputError != "" || r.InputAudit.Metadata.CoveredBars != 3 || r.Full.Capital != 10100 {
		t.Fatalf("future rule changed historical execution or adjacent intervals overlapped: %+v", r)
	}
}

func TestBasketMetadataDisjointPeriodsKeepCandleDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name      string
		published time.Duration
		tick      string
		covered   int
		failures  map[string]int
	}{
		{"crosses gap", -time.Minute, "0.01", 2, map[string]int{"metadata_period_uncovered": 1}},
		{"later evidence affects the gap diagnostic", 3 * time.Minute, "0.01", 1, map[string]int{"metadata_not_known_at_bar": 2}},
		{"new price grid", -time.Minute, "0.3", 1, map[string]int{"metadata_period_uncovered": 1, "metadata_price_off_tick_grid": 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stocks := dataContractStocks()
			at := stocks[0].Candles[0].Begin
			stocks[0].Candles[2] = entryCausalCandle(at.Add(2*time.Minute), 100, 100)
			first := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
				d.EffectiveUntil = at.Add(90 * time.Second)
			})
			later := metadataDeclaredFixture(t, func(d *marketmeta.Declaration) {
				d.EffectiveFrom = at.Add(2 * time.Minute)
				d.KnownAt = at.Add(tc.published)
				d.Tick = tc.tick
			})
			stocks[0].Metadata = []*marketmeta.Snapshot{later, first}
			audit := ValidateBasketInputs(stocks, metadataRequiredLegacyParams())
			if !reflect.DeepEqual(audit.FailureCodes, tc.failures) ||
				audit.Metadata.CoveredBars != tc.covered || audit.Metadata.UncoveredBars != 3-tc.covered {
				t.Fatalf("unexpected metadata audit: %+v, coverage %+v", audit.FailureCodes, audit.Metadata)
			}
			if stocks[0].Metadata[0] != later || stocks[0].Metadata[1] != first {
				t.Fatal("coverage reordered source metadata")
			}
		})
	}
}

func TestBasketMetadataIdentityIsBoundToSignalCache(t *testing.T) {
	set := strategy.NewSet(strategy.SetConfig{})
	s, p := dataContractStocks(), metadataRequiredLegacyParams()
	s[0].Metadata = []*marketmeta.Snapshot{metadataDeclaredFixture(t, nil)}
	p.Signals = PrecomputeSignals(set, s, p)
	if p.Signals.InputError != "" {
		t.Fatal(p.Signals.InputError)
	}
	s[0].Metadata = []*marketmeta.Snapshot{metadataDeclaredFixture(t, func(d *marketmeta.Declaration) { d.Tick = "0.1" })}
	r := RunBasket(set, s, p)
	if r.InputAudit.FailureCodes["cache_data_mismatch"] != 1 {
		t.Fatalf("metadata replacement did not invalidate cache identity: %+v", r.InputAudit)
	}
}

func TestBasketMetadataStrictCoverageRejectsEmptyHistory(t *testing.T) {
	s := dataContractStocks()
	s[0].Candles = nil
	s[0].Metadata = []*marketmeta.Snapshot{metadataDeclaredFixture(t, nil)}
	r := RunBasket(entryOnceCausal{}, s, metadataRequiredLegacyParams())
	if r.InputAudit.FailureCodes["metadata_history_empty"] != 1 || r.Full.InputError == "" {
		t.Fatalf("empty history passed declared-coverage gate: %+v", r.InputAudit)
	}
}
