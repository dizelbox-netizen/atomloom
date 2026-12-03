package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/executionprofile"
)

type aiTradeRead struct {
	RequestedAt           time.Time             `json:"requestedAt"`
	ReceivedAt            time.Time             `json:"receivedAt"`
	Configuration         string                `json:"configuration"`
	RecommendationPresent bool                  `json:"recommendationPresent"`
	AccuracyPresent       bool                  `json:"accuracyPresent"`
	Accuracy              aistrat.TickerAccStat `json:"accuracy"`
	Issue                 string                `json:"issue,omitempty"`
}

func applyAITradeInputs(q *Quote, inputs aistrat.TradeInputs, at time.Time) {
	q.AIStrongBuy, q.AIDriven, q.AITarget, q.AIAcc, q.AIAccN = false, false, 0, 0, 0
	if inputs.AccuracyPresent && inputs.Accuracy.Total > 0 {
		q.AIAcc, q.AIAccN = inputs.Accuracy.Acc(), inputs.Accuracy.Total
	}
	r := inputs.Recommendation
	if r != nil && r.Ticker != q.Ticker || !aistrat.RecommendationFreshAt(r, inputs.Config, at) {
		return
	}
	q.AIStrongBuy = r.Trained && r.Action == "BUY" && r.Confidence >= aiStrongBuyConf
	if r.Trained && r.Action == "BUY" && r.TargetPrice > 0 {
		q.AIDriven, q.AITarget = true, r.TargetPrice
	}
}

// Read once before model adjustment. All downstream decision and sizing code
// consumes these same quote fields; it must not reread mutable model services.
func (e *Engine) stampAITradeInputs(quotes []Quote, at time.Time, capture bool) {
	e.mu.Lock()
	ai := e.ai
	e.mu.Unlock()
	for i := range quotes {
		q := &quotes[i]
		q.AIStrongBuy, q.AIDriven, q.AITarget, q.AIAcc, q.AIAccN = false, false, 0, 0, 0
		if ai == nil || q.Error != "" || q.EntryDataIssue != "" || q.Price <= 0 {
			continue
		}
		doc := aiRecommendationConsumed{Schema: aiTradeConsumedSchema, Ticker: q.Ticker, RequestedAt: at, Usage: "auxiliary_only"}
		var original *aistrat.RecommendationObservation
		issue := ""
		if q.aiObservation != "" {
			if decisionStrictJSON([]byte(q.aiObservation), &doc) != nil || doc.Schema != aiRecommendationConsumedSchema || doc.Ticker != q.Ticker || doc.Issue != "" {
				issue = "original_provider_read_unavailable"
			} else {
				var err error
				original, err = aistrat.ParseRecommendationObservation([]byte(doc.Observation), []byte(q.aiClassifierModel))
				if err != nil {
					issue = "original_provider_read_unavailable"
				}
			}
			doc.Usage = "provider_and_auxiliary"
		}
		inputs, err := ai.ReadTradeInputs(q.Ticker, original)
		if err != nil {
			issue = "auxiliary_ai_read_unavailable"
		}
		received := time.Now()
		if issue == "" {
			applyAITradeInputs(q, inputs, received)
		}
		if debugEnabled && inputs.Recommendation != nil {
			r := inputs.Recommendation
			debugf("[ИИ] %s: сигнал=%s увер=%.2f цена=%.2f цель=%.2f стоп=%.2f обучена=%v свежая=%v", q.Ticker, r.Action, r.Confidence, r.Price, r.TargetPrice, r.StopLoss, r.Trained, aistrat.RecommendationFreshAt(r, inputs.Config, received))
		}
		if !capture {
			continue
		}
		aux := &aiTradeRead{RequestedAt: at, ReceivedAt: received, RecommendationPresent: inputs.Recommendation != nil, AccuracyPresent: inputs.AccuracyPresent, Accuracy: inputs.Accuracy, Issue: issue}
		aux.Configuration, err = inputs.ConfigurationText()
		if err != nil {
			aux.Issue = "auxiliary_configuration_unavailable"
		}
		if doc.Usage == "auxiliary_only" {
			doc.ReceivedAt = received
			doc.Result = aiRecommendationResult(inputs.Recommendation)
			if inputs.Observation != nil {
				doc.Observation = inputs.Observation.ArtifactText()
				q.aiClassifierModel = inputs.Observation.ModelArtifactText()
			} else if inputs.Recommendation != nil {
				aux.Issue = "original_recommendation_unavailable"
			}
		}
		doc.Schema, doc.Auxiliary = aiTradeConsumedSchema, aux
		raw, err := json.Marshal(doc)
		if err != nil || len(raw) > 512<<10 {
			q.aiObservation, q.aiObservationID, q.aiClassifierModel = "", "", ""
			q.AIStrongBuy, q.AIDriven, q.AITarget = false, false, 0
			continue
		}
		q.aiObservation, q.aiObservationID = string(raw), ai2ObservationHash(string(raw))
	}
}

type aiTradeBinding struct {
	RequestedAt           time.Time             `json:"requestedAt"`
	ReceivedAt            time.Time             `json:"receivedAt"`
	RecommendationPresent bool                  `json:"recommendationPresent"`
	AccuracyPresent       bool                  `json:"accuracyPresent"`
	Accuracy              aistrat.TickerAccStat `json:"accuracy"`
	Scope                 string                `json:"scope"`
}

func verifyAITradeRead(doc aiRecommendationConsumed, o *aistrat.RecommendationObservation, q Quote, profileConfiguration json.RawMessage, definition *executionprofile.Definition, usedAt time.Time) (*aiTradeBinding, error) {
	a := doc.Auxiliary
	if a == nil || a.Issue != "" || a.RequestedAt.IsZero() || doc.Usage == "provider_and_auxiliary" && a.RequestedAt.Before(doc.ReceivedAt) || doc.Usage == "auxiliary_only" && (!a.RequestedAt.Equal(doc.RequestedAt) || !a.ReceivedAt.Equal(doc.ReceivedAt)) || a.ReceivedAt.Before(a.RequestedAt) || a.ReceivedAt.After(usedAt) || a.RecommendationPresent != (o != nil) ||
		a.Accuracy.Hits < 0 || a.Accuracy.Total < 0 || a.Accuracy.Hits > a.Accuracy.Total || !a.AccuracyPresent && a.Accuracy != (aistrat.TickerAccStat{}) {
		return nil, fmt.Errorf("original auxiliary AI read unavailable or outside decision clocks")
	}
	cfg, configErr := aistrat.ParsePredictiveConfiguration([]byte(a.Configuration))
	if configErr != nil {
		return nil, fmt.Errorf("auxiliary AI configuration unavailable")
	}
	inputs := aistrat.TradeInputs{Config: cfg, Accuracy: a.Accuracy, AccuracyPresent: a.AccuracyPresent}
	canonical, err := inputs.ConfigurationText()
	if err != nil || canonical != a.Configuration || cfg.AnalysisIntervalMin <= 0 || cfg.AnalysisIntervalMin > 1440 || 1440%cfg.AnalysisIntervalMin != 0 {
		return nil, fmt.Errorf("auxiliary AI configuration invalid")
	}
	if o != nil {
		r := o.Recommendation()
		inputs.Recommendation = &r
		if !bytes.Equal(o.ConfigurationArtifact(), inputs.ConfigurationArtifact()) {
			return nil, fmt.Errorf("auxiliary and original recommendation configurations differ")
		}
		if err = o.FreshAt(a.ReceivedAt); err != nil {
			return nil, err
		}
		if err = o.FreshAt(usedAt); err != nil {
			return nil, err
		}
	}
	var actual, expected any
	da, db := json.NewDecoder(bytes.NewReader(inputs.ConfigurationArtifact())), json.NewDecoder(bytes.NewReader(profileConfiguration))
	da.UseNumber()
	db.UseNumber()
	if da.Decode(&actual) != nil || db.Decode(&expected) != nil || !reflect.DeepEqual(actual, expected) {
		return nil, fmt.Errorf("auxiliary configuration differs from Engine")
	}
	projected := Quote{Ticker: q.Ticker}
	applyAITradeInputs(&projected, inputs, a.ReceivedAt)
	if q.AIStrongBuy != projected.AIStrongBuy || q.AIDriven != projected.AIDriven || q.AITarget != projected.AITarget || q.AIAcc != projected.AIAcc || q.AIAccN != projected.AIAccN {
		return nil, fmt.Errorf("decision consumed other auxiliary AI inputs")
	}
	if definition != nil {
		if err = definition.CheckAuxiliaryAIInputs(o, inputs.Config, doc.Ticker, a.Accuracy, a.AccuracyPresent); err != nil {
			return nil, err
		}
	}
	return &aiTradeBinding{RequestedAt: a.RequestedAt, ReceivedAt: a.ReceivedAt, RecommendationPresent: a.RecommendationPresent, AccuracyPresent: a.AccuracyPresent, Accuracy: a.Accuracy, Scope: "original_recommendation_and_observed_accuracy_counter_not_validation_lineage"}, nil
}

func aiRowsHaveTradeInputs(rows []string) bool {
	for _, raw := range rows {
		var doc struct{ Auxiliary json.RawMessage }
		if json.Unmarshal([]byte(raw), &doc) == nil && len(doc.Auxiliary) > 0 && !bytes.Equal(doc.Auxiliary, []byte("null")) {
			return true
		}
	}
	return false
}
