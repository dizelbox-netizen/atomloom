package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/strategy"
)

func TestAI2PairAdapterOneObservationAndFreshRevocation(t *testing.T) {
	at := time.Date(2026, 11, 27, 16, 1, 0, 0, mskZone)
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": ai2PriceFixture(releaseAuthorityRecord(at), at, .01)}, at)
	s := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AI2StrategyName: true, strategy.AI2ProgName: true}})
	reads := 0
	s.SetAI2Signals(func(ticker string) (strategy.Result, strategy.Result) {
		reads++
		m, p := ai2ResultsAt(a, ticker, at, nil)
		if reads == 1 {
			if err := os.Remove(a.release.certificate); err != nil {
				t.Fatal(err)
			}
		}
		return m, p
	})
	first := s.EvaluateAllForTicker(nil, "SBER")
	second := s.EvaluateAllForTicker(nil, "SBER")
	if reads != 2 || len(first) != 2 || !first[0].Fired || !first[1].Fired || second[0].Fired || second[1].Fired {
		t.Fatal("one pair mixed reads or reused a revoked observation", reads, first, second)
	}
	m, p := ai2Signals(nil)("SBER")
	if m.Fired || p.Fired || m.Signal != strategy.Hold || p.Signal != strategy.Hold {
		t.Fatal("absent paired source did not refuse", m, p)
	}
}

func TestAI2PairActualCycleProposalAndAuditKeepFeaturePair(t *testing.T) {
	dir := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, filepath.Join(dir, "state.json"), br, nil)
	e.cfg.MaxShare = .2
	e.SetManual(true)
	at := time.Date(2026, 11, 27, 16, 1, 0, 0, mskZone)
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": ai2PriceFixture(releaseAuthorityRecord(at), at, .01)}, at)
	e.SetAI2Store(a)
	s := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AI2StrategyName: true, strategy.AI2ProgName: true}})
	reads := 0
	s.SetAI2Signals(func(ticker string) (strategy.Result, strategy.Result) {
		reads++
		return ai2ResultsAt(a, ticker, at, nil)
	})
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 2<<20); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), workflowTestSource{}, s, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if reads != 1 || len(e.PendingOrders()) != 1 || br.buys+br.sells != 0 {
		t.Fatal("actual cycle did not consume one pair and propose once", reads, e.CycleObservation(), e.Rejections())
	}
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
	binding, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 2<<20)
	if err != nil || len(binding.Bindings) != 1 {
		t.Fatal("paired cycle lost parameter lineage", err)
	}
	records, err := readDecisionAudit(bytes.NewReader(events), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	var values []float64
	for _, record := range records {
		if record.Envelope != nil {
			if len(record.Envelope.Input.Quotes) != 1 {
				t.Fatal("unique fixture ticker missing")
			}
			if err := json.Unmarshal(record.Envelope.Input.Quotes[0].Fields["Strats"], &values); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(values) != strategy.NStrategies || values[13] != .9 || values[14] != (.01/.012) {
		t.Fatal("actual quote feature pair changed", values)
	}
	denied := recoveryEngine(t, "", validSnapshotBroker(), nil)
	if err := denied.checkEntryRelease(time.Now(), Action{Ticker: "SBER", Strats: values}); err == nil {
		t.Fatal("paired callback bypassed full-profile release hold")
	}
	if root := os.Getenv("TRADERTIP_AI2_PAIR_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		result, _ := json.Marshal(map[string]any{"sourceReads": reads, "proposed": len(e.PendingOrders()), "strategies": values, "syntheticOnly": true, "realBrokerCalls": 0, "fullProfileReady": false})
		for name, raw := range map[string][]byte{"actual-cycle.json": result, "cycle-events.jsonl": events, "cycle-profiles.jsonl": profiles} {
			if err := os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
