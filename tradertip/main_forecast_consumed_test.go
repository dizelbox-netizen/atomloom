package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/strategy"
)

func TestForecastConsumedActualCycleBindsOriginalParameters(t *testing.T) {
	e, ai, _, audit := aiRecommendationCycleFixture(t)
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AIStrategyName: true, strategy.AIProgName: true}})
	set.SetNativeAISignal(aiStrategySignal(ai, true))
	set.SetNativeAIProgSignal(aiProgSignal(ai, nil, true), false)
	pipeline := definitionPipeline()
	pipeline.IntervalMinutes = 1
	_, definition, _ := captureDefinitionForTest(t, e, set, pipeline, time.Now())
	e.Cycle(context.Background(), workflowTestSource{}, set, []Stock{{Ticker: "SBER"}, {Ticker: "LKOH"}}, 1, 5, .001, .001)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	events, err := os.ReadFile(filepath.Join(audit, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := os.ReadFile(filepath.Join(audit, "parameter-profiles.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20, definition)
	if err != nil || len(result.Bindings) != 1 {
		t.Fatal("actual Cycle original forecasts failed", err)
	}
	binding := result.Bindings[0].Binding
	if len(binding.ConsumedForecasts) != 2 || len(binding.ConsumedAI) != 2 || binding.FullProfileReady || binding.ExecutionAuthorized || binding.LiveApproved {
		t.Fatal("incomplete or authorized forecast binding")
	}
	var row decisionParameterAuditRecord
	if json.Unmarshal(bytes.TrimSpace(profiles), &row) != nil || row.Schema != aiTradeAuditSchema || len(row.ForecastObservations) != 2 || len(row.ForecastParameters) != 1 {
		t.Fatal("forecast parameter deduplication failed")
	}
	for _, b := range binding.ConsumedForecasts {
		if b.DefinitionID != definition.Info().ID || b.Branch != "detached_forecast_fallback" {
			t.Fatal("definition/branch missing")
		}
	}
	for _, raw := range bytes.Split(bytes.TrimSpace(events), []byte{'\n'}) {
		var record decisionAuditRecord
		if json.Unmarshal(raw, &record) != nil || record.Stage != "decision" || record.Envelope == nil {
			continue
		}
		for i := range record.Envelope.Input.Quotes {
			record.Envelope.Input.Quotes[i].Trace.ForecastObservationID = ""
		}
		if _, err := verifyConsumedForecasts([]byte(row.Profile), record.Envelope, nil, nil, definition, binding.ConsumedForecasts[0].UsedAt); err == nil {
			t.Fatal("native definition accepted omitted original forecast evidence")
		}
	}
	e.SetAI(nil)
	if _, err = verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20, definition); err != nil {
		t.Fatal("offline verification reread current AI", err)
	}
	if e.br.(*decisionSandboxBroker).buys+e.br.(*decisionSandboxBroker).sells != 0 {
		t.Fatal("research mutated broker")
	}
	for name, mutate := range map[string]func(*decisionParameterAuditRecord){
		"missing_receipts":   func(r *decisionParameterAuditRecord) { r.ForecastObservations = nil },
		"missing_parameters": func(r *decisionParameterAuditRecord) { r.ForecastParameters = nil },
		"duplicate_parameters": func(r *decisionParameterAuditRecord) {
			r.ForecastParameters = append(r.ForecastParameters, r.ForecastParameters[0])
		},
		"schema_downgrade":     func(r *decisionParameterAuditRecord) { r.Schema = aiRecommendationAuditSchema },
		"receipt_substitution": func(r *decisionParameterAuditRecord) { r.ForecastObservations[0] = r.ForecastObservations[1] },
	} {
		t.Run(name, func(t *testing.T) {
			var changed decisionParameterAuditRecord
			json.Unmarshal(bytes.TrimSpace(profiles), &changed)
			mutate(&changed)
			changed.Digest, _ = parameterAuditDigest(changed)
			raw, _ := json.Marshal(changed)
			if _, err := verifyDecisionParameterAudit(events, append(raw, '\n'), decisionParametersCode(), 8<<20, definition); err == nil {
				t.Fatal("resealed forged sidecar accepted")
			}
		})
	}
	if folder := os.Getenv("TRADERTIP_FORECAST_CONSUMED_EXPORT"); folder != "" {
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
		resultRaw, _ := json.Marshal(result)
		for name, raw := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles, "definition.json": definition.Artifact(), "result.json": append(resultRaw, '\n')} {
			if err := os.WriteFile(filepath.Join(folder, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestForecastConsumedBranchesReplayAndRejectAlteration(t *testing.T) {
	for _, kind := range []string{"offered", "fallback", "source-refusal", "ai2-offered", "ai2-refused", "ai2-expired"} {
		t.Run(kind, func(t *testing.T) {
			profile, traceRaw, decision, args, code := forecastBufferDecisionFixture(t, kind)
			_, _, p, err := forecastBufferComponents(profile)
			if err != nil {
				t.Fatal(err)
			}
			var trace bufferProviderTrace
			json.Unmarshal(traceRaw, &trace)
			var envelope decisionEnvelope
			json.Unmarshal(decision, &envelope)
			provider, branch, err := replayObservedForecast(p, trace, &envelope)
			if err != nil {
				t.Fatal(err)
			}
			doc := forecastConsumed{Schema: forecastConsumedSchema, RequestedAt: trace.At, ReceivedAt: trace.At.Add(time.Millisecond), Trace: trace, Result: provider}
			raw, _ := json.Marshal(doc)
			args.Quotes[0].forecastObservationID = ai2ObservationHash(string(raw))
			args.Quotes[0].ProviderIssues = (&strategy.Set{}).ProviderIssuesFrom([]strategy.Result{provider})
			_, observed, err := observeDecision(args, code, func(string) int { return 10 }, decisionDependencies{}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			bindings, err := verifyConsumedForecasts(profile, observed, []string{string(raw)}, []string{string(p.Artifact())}, nil, trace.At.Add(2*time.Millisecond))
			if err != nil || len(bindings) != 1 || bindings[0].Branch != branch {
				t.Fatal("branch replay failed", branch, err)
			}
			for name, mutate := range map[string]func(*forecastConsumed){
				"clock":              func(d *forecastConsumed) { d.ReceivedAt = d.RequestedAt.Add(-time.Second) },
				"ticker":             func(d *forecastConsumed) { d.Trace.Ticker = "OTHER" },
				"result":             func(d *forecastConsumed) { d.Result.Score += .123 },
				"source":             func(d *forecastConsumed) { d.Trace.Source.Method = "other" },
				"parameter_identity": func(d *forecastConsumed) { d.Trace.ParametersID = decisionTestCode },
			} {
				t.Run(name, func(t *testing.T) {
					var altered forecastConsumed
					json.Unmarshal(raw, &altered)
					mutate(&altered)
					changed, _ := json.Marshal(altered)
					// Rebind the outer receipt digest: the negative case must fail on
					// mathematical/input/clock validation, not just a stale checksum.
					copyEnvelope := *observed
					copyEnvelope.Input.Quotes = append([]decisionQuote(nil), observed.Input.Quotes...)
					copyEnvelope.Input.Quotes[0].Trace.ForecastObservationID = ai2ObservationHash(string(changed))
					if _, err := verifyConsumedForecasts(profile, &copyEnvelope, []string{string(changed)}, []string{string(p.Artifact())}, nil, trace.At.Add(2*time.Millisecond)); err == nil {
						t.Fatal("rebound altered forecast accepted")
					}
				})
			}
		})
	}
}

func TestForecastConsumedWindowCheckPreservesEarlierProjection(t *testing.T) {
	d, training := webForecastAvailabilityFixture(t)
	day := training.AddDate(0, 0, 1)
	root, err := d.ai.Config().Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	writeDeclaredAIForecastDay(t, root, day, "SBER", []float64{100, 100, 100})
	p, err := d.ai.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	at := day.Add(10*time.Hour + 15*time.Minute)
	source, err := p.ForecastSourceAt(day, "SBER", at)
	if err != nil || source.Method != "network" || source.Issue != "" {
		t.Fatal("network fixture unavailable", source, err)
	}
	trace := bufferProviderTrace{At: at, Ticker: "SBER", Source: &source, CheckProjection: true,
		Fallback: &aistrat.ParametersInput{Day: at, At: at, Ticker: "SBER", Bars: d.ai.DayBars(day, "SBER")}}
	old, branch, err := replayObservedForecast(p, trace, nil)
	set := &strategy.Set{}
	if err != nil || branch != "detached_forecast_fallback" || len(set.ProviderIssuesFrom([]strategy.Result{old})) != 0 {
		t.Fatal("historical projection acquired new refusal", old, branch, err)
	}
	trace.CheckInputWindow = true
	current, branch, err := replayObservedForecast(p, trace, nil)
	issues := set.ProviderIssuesFrom([]strategy.Result{current})
	if err != nil || branch != "detached_forecast_fallback" || current.Fired || len(issues) != 1 || issues[0].Code != "provider_source_unavailable" {
		t.Fatal("current projection did not refuse short input", current, issues, branch, err)
	}
}

func TestForecastConsumedReversalCheckPreservesEarlierProjection(t *testing.T) {
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	root, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(mskZone).AddDate(0, 0, -2)
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, mskZone)
	writeDeclaredAIForecastDay(t, root, day, "SBER", []float64{100, 100, 100})
	at := day.Add(10*time.Hour + 15*time.Minute)
	p, err := ai.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	source, err := p.ForecastSourceAt(day, "SBER", at)
	if err != nil || source.Method != "fallback" {
		t.Fatal("unexpected forecast source", source, err)
	}
	trace := bufferProviderTrace{At: at, Ticker: "SBER", Source: &source, CheckProjection: true, CheckInputWindow: true,
		Fallback: &aistrat.ParametersInput{Day: at, At: at, Ticker: "SBER", Bars: ai.DayBars(day, "SBER")}}
	previous, _, err := replayObservedForecast(p, trace, nil)
	set := &strategy.Set{}
	if err != nil || len(set.ProviderIssuesFrom([]strategy.Result{previous})) != 0 {
		t.Fatal("historical network-only projection changed", previous, err)
	}
	trace.CheckReversalWindow = true
	current, _, err := replayObservedForecast(p, trace, nil)
	issues := set.ProviderIssuesFrom([]strategy.Result{current})
	if err != nil || current.Fired || len(issues) != 1 || issues[0].Code != "provider_source_unavailable" {
		t.Fatal("current projection accepted the incomplete reversal window", current, issues, err)
	}
}

func TestForecastConsumedPrivateEvidenceAndRejectedQuoteClearing(t *testing.T) {
	e, ai, _, _ := aiRecommendationCycleFixture(t)
	defer e.closeDecisionAudit()
	set := strategy.NewSet(strategy.SetConfig{})
	r := aiObservedForecast(ai, nil, "SBER", time.Now())
	receipt, parameters := set.ForecastObservationFrom([]strategy.Result{r})
	if receipt == "" || parameters == "" {
		t.Fatal("original evidence absent")
	}
	raw, _ := json.Marshal(r)
	if bytes.Contains(raw, []byte(forecastConsumedSchema)) || bytes.Contains(raw, []byte("all_in_memory_parameters")) {
		t.Fatal("private evidence leaked into API")
	}
	q := Quote{Ticker: "SBER", EntryDataIssue: "expired", forecastObservation: receipt, forecastObservationID: ai2ObservationHash(receipt), forecastParameters: parameters}
	stripUnusableSignal(&q)
	if q.forecastObservation != "" || q.forecastObservationID != "" || q.forecastParameters != "" {
		t.Fatal("rejected quote retained forecast evidence")
	}
	wrong := strategy.WithForecastObservation(strategy.Result{Name: strategy.AI2ProgName}, receipt, parameters)
	if a, b := set.ForecastObservationFrom([]strategy.Result{wrong}); a != "" || b != "" {
		t.Fatal("foreign source created a native receipt")
	}
}

func TestHistoricalForecastReplayIgnoresUnobservedChartCache(t *testing.T) {
	d, day := webForecastAvailabilityFixture(t)
	at := day.Add(15 * time.Hour)
	if curve := d.ai.ForecastAt(day, "SBER", at); len(curve) == 0 {
		t.Fatal("cache control absent")
	}
	root, err := d.ai.Config().Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	prices := make([]float64, 60)
	for i := range prices {
		prices[i] = 100 + float64(i)*.1
	}
	writeDeclaredAIForecastDay(t, root, day, "SBER", prices)
	var trace bufferProviderTrace
	provider := historicalForecastTrace(t, d.ai, nil, "SBER", at, &trace)
	p, err := aistrat.ParseParameters([]byte(trace.parameters))
	if err != nil || trace.Fallback == nil {
		t.Fatal("original forecast inputs absent", err)
	}
	view, err := p.ReplayForecast(*trace.Fallback)
	if err != nil {
		t.Fatal(err)
	}
	cached := d.ai.ForecastAt(day, "SBER", at)
	cachedRaw, _ := json.Marshal(cached)
	observedRaw, _ := json.Marshal(view.Forecast)
	if bytes.Equal(cachedRaw, observedRaw) {
		t.Fatal("negative cache control did not differ from newly observed inputs")
	}
	a, _ := json.Marshal(provider)
	b, _ := json.Marshal(forecastPlanResult(view.Plan))
	if !bytes.Equal(a, b) {
		t.Fatal("audited provider substituted chart cache for captured inputs")
	}
}
