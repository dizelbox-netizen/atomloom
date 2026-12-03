package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/strategy"
)

// Reflection keeps this regression executable against the unmodified adapter:
// the old function has no capture option and produces the observed failure.
func consumedAI2PairForRegression(a *AI2) func(string) (strategy.Result, strategy.Result) {
	f := reflect.ValueOf(ai2Signals)
	args := []reflect.Value{reflect.ValueOf(a)}
	if f.Type().IsVariadic() {
		args = append(args, reflect.ValueOf(true))
	}
	return f.Call(args)[0].Interface().(func(string) (strategy.Result, strategy.Result))
}

func TestAI2ConsumedActualCycleRetainsOriginalProviderObservation(t *testing.T) {
	dir := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, "", br, nil)
	e.SetManual(true)
	e.cfg.MaxShare = .2
	at := time.Now()
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": releaseAuthorityRecord(at)}, at)
	e.SetAI2Store(a)
	s := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AI2StrategyName: true, strategy.AI2ProgName: true}})
	reads := 0
	pair := consumedAI2PairForRegression(a)
	s.SetAI2Signals(func(ticker string) (strategy.Result, strategy.Result) { reads++; return pair(ticker) })
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), workflowTestSource{}, s, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	events, err := os.ReadFile(filepath.Join(dir, "audit/events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := os.ReadFile(filepath.Join(dir, "audit/parameter-profiles.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if reads != 1 || len(e.PendingOrders()) != 1 || br.buys+br.sells != 0 {
		t.Fatal("research recording changed the paired evaluation or manual proposal", reads, e.PendingOrders())
	}
	var row map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimSpace(profiles), &row); err != nil {
		t.Fatal(err)
	}
	var observations []string
	if err := json.Unmarshal(row["ai2Observations"], &observations); err != nil || len(observations) != 1 {
		t.Fatal("the actual paired provider observation did not reach the Cycle sidecar", err)
	}
	result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(result)
	if !bytes.Contains(raw, []byte(`"consumedAI2"`)) {
		t.Fatal("native verifier did not bind consumed AI2", string(raw))
	}
	if result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved {
		t.Fatal("observation granted trading authority")
	}
	if target := os.Getenv("TRADERTIP_CONSUMED_AI2_EXPORT"); target != "" {
		if err := os.MkdirAll(target, 0700); err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles, "result.json": raw} {
			if err := os.WriteFile(filepath.Join(target, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
