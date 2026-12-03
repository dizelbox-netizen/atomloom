package portfolio

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func fixture(t *testing.T) *State {
	t.Helper()
	c := DefaultConfig()
	c.MinTurnover = 0
	c.Commission = 0
	c.Slippage = 0
	s, err := New(c, map[string]Instrument{"A": {Lot: 10, Sector: "one"}, "B": {Lot: 1, Sector: "one"}})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 201; i++ {
		d := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format("2006-01-02")
		b := Bar{d, 100, 101, 99, 100, 1e7}
		if err = s.Step(d, map[string]Bar{"A": b, "B": b}); err != nil {
			t.Fatal(err)
		}
	}
	return s
}
func step(t *testing.T, s *State, day string, o, h, l, c float64) {
	t.Helper()
	b := Bar{day, o, h, l, c, 1e7}
	if err := s.Step(day, map[string]Bar{"A": b, "B": b}); err != nil {
		t.Fatal(err)
	}
}

func TestNextOpenLotsAndCash(t *testing.T) {
	s := fixture(t)
	step(t, s, "2025-07-21", 102, 104, 101, 103)
	if len(s.Fills) != 0 || len(s.Pending) == 0 {
		t.Fatal("close signal executed on same bar or absent")
	}
	step(t, s, "2025-07-22", 105, 107, 104, 106)
	if len(s.Fills) == 0 || s.Fills[0].Price != RUB(105) {
		t.Fatal("signal must execute at next open")
	}
	for _, f := range s.Fills {
		if f.Shares%s.Instruments[f.Ticker].Lot != 0 {
			t.Fatal("fractional lot")
		}
	}
	if s.Cash < 0 {
		t.Fatal("unfunded portfolio")
	}
	var value Money
	for _, p := range s.Positions {
		value += p.Mark * Money(p.Shares)
	}
	if s.equity() != s.Cash+value {
		t.Fatal("cash conservation")
	}
}

func TestGapAndEntryBarProtection(t *testing.T) {
	s := fixture(t)
	s.Pending = []Intent{{Ticker: "A", Buy: true, SignalDay: s.LastDay, StopDistance: 2}}
	step(t, s, "2025-07-21", 100, 110, 95, 105)
	if len(s.Trades) != 1 || s.Trades[0].Reason != "stop" || s.Fills[1].Price != RUB(98) {
		t.Fatal("entry bar stop was skipped")
	}
	s = fixture(t)
	s.Pending = []Intent{{Ticker: "A", Buy: true, SignalDay: s.LastDay, StopDistance: 2}}
	step(t, s, "2025-07-21", 100, 100, 100, 100)
	step(t, s, "2025-07-22", 90, 92, 89, 91)
	if s.Fills[1].Price != RUB(90) || s.Trades[0].Reason != "stop_gap" {
		t.Fatal("gap must fill at available open")
	}
}

func TestRestartIdempotenceAndInputAtomicity(t *testing.T) {
	s := fixture(t)
	s.Pending = []Intent{{Ticker: "A", Buy: true, SignalDay: s.LastDay, StopDistance: 2}}
	raw, _ := json.Marshal(s)
	var restored State
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	step(t, s, "2025-07-21", 100, 101, 99, 100)
	step(t, &restored, "2025-07-21", 100, 101, 99, 100)
	a, _ := json.Marshal(s)
	b, _ := json.Marshal(restored)
	if string(a) != string(b) {
		t.Fatal("restart changed execution")
	}
	step(t, s, "2025-07-21", 100, 101, 99, 100)
	b, _ = json.Marshal(s)
	if string(a) != string(b) {
		t.Fatal("duplicate session applied twice")
	}
	if err := s.Step("2025-07-21", map[string]Bar{"A": {"2025-07-21", 100, 101, 99, 99, 1e7}}); err == nil {
		t.Fatal("revised consumed session accepted")
	}
	if err := s.Step("2025-07-22", map[string]Bar{"A": {"2025-07-22", 100, 99, 101, 100, 1e7}}); err == nil {
		t.Fatal("invalid OHLC accepted")
	}
	b, _ = json.Marshal(s)
	if string(a) != string(b) {
		t.Fatal("invalid input partially mutated ledger")
	}
}

func TestPortfolioRiskAndCostReconciliation(t *testing.T) {
	s := fixture(t)
	s.Config.Commission = .001
	s.Config.Slippage = .002
	s.Config.PortfolioRisk = .003
	s.Pending = []Intent{{Ticker: "A", Buy: true, SignalDay: s.LastDay, StopDistance: 5}, {Ticker: "B", Buy: true, SignalDay: s.LastDay, StopDistance: 5}}
	step(t, s, "2025-07-21", 100, 101, 99, 100)
	for t, p := range s.Positions {
		s.Pending = append(s.Pending, Intent{Ticker: t, SignalDay: s.LastDay, Reason: "test_exit"})
		if p.Shares == 0 {
			panic("empty position")
		}
	}
	step(t, s, "2025-07-22", 100, 101, 99, 100)
	m := s.Metrics(.1)
	if len(s.Positions) != 0 || math.Abs(s.Cash.Rubles()-s.Config.Capital-m.Realized) > .00001 {
		t.Fatal("realized P/L does not reconcile to cash")
	}
	if m.Realized >= 0 || m.Fees <= 0 {
		t.Fatal("flat-price round trip must lose transaction costs")
	}
	if -m.Realized > s.Config.Capital*s.Config.PortfolioRisk {
		t.Fatal("cost reservation exhausted risk budget")
	}
}

func TestRiskHaltSurvivesRestartAndAllowsExit(t *testing.T) {
	s := fixture(t)
	s.Positions["A"] = Position{Shares: 1000, Entry: RUB(100), Mark: RUB(100), Stop: RUB(40), Day: s.LastDay}
	s.Cash -= RUB(100000)
	step(t, s, "2025-07-21", 40, 41, 39, 40)
	if s.Halt == "" || len(s.Positions) != 0 {
		t.Fatal("drawdown halt/exit failed")
	}
	raw, _ := json.Marshal(s)
	var r State
	json.Unmarshal(raw, &r)
	r.Pending = []Intent{{Ticker: "B", Buy: true, SignalDay: r.LastDay, StopDistance: 2}}
	step(t, &r, "2025-07-22", 100, 101, 99, 100)
	if len(r.Positions) != 0 || r.Halt == "" {
		t.Fatal("restart cleared halt")
	}
}

func TestNoBuyUsesOnlyPastAndMissingDataBlocksEntries(t *testing.T) {
	s := fixture(t)
	h := append([]Bar(nil), s.History["A"]...)
	h[len(h)-1].Close = 90
	h[len(h)-1].Low = 89
	r := decide(s.Config, h, false)
	if r.veto == "" || r.buy {
		t.Fatal("downtrend must have an explicit no-buy reason")
	}
	s.Positions["A"] = Position{Shares: 10, Entry: RUB(100), Mark: RUB(100), Stop: RUB(90), Day: s.LastDay}
	s.Cash -= RUB(1000)
	s.Pending = []Intent{{Ticker: "B", Buy: true, SignalDay: s.LastDay, StopDistance: 2}}
	if err := s.Step("2025-07-21", map[string]Bar{"B": {"2025-07-21", 100, 101, 99, 100, 1e7}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Positions["B"]; ok {
		t.Fatal("entry despite stale held instrument")
	}
}
