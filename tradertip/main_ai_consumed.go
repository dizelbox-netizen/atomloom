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
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

const aiRecommendationConsumedSchema = "ai-recommendation-consumed-v1"
const aiRecommendationAuditSchema = "decision-parameter-audit-v4-ai-recommendation"
const aiTradeConsumedSchema = "ai-recommendation-consumed-v2-trade-inputs"
const aiTradeAuditSchema = "decision-parameter-audit-v6-ai-trade-inputs"

type aiRecommendationConsumed struct {
	Schema      string          `json:"schema"`
	Ticker      string          `json:"ticker"`
	RequestedAt time.Time       `json:"requestedAt"`
	ReceivedAt  time.Time       `json:"receivedAt"`
	Observation string          `json:"observation"`
	Result      strategy.Result `json:"result"`
	Issue       string          `json:"issue,omitempty"`
	Usage       string          `json:"usage,omitempty"`
	Auxiliary   *aiTradeRead    `json:"auxiliary,omitempty"`
}

func aiObservedRecommendation(ai *aistrat.AIStrategy, ticker string, at time.Time) strategy.Result {
	doc := aiRecommendationConsumed{Schema: aiRecommendationConsumedSchema, Ticker: ticker, RequestedAt: at}
	var r *aistrat.Recommendation
	var observation *aistrat.RecommendationObservation
	var err error
	var inputs aistrat.TradeInputs
	if ai != nil {
		inputs, err = ai.ReadTradeInputs(ticker, nil)
		r, observation = inputs.Recommendation, inputs.Observation
	}
	doc.ReceivedAt = time.Now()
	doc.Result = aiRecommendationResult(r)
	model := ""
	if ai == nil || err != nil || observation == nil {
		doc.Issue = "original_recommendation_unavailable"
	} else {
		doc.Observation = observation.ArtifactText()
		model = observation.ModelArtifactText()
		if !aistrat.RecommendationFreshAt(r, inputs.Config, doc.ReceivedAt) || observation.FreshAt(doc.ReceivedAt) != nil {
			doc.Issue = "original_recommendation_expired_or_unavailable"
		}
	}
	if doc.Issue != "" {
		doc.Result = strategy.UnavailableProviderResult(strategy.AIStrategyName, "provider_source_unavailable")
	}
	raw, err := json.Marshal(doc)
	if err != nil || len(raw) > 512<<10 {
		return strategy.UnavailableProviderResult(strategy.AIStrategyName, "provider_source_unavailable")
	}
	return strategy.WithAIRecommendationObservation(doc.Result, string(raw), model)
}

func collectConsumedAIRecommendations(quotes []Quote) ([]string, []string, error) {
	var rows []string
	models := map[string]string{}
	total := 0
	for _, q := range quotes {
		if q.aiObservation == "" && q.aiObservationID == "" && q.aiClassifierModel == "" {
			continue
		}
		if q.aiObservation == "" || q.aiObservationID != researchstore.Hash([]byte(q.aiObservation)) || len(q.aiObservation) > 512<<10 || len(q.aiClassifierModel) > aistrat.RecommendationModelMaxBytes {
			return nil, nil, fmt.Errorf("original AI recommendation evidence unavailable")
		}
		if q.aiClassifierModel != "" {
			id := researchstore.Hash([]byte(q.aiClassifierModel))
			if _, ok := models[id]; !ok {
				models[id] = q.aiClassifierModel
				total += len(q.aiClassifierModel)
			}
		}
		total += len(q.aiObservation)
		if total > decisionAuditMaxRecord/4 || len(rows) >= 4096 {
			return nil, nil, fmt.Errorf("AI recommendation evidence over budget")
		}
		rows = append(rows, q.aiObservation)
	}
	ids := make([]string, 0, len(models))
	for id := range models {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	artifacts := make([]string, 0, len(ids))
	for _, id := range ids {
		artifacts = append(artifacts, models[id])
	}
	return rows, artifacts, nil
}

type aiRecommendationBinding struct {
	Ticker          string          `json:"ticker"`
	ObservationID   string          `json:"observationID"`
	ModelID         string          `json:"modelID"`
	ConfigurationID string          `json:"configurationID"`
	GeneratedAt     time.Time       `json:"generatedAt"`
	RequestedAt     time.Time       `json:"requestedAt"`
	ReceivedAt      time.Time       `json:"receivedAt"`
	UsedAt          time.Time       `json:"usedAt"`
	DefinitionID    string          `json:"definitionID,omitempty"`
	Usage           string          `json:"usage,omitempty"`
	Auxiliary       *aiTradeBinding `json:"auxiliary,omitempty"`
}

func verifyConsumedAIRecommendations(profile []byte, envelope *decisionEnvelope, rows, models []string, definition *executionprofile.Definition, usedAt time.Time) ([]aiRecommendationBinding, error) {
	if envelope == nil || len(rows) > 4096 || len(models) > 4096 || usedAt.IsZero() || usedAt.Before(envelope.Input.At) {
		return nil, fmt.Errorf("bounded consumed recommendation observation required")
	}
	expected := map[string]decisionQuote{}
	for _, q := range envelope.Input.Quotes {
		if definition != nil && definition.RequiresAIRecommendationObservation() && q.Trace.AIObservationID == "" {
			quote, err := q.restore()
			if err != nil {
				return nil, err
			}
			if _, selected := quote.StratsMap[strategy.AIStrategyName]; selected {
				return nil, fmt.Errorf("native AI recommendation evidence missing")
			}
		}
		if id := q.Trace.AIObservationID; id != "" {
			if _, ok := expected[id]; ok {
				return nil, fmt.Errorf("AI recommendation reused across quote observations")
			}
			expected[id] = q
		}
	}
	if len(rows) != len(expected) {
		return nil, fmt.Errorf("AI recommendation coverage differs from original decision")
	}
	modelMap := map[string]string{}
	usedModels := map[string]bool{}
	total := 0
	for _, raw := range models {
		total += len(raw)
		id := researchstore.Hash([]byte(raw))
		if _, ok := modelMap[id]; ok || len(raw) > aistrat.RecommendationModelMaxBytes || total > decisionAuditMaxRecord/4 {
			return nil, fmt.Errorf("duplicate or oversized AI classifier artifacts")
		}
		modelMap[id] = raw
	}
	var source struct {
		Components []struct{ Name, Artifact string }
	}
	if json.Unmarshal(profile, &source) != nil {
		return nil, fmt.Errorf("AI configuration profile unavailable")
	}
	var configuration struct{ AIResearchConfig json.RawMessage }
	for _, part := range source.Components {
		if part.Name == "configuration" {
			if json.Unmarshal([]byte(part.Artifact), &configuration) != nil {
				return nil, fmt.Errorf("AI configuration unavailable")
			}
		}
	}
	var results []aiRecommendationBinding
	for _, raw := range rows {
		total += len(raw)
		id := researchstore.Hash([]byte(raw))
		wire, ok := expected[id]
		if !ok || len(raw) > 512<<10 || total > decisionAuditMaxRecord/4 {
			return nil, fmt.Errorf("AI recommendation identity differs or exceeds budget")
		}
		delete(expected, id)
		var doc aiRecommendationConsumed
		if decisionStrictJSON([]byte(raw), &doc) != nil || (doc.Schema != aiRecommendationConsumedSchema && doc.Schema != aiTradeConsumedSchema) || doc.Issue != "" || doc.RequestedAt.IsZero() || doc.ReceivedAt.Before(doc.RequestedAt) || doc.ReceivedAt.After(usedAt) {
			return nil, fmt.Errorf("AI recommendation original read unavailable or outside decision clocks")
		}
		if doc.Schema == aiRecommendationConsumedSchema && (doc.Auxiliary != nil || doc.Usage != "") || doc.Schema == aiTradeConsumedSchema && (doc.Auxiliary == nil || doc.Usage != "provider_and_auxiliary" && doc.Usage != "auxiliary_only") {
			return nil, fmt.Errorf("AI consumed schema differs from read usage")
		}
		providerUsed := doc.Schema == aiRecommendationConsumedSchema || doc.Usage == "provider_and_auxiliary"
		var o *aistrat.RecommendationObservation
		var recommendation *aistrat.Recommendation
		if doc.Observation != "" {
			var ref struct {
				ModelID string `json:"modelID"`
			}
			if json.Unmarshal([]byte(doc.Observation), &ref) != nil || modelMap[ref.ModelID] == "" {
				return nil, fmt.Errorf("original classifier artifact absent")
			}
			var err error
			o, err = aistrat.ParseRecommendationObservation([]byte(doc.Observation), []byte(modelMap[ref.ModelID]))
			if err != nil {
				return nil, err
			}
			usedModels[ref.ModelID] = true
			if err = o.FreshAt(doc.ReceivedAt); err != nil {
				return nil, err
			}
			if err = o.FreshAt(usedAt); err != nil {
				return nil, err
			}
			var actualCfg, expectedCfg any
			da, db := json.NewDecoder(bytes.NewReader(o.ConfigurationArtifact())), json.NewDecoder(bytes.NewReader(configuration.AIResearchConfig))
			da.UseNumber()
			db.UseNumber()
			if da.Decode(&actualCfg) != nil || db.Decode(&expectedCfg) != nil || !reflect.DeepEqual(actualCfg, expectedCfg) {
				return nil, fmt.Errorf("original recommendation configuration differs from engine profile")
			}
			r := o.Recommendation()
			recommendation = &r
		} else if providerUsed || doc.Auxiliary == nil || doc.Auxiliary.RecommendationPresent {
			return nil, fmt.Errorf("original recommendation absent")
		}
		native := aiRecommendationResult(recommendation)
		if !reflect.DeepEqual(native, doc.Result) {
			return nil, fmt.Errorf("original AI provider projection differs")
		}
		q, err := wire.restore()
		if err != nil || q.Ticker != doc.Ticker || recommendation != nil && recommendation.Ticker != doc.Ticker {
			return nil, fmt.Errorf("AI recommendation ticker mismatch")
		}
		score, selected := q.StratsMap[strategy.AIStrategyName]
		fired, present := q.StratsFired[strategy.AIStrategyName]
		if providerUsed && (!selected || !present || score != native.Score || fired != native.Fired || len(q.Strats) != 0 && (len(q.Strats) != strategy.NStrategies || q.Strats[11] != score)) {
			return nil, fmt.Errorf("decision consumed another AI module signal")
		}
		if !providerUsed && selected && definition != nil && definition.RequiresAIRecommendationObservation() {
			return nil, fmt.Errorf("auxiliary read does not prove native provider observation")
		}
		binding := aiRecommendationBinding{Ticker: q.Ticker, ObservationID: id, RequestedAt: doc.RequestedAt, ReceivedAt: doc.ReceivedAt, UsedAt: usedAt, Usage: doc.Usage}
		if o != nil {
			binding.ModelID, binding.ConfigurationID, binding.GeneratedAt = o.ModelID(), researchstore.Hash(o.ConfigurationArtifact()), recommendation.Time
		}
		if doc.Auxiliary != nil {
			binding.Auxiliary, err = verifyAITradeRead(doc, o, q, configuration.AIResearchConfig, definition, usedAt)
			if err != nil {
				return nil, err
			}
		}
		if definition != nil && providerUsed {
			if err = definition.CheckAIRecommendationObservation(o); err != nil {
				return nil, err
			}
			binding.DefinitionID = definition.Info().ID
		}
		if definition != nil {
			binding.DefinitionID = definition.Info().ID
		}
		results = append(results, binding)
	}
	if len(usedModels) != len(modelMap) {
		return nil, fmt.Errorf("unconsumed AI classifier artifact supplied")
	}
	return results, nil
}
