package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAI2RuntimeFuturePublicationCannotAuthorizeCurrentEntry(t *testing.T) {
	at := time.Now().UTC().Truncate(time.Second)
	path := filepath.Join(t.TempDir(), "predictions.json")
	raw, err := json.Marshal(ai2File{GeneratedAt: at.Add(time.Hour).Format(time.RFC3339), Timeframe: "15min", Horizon: 10, Tickers: map[string]AI2Rec{"SBER": releaseAuthorityRecord(at)}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	a := newSignedAI2Fixture(t, path, .1, at)
	if ai2StrategySignal(a)("SBER").Fired || ai2ProgSignal(a)("SBER").Fired {
		t.Fatal("future-published signed forecast entered before its declared availability")
	}
}

func TestAI2RuntimeRejectsTickerPublishedAfterItsSignedSnapshot(t *testing.T) {
	at := time.Now().UTC().Truncate(time.Second)
	valid := releaseAuthorityRecord(at)
	valid.PublishedAt = &at
	invalid := valid
	next := at.Add(time.Second)
	invalid.PublishedAt = &next
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"VALID": valid, "INVALID": invalid}, at)
	for _, ticker := range []string{"VALID", "INVALID"} {
		rec, snapshot, err := a.recommendationObservedAt(ticker, at, true)
		if err != nil {
			t.Fatal(err)
		}
		replay, err := snapshot.At(ticker, at)
		want := ticker == "VALID"
		if err != nil || rec.entryEligible(at) != want || replay.CandidateEligible != want ||
			replay.ReleaseReason != rec.ExecutionReleaseReason {
			t.Fatalf("%s provider and replay differ: decision=%t replay=%+v err=%v", ticker, rec.entryEligible(at), replay, err)
		}
	}
}
