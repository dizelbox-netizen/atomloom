package main

import (
	"encoding/json"
	"testing"
	"time"
)

// JSON inspection lets this exact regression run on the pre-change archive.
func TestAdaptiveConsumedSourceOriginalReferenceAtEveryNativeRead(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	a.account(admittedLearningTrade("first-source-loss", -10, time.Now().Add(-time.Second)))
	e.SetAdaptive(a)
	_, blocking := e.adaptiveBlocksObserved([]Quote{{Ticker: "A", Price: 100}}, time.Now(), true)
	_, sized := e.adaptiveSizeObserved(11, true)
	sizing := sized.read
	_, final, err := e.adaptiveEntryControlObserved(Action{Ticker: "A", IsBuy: true, Shares: 1}, true)
	if err != nil {
		t.Fatal(err)
	}
	encoded := map[string][]byte{"blocking": []byte(blocking)}
	encoded["sizing"], _ = json.Marshal(sizing)
	encoded["final"], _ = json.Marshal(final)
	for name, raw := range encoded {
		t.Run(name, func(t *testing.T) {
			var fields map[string]json.RawMessage
			if json.Unmarshal(raw, &fields) != nil || len(fields["Source"]) == 0 || string(fields["Source"]) == "null" {
				t.Fatal("native consumed read lacks its original journal reference")
			}
			var ref adaptiveSourceRef
			if json.Unmarshal(fields["Source"], &ref) != nil || ref.Records != 4 || ref.Schema != adaptiveSourceSchema {
				t.Fatal("consumed read did not retain the exact two-transition prefix")
			}
		})
	}
}
