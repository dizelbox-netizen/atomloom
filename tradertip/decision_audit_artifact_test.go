package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategy"
)

type auditArtifactBroker struct{ identityBroker }

func (*auditArtifactBroker) Live() bool { return false }
func (*auditArtifactBroker) CachedInstrumentMetadata(string) (broker.InstrumentMetadata, bool) {
	return broker.InstrumentMetadata{Lot: 1, Tick: .01, KnownAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Source: "synthetic-test-only"}, true
}

// Explicit test-binary-only artifact export, never connects to a broker.
func TestDecisionAuditArtifactExport(t *testing.T) {
	dir := os.Getenv("TRADERTIP_CYCLE_AUDIT_OUT")
	if dir == "" {
		t.Skip("artifact export not requested")
	}
	code := os.Getenv("TRADERTIP_CYCLE_CODE_ID")
	if !decisionValidHash(code) {
		t.Fatal("source manifest SHA256 required")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "engine.json")
	b := &auditArtifactBroker{identityBroker: identityBroker{t: t, path: path}}
	e := recoveryEngine(t, path, b, nil)
	e.ledger["SBER"] = &ledgerPos{qty: 20, opened: 20, avg: 100}
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), code, 2<<20); err != nil {
		t.Fatal(err)
	}
	a := decisionTestArguments()
	a.Positions["SBER"] = 20
	a.Average["SBER"] = 100
	a.Quotes[0].Signal = strategy.Sell
	acts, c := e.decisionAudit.decide(a, b.Lot, productionDecisionDependencies(a.Config), nil)
	if len(acts) != 1 || acts[0].IsBuy || acts[0].Shares != 20 {
		t.Fatal(acts)
	}
	c.stage("after_rebalance", acts)
	c.stage("execution_candidates", acts)
	if err := c.place(context.Background(), e, 0, acts[0]); err != nil {
		t.Fatal(err)
	}
	c.end()
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	if len(b.requests) != 1 {
		t.Fatal("mock submission count", len(b.requests))
	}
	events := readSubmissionEvents(t, path)
	summary := map[string]any{"synthetic_only": true, "real_api_calls": 0, "mock_submit_calls": len(b.requests), "order_status": "working, no fills", "cycle_id": c.id, "action_id": events[0].DecisionActionID, "request_id": events[0].ID, "broker_order_id": events[1].BrokerOrderID, "code_id": code}
	raw, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "summary.json"), append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("synthetic cycle %s linked to one mock working order; zero broker API calls", c.id)
}

func TestDecisionAuditArtifactReplay(t *testing.T) {
	dir := os.Getenv("TRADERTIP_CYCLE_AUDIT_IN")
	if dir == "" {
		t.Skip("artifact replay not requested")
	}
	code := os.Getenv("TRADERTIP_CYCLE_CODE_ID")
	if !decisionValidHash(code) {
		t.Fatal("source manifest SHA256 required")
	}
	f, err := os.Open(filepath.Join(dir, "audit/events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	records, err := readDecisionAudit(f, 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	cycles := map[string]bool{}
	for _, r := range records {
		if r.CodeID != code {
			t.Fatal("unexpected source version")
		}
		if r.Envelope != nil {
			raw, err := json.Marshal(r.Envelope)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = replayDecisionEnvelope(raw, code); err != nil {
				t.Fatal(err)
			}
			checked++
			cycles[r.Cycle] = true
		}
	}
	events := readSubmissionEvents(t, filepath.Join(dir, "engine.json"))
	if checked != 1 || len(events) != 2 || !cycles[events[0].CycleID] || events[0].DecisionActionID != events[0].CycleID+"/execution/0" || events[1].ID != events[0].ID || events[1].BrokerOrderID == "" {
		t.Fatal("decision/request/order join incomplete")
	}
	t.Logf("independent process: %d replayed decision; durable request/order join PASS", checked)
}

func BenchmarkDecisionObservation112(b *testing.B) {
	a := decisionTestArguments()
	a.Quotes = nil
	a.Instruments = map[string]decisionInstrument{}
	for i := 0; i < 112; i++ {
		ticker := fmt.Sprintf("S%03d", i)
		a.Quotes = append(a.Quotes, mkQuote(ticker, 100, 0, 0, strategy.Hold))
		a.Instruments[ticker] = decisionInstrument{Lot: 10, Tick: .01, KnownAt: a.At.Add(-time.Hour), Source: "synthetic"}
	}
	lot := func(string) int { return 10 }
	b.Run("plain", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			decideWithDependencies(a.Config, a.Quotes, a.Positions, a.Free, a.Equity, lot, a.LastTrade, a.At, a.Average, a.Scaled, a.Hurdle, a.Peak, a.Gates, decisionDependencies{}, nil)
		}
	})
	b.Run("observed", func(b *testing.B) {
		_, sample, err := observeDecision(a, decisionTestCode, lot, decisionDependencies{}, nil, nil)
		if err != nil {
			b.Fatal(err)
		}
		raw, err := json.Marshal(sample)
		if err != nil {
			b.Fatal(err)
		}
		// Measure CPU/allocations for capture only; disk sync is not included.
		b.ResetTimer()
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_, e, err := observeDecision(a, decisionTestCode, lot, decisionDependencies{}, nil, nil)
			if err != nil {
				b.Fatal(err)
			}
			if bytes.Equal(e.Input.Config["MaxShare"], []byte("null")) {
				b.Fatal("lost input")
			}
		}
		b.ReportMetric(float64(len(raw)), "envelope-bytes")
	})
}
