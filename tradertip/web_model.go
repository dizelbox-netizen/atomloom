package main

import (
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"time"
	"tradertip/internal/model"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// Файл web_model.go — самообучаемая модель сделок: REST-обработчик /api/model
// для панели дашборда.

type modelRec struct {
	Ticker  string  `json:"ticker"`
	Bias    float64 `json:"bias"`              // смещение рекомендации модели в [-1,1]
	Score   float64 `json:"score"`             // базовый балл стратегии
	Effect  string  `json:"effect"`            // усиливает / ослабляет / нейтрально
	WinRate float64 `json:"winRate,omitempty"` // выученный win rate тикера
	EV      float64 `json:"ev,omitempty"`      // выученная ожидаемая доходность, п.п.
}

// modelResp — снимок состояния модели и её текущие рекомендации.
type modelResp struct {
	Enabled          bool                `json:"enabled"`
	Info             model.Info          `json:"info"`
	Recs             []modelRec          `json:"recs"`
	ResearchSnapshot model.SnapshotInfo  `json:"researchSnapshot"`
	Execution        modelExecutionState `json:"execution"`
}

func (d *dashboard) modelAnalyzer() *model.Analyzer {
	if d.modelAn != nil {
		return d.modelAn
	}
	if d.eng == nil {
		return nil
	}
	return d.eng.Model()
}

// applyDashboardModelToQuotes применяет смещения моделей к котировкам в web-only
// режиме. Движок в этом режиме не создается, но дашборд должен показывать тот же
// итоговый балл и те же рекомендации, что и автоторговля.
func applyDashboardModelToQuotes(quotes []Quote, now time.Time, an *model.Analyzer, shortEnabled bool) {
	if an == nil || !an.Enabled() {
		return
	}
	frozen, err := an.Snapshot()
	if err != nil {
		return
	}
	for i := range quotes {
		q := &quotes[i]
		if q.Error != "" || q.Price <= 0 {
			continue
		}
		estimate := frozen.Evaluate(model.Features{
			Ticker: q.Ticker, Ind: q.Indicators, Vol: q.Volatility,
			Regime: q.Regime, Weekday: now.In(risk.MSK).Weekday(),
			IsShort: shortEnabled && q.Raw == strategy.Sell && q.Held == 0,
			Rvol:    q.RVOL, DropPct: q.DropPct,
			TrendOK: q.TrendOK, HTFOK: q.HTFOK, HTFDown: q.HTFDown,
			Strats: q.Strats,
		}, now)
		b, edge := estimate.Bias, estimate.NetEdge
		q.ExperienceModelID = frozen.Info().ID
		q.ModelFactor = clampM(1+edge, 0.25, 1.5)
		q.traceModel = b
		q.traceEdge = edge
		q.Score += 0.2 * b
		if q.Score > 1 {
			q.Score = 1
		} else if q.Score < -1 {
			q.Score = -1
		}
		if b > 0.45 && q.Score > 0.2 && q.Raw != strategy.Sell {
			q.Raw = strategy.Buy
		} else if b < -0.3 && q.Raw == strategy.Buy {
			q.Raw = strategy.Hold
		} else if shortEnabled && b < -0.3 && q.Raw != strategy.Sell && q.Held == 0 {
			q.Raw = strategy.Sell
		}
	}
}

func (d *dashboard) apiModelHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	an := d.modelAnalyzer()
	resp := modelResp{Enabled: an != nil && an.Enabled(), Execution: d.eng.modelState()}
	var frozen *model.InferenceSnapshot
	if an != nil {
		var err error
		frozen, err = an.Snapshot()
		if err != nil {
			http.Error(w, "Исследовательская модель обновляется или требует проверки. Повторите чтение.", http.StatusServiceUnavailable)
			return
		}
		resp.ResearchSnapshot = frozen.Info()
	} else if d.eng == nil {
		resp.Execution.Mode = "DISABLED"
	}

	src := d.tr // account-scoped; pooled history belongs to research only
	tradesList, err := tradesRange(src)
	if err != nil {
		http.Error(w, "История текущего счёта недоступна. Статистика модели не подтверждена.", http.StatusServiceUnavailable)
		return
	}
	if an != nil {
		resp.Info = frozen.ResearchInfo(tradesList)
	}
	if an != nil && an.Enabled() {
		d.mu.RLock()
		quotes := append([]Quote(nil), d.quotes...)
		d.mu.RUnlock()
		now := time.Now()
		for i := range quotes {
			q := &quotes[i]
			if q.Error != "" || q.Price <= 0 {
				continue
			}
			b := frozen.Evaluate(model.Features{
				Ticker: q.Ticker, Ind: q.Indicators, Vol: q.Volatility,
				Regime: q.Regime, Weekday: now.In(risk.MSK).Weekday(),
				Rvol: q.RVOL, DropPct: q.DropPct,
				TrendOK: q.TrendOK, HTFOK: q.HTFOK, HTFDown: q.HTFDown,
				Strats: q.Strats,
			}, now).Bias
			rec := modelRec{Ticker: q.Ticker, Bias: b, Score: q.Score}
			switch {
			case b > 0.2:
				rec.Effect = "усиливает рекомендацию"
			case b < -0.2:
				rec.Effect = "ослабляет (перестраховка)"
			default:
				rec.Effect = "нейтрально"
			}
			for _, sl := range resp.Info.ByTicker {
				if sl.Ticker == q.Ticker {
					rec.WinRate = sl.WinRate
					rec.EV = sl.EV
					break
				}
			}
			resp.Recs = append(resp.Recs, rec)
		}
		// Самые «уверенные» решения — сверху.
		sort.SliceStable(resp.Recs, func(i, j int) bool {
			return math.Abs(resp.Recs[i].Bias) > math.Abs(resp.Recs[j].Bias)
		})
		if len(resp.Recs) > 25 {
			resp.Recs = resp.Recs[:25]
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func (d *dashboard) apiModelLearnHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "используйте POST для переобучения", http.StatusMethodNotAllowed)
		return
	}
	an := d.modelAnalyzer()
	if an == nil || !an.Enabled() {
		http.Error(w, "модель не включена (запустите с --model)", http.StatusBadRequest)
		return
	}
	src := d.tr // account-scoped; pooled history belongs to research only
	if src == nil {
		http.Error(w, "хранилище сделок не подключено", http.StatusBadRequest)
		return
	}
	tl, err := src.All()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	an.Rebuild(tl)
	info := an.Info(tl)
	if info.PersistenceError != "" {
		http.Error(w, "Обучение рассчитано, но модель не сохранена. Проверьте доступность хранилища.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(struct {
		OK        bool                `json:"ok"`
		Info      model.Info          `json:"info"`
		Execution modelExecutionState `json:"execution"`
	}{OK: true, Info: info, Execution: d.eng.modelState()})
}
