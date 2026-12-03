package proactive

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"
	"time"
)

func entryExitFixture(t *testing.T) *EntryExit {
	t.Helper()
	p, err := SealEntryExit(&Branch{ID: "SBER|breakoutHigh|prevHigh|100", Ticker: "SBER", Kind: "breakoutHigh", Dir: 1, atr: 2, medianVol: 1000, Exit: ExitPlan{StopATR: 1, TakeATR: 3, TrailATR: 1, FlatMins: 10, VolSpikeMult: 3}}, time.Date(2026, 11, 10, 11, 0, 0, 0, msk))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProactiveEntryExitCapturesHiddenContextAndOwnsCopies(t *testing.T) {
	p := entryExitFixture(t)
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var restored EntryExit
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if restored != *p {
		t.Fatal("roundtrip changed plan")
	}
	b := restored.Branch()
	if b.atr != 2 || b.medianVol != 1000 || b.Exit.FlatMins != 10 {
		t.Fatal("hidden context absent", b)
	}
	b.Exit.FlatMins = 999
	b.atr = 999
	if restored.Plan.FlatMins != 10 || restored.ATR != 2 {
		t.Fatal("returned branch aliases capsule")
	}
	copy := CopyEntryExit(p)
	copy.Plan.FlatMins = 999
	if p.Plan.FlatMins != 10 || copy.Validate() == nil {
		t.Fatal("copy changed original or bypassed content seal")
	}
	cloned := CloneEntryExits(map[string]*EntryExit{"SBER": p})
	cloned["SBER"].Plan.FlatMins = 99
	if p.Plan.FlatMins != 10 {
		t.Fatal("runtime map aliases original")
	}
}

func TestProactiveEntryExitRejectsMalformedAndChangedContent(t *testing.T) {
	p := entryExitFixture(t)
	raw, _ := json.Marshal(p)
	for _, bad := range [][]byte{[]byte(`null`), []byte(`{}`), append(append([]byte(nil), raw[:len(raw)-1]...), []byte(`,"id":"duplicate"}`)...), bytes.Replace(raw, []byte(`"atr":2`), []byte(`"atr":3`), 1), bytes.Replace(raw, []byte(`"plan":`), []byte(`"unexpected":1,"plan":`), 1)} {
		var target EntryExit
		if json.Unmarshal(bad, &target) == nil {
			t.Fatal("malformed capsule accepted", string(bad))
		}
	}
	for _, v := range []float64{math.NaN(), math.Inf(1), -1} {
		b := p.Branch()
		b.atr = v
		if _, err := SealEntryExit(b, p.CapturedAt); err == nil {
			t.Fatal("invalid ATR accepted")
		}
	}
	if p.Matches("GAZP", p.BranchID, true, p.CapturedAt) || p.Matches("SBER", "another", true, p.CapturedAt) || p.Matches("SBER", p.BranchID, false, p.CapturedAt) || p.Matches("SBER", p.BranchID, true, p.CapturedAt.Add(-time.Second)) {
		t.Fatal("identity/time mismatch accepted")
	}
	if !p.Matches("SBER", p.BranchID, true, p.CapturedAt.AddDate(0, 0, 1)) {
		t.Fatal("next-day position lost original rules")
	}
}

func TestProactiveEntryExitPreservesHandCalculatedExitThresholds(t *testing.T) {
	p := entryExitFixture(t)
	c := NewIsolated(Cfg{})
	// Old ATR=2, average=100, StopATR=1: progress threshold=1%.
	// 10 minutes / 5 minute bars means two bars; 100.5 has only 0.5% progress.
	if bad, _ := c.ExitCheck(p.Branch(), 100.5, 100, true, 2, 5, 100); !bad {
		t.Fatal("original flat exit lost")
	}
	if bad, _ := c.ExitCheck(p.Branch(), 101.5, 100, true, 2, 5, 100); bad {
		t.Fatal("winner exited below captured threshold")
	}
	if bad, _ := c.ExitCheck(p.Branch(), 99, 100, true, 1, 5, 3000); !bad {
		t.Fatal("original median-volume exit lost")
	}
}

func TestProactiveEntryExitOriginalOutcomeCannotCreditNewSessionBranch(t *testing.T) {
	c, at := runtimeFixture(t)
	id := "SBER|breakoutHigh|prevHigh|100"
	p, err := SealEntryExit(c.BranchByID("SBER", id), at)
	if err != nil {
		t.Fatal(err)
	}
	c.OnCloseOriginal("SBER", at.Format("2006-01-02"), 10, p, 1)
	c.RecordOriginalAdmission(at.Format("2006-01-02"), "SBER", p, true)
	if c.BranchByID("SBER", id).Stats.Trades != 1 {
		t.Fatal("original admission was lost")
	}
	if c.BranchByID("SBER", id).Stats.PnL != 10 || c.Stats().DayPnL != 0 {
		t.Fatal("same-session outcome or cash accounting changed")
	}
	next := at.AddDate(0, 0, 1)
	c.Feed("SBER", next.Format("2006-01-02"), next, 100.2, 1500, map[string]DayAgg{at.Format("2006-01-02"): {High: 100, Low: 90, VWAP: 95, ATR: 1, MedianVol: 1000, Close: 95}})
	if c.BranchByID("SBER", id) == nil {
		t.Fatal("new-session same-ID fixture absent")
	}
	c.OnCloseOriginal("SBER", next.Format("2006-01-02"), 5, p, 1)
	c.RecordOriginalAdmission(next.Format("2006-01-02"), "SBER", p, true)
	if c.BranchByID("SBER", id).Stats.Trades != 0 || c.BudgetState().Entries != 1 {
		t.Fatal("old admission contaminated new branch or disappeared from quota")
	}
	if c.BranchByID("SBER", id).Stats.PnL != 0 || c.Stats().ApprovedPL != 15 || c.Stats().DayPnL != 0 {
		t.Fatal("old outcome contaminated new-session branch or cash")
	}
}
