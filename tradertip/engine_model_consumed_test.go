package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/model"
	"tradertip/internal/strategy"
	"tradertip/internal/tune"
)

func experienceConsumedFixture(t *testing.T) (*Engine, *executionprofile.Snapshot, *decisionEnvelope, string) {
	t.Helper()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e.SetModel(an)
	at := time.Now()
	e.gateCtx["SBER"] = &gateCounts{peak: 2, knife: 1, wall: 3, last: at.Add(-time.Minute)}
	q := experienceIsolationQuote()
	q.traceSignal, q.traceScore = q.Raw, q.Score
	quotes := []Quote{q}
	raw := e.applyModelToQuotesObserved(quotes, at, true)
	profile, err := e.captureDecisionParameterProfile(nil)
	if err != nil {
		t.Fatal(err)
	}
	profile, err = bindOriginalExperienceProfile(profile, raw)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := decisionQuoteSnapshot(quotes[0])
	if err != nil {
		t.Fatal(err)
	}
	envelope := &decisionEnvelope{Input: decisionInputs{At: at, Quotes: []decisionQuote{wire}}}
	return e, profile, envelope, raw
}

func TestExperienceConsumedOriginalInputsSurviveLaterModelAndGateChanges(t *testing.T) {
	e, profile, envelope, raw := experienceConsumedFixture(t)
	binding, err := verifyConsumedExperience(string(profile.Artifact()), envelope, raw, time.Now())
	if err != nil || binding == nil || binding.Mode != "FROZEN_RESEARCH" || binding.Evaluations != 1 || binding.ModelID == "" || binding.ClockBoundToCycle {
		t.Fatal("original inference not linked", binding, err)
	}
	e.gateCtx["SBER"].peak = 99
	replacement, _ := model.NewAnalyzer("")
	replacement.Rebuild(experienceIsolationTrades(t, false))
	e.SetModel(replacement)
	again, err := verifyConsumedExperience(string(profile.Artifact()), envelope, raw, time.Now())
	if err != nil || !reflect.DeepEqual(binding, again) || binding.ModelID == e.modelState().Snapshot.ID {
		t.Fatal("later model/gate capture replaced original consumption", err)
	}
}

func TestExperienceConsumedProfilePreservesOriginalOtherComponents(t *testing.T) {
	e, _, _, raw := experienceConsumedFixture(t)
	e.SetParamProvider(profileProvider(t, true, false))
	before, err := e.captureCandidateProfile()
	if err != nil {
		t.Fatal(err)
	}
	after, err := bindOriginalExperienceProfile(before, raw)
	if err != nil || !bytes.Equal(before.Artifact(), after.Artifact()) {
		t.Fatal("binding original model dropped another captured component or blocker", err)
	}
	var tuningCaptured bool
	for _, part := range after.Info().Components {
		if part.Name == "tuning" {
			tuningCaptured = part.State == "CAPTURED"
		}
	}
	if !tuningCaptured {
		t.Fatal("positive control did not contain an independent tuning snapshot")
	}
}

func TestExperienceConsumedCapturePreservesNativeTransform(t *testing.T) {
	e, _, _, _ := experienceConsumedFixture(t)
	for _, signal := range []strategy.Signal{strategy.Buy, strategy.Hold, strategy.Sell} {
		for _, strong := range []bool{false, true} {
			q := experienceIsolationQuote()
			q.Raw, q.AIStrongBuy = signal, strong
			left, right := []Quote{q}, []Quote{q}
			at := time.Now()
			e.applyModelToQuotes(left, at)
			if raw := e.applyModelToQuotesObserved(right, at, true); raw == "" || !reflect.DeepEqual(left, right) {
				t.Fatal("observation changed model decision")
			}
		}
	}
	// Independently calculated transformation controls exercise both score
	// caps and the buy/hold branches, including the owner's strong-AI rule.
	q := Quote{Raw: strategy.Hold, Score: .95}
	applyExperienceEstimate(&q, model.Estimate{Bias: .6, NetEdge: 1}, "id", false)
	if q.Raw != strategy.Buy || q.Score != 1 || q.ModelFactor != 1.5 {
		t.Fatal(q)
	}
	q = Quote{Raw: strategy.Buy, Score: -.95}
	applyExperienceEstimate(&q, model.Estimate{Bias: -.6, NetEdge: -1}, "id", false)
	if q.Raw != strategy.Hold || q.Score != -1 || q.ModelFactor != .25 {
		t.Fatal(q)
	}
	q = Quote{Raw: strategy.Buy, AIStrongBuy: true}
	applyExperienceEstimate(&q, model.Estimate{Bias: -.6}, "id", false)
	if q.Raw != strategy.Buy {
		t.Fatal("strong-AI contract changed")
	}
}

func TestExperienceConsumedRejectsRehashedSourceEstimateAndOutputChanges(t *testing.T) {
	_, profile, envelope, raw := experienceConsumedFixture(t)
	for name, change := range map[string]func(*experienceConsumption){
		"model":            func(d *experienceConsumption) { d.Model = "{}" },
		"gate":             func(d *experienceConsumption) { d.Gates["SBER"].Peak++ },
		"window":           func(d *experienceConsumption) { d.GateWindow = time.Nanosecond },
		"future gate":      func(d *experienceConsumption) { d.Gates["SBER"].Last = d.CompletedAt.Add(time.Second) },
		"feature":          func(d *experienceConsumption) { d.Quotes[0].Features.Vol++ },
		"estimate":         func(d *experienceConsumption) { d.Quotes[0].Estimate.Bias += .01 },
		"factor":           func(d *experienceConsumption) { d.Quotes[0].Output.Factor += .01 },
		"signal":           func(d *experienceConsumption) { d.Quotes[0].Output.Raw = strategy.Sell },
		"missing features": func(d *experienceConsumption) { d.Quotes[0].Features = nil },
		"missing quote":    func(d *experienceConsumption) { d.Quotes = nil },
		"mode":             func(d *experienceConsumption) { d.Mode = "RESEARCH_ONLY" },
		"clock":            func(d *experienceConsumption) { d.At = d.At.Add(-time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			var doc experienceConsumption
			if err := json.Unmarshal([]byte(raw), &doc); err != nil {
				t.Fatal(err)
			}
			change(&doc)
			changed, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := verifyConsumedExperience(string(profile.Artifact()), envelope, string(changed), time.Now()); err == nil {
				t.Fatal("changed original input or result accepted")
			}
		})
	}
	if _, err := verifyConsumedExperience(string(profile.Artifact()), envelope, "", time.Now()); err == nil {
		t.Fatal("missing read accepted")
	}
	q, _ := envelope.Input.Quotes[0].restore()
	q.Indicators = append([]float64(nil), q.Indicators...)
	q.Indicators[0] += .01
	envelope.Input.Quotes[0], _ = decisionQuoteSnapshot(q)
	if _, err := verifyConsumedExperience(string(profile.Artifact()), envelope, raw, time.Now()); err == nil {
		t.Fatal("other decision feature accepted")
	}
}

func TestExperienceConsumedClockAndSkippedQuoteGuards(t *testing.T) {
	e, profile, envelope, raw := experienceConsumedFixture(t)
	var doc experienceConsumption
	json.Unmarshal([]byte(raw), &doc)
	envelope.Input.CycleInputsID = strings.Repeat("a", 64)
	if _, err := verifyConsumedExperience(string(profile.Artifact()), envelope, raw, doc.CompletedAt.Add(-time.Nanosecond)); err == nil {
		t.Fatal("read after consumption accepted")
	}
	if result, err := verifyConsumedExperience(string(profile.Artifact()), envelope, raw, doc.CompletedAt); err != nil || !result.ClockBoundToCycle {
		t.Fatal(result, err)
	}
	quotes := []Quote{{Ticker: "SBER", Error: "source unavailable", Raw: strategy.Hold}}
	at := time.Now()
	raw = e.applyModelToQuotesObserved(quotes, at, true)
	wire, _ := decisionQuoteSnapshot(quotes[0])
	envelope = &decisionEnvelope{Input: decisionInputs{At: at, Quotes: []decisionQuote{wire}}}
	if result, err := verifyConsumedExperience(string(profile.Artifact()), envelope, raw, time.Now()); err != nil || result.Quotes != 1 || result.Evaluations != 0 {
		t.Fatal(result, err)
	}
}

func TestExperienceConsumedBrokerGuardNeverEvaluatesOrAuthorizes(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e.SetModel(an)
	at := time.Now()
	quotes := []Quote{experienceIsolationQuote()}
	want := []Quote{experienceIsolationQuote()}
	raw := e.applyModelToQuotesObserved(quotes, at, true)
	if !reflect.DeepEqual(quotes, want) || e.inferenceModel() != nil {
		t.Fatal("broker model guard bypassed")
	}
	profile, err := e.captureDecisionParameterProfile(nil)
	if err != nil {
		t.Fatal(err)
	}
	wire, _ := decisionQuoteSnapshot(quotes[0])
	envelope := &decisionEnvelope{Input: decisionInputs{At: at, Quotes: []decisionQuote{wire}}}
	result, err := verifyConsumedExperience(string(profile.Artifact()), envelope, raw, time.Now())
	if err != nil || result.Mode != "RESEARCH_ONLY" || result.ModelID != "" || result.Evaluations != 0 || !e.modelState().EntriesBlocked {
		t.Fatal(result, err)
	}
	if e.checkEntryRelease(time.Now(), Action{Ticker: "SBER", IsBuy: true}) == nil {
		t.Fatal("recording granted release")
	}
	e.SetModel(nil)
	if raw = e.applyModelToQuotesObserved(quotes, time.Now(), true); raw == "" || !e.modelState().EntriesBlocked {
		t.Fatal("detach erased hold receipt")
	}
}

func TestExperienceConsumedActualCycleRetainsOriginalModelBeforeLateReplacement(t *testing.T) {
	dir := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, filepath.Join(dir, "state.json"), br, nil)
	e.cfg.MaxShare, e.cfg.MinEntryScore = .2, .99
	e.SetManual(true)
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e.SetModel(an)
	originalID := e.modelState().Snapshot.ID
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	e.decisionAudit.parameters = func(p tune.ParamProvider) (*executionprofile.Snapshot, error) {
		profile, err := e.captureDecisionParameterProfile(p)
		replacement, _ := model.NewAnalyzer("")
		replacement.Rebuild(experienceIsolationTrades(t, false))
		e.SetModel(replacement)
		return profile, err
	}
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{}})
	e.Cycle(context.Background(), workflowTestSource{}, set, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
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
	if err != nil || len(result.Bindings) != 1 {
		t.Fatal("actual Cycle did not bind", err)
	}
	binding := result.Bindings[0].Binding.ConsumedExperience
	if binding == nil || binding.Evaluations != 1 || binding.ModelID != originalID || binding.ModelID == e.modelState().Snapshot.ID || !binding.ClockBoundToCycle || result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved || br.buys+br.sells != 0 {
		t.Fatal("original identity lost or execution escalated", binding)
	}
	var row decisionParameterAuditRecord
	if json.Unmarshal(bytes.TrimSpace(profiles), &row) != nil || !strings.HasSuffix(row.Schema, experienceAuditSuffix) || row.ExperienceObservation == "" {
		t.Fatal("receipt absent from native journal")
	}
	var original experienceConsumption
	if json.Unmarshal([]byte(row.ExperienceObservation), &original) != nil || len(original.Quotes) != 1 || original.Quotes[0].Estimate == nil || original.Quotes[0].Estimate.NetEdge == 0 {
		t.Fatal("actual Cycle did not exercise nonzero model inference")
	}
	captured, err := executionprofile.Parse([]byte(row.Profile))
	if err != nil {
		t.Fatal(err)
	}
	var modelBound bool
	for _, part := range captured.Info().Components {
		if part.Name == "experienceModel" {
			modelBound = part.State == "CAPTURED" && part.ID == originalID
		}
	}
	if !modelBound {
		t.Fatal("original profile omitted the consumed model")
	}
	row.ExperienceObservation = ""
	row.Schema = strings.TrimSuffix(row.Schema, experienceAuditSuffix)
	row.Digest, _ = parameterAuditDigest(row)
	changed, _ := json.Marshal(row)
	if _, err := verifyDecisionParameterAudit(events, append(changed, '\n'), decisionParametersCode(), 8<<20); err == nil {
		t.Fatal("rehashing omitted receipt bypassed model binding")
	}
	if root := os.Getenv("TRADERTIP_EXPERIENCE_CONSUMED_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(result)
		for name, data := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles, "result.json": append(raw, '\n')} {
			if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestExperienceConsumedRuntimeChainRetainsBrokerReleaseHold(t *testing.T) {
	in := runtimeChainFixture(t, true, "experience-hold")
	result, err := verifyRuntimeChain(in)
	if err != nil || result.Requests != 0 || result.OrderFills != 0 || result.RecordedExecutionLinked || result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved {
		t.Fatal("experience receipt granted dispatch or release", err, result)
	}
	for _, cycle := range result.Cycles {
		var found bool
		for _, part := range cycle.Components {
			if part.Name == "experienceModel" {
				found = true
				if part.State != "VERIFIED_NOT_CONSUMED_RELEASE_HOLD" {
					t.Fatal(part)
				}
			}
		}
		if !found {
			t.Fatal("experience coverage absent")
		}
	}
	exportRuntimeChain(t, in, result, "experience-hold")
}

func TestExperienceConsumedDisabledAndUnavailableStayExplicit(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	at := time.Now()
	quotes := []Quote{experienceIsolationQuote()}
	if raw := e.applyModelToQuotesObserved(quotes, at, true); raw != "" {
		t.Fatal("disabled model fabricated consumption")
	}
	profile, err := e.captureDecisionParameterProfile(nil)
	if err != nil {
		t.Fatal(err)
	}
	wire, _ := decisionQuoteSnapshot(quotes[0])
	envelope := &decisionEnvelope{Input: decisionInputs{At: at, Quotes: []decisionQuote{wire}}}
	if binding, err := verifyConsumedExperience(string(profile.Artifact()), envelope, "", at); err != nil || binding != nil {
		t.Fatal(binding, err)
	}
	quotes[0].traceModel = .1
	envelope.Input.Quotes[0], _ = decisionQuoteSnapshot(quotes[0])
	if _, err := verifyConsumedExperience(string(profile.Artifact()), envelope, "", at); err == nil {
		t.Fatal("unattributed model influence accepted")
	}
	quotes[0].traceModel = 0
	an, _ := model.NewAnalyzer("")
	e.SetModel(an)
	e.SetModel(nil)
	raw := e.applyModelToQuotesObserved(quotes, at, true)
	profile, err = e.captureDecisionParameterProfile(nil)
	if err != nil {
		t.Fatal(err)
	}
	envelope.Input.Quotes[0], _ = decisionQuoteSnapshot(quotes[0])
	if binding, err := verifyConsumedExperience(string(profile.Artifact()), envelope, raw, time.Now()); err != nil || binding.Mode != "UNAVAILABLE" || binding.Evaluations != 0 || binding.ModelID != "" {
		t.Fatal(binding, err)
	}
}

func TestExperienceConsumedConcurrentResearchDoesNotChangeReceipt(t *testing.T) {
	e, profile, envelope, raw := experienceConsumedFixture(t)
	list := experienceIsolationTrades(t, false)
	want, err := verifyConsumedExperience(string(profile.Artifact()), envelope, raw, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 30; i++ {
			e.Model().Rebuild(list)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 30; i++ {
			got, err := verifyConsumedExperience(string(profile.Artifact()), envelope, raw, time.Now())
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Error("replay drifted during research", err)
				return
			}
		}
	}()
	wg.Wait()
}
