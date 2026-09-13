package main

import (
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"time"
	"tradertip/internal/model"
	"tradertip/internal/news"
	"tradertip/internal/strategy"
)

// Файл web_model.go — самообучаемая модель и новостной фон: REST-обработчики
// /api/model и /api/news для панели дашборда.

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
	Enabled bool       `json:"enabled"`
	Info    model.Info `json:"info"`
	Recs    []modelRec `json:"recs"`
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
	for i := range quotes {
		q := &quotes[i]
		if q.Error != "" || q.Price <= 0 {
			continue
		}
		b := an.Bias(model.Features{
			Ticker: q.Ticker, Ind: q.Indicators, Vol: q.Volatility,
			Regime: q.Regime, Weekday: now.Weekday(),
			IsShort: shortEnabled && q.Raw == strategy.Sell && q.Held == 0,
			Rvol:    q.RVOL, DropPct: q.DropPct,
			TrendOK: q.TrendOK, HTFOK: q.HTFOK, HTFDown: q.HTFDown,
			Strats: q.Strats,
		})
		edge := an.NetEdge(model.Features{
			Ticker: q.Ticker, Ind: q.Indicators, Vol: q.Volatility,
			Regime: q.Regime, Weekday: now.Weekday(),
			IsShort: shortEnabled && q.Raw == strategy.Sell && q.Held == 0,
			Rvol:    q.RVOL, DropPct: q.DropPct,
			TrendOK: q.TrendOK, HTFOK: q.HTFOK, HTFDown: q.HTFDown,
			Strats: q.Strats,
		})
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

func applyDashboardNewsToQuotes(quotes []Quote, newsAn *news.Analyzer) {
	if newsAn == nil || !newsAn.Enabled() {
		return
	}
	for i := range quotes {
		q := &quotes[i]
		if q.Error != "" || q.Price <= 0 {
			continue
		}
		b := newsAn.Bias(q.Ticker)
		q.traceNews = b
		if b == 0 {
			continue
		}
		q.Score += 0.15 * b
		if q.Score > 1 {
			q.Score = 1
		} else if q.Score < -1 {
			q.Score = -1
		}
		if b < -0.45 && q.Raw == strategy.Buy {
			q.Raw = strategy.Hold
		}
	}
}

func (d *dashboard) apiModelHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	an := d.modelAnalyzer()
	resp := modelResp{Enabled: an != nil && an.Enabled()}

	src := d.allTr
	if src == nil {
		src = d.tr
	}
	tradesList, _ := tradesRange(src)
	if an != nil {
		resp.Info = an.Info(tradesList)
	}
	if an != nil && an.Enabled() {
		d.mu.RLock()
		quotes := d.quotes
		d.mu.RUnlock()
		now := time.Now()
		for i := range quotes {
			q := &quotes[i]
			if q.Error != "" || q.Price <= 0 {
				continue
			}
			b := an.Bias(model.Features{
				Ticker: q.Ticker, Ind: q.Indicators, Vol: q.Volatility,
				Regime: q.Regime, Weekday: now.Weekday(),
				Rvol: q.RVOL, DropPct: q.DropPct,
				TrendOK: q.TrendOK, HTFOK: q.HTFOK, HTFDown: q.HTFDown,
				Strats: q.Strats,
			})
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
	an := d.modelAnalyzer()
	if an == nil || !an.Enabled() {
		http.Error(w, "модель не включена (запустите с --model)", http.StatusBadRequest)
		return
	}
	src := d.allTr
	if src == nil {
		src = d.tr
	}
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
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (d *dashboard) newsAnalyzer() *news.Analyzer {
	if d.newsAn != nil {
		return d.newsAn
	}
	if d.eng != nil {
		return d.eng.NewsAnalyzer()
	}
	return nil
}

type newsRec struct {
	Ticker    string  `json:"ticker"`
	Sector    string  `json:"sector,omitempty"`
	Sentiment float64 `json:"sentiment"` // -1..1 по новостям
	Count     int     `json:"count"`     // сколько свежих новостей по бумаге
	Score     float64 `json:"score"`     // текущий балл рекомендации
	Effect    string  `json:"effect"`
}

type newsResp struct {
	Enabled bool      `json:"enabled"`
	Info    news.Info `json:"info"`
	Recs    []newsRec `json:"recs"`
}

func (d *dashboard) apiNewsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	an := d.newsAnalyzer()
	resp := newsResp{Enabled: an != nil && an.Enabled()}

	src := d.allTr
	if src == nil {
		src = d.tr
	}
	tradesList, _ := tradesRange(src)
	if an != nil {
		resp.Info = an.Info(tradesList)
	}
	if an != nil && an.Enabled() {
		info := resp.Info
		d.mu.RLock()
		quotes := d.quotes
		d.mu.RUnlock()
		score := make(map[string]float64, len(quotes))
		for i := range quotes {
			q := &quotes[i]
			if q.Error != "" || q.Price <= 0 {
				continue
			}
			score[q.Ticker] = q.Score
		}
		for _, ts := range info.ByTicker {
			rec := newsRec{Ticker: ts.Ticker, Sector: ts.Sector, Sentiment: ts.Sentiment, Count: ts.Count}
			if s, ok := score[ts.Ticker]; ok {
				rec.Score = s
			}
			switch {
			case ts.Sentiment > 0.2:
				rec.Effect = "позитивный фон"
			case ts.Sentiment < -0.2:
				rec.Effect = "негативный фон"
			default:
				rec.Effect = "нейтрально"
			}
			resp.Recs = append(resp.Recs, rec)
		}
		sort.SliceStable(resp.Recs, func(i, j int) bool {
			return math.Abs(resp.Recs[i].Sentiment) > math.Abs(resp.Recs[j].Sentiment)
		})
		if len(resp.Recs) > 25 {
			resp.Recs = resp.Recs[:25]
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}
