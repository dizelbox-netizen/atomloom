package risk

import (
	"math"
	"testing"
	"time"
)

func TestDrawdownAccumulatesAcrossDaysAndRestart(t *testing.T) {
	cfg := Config{MaxDailyLoss: .03, MaxDrawdown: .05, TradeOnGap: true}
	e := New(cfg)
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, MSK)
	for i, equity := range []float64{1000, 980, 960, 940} {
		st := e.Update(equity, start.AddDate(0, 0, i))
		if st.Halted != (i == 3) {
			t.Fatalf("day=%d state=%+v", i, st)
		}
		if math.Abs(st.Drawdown-float64(i)*.02) > 1e-12 {
			t.Fatal("wrong peak drawdown", st)
		}
		e = New(cfg)
		e.SetState(st)
	}
	st := e.Update(1100, start.AddDate(0, 0, 4))
	if !st.DrawdownHalted || !st.Halted || e.CanEnter(start.AddDate(0, 0, 4)).Allow {
		t.Fatal("restart, new day or deposit reset drawdown halt", st)
	}
}

func TestDrawdownUsesPeakAndIncludesThreshold(t *testing.T) {
	e := New(Config{MaxDrawdown: .1})
	now := time.Now()
	e.Update(1000, now)
	e.Update(1200, now)
	st := e.Update(1080, now)
	if !st.Halted || st.PeakEquity != 1200 || math.Abs(st.Drawdown-.1) > 1e-12 {
		t.Fatalf("expected 10%% from 1200 peak: %+v", st)
	}
}

func TestDrawdownLegacyMissingOrInvalidPeakFailsClosed(t *testing.T) {
	for _, st := range []State{
		{}, {Day: time.Now(), DayStart: 1000},
		{Day: time.Now(), DrawdownVersion: 1, PeakEquity: math.NaN()},
		{Day: time.Now(), DrawdownVersion: 1, PeakEquity: math.Inf(1)},
		{Day: time.Now(), DrawdownVersion: 1, PeakEquity: -1},
	} {
		e := New(Config{MaxDrawdown: .1})
		e.SetState(st)
		got := e.Update(1000, time.Now().AddDate(0, 0, 1))
		if !got.Halted || !got.DrawdownHalted {
			t.Fatal("missing history accepted", st, got)
		}
	}
}

func TestDrawdownLimitInvalidConfigurationAndClockRollback(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(1), -.1, 1.1} {
		e := New(Config{MaxDrawdown: v})
		if !e.Update(1000, time.Now()).Halted {
			t.Fatal("invalid drawdown limit accepted", v)
		}
	}
	e := New(Config{MaxDailyLoss: .02})
	now := time.Now()
	e.Update(1000, now)
	e.Update(900, now)
	if !e.Update(900, now.Add(-24*time.Hour)).Halted {
		t.Fatal("clock rollback reset loss baseline")
	}
}
