package trades

import (
	"encoding/json"
	"testing"
	"time"
)

func marketFixture() *EntryMarketData {
	at := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	return &EntryMarketData{BarBegin: at.Add(-time.Minute), ObservedAt: at, IntervalMinutes: 5}
}

func TestEntryMarketFreshnessBoundaries(t *testing.T) {
	m := marketFixture()
	for _, tc := range []struct {
		name  string
		at    time.Time
		valid bool
	}{
		{"received", m.ObservedAt, true}, {"exact expiry", m.ObservedAt.Add(EntrySignalTTL), true},
		{"expired", m.ObservedAt.Add(EntrySignalTTL + time.Nanosecond), false}, {"future receipt", m.ObservedAt.Add(-time.Nanosecond), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if (m.ValidateFreshness(tc.at) == nil) != tc.valid {
				t.Fatal("unexpected freshness decision")
			}
		})
	}
}

func TestEntryMarketBarCoverageDoesNotBecomeReceiptTime(t *testing.T) {
	m := marketFixture()
	m.BarBegin = m.ObservedAt.Add(-7*time.Minute - time.Nanosecond)
	if m.ValidateFreshness(m.ObservedAt) == nil {
		t.Fatal("old bar was made fresh by receiving it now")
	}
	m.BarBegin = m.ObservedAt.Add(time.Second)
	if m.Validate() == nil {
		t.Fatal("future candle passed")
	}
}

func TestEntryMarketDecisionDigestAndCopyOwnProvenance(t *testing.T) {
	m := marketFixture()
	d, err := SealEntryDecision(EntryDecision{At: m.ObservedAt, Ticker: "A", Buy: true, ReferencePrice: 100, Market: m})
	if err != nil {
		t.Fatal(err)
	}
	m.IntervalMinutes = 60
	copy := CopyEntryDecision(d)
	copy.Market.IntervalMinutes = 60
	if d.Market.IntervalMinutes != 5 || d.Validate() != nil || copy.Validate() == nil {
		t.Fatal("provenance aliases caller or digest ignores it")
	}
	var restored EntryDecision
	b, _ := json.Marshal(d)
	if json.Unmarshal(b, &restored) != nil || restored.Validate() != nil || restored.ID != d.ID {
		t.Fatal("provenance round-trip changed identity")
	}
}

func TestEntryMarketOriginalReceiptMustPrecedeDecision(t *testing.T) {
	m := marketFixture()
	if _, err := SealEntryDecision(EntryDecision{At: m.ObservedAt.Add(-time.Nanosecond), Ticker: "A", Buy: true, ReferencePrice: 100, Market: m}); err == nil {
		t.Fatal("post-decision data admitted as original input")
	}
}

func TestEntryMarketLegacyRecordRemainsReadableButNotFreshProductionInput(t *testing.T) {
	m := marketFixture()
	d, err := SealEntryDecision(EntryDecision{At: m.ObservedAt, Ticker: "A", Buy: true, ReferencePrice: 100})
	if err != nil {
		t.Fatal(err)
	}
	if d.ValidateFreshness(m.ObservedAt, true) == nil || d.ValidateFreshness(m.ObservedAt, false) != nil {
		t.Fatal("legacy production timing admitted or offline contract lost")
	}
	oldID := d.ID
	b, _ := json.Marshal(d)
	var again EntryDecision
	if json.Unmarshal(b, &again) != nil || again.Validate() != nil || again.ID != oldID {
		t.Fatal("legacy nil provenance changed digest")
	}
}

func TestEntryMarketAuxiliaryClocksAreSealedAndOwned(t *testing.T) {
	m := marketFixture()
	m.Dependencies = []EntryTimeframeObservation{{BarBegin: m.BarBegin, ObservedAt: m.ObservedAt, IntervalMinutes: 60}}
	d, err := SealEntryDecision(EntryDecision{At: m.ObservedAt, Ticker: "A", Buy: true, ReferencePrice: 100, Market: m})
	if err != nil {
		t.Fatal(err)
	}
	m.Dependencies[0].IntervalMinutes = 1440
	copy := CopyEntryDecision(d)
	copy.Market.Dependencies[0].IntervalMinutes = 1440
	if d.Market.Dependencies[0].IntervalMinutes != 60 || copy.Validate() == nil {
		t.Fatal("auxiliary provenance not isolated or sealed")
	}
	bad := CopyEntryMarketData(d.Market)
	bad.Dependencies[0].ObservedAt = bad.ObservedAt.Add(-3 * time.Minute)
	bad.Dependencies[0].BarBegin = bad.Dependencies[0].ObservedAt.Add(-time.Minute)
	if bad.ValidateFreshness(bad.ObservedAt) == nil {
		t.Fatal("expired auxiliary observation passed")
	}
	bad = CopyEntryMarketData(d.Market)
	bad.Dependencies[0].ObservedAt = bad.ObservedAt.Add(time.Second)
	if _, err := SealEntryDecision(EntryDecision{At: bad.ObservedAt, Ticker: "A", Buy: true, ReferencePrice: 100, Market: bad}); err == nil {
		t.Fatal("future auxiliary input sealed")
	}
}
