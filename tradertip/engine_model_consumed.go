package main

// Original experience inference receipt. Capture runs at the native read and
// transformation boundary; verification has no engine, training or broker I/O.
import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/executionprofile"
	"tradertip/internal/model"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

const experienceConsumedSchema = "consumed-experience-inference-v1"
const experienceAuditSuffix = "+experience-v1"

type experienceQuoteOutput struct {
	Raw, TraceSignal strategy.Signal
	Score, Factor    float64
	ModelID          string
	TraceScore       float64
	Bias, Edge       float64
}

type experienceQuoteRead struct {
	Input        decisionQuote
	ShortEnabled bool
	Features     *model.Features
	Estimate     *model.Estimate
	Output       experienceQuoteOutput
}

type experienceConsumption struct {
	Schema, Mode               string
	At, StartedAt, CompletedAt time.Time
	Model                      string
	GateWindow                 time.Duration
	Gates                      map[string]*decisionGate
	Quotes                     []experienceQuoteRead
	Issue                      string `json:",omitempty"`
}

type experienceConsumedBinding struct {
	ObservationID, Mode, ModelID string `json:",omitempty"`
	At                           time.Time
	Quotes, Evaluations          int
	ClockBoundToCycle            bool
	Scope                        string
}

func experienceOutput(q Quote) experienceQuoteOutput {
	return experienceQuoteOutput{Raw: q.Raw, TraceSignal: q.traceSignal, Score: q.Score, Factor: q.ModelFactor,
		ModelID: q.ExperienceModelID, TraceScore: q.traceScore, Bias: q.traceModel, Edge: q.traceEdge}
}

func experienceFeatures(q Quote, at time.Time, short bool, gates map[string]*gateCounts, window time.Duration) model.Features {
	return model.Features{Ticker: q.Ticker, Ind: q.Indicators, Vol: q.Volatility, Regime: q.Regime,
		Weekday: at.In(risk.MSK).Weekday(), IsShort: short && q.Raw == strategy.Sell && q.Held == 0,
		Rvol: q.RVOL, DropPct: q.DropPct, TrendOK: q.TrendOK, HTFOK: q.HTFOK, HTFDown: q.HTFDown,
		GatePeak: gateCtxFloat(gates, q.Ticker, "peak", at, window), GateKnife: gateCtxFloat(gates, q.Ticker, "knife", at, window),
		GateWall: gateCtxFloat(gates, q.Ticker, "wall", at, window), Strats: q.Strats}
}

func applyExperienceEstimate(q *Quote, estimate model.Estimate, id string, short bool) string {
	b, edge := estimate.Bias, estimate.NetEdge
	q.ExperienceModelID = id
	q.ModelFactor = clampM(1+edge, 0.25, 1.5)
	q.traceModel, q.traceEdge = b, edge
	q.Score = clampM(q.Score+0.2*b, -1, 1)
	if b > 0.45 && q.Score > 0.2 && q.Raw != strategy.Sell {
		q.Raw = strategy.Buy
		return "buy"
	} else if b < modelBiasHoldThr && q.Raw == strategy.Buy && !q.AIStrongBuy {
		q.Raw = strategy.Hold
		return "hold"
	} else if short && b < modelBiasHoldThr && q.Raw != strategy.Sell && q.Held == 0 && !q.AIStrongBuy {
		q.Raw = strategy.Sell
		return "short"
	}
	return ""
}

// With capture=false this preserves the ordinary engine/dashboard path. Only
// the explicit sandbox audit retains the receipt. The model pointer and gate
// map are the ones used here, never a later candidate-profile capture.
func (e *Engine) applyModelToQuotesObserved(quotes []Quote, at time.Time, capture bool) string {
	started := time.Now()
	frozen := e.inferenceModelAt(at)
	var doc *experienceConsumption
	if capture {
		e.modelMu.RLock()
		configured := e.modelConfigured
		e.modelMu.RUnlock()
		if configured || frozen != nil {
			doc = &experienceConsumption{Schema: experienceConsumedSchema, At: at, StartedAt: started, Mode: "UNAVAILABLE"}
			if _, backed := e.br.(broker.AccountSnapshotter); backed {
				doc.Mode = "RESEARCH_ONLY"
			}
		}
	}
	finish := func() string {
		if doc == nil {
			return ""
		}
		doc.CompletedAt = time.Now()
		raw, err := json.Marshal(doc)
		if err != nil || len(raw) > decisionAuditMaxRecord {
			// Nonempty explicit refusal prevents a missing capture from being
			// mistaken for a disabled source. Never alter trade behavior here.
			return `{"Schema":"consumed-experience-inference-v1","Issue":"capture_unavailable"}`
		}
		return string(raw)
	}
	if frozen == nil {
		return finish()
	}
	gateSnap, window := e.snapshotGateCtx(), e.gateWindow()
	if doc != nil {
		doc.Mode, doc.Model, doc.GateWindow = "FROZEN_RESEARCH", string(frozen.Artifact()), window
		doc.Gates = map[string]*decisionGate{}
		for ticker, value := range gateSnap {
			if value != nil {
				doc.Gates[ticker] = &decisionGate{Peak: value.peak, Knife: value.knife, Wall: value.wall, Last: value.last, StopVeto: value.stopVeto}
			}
		}
		doc.Quotes = make([]experienceQuoteRead, 0, len(quotes))
	}
	for i := range quotes {
		q := &quotes[i]
		var read experienceQuoteRead
		if doc != nil {
			var err error
			read.Input, err = decisionQuoteSnapshot(*q)
			if err != nil {
				doc.Issue = "quote_capture_unavailable"
			}
		}
		if q.Error == "" && q.Price > 0 {
			// One owned side-control read per quote prevents feature direction
			// and transformation from observing different switch values.
			short := e.ShortEnabled()
			features := experienceFeatures(*q, at, short, gateSnap, window)
			estimate := frozen.Evaluate(features, at)
			switch applyExperienceEstimate(q, estimate, frozen.Info().ID, short) {
			case "buy":
				debugf("[модель] %s: положительный опыт усиливает до ПОКУПКИ (bias %+.2f, сетап %+.2f)", q.Ticker, estimate.Bias, estimate.NetEdge)
			case "hold":
				debugf("[модель] %s: негативный опыт придерживает покупку (bias %+.2f, сетап %+.2f)", q.Ticker, estimate.Bias, estimate.NetEdge)
			case "short":
				debugf("[модель] %s: сильный негативный опыт → рекомендация шорта (bias %+.2f, сетап %+.2f)", q.Ticker, estimate.Bias, estimate.NetEdge)
			}
			if doc != nil {
				read.ShortEnabled, read.Features, read.Estimate = short, &features, &estimate
			}
		}
		if doc != nil {
			read.Output = experienceOutput(*q)
			doc.Quotes = append(doc.Quotes, read)
		}
	}
	return finish()
}

// Enrich only from the already-consumed receipt. This never asks the current
// researcher/engine for replacement weights. Preserve every other component's
// original bytes or explicit unavailability when rebuilding the tuple.
func bindOriginalExperienceProfile(profile *executionprofile.Snapshot, raw string) (*executionprofile.Snapshot, error) {
	if raw == "" {
		return profile, nil
	}
	if profile == nil {
		return nil, fmt.Errorf("original parameter profile absent")
	}
	var doc experienceConsumption
	if decisionStrictJSON([]byte(raw), &doc) != nil || doc.Schema != experienceConsumedSchema || doc.Issue != "" {
		return nil, fmt.Errorf("original experience capture unavailable")
	}
	var artifact []byte
	var issue string
	switch doc.Mode {
	case "FROZEN_RESEARCH":
		if _, err := model.ParseSnapshotForReplay([]byte(doc.Model)); err != nil {
			return nil, err
		}
		artifact = []byte(doc.Model)
	case "RESEARCH_ONLY":
		issue = "broker_release_hold_not_consumed"
	case "UNAVAILABLE":
		issue = "snapshot_missing_at_original_read"
	default:
		return nil, fmt.Errorf("unknown original experience mode")
	}
	return replaceObservedProfileComponent(profile, "experienceModel", artifact, issue)
}

func verifyConsumedExperience(profile string, envelope *decisionEnvelope, raw string, usedAt time.Time) (*experienceConsumedBinding, error) {
	var configuration struct{ ConfiguredComponents map[string]bool }
	configurationRaw, _, _, _, _, err := runtimeConfiguration(profile)
	if err != nil || json.Unmarshal(configurationRaw, &configuration) != nil {
		return nil, fmt.Errorf("experience configuration unavailable")
	}
	configured := configuration.ConfiguredComponents["experienceModel"]
	var parts struct {
		Components []struct{ Name, State, Artifact string }
	}
	if json.Unmarshal([]byte(profile), &parts) != nil {
		return nil, fmt.Errorf("experience profile unavailable")
	}
	var modelState, modelArtifact string
	for _, part := range parts.Components {
		if part.Name == "experienceModel" {
			modelState, modelArtifact = part.State, part.Artifact
		}
	}
	if raw == "" {
		if configured {
			return nil, fmt.Errorf("original experience read missing")
		}
		for _, quote := range envelope.Input.Quotes {
			q, err := quote.restore()
			if err != nil || q.ExperienceModelID != "" || q.traceModel != 0 || q.traceEdge != 0 {
				return nil, fmt.Errorf("unbound experience-model influence")
			}
		}
		return nil, nil
	}
	var doc experienceConsumption
	if !configured || decisionStrictJSON([]byte(raw), &doc) != nil || doc.Schema != experienceConsumedSchema || doc.Issue != "" || !doc.At.Equal(envelope.Input.At) || doc.StartedAt.IsZero() || doc.CompletedAt.Before(doc.StartedAt) || doc.StartedAt.Before(doc.At) {
		return nil, fmt.Errorf("original experience read invalid")
	}
	clockBound := envelope.Input.CycleInputsID != ""
	if clockBound && (usedAt.IsZero() || doc.CompletedAt.After(usedAt)) {
		return nil, fmt.Errorf("experience read outside original Cycle clocks")
	}
	result := &experienceConsumedBinding{ObservationID: researchstore.Hash([]byte(raw)), Mode: doc.Mode, At: doc.At, ClockBoundToCycle: clockBound,
		Scope: "original_inference_inputs_not_training_provenance_or_release"}
	if doc.Mode == "RESEARCH_ONLY" || doc.Mode == "UNAVAILABLE" {
		if doc.Model != "" || doc.GateWindow != 0 || doc.Gates != nil || doc.Quotes != nil || modelState != "UNAVAILABLE" || modelArtifact != "" {
			return nil, fmt.Errorf("unused experience read declares evaluated state")
		}
		for _, quote := range envelope.Input.Quotes {
			q, err := quote.restore()
			if err != nil || q.ExperienceModelID != "" || q.traceModel != 0 || q.traceEdge != 0 {
				return nil, fmt.Errorf("disabled experience model changed decision")
			}
		}
		return result, nil
	}
	if doc.Mode != "FROZEN_RESEARCH" || doc.GateWindow <= 0 || doc.Gates == nil || len(doc.Quotes) != len(envelope.Input.Quotes) {
		return nil, fmt.Errorf("experience inference inputs incomplete")
	}
	if modelState != "CAPTURED" || modelArtifact != doc.Model {
		return nil, fmt.Errorf("profile did not retain the original consumed model")
	}
	replay, err := model.ParseSnapshotForReplay([]byte(doc.Model))
	if err != nil {
		return nil, err
	}
	result.ModelID, result.Quotes = replay.Info().ID, len(doc.Quotes)
	gates := map[string]*gateCounts{}
	for ticker, value := range doc.Gates {
		if value == nil || value.Peak < 0 || value.Knife < 0 || value.Wall < 0 || value.Last.After(doc.CompletedAt) {
			return nil, fmt.Errorf("invalid original experience gate context")
		}
		gates[ticker] = &gateCounts{peak: value.Peak, knife: value.Knife, wall: value.Wall, last: value.Last, stopVeto: value.StopVeto}
	}
	for i, read := range doc.Quotes {
		before, err := read.Input.restore()
		if err != nil {
			return nil, err
		}
		consumed, err := envelope.Input.Quotes[i].restore()
		if err != nil {
			return nil, err
		}
		expected := before
		if before.Error == "" && before.Price > 0 {
			features := experienceFeatures(before, doc.At, read.ShortEnabled, gates, doc.GateWindow)
			estimate := replay.Evaluate(features, doc.At)
			if read.Features == nil || read.Estimate == nil || !reflect.DeepEqual(features, *read.Features) || estimate != *read.Estimate {
				return nil, fmt.Errorf("experience estimate differs from original inputs")
			}
			applyExperienceEstimate(&expected, estimate, replay.Info().ID, read.ShortEnabled)
			result.Evaluations++
		} else if read.Features != nil || read.Estimate != nil || read.ShortEnabled {
			return nil, fmt.Errorf("skipped experience quote declares inference")
		}
		// Later stop/position bookkeeping may change unrelated quote fields.
		// Every inference source feature and transformed scalar must survive
		// unchanged into decide; quarantine invalidates this binding explicitly.
		sourceBefore := experienceFeatures(before, doc.At, false, gates, doc.GateWindow)
		sourceAfter := experienceFeatures(consumed, doc.At, false, gates, doc.GateWindow)
		if !reflect.DeepEqual(sourceBefore, sourceAfter) || before.Price != consumed.Price || before.Held != consumed.Held || before.Error != consumed.Error || before.AIStrongBuy != consumed.AIStrongBuy ||
			read.Output != experienceOutput(expected) || read.Output != experienceOutput(consumed) {
			return nil, fmt.Errorf("decision consumed other experience inputs or transformed quote")
		}
	}
	return result, nil
}
