package proactive

import (
	"bytes"
	"reflect"
	"testing"
	"time"
)

func runtimeFixture(t *testing.T) (*Controller, time.Time) {
	t.Helper()
	at := time.Date(2026, 10, 8, 11, 0, 0, 0, msk)
	cfg := DefaultCfg()
	cfg.Forbidden = nil
	cfg.SoftMode = false
	c := NewIsolated(cfg)
	aggs := map[string]DayAgg{"2026-10-07": {High: 100, Low: 90, VWAP: 95, ATR: 1, MedianVol: 1000, Close: 95, Nodes: []float64{93}}}
	c.Feed("SBER", "2026-10-08", at.Add(-5*time.Minute), 100.2, 1500, aggs)
	c.Feed("SBER", "2026-10-08", at, 100.3, 1500, aggs)
	return c, at
}
func TestProactiveRuntimeSnapshotOwnsFullPrivateState(t *testing.T) {
	c, at := runtimeFixture(t)
	ok, _, br, _ := c.Filter("SBER", "2026-10-08", at, 100.3, 1, 0)
	if !ok || br == nil {
		t.Fatal("fixture")
	}
	c.OnEntry("SBER", br)
	c.OnRealized(2)
	c.OnCloseSettled("SBER", "2026-10-08", 10, 3, br, 1)
	c.NoteMC(.4, false)
	s, e := c.TrySnapshotRuntime()
	if e != nil {
		t.Fatal(e)
	}
	parsed, e := ParseRuntime(s.Artifact())
	if e != nil || parsed.ID() != s.ID() {
		t.Fatal(e)
	}
	restored, e := parsed.Restore()
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(c.Stats(), restored.Stats()) {
		t.Fatal("private report-omitted counters lost", c.Stats(), restored.Stats())
	}
	if restored.regPath != "" || restored.cfg.RegistryPath != "" {
		t.Fatal("restored I/O capability")
	}
	copy := restored.BranchByID("SBER", br.ID)
	if copy.atr != 1 || copy.medianVol != 1000 {
		t.Fatal("private branch context lost")
	}
	before := s.Artifact()
	restored.OnRealized(-100)
	restored.Feed("SBER", "2026-10-08", at.Add(5*time.Minute), 101, 2000, nil)
	if !bytes.Equal(before, s.Artifact()) || c.Stats().DayPnL != 5 {
		t.Fatal("restore aliases source")
	}
	if _, e := ParseRuntimeRules(s.Rules().Artifact()); e != nil {
		t.Fatal(e)
	}
	c.OnEntry("SBER", nil)
	changed, e := c.TrySnapshotRuntime()
	if e != nil || s.ID() == changed.ID() || s.Rules().ID() != changed.Rules().ID() {
		t.Fatal("state/rules conflated", e)
	}
}
func TestProactiveRuntimeCanonicalStateAndTime(t *testing.T) {
	c, at := runtimeFixture(t)
	s, e := c.TrySnapshotRuntime()
	if e != nil {
		t.Fatal(e)
	}
	for _, raw := range [][]byte{append(s.Artifact(), '\n'), bytes.Replace(s.Artifact(), []byte(`"issues":{}`), []byte(`"issues":null`), 1), bytes.Replace(s.Artifact(), []byte(`"scope":"controller_state"`), []byte(`"scope":"controller_state","executionAuthorized":true`), 1)} {
		if _, e := ParseRuntime(raw); e == nil {
			t.Fatal("incomplete/forged state accepted")
		}
	}
	if e := s.AvailableAt(at.Add(-time.Nanosecond)); e == nil {
		t.Fatal("future bar accepted")
	}
	c.mu.Lock()
	_, e = c.TrySnapshotRuntime()
	c.mu.Unlock()
	if e != ErrRuntimeBusy {
		t.Fatal("busy capture blocked or succeeded", e)
	}
}
func TestProactiveRuntimeDuplicateBarsDoNotConfirmHold(t *testing.T) {
	c, at := runtimeFixture(t)
	c.recent["SBER"] = c.recent["SBER"][1:]
	c.Feed("SBER", "2026-10-08", at, 100.3, 1500, nil)
	if ok, _, _, _ := c.Filter("SBER", "2026-10-08", at, 100.3, 1, 0); ok {
		t.Fatal("one bar counted twice")
	}
	c.Feed("SBER", "2026-10-08", at, 100.4, 1500, nil)
	if ok, why, _, _ := c.Filter("SBER", "2026-10-08", at, 100.3, 1, 0); ok || why != "данные плана не подтверждены" {
		t.Fatal("conflicting closed bar ignored", why)
	}
}

func TestProactiveRuntimeRecoversInvalidHistory(t *testing.T) {
	const ticker, day, prev = "SBER", "2026-10-08", "2026-10-07"
	at := timeMSK(2026, 10, 8, 11, 0)
	cfg := DefaultCfg()
	cfg.Forbidden, cfg.SoftMode = nil, false
	for _, conflictingBar := range []bool{false, true} {
		c := NewIsolated(cfg)
		c.Feed(ticker, day, at, 100.2, 1500, map[string]DayAgg{prev: {High: 99, Low: 100}})
		if ok, why, _, _ := c.Filter(ticker, day, at, 100.2, 1, 0); ok || why != invalidPlanHistory {
			t.Fatal("invalid history did not block entry", why)
		}
		if conflictingBar {
			c.Feed(ticker, day, at, 100.4, 1500, nil)
		}
		aggs := map[string]DayAgg{prev: {High: 100, Low: 90, VWAP: 95, ATR: 1, MedianVol: 1000, Close: 95}}
		c.Feed(ticker, day, at, 100.2, 1500, aggs)
		next := at.Add(5 * time.Minute)
		c.Feed(ticker, day, next, 100.3, 1500, aggs)
		ok, why, branch, _ := c.Filter(ticker, day, next, 100.3, 1, 0)
		if conflictingBar {
			if ok || why != "данные плана не подтверждены" {
				t.Fatal("repaired history cleared a conflicting closed bar", why)
			}
		} else if !ok || branch == nil || branch.Kind != "breakoutHigh" {
			t.Fatal("valid replacement history did not recover the breakout", why, branch)
		}
	}
}
func TestProactiveRuntimeFreshSessionClearsOnlyEntryContext(t *testing.T) {
	c, at := runtimeFixture(t)
	c.OnEntry("SBER", nil)
	c.OnRealized(-1)
	c.BeginDay("2026-10-09")
	if len(c.recent) != 0 || len(c.plans) == 0 || c.dayTrades != 0 || c.dayPnL != 0 {
		t.Fatal("session context or reduction plans lost")
	}
	if ok, why, _, _ := c.Filter("SBER", "2026-10-09", at.AddDate(0, 0, 1), 100.3, 1, 0); ok || why != "план другой торговой сессии" {
		t.Fatal(ok, why)
	}
}
