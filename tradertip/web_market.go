package main

import (
	"encoding/json"
	"net/http"
	"time"
	"tradertip/internal/strategy"
)

// Файл web_market.go — сводка рынка и рисков: карта/преп, риск-панель и метрики рынка.

// riskResp — состояние рискового движка для карточки «Риски» в UI.
type riskResp struct {
	Halted        bool    `json:"halted"` // робот остановлен до конца дня
	Reason        string  `json:"reason,omitempty"`
	ErrHalted     bool    `json:"errHalted"`           // пауза новых входов из-за ошибок заявок
	ErrReason     string  `json:"errReason,omitempty"` // причина паузы входов по ошибкам
	DayPnL        float64 `json:"dayPnl"`              // дневная просадка/прибыль, доля
	MaxDailyLoss  float64 `json:"maxDailyLoss"`
	MaxPosShare   float64 `json:"maxPosShare"`
	MaxShortShare float64 `json:"maxShortShare"`
	ShortLeverage float64 `json:"shortLeverage"`
	PerTradeRisk  float64 `json:"perTradeRisk"`
	Intraday      bool    `json:"intraday"`               // включён внутридневной режим
	IntradayNote  string  `json:"intradayNote,omitempty"` // человекочитаемая строка режима

	// Signals — forward-метрики качества сигналов (точность/средний выигрыш/проигрыш).
	Signals SignalsMetrics `json:"signals,omitempty"`
}

func (d *dashboard) apiRiskHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if d.eng == nil {
		_ = json.NewEncoder(w).Encode(riskResp{})
		return
	}
	st := d.eng.RiskState()
	cfg := d.eng.RiskConfig()
	eh, eReason := d.eng.ErrHalted()
	resp := riskResp{
		Halted:        st.Halted,
		Reason:        st.HaltReason,
		ErrHalted:     eh,
		ErrReason:     eReason,
		DayPnL:        st.DayPnL,
		MaxDailyLoss:  cfg.MaxDailyLoss,
		MaxPosShare:   cfg.MaxPosShare,
		MaxShortShare: cfg.MaxShortShare,
		ShortLeverage: cfg.ShortLeverage,
		PerTradeRisk:  cfg.PerTradeRisk,
	}
	if iday := d.eng.Intraday(); iday != nil && iday.Config().Enabled {
		resp.Intraday = true
		resp.IntradayNote = iday.Summary()
	}
	if tr := d.eng.SignalTracker(); tr != nil {
		resp.Signals = tr.Metrics()
	}
	_ = json.NewEncoder(w).Encode(resp)
}

type marketBreadth struct {
	Buy   int `json:"buy"`
	Sell  int `json:"sell"`
	Hold  int `json:"hold"`
	Total int `json:"total"`
}

type marketVol struct {
	Avg     float64 `json:"avg"`     // средняя реализованная волатильность по бумагам
	Max     float64 `json:"max"`     // максимальная
	MostVol string  `json:"mostVol"` // тикер с максимальной волатильностью
}

type prepResp struct {
	Ticker      string  `json:"ticker"`
	Name        string  `json:"name"`
	Action      string  `json:"action"` // купить | продать | держать
	Stage       string  `json:"stage"`  // готова / набюдение / причина пропуска
	Ready       bool    `json:"ready"`  // готова ли заявка к исполнению сейчас
	Score       float64 `json:"score"`  // композитный балл силы [-1,1]
	Signal      string  `json:"signal"` // ПОКУПАТЬ | ПРОДАВАТЬ | НЕ ТОРГОВАТЬ
	Regime      string  `json:"regime,omitempty"`
	Vol         float64 `json:"vol,omitempty"` // волатильность, %
	BuyLimit    float64 `json:"buyLimit,omitempty"`
	SellLimit   float64 `json:"sellLimit,omitempty"`
	StopLoss    float64 `json:"stopLoss,omitempty"`
	TakeProfit  float64 `json:"takeProfit,omitempty"`
	BuyBudget   float64 `json:"buyBudget,omitempty"`
	ShortBudget float64 `json:"shortBudget,omitempty"`
	Reason      string  `json:"reason,omitempty"`

	// Подробности расчётов (для разворачиваемой строки «подготовки заявок»).
	StratsMap map[string]float64 `json:"stratsMap,omitempty"` // сила каждой стратегии набора
	Strategy  string             `json:"strategy,omitempty"`  // имя сильнейшей сработавшей
	ModelOn   bool               `json:"modelOn,omitempty"`   // включён ли анализатор сделок
	ModelBias float64            `json:"modelBias,omitempty"` // смещение нейросети сделок по сетапу
	ModelEdge float64            `json:"modelEdge,omitempty"` // «чистая» оценка сети сетапа [-1,1]
	NewsOn    bool               `json:"newsOn,omitempty"`    // включён ли новостной фон
	NewsBias  float64            `json:"newsBias,omitempty"`  // смещение новостной сети
}

// marketResp — сводка рынка: настроение (бычий/медвежий), волатильность,
// режимы и подготовка заявок по всему списку.
type marketResp struct {
	Updated   time.Time      `json:"updated"`
	Mood      string         `json:"mood"`      // бычий | медвежий | нейтральный | нет данных
	MoodScore float64        `json:"moodScore"` // взвешенный балл рынка в [-1,1]
	Breadth   marketBreadth  `json:"breadth"`
	Vol       marketVol      `json:"vol"`
	Regimes   map[string]int `json:"regimes"` // тренд/боковик/волатильность
	TopBuy    string         `json:"topBuy,omitempty"`
	TopSell   string         `json:"topSell,omitempty"`
	Prep      []prepResp     `json:"prep"`
}

func (d *dashboard) apiMarketHandler(w http.ResponseWriter, r *http.Request) {
	d.mu.RLock()
	quotes := d.quotes
	free := d.freeCapital
	d.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(marketSummary(quotes, free, d.eng))
}

func marketSummary(quotes []Quote, free float64, eng *Engine) marketResp {
	resp := marketResp{Updated: time.Now(), Regimes: map[string]int{}}
	var valid, volN int
	var moodSum, volSum, volMax, topBuyScore, topSellScore float64
	topBuyScore, topSellScore = -2, 2
	for i := range quotes {
		q := &quotes[i]
		if q.Error != "" || q.Price <= 0 {
			continue
		}
		valid++
		resp.Breadth.Total++
		switch q.Signal {
		case strategy.Buy:
			resp.Breadth.Buy++
			moodSum += q.Score
			if q.Score > topBuyScore {
				topBuyScore = q.Score
				resp.TopBuy = q.Ticker
			}
		case strategy.Sell:
			resp.Breadth.Sell++
			moodSum += q.Score
			if q.Score < topSellScore {
				topSellScore = q.Score
				resp.TopSell = q.Ticker
			}
		default:
			resp.Breadth.Hold++
		}
		resp.Regimes[q.Regime]++
		if q.Volatility > 0 {
			volN++
			volSum += q.Volatility
			if q.Volatility > volMax {
				volMax = q.Volatility
				resp.Vol.MostVol = q.Ticker
			}
		}
	}
	if valid > 0 {
		resp.MoodScore = moodSum / float64(valid)
		if volN > 0 {
			resp.Vol.Avg = volSum / float64(volN)
		}
		resp.Vol.Max = volMax
		switch {
		case resp.MoodScore >= 0.15:
			resp.Mood = "бычий"
		case resp.MoodScore <= -0.15:
			resp.Mood = "медвежий"
		default:
			resp.Mood = "нейтральный"
		}
	}
	resp.Prep = prepList(quotes, free, eng, time.Now())
	return resp
}

// prepList строит «подготовку заявок» по каждой бумаге: действие и текущую стадию
// (готова к исполнению либо причина ожидания/пропуска). now — текущий момент
// (передаётся явно, чтобы тесты были детерминированы, а не зависели от времени суток).
func prepList(quotes []Quote, free float64, eng *Engine, now time.Time) []prepResp {
	halted, haltReason := false, ""
	entryOK, entryWhy := true, ""
	if eng != nil {
		st := eng.RiskState()
		halted = st.Halted
		haltReason = st.HaltReason
		if iday := eng.Intraday(); iday != nil {
			if ok, why := iday.EntryAllowed(now); !ok {
				entryOK = false
				entryWhy = why
			}
		}
	}

	out := make([]prepResp, 0, len(quotes))
	for i := range quotes {
		q := &quotes[i]
		p := prepResp{Ticker: q.Ticker, Name: q.Name, Score: q.Score, Signal: string(q.Signal),
			Regime: q.Regime, Vol: q.Volatility, BuyLimit: q.BuyLimit, SellLimit: q.SellLimit,
			StopLoss: q.StopLoss, TakeProfit: q.TakeProfit,
			BuyBudget: q.BuyBudget, ShortBudget: q.ShortBudget, Reason: q.Reason,
			StratsMap: q.StratsMap, Strategy: q.Strategy}
		// Рекомендации нейросетей по текущему сетапу (заполнены в Cycle перед решительным
		// вызовом decide): модель сделок и новостной фон, с флагом «включен ли блок».
		if eng != nil && eng.model != nil && eng.model.Enabled() {
			p.ModelOn, p.ModelBias, p.ModelEdge = true, q.traceModel, q.traceEdge
		}
		if eng != nil && eng.news != nil && eng.news.Enabled() {
			p.NewsOn, p.NewsBias = true, q.traceNews
		}
		if q.Error != "" || q.Price <= 0 {
			p.Action, p.Stage = "—", "нет данных"
			out = append(out, p)
			continue
		}
		switch q.Signal {
		case strategy.Buy:
			p.Action = "купить"
			if q.Held > 0 {
				p.Stage = "уже в портфеле"
			} else if halted {
				p.Stage = "пауза по риску: " + haltReason
			} else if !entryOK {
				p.Stage = "вход закрыт: " + entryWhy
			} else if free <= 0 || q.BuyBudget <= 0 {
				p.Stage = "нет свободного капитала"
			} else {
				p.Stage, p.Ready = "готова", true
			}
		case strategy.Sell:
			p.Action = "продать"
			if q.Held == 0 {
				// Сигнал Sell без позиции — это шорт-кандидат, а не ошибка:
				// он доступен только при включенной марже и при свободной марже.
				if q.ShortBudget <= 0 {
					p.Stage = "шорт недоступен"
				} else {
					p.Stage, p.Ready = "готова", true
				}
			} else if q.Held < 0 {
				p.Stage = "уже короткая позиция"
			} else {
				p.Stage, p.Ready = "готова", true
			}
		default:
			p.Action, p.Stage = "держать", "наблюдение"
		}
		out = append(out, p)
	}
	return out
}
