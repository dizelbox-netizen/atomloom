package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/executionprofile"
	"tradertip/internal/forecastbuffer"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

const forecastConsumedSchema = "ai-forecast-consumed-v1"
const forecastConsumedAuditSchema = "decision-parameter-audit-v5-forecast"
const forecastReceiptMaxBytes = 16 << 20

type forecastConsumed struct {
	Schema      string              `json:"schema"`
	RequestedAt time.Time           `json:"requestedAt"`
	ReceivedAt  time.Time           `json:"receivedAt"`
	Trace       bufferProviderTrace `json:"trace"`
	Result      strategy.Result     `json:"result"`
}

// Audit mode deliberately computes from one detached parameter set. A later
// snapshot plus a possibly cached live plan cannot establish original inputs.
// The normal UI/cached provider is unchanged when capture is disabled.
func aiProgObservedResultAt(ai *aistrat.AIStrategy, buf *forecastBuffer, ticker string, at time.Time, trace *bufferProviderTrace) strategy.Result {
	*trace = bufferProviderTrace{At: at, Ticker: ticker, CheckProjection: true, CheckInputWindow: true, CheckReversalWindow: true}
	unavailable := func(issue string) strategy.Result {
		trace.Issue = issue
		return strategy.UnavailableProviderResult(strategy.AIProgName, "provider_source_unavailable")
	}
	if ai == nil {
		return unavailable("forecast_parameters_unavailable")
	}
	p, err := ai.TradingParametersForTickerAt(ticker, at)
	if err != nil {
		return unavailable("forecast_parameters_unavailable")
	}
	trace.ParametersID, trace.parameters = p.Info().ID, string(p.Artifact())
	source, err := p.ForecastSourceAt(at, ticker, at)
	if err != nil {
		return unavailable("forecast_source_unavailable")
	}
	trace.Source = &source
	if source.Issue != "" {
		code := "provider_source_unavailable"
		if source.Issue == "forecast_inputs_after_request" {
			code = "provider_inputs_after_request"
		}
		return strategy.UnavailableProviderResult(strategy.AIProgName, code)
	}
	if buf != nil {
		entry, observation, err := checkedSandboxBufferOffer(ai, p, buf, ticker, at)
		trace.Buffer = observation
		if err != nil {
			return unavailable("buffer_capture_unavailable")
		}
		if entry.Offered {
			return forecastEntryResult(entry)
		}
	}
	_, input, inputErr := ai.SandboxForecastInputAt(at, ticker, at)
	if inputErr != nil {
		return unavailable("forecast_input_unavailable")
	}
	trace.Fallback = &input
	view, err := p.ReplayForecast(input)
	if err != nil {
		return unavailable("forecast_input_unavailable")
	}
	return forecastPlanResult(view.DecisionPlan())
}

func forecastEntryResult(entry forecastbuffer.Entry) strategy.Result {
	r := strategy.Result{Name: strategy.AIProgName, Signal: strategy.Hold}
	if entry.Offered {
		switch entry.Signal {
		case "BUY":
			r.Signal, r.Score, r.Fired, r.Detail = strategy.Buy, entry.Score, true, entry.Detail
		case "SELL":
			r.Signal, r.Score, r.Fired, r.Detail = strategy.Sell, -entry.Score, true, entry.Detail
		}
	}
	return r
}
func forecastPlanResult(plan *aistrat.ForecastTradePlan) strategy.Result {
	r := strategy.Result{Name: strategy.AIProgName, Signal: strategy.Hold}
	if plan == nil {
		return r
	}
	switch plan.Issue {
	case aistrat.ForecastNetworkSaturated, aistrat.ForecastNetworkWindowShort, aistrat.ForecastNetworkInputStale,
		aistrat.ForecastReversalWindowShort, aistrat.ForecastReversalInputStale:
		return strategy.UnavailableProviderResult(strategy.AIProgName, "provider_source_unavailable")
	case "":
	default:
		return strategy.UnavailableProviderResult(strategy.AIProgName, "provider_inputs_after_request")
	}
	switch plan.Signal {
	case "BUY":
		r.Signal, r.Score, r.Fired, r.Detail = strategy.Buy, plan.Score, true, plan.Reason
	case "SELL":
		r.Signal, r.Score, r.Fired, r.Detail = strategy.Sell, -plan.Score, true, plan.Reason
	}
	return r
}
func aiObservedForecast(ai *aistrat.AIStrategy, buf *forecastBuffer, ticker string, at time.Time) strategy.Result {
	doc := forecastConsumed{Schema: forecastConsumedSchema, RequestedAt: at}
	doc.Result = aiProgResultTraceAt(ai, buf, ticker, at, &doc.Trace)
	doc.ReceivedAt = time.Now()
	raw, err := json.Marshal(doc)
	if err != nil || len(raw) > forecastReceiptMaxBytes {
		return strategy.UnavailableProviderResult(strategy.AIProgName, "provider_source_unavailable")
	}
	return strategy.WithForecastObservation(doc.Result, string(raw), doc.Trace.parameters)
}

func collectConsumedForecasts(quotes []Quote) ([]string, []string, error) {
	var rows []string
	parameters := map[string]string{}
	total := 0
	for _, q := range quotes {
		if q.forecastObservation == "" && q.forecastObservationID == "" && q.forecastParameters == "" {
			continue
		}
		if q.forecastObservation == "" || q.forecastObservationID != researchstore.Hash([]byte(q.forecastObservation)) || len(q.forecastObservation) > forecastReceiptMaxBytes || q.forecastParameters == "" || len(q.forecastParameters) > aistrat.ParametersMaxBytes {
			return nil, nil, fmt.Errorf("original forecast evidence unavailable")
		}
		id := researchstore.Hash([]byte(q.forecastParameters))
		if _, ok := parameters[id]; !ok {
			parameters[id] = q.forecastParameters
			total += len(q.forecastParameters)
		}
		total += len(q.forecastObservation)
		if total > decisionAuditMaxRecord/4 || len(rows) >= 4096 {
			return nil, nil, fmt.Errorf("forecast evidence over budget")
		}
		rows = append(rows, q.forecastObservation)
	}
	ids := make([]string, 0, len(parameters))
	for id := range parameters {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	artifacts := make([]string, 0, len(ids))
	for _, id := range ids {
		artifacts = append(artifacts, parameters[id])
	}
	return rows, artifacts, nil
}

type forecastConsumedBinding struct {
	Ticker        string    `json:"ticker"`
	ObservationID string    `json:"observationID"`
	ParametersID  string    `json:"parametersID"`
	Branch        string    `json:"branch"`
	RequestedAt   time.Time `json:"requestedAt"`
	ReceivedAt    time.Time `json:"receivedAt"`
	UsedAt        time.Time `json:"usedAt"`
	DefinitionID  string    `json:"definitionID,omitempty"`
	OriginID      string    `json:"originID,omitempty"`
	BufferSource  string    `json:"bufferSource,omitempty"`
	AI2ReleaseID  string    `json:"ai2ReleaseId,omitempty"`
}

func verifyConsumedForecasts(profile []byte, envelope *decisionEnvelope, rows, artifacts []string, definition *executionprofile.Definition, usedAt time.Time) ([]forecastConsumedBinding, error) {
	if envelope == nil || len(rows) > 4096 || len(artifacts) > 4096 || usedAt.IsZero() || usedAt.Before(envelope.Input.At) {
		return nil, fmt.Errorf("bounded forecast observations required")
	}
	expected := map[string]decisionQuote{}
	for _, q := range envelope.Input.Quotes {
		if definition != nil && definition.RequiresForecastObservation() && q.Trace.ForecastObservationID == "" {
			quote, err := q.restore()
			if err != nil {
				return nil, err
			}
			if _, evaluated := quote.StratsMap[strategy.AIProgName]; evaluated {
				return nil, fmt.Errorf("native forecast definition requires original provider evidence")
			}
		}
		if id := q.Trace.ForecastObservationID; id != "" {
			if _, ok := expected[id]; ok {
				return nil, fmt.Errorf("forecast receipt reused across quotes")
			}
			expected[id] = q
		}
	}
	if len(rows) != len(expected) {
		return nil, fmt.Errorf("forecast coverage differs from decision")
	}
	parameters := map[string]*aistrat.ParametersSnapshot{}
	used := map[string]bool{}
	total := 0
	for _, raw := range artifacts {
		total += len(raw)
		id := researchstore.Hash([]byte(raw))
		if _, ok := parameters[id]; ok || total > decisionAuditMaxRecord/4 {
			return nil, fmt.Errorf("duplicate or oversized forecast parameters")
		}
		p, err := aistrat.ParseParameters([]byte(raw))
		if err != nil {
			return nil, err
		}
		parameters[id] = p
	}
	var bindings []forecastConsumedBinding
	for _, raw := range rows {
		total += len(raw)
		id := researchstore.Hash([]byte(raw))
		wire, ok := expected[id]
		if !ok || total > decisionAuditMaxRecord/4 || len(raw) > forecastReceiptMaxBytes {
			return nil, fmt.Errorf("forecast observation differs or exceeds budget")
		}
		delete(expected, id)
		var doc forecastConsumed
		if decisionStrictJSON([]byte(raw), &doc) != nil || doc.Schema != forecastConsumedSchema || doc.Trace.Issue != "" || doc.RequestedAt.IsZero() || !doc.RequestedAt.Equal(doc.Trace.At) || doc.ReceivedAt.Before(doc.RequestedAt) || doc.ReceivedAt.After(usedAt) {
			return nil, fmt.Errorf("forecast original read unavailable or outside decision clocks")
		}
		p := parameters[doc.Trace.ParametersID]
		if p == nil || p.CheckForecastConsumption(doc.RequestedAt, usedAt) != nil {
			return nil, fmt.Errorf("forecast parameters absent or observation expired")
		}
		used[doc.Trace.ParametersID] = true
		if err := checkForecastConfiguration(profile, p); err != nil {
			return nil, err
		}
		provider, branch, err := replayObservedForecast(p, doc.Trace, envelope)
		projected, projectionErr := json.Marshal(provider)
		observed, observationErr := json.Marshal(doc.Result)
		if err != nil || projectionErr != nil || observationErr != nil || !bytes.Equal(projected, observed) {
			return nil, fmt.Errorf("forecast provider differs from original replay: %v", err)
		}
		q, err := wire.restore()
		if err != nil || q.Ticker != doc.Trace.Ticker {
			return nil, fmt.Errorf("forecast ticker mismatch")
		}
		var issues []strategy.ProviderIssue
		for _, issue := range q.ProviderIssues {
			if issue.Source == strategy.AIProgName {
				issues = append(issues, issue)
			}
		}
		if !reflect.DeepEqual(issues, (&strategy.Set{}).ProviderIssuesFrom([]strategy.Result{provider})) {
			return nil, fmt.Errorf("forecast refusal differs from consumed provider notice")
		}
		score, hasScore := q.StratsMap[strategy.AIProgName]
		fired, hasFired := q.StratsFired[strategy.AIProgName]
		if !hasScore || !hasFired || score != provider.Score || fired != provider.Fired || len(q.Strats) != 0 && (len(q.Strats) != strategy.NStrategies || q.Strats[12] != provider.Score) {
			return nil, fmt.Errorf("decision consumed another forecast")
		}
		binding := forecastConsumedBinding{Ticker: q.Ticker, ObservationID: id, ParametersID: doc.Trace.ParametersID, Branch: branch, RequestedAt: doc.RequestedAt, ReceivedAt: doc.ReceivedAt, UsedAt: usedAt}
		if b := doc.Trace.Buffer; b != nil {
			state, err := forecastbuffer.Parse([]byte(b.State))
			if err != nil {
				return nil, err
			}
			task := state.State().Tasks[q.Ticker]
			binding.OriginID, err = verifyBufferOrigin(task, b.Origin, p)
			if err != nil {
				return nil, err
			}
			if branch == "buffer" {
				current, err := state.EntryAt(q.Ticker, usedAt, b.AuthorityObserved)
				if err != nil || current != b.Result {
					return nil, fmt.Errorf("original buffered forecast expired before use")
				}
				binding.BufferSource, binding.AI2ReleaseID = task.Source, b.AI2ReleaseID
				if binding.AI2ReleaseID != "" && (task.Source != "ai2" || !decisionValidHash(binding.AI2ReleaseID)) {
					return nil, fmt.Errorf("invalid original AI2 release identity")
				}
			}
		}
		if definition != nil {
			if err := definition.CheckForecastParameters(p, q.Ticker); err != nil {
				return nil, err
			}
			binding.DefinitionID = definition.Info().ID
		}
		bindings = append(bindings, binding)
	}
	if len(used) != len(parameters) {
		return nil, fmt.Errorf("unconsumed forecast parameters supplied")
	}
	return bindings, nil
}

func checkForecastConfiguration(profile []byte, p *aistrat.ParametersSnapshot) error {
	var doc struct {
		Components []struct{ Name, Artifact string }
	}
	if json.Unmarshal(profile, &doc) != nil {
		return fmt.Errorf("forecast configuration profile unavailable")
	}
	for _, part := range doc.Components {
		if part.Name != "configuration" {
			continue
		}
		var cfg struct{ AIResearchConfig json.RawMessage }
		if json.Unmarshal([]byte(part.Artifact), &cfg) != nil {
			break
		}
		var a, b any
		da, db := json.NewDecoder(bytes.NewReader(cfg.AIResearchConfig)), json.NewDecoder(bytes.NewReader(p.ConfigurationArtifact()))
		da.UseNumber()
		db.UseNumber()
		if da.Decode(&a) == nil && db.Decode(&b) == nil && reflect.DeepEqual(a, b) {
			return nil
		}
	}
	return fmt.Errorf("forecast configuration differs from engine profile")
}

func replayObservedForecast(p *aistrat.ParametersSnapshot, trace bufferProviderTrace, envelope *decisionEnvelope) (strategy.Result, string, error) {
	zero := strategy.Result{}
	guard, err := p.ForecastSourceAt(trace.At, trace.Ticker, trace.At)
	if err != nil || trace.Source == nil || !reflect.DeepEqual(guard, *trace.Source) {
		return zero, "", fmt.Errorf("forecast source differs from original parameters")
	}
	if guard.Issue != "" {
		if trace.Buffer != nil || trace.Fallback != nil {
			return zero, "", fmt.Errorf("source refusal must precede buffer and fallback")
		}
		code := "provider_source_unavailable"
		if guard.Issue == "forecast_inputs_after_request" {
			code = "provider_inputs_after_request"
		}
		return strategy.UnavailableProviderResult(strategy.AIProgName, code), "source_refusal", nil
	}
	if b := trace.Buffer; b != nil {
		state, err := forecastbuffer.Parse([]byte(b.State))
		if err != nil || !b.Stable || !b.At.Equal(trace.At) || b.Ticker != trace.Ticker || state.State().Held[trace.Ticker] != envelope.Input.State.Positions[trace.Ticker] {
			return zero, "", fmt.Errorf("original buffer observation unavailable")
		}
		entry, err := state.EntryAt(trace.Ticker, trace.At, b.AuthorityObserved)
		if err != nil || entry != b.Result {
			return zero, "", fmt.Errorf("buffer result differs from replay")
		}
		if _, err := verifyBufferOrigin(state.State().Tasks[trace.Ticker], b.Origin, p); err != nil {
			return zero, "", err
		}
		if entry.Offered {
			if trace.Fallback != nil {
				return zero, "", fmt.Errorf("offered buffer must precede fallback")
			}
			return forecastEntryResult(entry), "buffer", nil
		}
	}
	input := trace.Fallback
	if input == nil || input.Ticker != trace.Ticker || !input.Day.Equal(trace.At) || !input.At.Equal(trace.At) || input.Classification != nil {
		return zero, "", fmt.Errorf("exact original forecast input required")
	}
	view, err := p.ReplayForecast(*input)
	if err != nil {
		return zero, "", err
	}
	plan := view.Plan
	switch {
	case trace.CheckReversalWindow:
		plan = view.DecisionPlan()
	case trace.CheckInputWindow:
		plan = view.NetworkCheckedDecisionPlan()
	case trace.CheckProjection:
		plan = view.RecordedDecisionPlan()
	}
	return forecastPlanResult(plan), "detached_forecast_fallback", nil
}

// An observation release cannot retroactively admit an older research-origin
// queued entry. AI2 authority remains checked by its independent buffer path.
func checkedSandboxBufferOffer(ai *aistrat.AIStrategy, p *aistrat.ParametersSnapshot, buf *forecastBuffer, ticker string, at time.Time) (forecastbuffer.Entry, *bufferEntryObservation, error) {
	entry, observation, err := buf.offerEntryObserved(ticker, at, true)
	if err != nil || !entry.Offered {
		return entry, observation, err
	}
	if observation == nil || !observation.Stable {
		return entry, observation, fmt.Errorf("sandbox buffer observation unavailable")
	}
	view, err := forecastbuffer.Parse([]byte(observation.State))
	if err != nil {
		return entry, observation, err
	}
	task := view.State().Tasks[ticker]
	if _, err := verifyBufferOrigin(task, observation.Origin, p); err != nil {
		return entry, observation, err
	}
	if task != nil && task.Source == "ai" {
		origin, err := aistrat.ParseForecastOrigin([]byte(observation.Origin))
		if err != nil {
			return entry, observation, err
		}
		if err := ai.CheckSandboxForecastOrigin(origin); err != nil {
			return entry, observation, err
		}
	}
	return entry, observation, nil
}
