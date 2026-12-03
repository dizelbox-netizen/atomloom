package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

func runtimeBehaviorArtifact(t *testing.T, raw []byte) string {
	t.Helper()
	var doc struct {
		Components []struct {
			Name     string `json:"name"`
			Artifact string `json:"artifact"`
		} `json:"components"`
	}
	if e := json.Unmarshal(raw, &doc); e != nil {
		t.Fatal(e)
	}
	for _, part := range doc.Components {
		if part.Name == "behavior" {
			return part.Artifact
		}
	}
	t.Fatal("behavior missing")
	return ""
}
func TestBehaviorRuntimeProfileIncludesActualContext(t *testing.T) {
	at := behNow()
	e, _ := behaviorReadyEngine(t, at)
	source, err := e.captureCandidateProfileAt(at)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runtimeBehaviorArtifact(t, source.Artifact()), `"schema":"behavior-runtime-v1"`) {
		t.Fatal("actual behavior context is absent from candidate profile")
	}
}
func TestBehaviorRuntimeSourceTracksConsumedMarketContext(t *testing.T) {
	at := behNow()
	e, _ := behaviorReadyEngine(t, at)
	first, err := e.captureCandidateProfileAt(at)
	if err != nil {
		t.Fatal(err)
	}
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 99)}, at.Add(time.Second), 5)
	second, err := e.captureCandidateProfileAt(at.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if first.Info().ID == second.Info().ID {
		t.Fatal("different actual behavior context retains the same source identity")
	}
}

func TestBehaviorRuntimeDailyWitnessRejectsRehashedOuterTampering(t *testing.T) {
	profile, decision, _, code := actualBehaviorDecisionFixture(t, "history-veto")
	for _, change := range []string{"daily-price", "daily-future", "receipt-future", "history-ID", "null-completeness", "primary-future"} {
		t.Run(change, func(t *testing.T) {
			var source map[string]any
			if json.Unmarshal(profile, &source) != nil {
				t.Fatal("source")
			}
			var part map[string]any
			for _, item := range source["components"].([]any) {
				candidate := item.(map[string]any)
				if candidate["name"] == "behavior" {
					part = candidate
					break
				}
			}
			var runtime map[string]any
			if json.Unmarshal([]byte(part["artifact"].(string)), &runtime) != nil {
				t.Fatal("runtime")
			}
			record := runtime["records"].(map[string]any)["SBER"].(map[string]any)
			var ctx map[string]any
			if json.Unmarshal([]byte(record["context"].(string)), &ctx) != nil {
				t.Fatal("context")
			}
			history := ctx["history"].(map[string]any)
			switch change {
			case "daily-price":
				b := history["bars"].([]any)[0].(map[string]any)
				b["High"] = b["High"].(float64) + 1
			case "daily-future":
				history["bars"].([]any)[0].(map[string]any)["Begin"] = ctx["at"]
			case "receipt-future":
				at, _ := time.Parse(time.RFC3339, ctx["at"].(string))
				history["observedAt"] = at.Add(time.Second).Format(time.RFC3339)
			case "history-ID":
				history["inputsID"] = strings.Repeat("b", 64)
			case "null-completeness":
				history["completenessVerified"] = nil
			case "primary-future":
				ctx["primary"].([]any)[0].(map[string]any)["Begin"] = ctx["at"]
			}
			data, _ := json.Marshal(ctx)
			record["context"] = string(data)
			data, _ = json.Marshal(runtime)
			part["artifact"] = string(data)
			part["id"] = researchstore.Hash(data)
			part["bytes"] = len(data)
			changed, _ := json.Marshal(source)
			if _, err := verifyBehaviorDecisionBinding(changed, decision, code); err == nil {
				t.Fatal("rehashing outer evidence accepted changed market source", change)
			}
		})
	}
}
func TestBehaviorRuntimeHistoryBarSnapshotsAreOwned(t *testing.T) {
	at := behNow()
	src := historySource(at, 2)
	h, _ := historyLoaderAt(at)
	h.snapshot(context.Background(), src, 1, []string{"SBER"}, at)
	waitHistory(t, h)
	first := h.snapshot(context.Background(), src, 1, []string{"SBER"}, at)
	r := first.records["SBER"]
	if len(r.bars) != 2 {
		t.Fatal("raw daily bars absent")
	}
	price := r.bars[0].Close
	r.bars[0].Close = 1
	next := h.snapshot(context.Background(), src, 1, []string{"SBER"}, at)
	if next.records["SBER"].bars[0].Close != price {
		t.Fatal("caller changed worker history")
	}
}
func TestBehaviorRuntimeConcurrentContextCaptureRemainsCoherent(t *testing.T) {
	at := behNow()
	e, _ := behaviorReadyEngine(t, at)
	var wg sync.WaitGroup
	errors := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 30; i++ {
			e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 100-float64(i%2))}, at.Add(time.Duration(i)*time.Millisecond), 5)
		}
	}()
	successes := 0
	for i := 0; i < 60; i++ {
		source, err := e.captureCandidateProfileAt(at.Add(time.Second))
		if err != nil {
			continue
		}
		state, err := behaviorComponent(source.Artifact())
		if err != nil {
			errors <- err
			break
		}
		if _, _, err = state.PriorsAt(at.Add(time.Second)); err != nil {
			errors <- err
			break
		}
		successes++
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	if successes == 0 {
		t.Fatal("no coherent runtime captured")
	}
}
func TestBehaviorRuntimeUnavailableContextDoesNotBlockRecordedReduction(t *testing.T) {
	profile, _, args, code := actualBehaviorDecisionFixture(t, "unobserved")
	args.Positions["SBER"] = 20
	args.Quotes[0].Signal = strategy.Sell
	_, envelope, err := observeDecision(args, code, func(string) int { return 10 }, decisionDependencies{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(envelope.Output.Actions) != 1 || envelope.Output.Actions[0].IsBuy || envelope.Output.Actions[0].Shares != 20 {
		t.Fatal("behavior block suppressed long reduction", envelope.Output.Actions)
	}
	raw, _ := json.Marshal(envelope)
	if _, err := verifyBehaviorDecisionBinding(profile, raw, code); err != nil {
		t.Fatal(err)
	}
}
