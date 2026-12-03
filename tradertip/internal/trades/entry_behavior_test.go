package trades

import (
	"math"
	"strings"
	"testing"
	"time"
)

func behaviorEvidenceFixture() EntryBehavior {
	at := time.Date(2026, 10, 15, 8, 0, 0, 0, time.UTC)
	return EntryBehavior{Ticker: "SBER", MarketDay: "2026-10-15", PassportID: strings.Repeat("a", 64), InputsID: strings.Repeat("b", 64), At: at, ValidUntil: at.Add(EntrySignalTTL), BarEnd: at, IntervalMinutes: 5, Days: 2}
}

func TestEntryBehaviorSealsStateSeparatelyFromObservation(t *testing.T) {
	b := behaviorEvidenceFixture()
	first, err := SealEntryBehavior(b)
	if err != nil {
		t.Fatal(err)
	}
	b.At = b.At.Add(time.Second)
	b.ValidUntil = b.ValidUntil.Add(time.Second)
	second, err := SealEntryBehavior(b)
	if err != nil {
		t.Fatal(err)
	}
	if first.StateID != second.StateID || first.ID == second.ID {
		t.Fatal("observation refresh changed consumed state identity")
	}
	if first.ValidateAt("SBER", first.ValidUntil) == nil || first.ValidateAt("SBER", first.At.Add(-time.Nanosecond)) == nil {
		t.Fatal("future or expired evidence accepted")
	}
	if first.ValidateAt("GAZP", first.At) == nil {
		t.Fatal("wrong ticker accepted")
	}
}

func TestEntryBehaviorRejectsInvalidOrMutableEvidence(t *testing.T) {
	changes := []func(*EntryBehavior){func(b *EntryBehavior) { b.PassportID = "bad" }, func(b *EntryBehavior) { b.BarEnd = b.At.Add(time.Second) }, func(b *EntryBehavior) { b.ValidUntil = b.At.Add(EntrySignalTTL + time.Second) }, func(b *EntryBehavior) { b.Days = 1 }, func(b *EntryBehavior) { b.Streak = 2 }, func(b *EntryBehavior) { b.DDPct = math.NaN() }, func(b *EntryBehavior) { b.MinScoreAdd = -1 }, func(b *EntryBehavior) { b.MarketDay = "2026-10-14" }, func(b *EntryBehavior) { b.Ticker = " sber" }}
	for _, change := range changes {
		b := behaviorEvidenceFixture()
		change(&b)
		if _, err := SealEntryBehavior(b); err == nil {
			t.Fatal("invalid evidence sealed")
		}
	}
	b, err := SealEntryBehavior(behaviorEvidenceFixture())
	if err != nil {
		t.Fatal(err)
	}
	b.VetoLong = true
	if b.Validate() == nil {
		t.Fatal("changed decision inputs preserved identity")
	}
}

func TestEntryDecisionBindsBehaviorAndCopiesIt(t *testing.T) {
	b, _ := SealEntryBehavior(behaviorEvidenceFixture())
	d, err := SealEntryDecision(EntryDecision{At: b.At, Ticker: "SBER", Buy: true, ReferencePrice: 100, Behavior: b})
	if err != nil {
		t.Fatal(err)
	}
	b.VetoLong = true
	if d.Validate() != nil {
		t.Fatal("source pointer changed sealed decision")
	}
	copy := CopyEntryDecision(d)
	copy.Behavior.Why = "changed"
	if d.Validate() != nil || copy.Validate() == nil {
		t.Fatal("copy aliases original or changed record remains valid")
	}
}
