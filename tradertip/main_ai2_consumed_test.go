package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/strategy"
)

func consumedAI2Fixture(t *testing.T, module, forecast bool) (*AI2, *decisionEnvelope, string) {
	t.Helper()
	at := time.Now().Add(-time.Second)
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": releaseAuthorityRecord(at)}, at)
	m, p := ai2ObservedSignalsAt(a, "SBER", at)
	set := strategy.NewSet(strategy.SetConfig{})
	var rows []strategy.Result
	if module {
		rows = append(rows, m)
	}
	if forecast {
		rows = append(rows, p)
	}
	raw := set.AI2ObservationFrom(rows)
	args := decisionTestArguments()
	args.At = time.Now()
	q := &args.Quotes[0]
	q.Strats = set.ScoresFrom(rows)
	q.StratsMap = set.ScoreMapFrom(rows)
	q.StratsFired = set.FiredMapFrom(rows)
	q.ai2Observation = raw
	q.ai2ObservationID = ai2ObservationHash(raw)
	return a, decisionTestCapture(t, args, decisionDependencies{}, nil), raw
}

func TestAI2ConsumedNativeReplayBothClocksAndSelectedComponents(t *testing.T) {
	for _, selected := range [][2]bool{{true, true}, {true, false}, {false, true}} {
		a, envelope, raw := consumedAI2Fixture(t, selected[0], selected[1])
		if err := os.Remove(a.release.certificate); err != nil {
			t.Fatal(err)
		}
		// Offline validation still uses the original bytes, after source deletion.
		for i := 0; i < 2; i++ {
			binding, err := verifyConsumedAI2(envelope, []string{raw})
			if err != nil || len(binding) != 1 {
				t.Fatal(err, binding)
			}
			if !binding[0].RequestedAt.Before(binding[0].ReceivedAt) || binding[0].ReceivedAt.After(binding[0].UsedAt) {
				t.Fatal("receipt clocks were replaced", binding)
			}
			count := 0
			for _, enabled := range selected {
				if enabled {
					count++
				}
			}
			if len(binding[0].Sources) != count {
				t.Fatal("disabled source was treated as consumed")
			}
		}
	}
}

func TestAI2ConsumedMutationsFailNativeValidation(t *testing.T) {
	for _, kind := range []string{"request-clock", "receipt-clock", "missing-clock", "issue", "ticker", "provider-value", "state", "feature", "fired", "vector", "missing", "duplicate", "foreign", "expired-at-use"} {
		t.Run(kind, func(t *testing.T) {
			_, envelope, raw := consumedAI2Fixture(t, true, true)
			var observation ai2ConsumedObservation
			if err := json.Unmarshal([]byte(raw), &observation); err != nil {
				t.Fatal(err)
			}
			rows := []string{raw}
			switch kind {
			case "request-clock":
				observation.Trace.At = observation.ReceivedAt.Add(time.Second)
			case "receipt-clock":
				observation.ReceivedAt = envelope.Input.At.Add(time.Second)
			case "missing-clock":
				observation.ReceivedAt = time.Time{}
			case "issue":
				observation.Trace.Issue = "snapshot_unavailable"
			case "ticker":
				observation.Trace.Ticker = "GAZP"
			case "provider-value":
				observation.Trace.Module.Score = .1
			case "state":
				observation.Trace.State = "{}"
			case "feature":
				envelope.Input.Quotes[0].Fields["StratsMap"] = json.RawMessage(`{"ИИ2-модуль":0.1,"ИИ2-прогноз":0.8333333333333334}`)
			case "fired":
				envelope.Input.Quotes[0].Fields["StratsFired"] = json.RawMessage(`{"ИИ2-модуль":false,"ИИ2-прогноз":true}`)
			case "vector":
				envelope.Input.Quotes[0].Fields["Strats"] = json.RawMessage(`[0]`)
			case "missing":
				rows = nil
			case "duplicate":
				rows = append(rows, raw)
			case "foreign":
				rows = []string{raw + " "}
			case "expired-at-use":
				envelope.Input.At = envelope.Input.At.Add(2 * time.Hour)
			}
			if kind == "request-clock" || kind == "receipt-clock" || kind == "missing-clock" || kind == "issue" || kind == "ticker" || kind == "provider-value" || kind == "state" {
				changed, _ := json.Marshal(observation)
				rows = []string{string(changed)}
				// Rebinding the receipt hash must not bypass native semantic checks.
				envelope.Input.Quotes[0].Trace.AI2ObservationID = ai2ObservationHash(rows[0])
			}
			if result, err := verifyConsumedAI2(envelope, rows); err == nil || result != nil {
				t.Fatal("invalid receipt verified", kind, result)
			}
		})
	}
}

func TestAI2ConsumedCaptureIsOptInAndNeverChangesSignals(t *testing.T) {
	at := time.Now()
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": releaseAuthorityRecord(at)}, at)
	set := strategy.NewSet(strategy.SetConfig{})
	legacyM, legacyP := ai2Signals(a)("SBER")
	observedM, observedP := ai2Signals(a, true)("SBER")
	legacy, _ := json.Marshal([]strategy.Result{legacyM, legacyP})
	observed, _ := json.Marshal([]strategy.Result{observedM, observedP})
	if !bytes.Equal(legacy, observed) || set.AI2ObservationFrom([]strategy.Result{legacyM, legacyP}) != "" {
		t.Fatal("capture changed normal evaluation")
	}
	if set.AI2ObservationFrom([]strategy.Result{observedM, observedP}) == "" {
		t.Fatal("opt-in capture missing")
	}
	if err := os.Remove(a.release.certificate); err != nil {
		t.Fatal(err)
	}
	m, p := ai2Signals(a, true)("SBER")
	if m.Fired || p.Fired {
		t.Fatal("new evaluation reused revoked receipt")
	}
	q := Quote{ai2Observation: set.AI2ObservationFrom([]strategy.Result{m, p})}
	raw, _ := json.Marshal(q)
	if bytes.Contains(raw, []byte("certificate")) || bytes.Contains(raw, []byte("ai2Observation")) {
		t.Fatal("private receipt leaked to quote/UI")
	}
}

func TestAI2ConsumedDisabledSourceCannotHideInVector(t *testing.T) {
	_, envelope, raw := consumedAI2Fixture(t, true, false)
	var vector []float64
	if err := json.Unmarshal(envelope.Input.Quotes[0].Fields["Strats"], &vector); err != nil {
		t.Fatal(err)
	}
	vector[14] = .5 // The absent forecast cannot be an unaccounted model feature.
	envelope.Input.Quotes[0].Fields["Strats"], _ = json.Marshal(vector)
	if _, err := verifyConsumedAI2(envelope, []string{raw}); err == nil {
		t.Fatal("disabled AI2 forecast had a nonzero consumed feature")
	}
}

func TestAI2ConsumedJournalRejectsDroppedAndReboundEvidence(t *testing.T) {
	_, envelope, raw := consumedAI2Fixture(t, true, true)
	profile, err := recoveryEngine(t, "", &fakeBroker{}, nil).captureDecisionParameterProfile(nil)
	if err != nil {
		t.Fatal(err)
	}
	journal, _ := testDecisionJournal(t)
	q := Quote{ai2Observation: raw, ai2ObservationID: ai2ObservationHash(raw)}
	if err := journal.writeParameterProfile("synthetic", envelope.Input.At, profile, envelope, q); err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	rows, snapshots, err := collectConsumedAI2([]Quote{q})
	if err != nil || len(rows) != 1 || len(snapshots) != 1 {
		t.Fatal(err)
	}
	for _, broken := range []Quote{{ai2ObservationID: q.ai2ObservationID}, {ai2Observation: raw, ai2ObservationID: strings.Repeat("f", 64)}} {
		if _, _, err := collectConsumedAI2([]Quote{broken}); err == nil {
			t.Fatal("missing/foreign receipt collected")
		}
	}
	tooLarge := Quote{ai2Observation: strings.Repeat("x", strategy.MaxProviderObservation+1)}
	tooLarge.ai2ObservationID = ai2ObservationHash(tooLarge.ai2Observation)
	if _, _, err := collectConsumedAI2([]Quote{tooLarge}); err == nil {
		t.Fatal("unbounded receipt collected")
	}
	q.EntryDataIssue = "synthetic-invalid-history"
	stripUnusableSignal(&q)
	if q.ai2Observation != "" || q.ai2ObservationID != "" {
		t.Fatal("quarantined signal retained claimed consumed observation")
	}
}

func TestAI2ConsumedWholeWatchlistFitsParameterAudit(t *testing.T) {
	at := time.Now().Add(-time.Second)
	rec := releaseAuthorityRecord(at)
	for i := 1; i <= 32; i++ {
		rec.Forecast = append(rec.Forecast, AI2Point{Time: at.Add(time.Duration(i) * 15 * time.Minute), Price: 100, Lo: 99, Hi: 101})
	}
	const n = 112
	names := make([]string, n)
	records := make(map[string]AI2Rec, n)
	for i := range names {
		names[i] = fmt.Sprintf("T%03d", i)
		records[names[i]] = rec
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "predictions.sandbox.json")
	writeAI2PublicationFixture(t, path, ai2File{GeneratedAt: at.Format(time.RFC3339Nano), Timeframe: "15min", Horizon: 10, Tickers: records})
	a := NewAI2(path, 0)
	set := strategy.NewSet(strategy.SetConfig{})
	quotes := make([]Quote, n)
	var envelope decisionEnvelope
	envelope.Input.Quotes = make([]decisionQuote, n)
	inlineBytes := 0
	for i, ticker := range names {
		m, p := ai2ObservedSignalsAt(a, ticker, at)
		rows := []strategy.Result{m, p}
		q := decisionTestArguments().Quotes[0]
		q.Ticker, q.Strats, q.StratsMap, q.StratsFired = ticker, set.ScoresFrom(rows), set.ScoreMapFrom(rows), set.FiredMapFrom(rows)
		q.ai2Observation = set.AI2ObservationFrom(rows)
		q.ai2ObservationID = ai2ObservationHash(q.ai2Observation)
		wire, err := decisionQuoteSnapshot(q)
		if err != nil || q.ai2Observation == "" {
			t.Fatal("fixture did not capture the provider pair", ticker, err)
		}
		inlineBytes += len(q.ai2Observation)
		quotes[i], envelope.Input.Quotes[i] = q, wire
	}
	if inlineBytes <= decisionAuditMaxRecord/4 {
		t.Fatalf("fixture does not exceed the original inline budget: %d bytes", inlineBytes)
	}
	envelope.Input.At = time.Now()
	profile, err := recoveryEngine(t, "", &fakeBroker{}, nil).captureDecisionParameterProfile(nil)
	if err != nil {
		t.Fatal(err)
	}
	journal, eventsPath := testDecisionJournal(t)
	if err := journal.writeParameterProfile("full-watchlist", envelope.Input.At, profile, &envelope, quotes...); err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(eventsPath), "parameter-profiles.jsonl"))
	var row decisionParameterAuditRecord
	if err != nil || json.Unmarshal(raw, &row) != nil || row.Issue != "" || !validParameterEvidenceSchema(row) || len(row.AI2Observations) != n || len(row.AI2Snapshots) != 1 {
		t.Fatalf("full-watchlist AI2 evidence: %q, %d observations, %d snapshots, %v", row.Issue, len(row.AI2Observations), len(row.AI2Snapshots), err)
	}
	bindings, err := verifyConsumedAI2WithSnapshots(&envelope, row.AI2Observations, row.AI2Snapshots)
	if err != nil || len(bindings) != n {
		t.Fatalf("full-watchlist replay: %d bindings, %v", len(bindings), err)
	}
	for i, binding := range bindings {
		if binding.Ticker != names[i] || binding.ObservationID != quotes[i].ai2ObservationID {
			t.Fatalf("wrong original AI2 receipt for %s: %+v", names[i], binding)
		}
	}
	for _, extra := range []string{row.AI2Snapshots[0], "{}"} {
		if _, err := verifyConsumedAI2WithSnapshots(&envelope, row.AI2Observations, append(row.AI2Snapshots, extra)); err == nil {
			t.Fatal("duplicate or unreferenced snapshot accepted")
		}
	}
}

func TestAI2ConsumedMixedSidecarsKeepLegacyAndRefusedObservations(t *testing.T) {
	dir := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, "", br, nil)
	e.SetManual(true)
	e.cfg.MaxShare = .2
	at := time.Now()
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": releaseAuthorityRecord(at)}, at)
	e.SetAI2Store(a)
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AI2StrategyName: true, strategy.AI2ProgName: true}})
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		set.SetAI2Signals(ai2Signals(a, i != 0))
		if i == 2 {
			if err := os.Remove(a.release.certificate); err != nil {
				t.Fatal(err)
			}
		}
		e.Cycle(context.Background(), workflowTestSource{}, set, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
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
	result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20)
	if err != nil || len(result.Bindings) != 3 {
		t.Fatal(err, result)
	}
	if len(result.Bindings[0].Binding.ConsumedAI2) != 0 || len(result.Bindings[1].Binding.ConsumedAI2) != 1 || len(result.Bindings[2].Binding.ConsumedAI2) != 1 {
		t.Fatal("mixed sidecar coverage changed", result)
	}
	if !result.Bindings[1].Binding.ConsumedAI2[0].CandidateEligible || result.Bindings[2].Binding.ConsumedAI2[0].CandidateEligible {
		t.Fatal("refusal not preserved", result)
	}
	if br.buys+br.sells != 0 || result.ExecutionAuthorized || result.FullProfileReady {
		t.Fatal("recording changed financial authority")
	}
	lines := bytes.Split(bytes.TrimSpace(profiles), []byte("\n"))
	for _, kind := range []string{"drop", "downgrade", "foreign", "unknown-schema", "missing-snapshot", "changed-snapshot"} {
		var row decisionParameterAuditRecord
		if err := json.Unmarshal(lines[2], &row); err != nil {
			t.Fatal(err)
		}
		switch kind {
		case "drop":
			row.AI2Observations = nil
		case "downgrade":
			row.AI2Observations = nil
			row.Schema = decisionParameterAuditSchema
		case "foreign":
			row.AI2Observations[0] += " "
		case "unknown-schema":
			row.Schema = "unverified"
		case "missing-snapshot":
			row.AI2Snapshots = nil
		case "changed-snapshot":
			row.AI2Snapshots[0] += " "
		}
		row.Digest, _ = parameterAuditDigest(row)
		changed, _ := json.Marshal(row)
		input := bytes.Join([][]byte{lines[0], lines[1], changed, nil}, []byte("\n"))
		if _, err := verifyDecisionParameterAudit(events, input, decisionParametersCode(), 8<<20); err == nil {
			t.Fatal("rehashed incomplete sidecar passed", kind)
		}
	}
}
