package trades

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

func decisionFixture(t *testing.T) *EntryDecision {
	t.Helper()
	d, err := SealEntryDecision(EntryDecision{At: time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC), Ticker: "SBER", Buy: true, ReferencePrice: 100, Score: .9, Vol: 1, RVOL: 1, Ind: []float64{.2, .3}})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestEntryDecisionCloneAndDigestDetectMutation(t *testing.T) {
	d := decisionFixture(t)
	cp := CopyEntryDecision(d)
	cp.Ind[0] = 9
	if d.Ind[0] != .2 || d.Validate() != nil || cp.Validate() == nil {
		t.Fatal("copy aliases proof or changed fields remain sealed")
	}
	if cp.ID != d.ID {
		t.Fatal("copy silently resealed modified data")
	}
}

func TestEntryDecisionRejectsInvalidFields(t *testing.T) {
	for _, change := range []func(*EntryDecision){func(d *EntryDecision) { d.ReferencePrice = math.NaN() }, func(d *EntryDecision) { d.Ind[0] = math.Inf(1) }, func(d *EntryDecision) { d.Turnover = -1 }, func(d *EntryDecision) { d.PolicyID = "bad" }, func(d *EntryDecision) { d.BreadthKnown = false; d.Breadth = .1 }, func(d *EntryDecision) { d.At = time.Time{} }} {
		d := decisionFixture(t)
		change(d)
		if _, err := SealEntryDecision(*d); err == nil {
			t.Fatal("invalid fields were sealed")
		}
	}
}

func TestEntryDecisionRecordedTradeRejectsMismatches(t *testing.T) {
	d := decisionFixture(t)
	entry, exit := d.At.Add(time.Minute), d.At.Add(2*time.Minute)
	tr := Trade{ID: "trade", Ticker: "SBER", Qty: 10, EntryPrice: 100, ExitPrice: 101, PnL: 10, PnLPct: 1, Win: true, CommissionSource: "broker", EntryTime: entry.Format(time.RFC3339Nano), ExitTime: exit.Format(time.RFC3339Nano), ContextSource: "snapshot", EntryDecision: d, Score: d.Score, Vol: d.Vol, EntryRvol: d.RVOL, Ind: append([]float64(nil), d.Ind...)}
	tr = syntheticOutcomeCash(tr)
	if reason := LearningOutcomeExclusion(tr, exit); reason != "" {
		t.Fatal("invalid positive control", reason)
	}
	tr.Score = .1
	if reason := LearningOutcomeExclusion(tr, exit); reason != "invalid_entry_decision" {
		t.Fatal("mismatched score accepted", reason)
	}
	tr.Score = d.Score
	future := CopyEntryDecision(d)
	future.At = entry.Add(time.Second)
	tr.EntryDecision, _ = SealEntryDecision(*future)
	if reason := LearningOutcomeExclusion(tr, exit); reason != "invalid_entry_decision" {
		t.Fatal("future decision accepted as entry context", reason)
	}
}

func TestEntryDecisionRoundtripHasStableIdentityAndTime(t *testing.T) {
	d := decisionFixture(t)
	local := *d
	local.At = d.At.In(time.FixedZone("MSK", 3*60*60))
	same, err := SealEntryDecision(local)
	if err != nil {
		t.Fatal(err)
	}
	if same.ID != d.ID {
		t.Fatal("equivalent time zones change identity")
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var restored EntryDecision
	if err := json.Unmarshal(raw, &restored); err != nil || restored.Validate() != nil || !reflect.DeepEqual(d, &restored) {
		t.Fatal("roundtrip changes immutable context")
	}
}
