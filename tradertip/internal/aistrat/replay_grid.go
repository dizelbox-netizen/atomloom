// Файл replay_grid.go (пакет aistrat) — ас-оф реплей обученной модели по
// историческим барам для грида самонастройки («Подобрать сейчас» на /auto-tune).
// Симуляция торговли должна учитывать ТУ ЖЕ нейросеть, что работает в реальном
// времени. Путь реплея повторяет живой инференс точно: сырые 1-минутные бары →
// analyze (агрегация до AnalysisIntervalMin + индикаторы + стратегии набора) →
// признаки (текущий бар + предыдущий) → прогноз ТЕКУЩЕЙ модели. Живое состояние
// модуля (s.last/s.recs) при этом НЕ трогается — реплей полностью локален и не
// влияет на торговый цикл. (05.10.2026: раньше реплей кормил модели 1-минутные
// записи напрямую — интервал не совпадал с обучением; теперь ровно как в live.)
package aistrat

import (
	"time"
)

// DaySignal — сигнал модели на одном анализ-баре (результат реплея).
type DaySignal struct {
	T          time.Time // earliest theoretical availability, after all source bars close
	ValidUntil time.Time // exclusive end of the recommendation's analysis-bar lifetime
	BarBegin   time.Time
	ModelID    string
	Reason     string
	Min        int     // минута дня МСК (0..1439)
	Dir        int     // +1 BUY, -1 SELL, 0 HOLD
	Prob       float64 // уверенность модели в действии (ActionProb)
}

// ReplayBars — реплей модели по серии сырых баров тикера (весь период сразу).
// bars — 1-минутные бары сбора (как в raw-файлах); агрегация/индикаторы/стратегии —
// те же, что в live-рекомендации (analyze → BuildFeatures → Predict).
// Модель не обучена — nil. Горутинно-безопасно: указатель модели копируется под
// RLock (переобучение подменяет указатель целиком, старый объект остаётся валидным).
func (s *AIStrategy) ReplayBars(ticker string, bars []Bar) []DaySignal {
	if s == nil || len(bars) == 0 {
		return nil
	}
	s.mu.RLock()
	mdl := s.mdl.detached()
	trained := mdl != nil && mdl.Trained()
	cfg := s.cfg
	s.mu.RUnlock()
	if !trained {
		return nil
	}
	// Анализ-бары: агрегация до интервала анализа + индикаторы + стратегии — тот же
	// путь, что живые рекомендации, но на ИЗОЛИРОВАННОМ наборе (живой движок
	// concurrently использует общий stratSetVal — его трогать нельзя).
	recs := s.analyzeIsolated(ticker, bars)
	if len(recs) == 0 {
		return nil
	}
	core, err := mdl.Snapshot()
	if err != nil {
		return nil
	}
	out := make([]DaySignal, 0, len(recs))
	loc := time.FixedZone("MSK", 3*60*60)
	step := time.Duration(cfg.AnalysisIntervalMin) * time.Minute
	for i := range recs {
		rec := &recs[i]
		// Гейт «покупка только у минимума» — как в live (recommendFrom/OnTick):
		// симуляция грида должна видеть ТУ ЖЕ рекомендацию, что и живой движок.
		pred, issue := mdl.PredictObservation(cfg, *rec)
		if reason := mdl.replayIssue(rec.Bar.Time); reason != "" {
			pred = Prediction{Action: "HOLD"}
			issue = reason
		}
		if issue == "" {
			pred, _ = s.applyMinGate(*rec, pred)
		}
		available := rec.Bar.Time.Add(step)
		sig := DaySignal{Prob: pred.ActionProb, T: available, ValidUntil: available.Add(step),
			BarBegin: rec.Bar.Time, Reason: issue, ModelID: core.Info().ID}
		if t := available.In(loc); !t.IsZero() {
			sig.Min = t.Hour()*60 + t.Minute()
		}
		switch pred.Action {
		case "BUY":
			sig.Dir = 1
		case "SELL":
			sig.Dir = -1
		}
		out = append(out, sig)
	}
	return out
}
