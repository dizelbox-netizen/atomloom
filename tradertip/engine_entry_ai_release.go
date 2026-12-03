package main

import (
	"fmt"
	"slices"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

type entryAISources uint8

const (
	entryAIRecommendation entryAISources = 1 << iota
	entryAIForecast
	entryAI2Module
	entryAI2Forecast
	entryAIAuxiliary
	entryAIUnknown
)

func entryActionAISources(a Action) entryAISources {
	var sources entryAISources
	var decisionStrategy string
	var decisionScores []float64
	if d := a.EntryDecision; d != nil {
		decisionStrategy, decisionScores = d.Strategy, d.Strats
	}
	if len(a.Strats) > strategy.NStrategies || len(decisionScores) > strategy.NStrategies {
		sources |= entryAIUnknown
	}
	for i, name := range [...]string{strategy.AIStrategyName, strategy.AIProgName, strategy.AI2StrategyName, strategy.AI2ProgName} {
		slot := strategy.NStrategies - 4 + i
		if a.Strategy == name || decisionStrategy == name ||
			(slot < len(a.Strats) && a.Strats[slot] != 0) ||
			(slot < len(decisionScores) && decisionScores[slot] != 0) {
			sources |= 1 << i
		}
	}
	if a.AIDriven || a.AIEarly || a.AIConfirm {
		sources |= entryAIAuxiliary
	}
	if a.Rev || a.AIConfirm {
		sources |= entryAIForecast
	}
	return sources
}

func decisionHasAIReferences(d *trades.EntryDecision) bool {
	return d != nil && (d.AIRecommendationID != "" || d.AIForecastID != "" || d.AI2ObservationID != "")
}

// Only snapshots used for this cycle's actual entry decisions are retained.
// The raw provider data stays in memory and is discarded on the next cycle
// or restore. The sealed decision stores the digests, not copies of models.
type entryAIObservation struct {
	decision                                              *trades.EntryDecision
	sources                                               entryAISources
	quote                                                 decisionQuote
	held                                                  int
	target                                                float64
	issue                                                 string
	recommendation, classifier, forecast, parameters, ai2 string
}

func captureEntryAIObservation(a Action, q Quote, held, remaining int) (entryAIObservation, int, error) {
	d := a.EntryDecision
	sources := entryActionAISources(a)
	if q.AIDriven || q.AIStrongBuy {
		sources |= entryAIAuxiliary
	}
	if d.AIRecommendationID != q.aiObservationID || d.AIForecastID != q.forecastObservationID || d.AI2ObservationID != q.ai2ObservationID {
		return entryAIObservation{}, 0, fmt.Errorf("ссылки на расчёты ИИ отличаются от решения")
	}
	observation := entryAIObservation{decision: trades.CopyEntryDecision(d), sources: sources, held: held}
	if q.AIDriven {
		observation.target = q.AITarget
	}
	if sources == 0 {
		return observation, 0, nil
	}
	var err error
	observation.quote, err = decisionQuoteSnapshot(q)
	if err != nil {
		return entryAIObservation{}, 0, err
	}
	if sources&(entryAIRecommendation|entryAIAuxiliary) != 0 {
		observation.recommendation, observation.classifier = q.aiObservation, q.aiClassifierModel
	}
	if sources&entryAIForecast != 0 {
		observation.forecast, observation.parameters = q.forecastObservation, q.forecastParameters
	}
	if sources&(entryAI2Module|entryAI2Forecast) != 0 {
		observation.ai2 = q.ai2Observation
	}
	size := len(observation.recommendation) + len(observation.classifier) + len(observation.forecast) + len(observation.parameters) + len(observation.ai2)
	if size > remaining {
		return entryAIObservation{}, 0, fmt.Errorf("исходные расчёты ИИ превышают лимит хранения цикла")
	}
	return observation, size, nil
}

func (e *Engine) checkEntryAI(at time.Time, a Action, definition *executionprofile.Definition) error {
	sources := entryActionAISources(a)
	d := a.EntryDecision
	var observed entryAIObservation
	var ok bool
	if definition != nil && d != nil {
		e.mu.Lock()
		observed, ok = e.entryAIObservations[d.ID]
		e.mu.Unlock()
	}
	if sources == 0 && !decisionHasAIReferences(d) && !ok {
		return nil
	}
	if sources&entryAIUnknown != 0 {
		return fmt.Errorf("%w: в решении есть неизвестный источник сигнала", errResearchForecastRelease)
	}
	if definition == nil {
		// A neutral provider observation has no trade effect in research mode.
		if sources == 0 {
			return nil
		}
		return errResearchForecastRelease
	}
	if d == nil || d.Ticker != a.Ticker || d.Buy != a.IsBuy || d.ValidateFreshness(at, true) != nil ||
		!definition.UsesMarket(a.Ticker, d.Market.IntervalMinutes) {
		return fmt.Errorf("%w: нет свежего решения цикла с исходными расчётами ИИ", errResearchForecastRelease)
	}
	if observed.issue != "" {
		return fmt.Errorf("%w: %s", errResearchForecastRelease, observed.issue)
	}
	if !ok || sources&^observed.sources != 0 || observed.sources&entryAIUnknown != 0 ||
		(len(a.Strats) != 0 && !slices.Equal(a.Strats, d.Strats)) || (a.Strategy != "" && a.Strategy != d.Strategy) {
		return fmt.Errorf("%w: источники ИИ не совпадают с исходным решением цикла", errResearchForecastRelease)
	}
	if err := observed.verify(at, a, definition); err != nil {
		return fmt.Errorf("%w: %v", errResearchForecastRelease, err)
	}
	return nil
}

func (e *Engine) entryAIForQuote(q Quote, buy bool) *trades.EntryDecision {
	if q.EntryMarket == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, witness := range e.entryAIObservations {
		d := witness.decision
		if d != nil && d.Ticker == q.Ticker && d.Buy == buy && d.Market != nil &&
			d.Market.BarBegin.Equal(q.EntryMarket.BarBegin) && d.Market.ObservedAt.Equal(q.EntryMarket.ObservedAt) &&
			d.Market.VolumeReceiptID == q.EntryMarket.VolumeReceiptID && d.ReferencePrice == q.Price &&
			d.AIRecommendationID == q.aiObservationID && d.AIForecastID == q.forecastObservationID && d.AI2ObservationID == q.ai2ObservationID {
			return trades.CopyEntryDecision(d)
		}
	}
	return nil
}

func (o entryAIObservation) verify(at time.Time, a Action, definition *executionprofile.Definition) error {
	if o.sources == 0 {
		return nil
	}
	d := o.decision
	quote, err := o.quote.restore()
	if err != nil || quote.Ticker != d.Ticker || (len(d.Strats) != 0 && !slices.Equal(d.Strats, quote.Strats)) ||
		(a.AIDriven && (!quote.AIDriven || a.AITarget != quote.AITarget)) {
		return fmt.Errorf("сигнал ИИ отличается от исходного расчёта бумаги")
	}
	for _, name := range [...]string{strategy.AIStrategyName, strategy.AIProgName, strategy.AI2StrategyName, strategy.AI2ProgName} {
		if (d.Strategy == name || a.Strategy == name) && (!quote.StratsFired[name] || quote.StratsMap[name] == 0) {
			return fmt.Errorf("источник %s не сформировал сигнал для решения", name)
		}
	}
	envelope := &decisionEnvelope{Input: decisionInputs{
		At: d.At, Quotes: []decisionQuote{o.quote},
		State: decisionState{Positions: map[string]int{d.Ticker: o.held}},
	}}
	profile := definition.Artifact()
	if o.sources&(entryAIRecommendation|entryAIAuxiliary) != 0 {
		var models []string
		if o.classifier != "" {
			models = []string{o.classifier}
		}
		reads, err := verifyConsumedAIRecommendations(profile, envelope, []string{o.recommendation}, models, definition, at)
		if err != nil || len(reads) != 1 {
			return fmt.Errorf("исходный расчёт ИИ-модуля недоступен или изменился: %v", err)
		}
		if (o.sources&entryAIRecommendation != 0 && reads[0].Usage == "auxiliary_only") ||
			(o.sources&entryAIAuxiliary != 0 && reads[0].Auxiliary == nil) {
			return fmt.Errorf("ИИ-модуль не подтвердил использование сигнала или дополнительных параметров")
		}
	}
	if o.sources&entryAIForecast != 0 {
		reads, err := verifyConsumedForecasts(profile, envelope, []string{o.forecast}, []string{o.parameters}, definition, at)
		if err != nil || len(reads) != 1 {
			return fmt.Errorf("исходный расчёт ИИ-прогноза недоступен или изменился: %v", err)
		}
		r := reads[0]
		if r.Branch == "buffer" {
			switch r.BufferSource {
			case "ai2":
				if err := definition.CheckCurrentAI2Release(d.Ticker, at, r.AI2ReleaseID, ""); err != nil {
					return err
				}
			case "ai":
				if r.OriginID == "" {
					return fmt.Errorf("у отложенного сигнала нет исходного расчёта ИИ-прогноза")
				}
			default:
				return fmt.Errorf("источник отложенного сигнала неизвестен")
			}
		}
	}
	module, forecast := o.sources&entryAI2Module != 0, o.sources&entryAI2Forecast != 0
	if module || forecast {
		reads, err := verifyConsumedAI2(envelope, []string{o.ai2}, at)
		if err != nil || len(reads) != 1 {
			return fmt.Errorf("исходный парный расчёт ИИ2 недоступен или изменился: %v", err)
		}
		r := reads[0]
		if !r.CandidateEligible || (module && !slices.Contains(r.Sources, strategy.AI2StrategyName)) ||
			(forecast && !slices.Contains(r.Sources, strategy.AI2ProgName)) {
			return fmt.Errorf("ИИ2 не подтвердил использованные источники")
		}
		return definition.CheckCurrentAI2(d.Ticker, at, r.RulesID, r.ReleaseID, r.RecordID, module, forecast)
	}
	return nil
}
