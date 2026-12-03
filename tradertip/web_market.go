package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"tradertip/internal/ai2runtime"
	"tradertip/internal/aistrat"
	"tradertip/internal/executionprofile"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

// Файл web_market.go — сводка рынка и рисков: карта/преп, риск-панель и метрики рынка.

// riskResp — состояние рискового движка для карточки «Риски» в UI.
type riskResp struct {
	Halted          bool                  `json:"halted"` // робот остановлен до конца дня
	Reason          string                `json:"reason,omitempty"`
	EntryRiskCode   risk.EntryRestriction `json:"entryRiskCode,omitempty"`
	EntryRiskReason string                `json:"entryRiskReason,omitempty"`
	ErrHalted       bool                  `json:"errHalted"`           // есть бумаги с паузой входов из-за ошибок заявок
	ErrReason       string                `json:"errReason,omitempty"` // перечень бумаг на паузе
	DayPnL          float64               `json:"dayPnl"`              // дневная просадка/прибыль, доля
	MaxDailyLoss    float64               `json:"maxDailyLoss"`
	MaxPosShare     float64               `json:"maxPosShare"`
	MaxShortShare   float64               `json:"maxShortShare"`
	ShortLeverage   float64               `json:"shortLeverage"`
	PerTradeRisk    float64               `json:"perTradeRisk"`
	Intraday        bool                  `json:"intraday"`               // включён внутридневной режим
	IntradayNote    string                `json:"intradayNote,omitempty"` // человекочитаемая строка режима

	// Signals — forward-метрики качества сигналов (точность/средний выигрыш/проигрыш).
	Signals SignalsMetrics `json:"signals,omitempty"`
}

func (d *dashboard) apiRiskHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(d.riskSnapshotAt(time.Now()))
}

func (d *dashboard) riskSnapshotAt(now time.Time) riskResp {
	eng := d.eng
	if eng == nil {
		return riskResp{}
	}
	eng.mu.Lock()
	schedule, session := eng.sessionSchedule, eng.iday
	window := EngineConfig{NoEntryFirstMin: eng.cfg.NoEntryFirstMin, LastEntryMinute: eng.cfg.LastEntryMinute}
	eng.mu.Unlock()
	venue := schedule.decision(session, "", now)
	code, reason, st := eng.entryRiskForDisplay(now, venue)
	cfg := eng.RiskConfig()
	// Пауза входов из-за ошибок заявок — по-тикетерная: сводка перечисляет бумаги
	// на паузе (ошибка одной бумаги остальные не трогает).
	ht := eng.ErrHaltedTickers()
	errReason := ""
	if len(ht) > 0 {
		errReason = fmt.Sprintf("пауза новых входов по бумагам (%d): %s", len(ht), strings.Join(ht, ", "))
	}
	resp := riskResp{
		Halted:          st.Halted,
		Reason:          st.HaltReason,
		EntryRiskCode:   code,
		EntryRiskReason: reason,
		ErrHalted:       len(ht) > 0,
		ErrReason:       errReason,
		DayPnL:          st.DayPnL,
		MaxDailyLoss:    cfg.MaxDailyLoss,
		MaxPosShare:     cfg.MaxPosShare,
		MaxShortShare:   cfg.MaxShortShare,
		ShortLeverage:   cfg.ShortLeverage,
		PerTradeRisk:    cfg.PerTradeRisk,
	}
	if session != nil && session.Config().Enabled {
		resp.Intraday = true
		resp.IntradayNote = session.Summary()
		if schedule != nil {
			deadline := venue.effectiveEntryDeadline(window, now)
			windowReason := venue.displayEntryWindowReason(window, now)
			switch {
			case windowReason != "":
				resp.IntradayNote = "внутридневной режим · " + windowReason
			case !deadline.IsZero():
				label := "отсечка по расписанию TQBR в "
				if deadline.Before(venue.EntryDeadline) {
					label = "входы по настройкам до "
				}
				resp.IntradayNote = "внутридневной режим · " + label + deadline.In(risk.MSK).Format("15:04:05") + " МСК"
			default:
				resp.IntradayNote = "внутридневной режим"
			}
		}
	}
	if tr := eng.SignalTracker(); tr != nil {
		resp.Signals = tr.Metrics()
	}
	return resp
}

type marketBreadth struct {
	Buy         int `json:"buy"`
	Sell        int `json:"sell"`
	Hold        int `json:"hold"`
	Total       int `json:"total"`
	Unavailable int `json:"unavailable,omitempty"`
}

type marketCalculation struct {
	ObservedAt  time.Time          `json:"observedAt"`
	BarBegin    time.Time          `json:"barBegin"`
	BarClosedAt *time.Time         `json:"barClosedAt,omitempty"`
	Interval    int                `json:"interval"`
	AwaitingBar bool               `json:"awaitingBar,omitempty"`
	PreviousDay bool               `json:"previousDay,omitempty"`
	Signal      strategy.Signal    `json:"signal"`
	Score       float64            `json:"score"`
	Strategy    string             `json:"strategy,omitempty"`
	StratsMap   map[string]float64 `json:"stratsMap,omitempty"`
}

type marketVol struct {
	Avg     float64 `json:"avg"`     // средняя реализованная волатильность по бумагам
	Max     float64 `json:"max"`     // максимальная
	MostVol string  `json:"mostVol"` // тикер с максимальной волатильностью
}

type prepResp struct {
	Ticker          string                   `json:"ticker"`
	Name            string                   `json:"name"`
	Action          string                   `json:"action"` // купить | продать | держать
	Stage           string                   `json:"stage"`  // готова / набюдение / причина пропуска
	Ready           bool                     `json:"ready"`  // готова ли заявка к исполнению сейчас
	Score           float64                  `json:"score"`  // композитный балл силы [-1,1]
	Signal          string                   `json:"signal"` // ПОКУПАТЬ | ПРОДАВАТЬ | НЕ ТОРГОВАТЬ
	SignalIssue     string                   `json:"signalIssue,omitempty"`
	QuoteObservedAt *time.Time               `json:"quoteObservedAt,omitempty"`
	QuoteValidUntil *time.Time               `json:"quoteValidUntil,omitempty"`
	LastCalculation *marketCalculation       `json:"lastCalculation,omitempty"`
	Regime          string                   `json:"regime,omitempty"`
	Vol             float64                  `json:"vol,omitempty"` // волатильность, %
	BuyLimit        float64                  `json:"buyLimit,omitempty"`
	SellLimit       float64                  `json:"sellLimit,omitempty"`
	StopLoss        float64                  `json:"stopLoss,omitempty"`
	TakeProfit      float64                  `json:"takeProfit,omitempty"`
	BuyBudget       float64                  `json:"buyBudget,omitempty"`
	ShortBudget     float64                  `json:"shortBudget,omitempty"`
	Reason          string                   `json:"reason,omitempty"`
	ProviderIssues  []strategy.ProviderIssue `json:"providerIssues,omitempty"`

	// Подробности расчётов (для разворачиваемой строки «подготовки заявок»).
	StratsMap map[string]float64 `json:"stratsMap,omitempty"` // сила каждой стратегии набора
	Strategy  string             `json:"strategy,omitempty"`  // имя сильнейшей сработавшей
	ModelOn   bool               `json:"modelOn,omitempty"`   // включён ли анализатор сделок
	ModelBias float64            `json:"modelBias,omitempty"` // смещение нейросети сделок по сетапу
	ModelEdge float64            `json:"modelEdge,omitempty"` // «чистая» оценка сети сетапа [-1,1]

	// Рекомендация ИИ-модуля (Блок 5): справочный сигнал, считаемый независимым фоном.
	// Заполняется в apiMarketHandler из d.ai — не управляет заявками, только отображается.
	AIOn           bool    `json:"aiOn,omitempty"`         // включён ли ИИ-модуль онлайн
	AIAction       string  `json:"aiAction,omitempty"`     // BUY / SELL / HOLD
	AIConfidence   float64 `json:"aiConfidence,omitempty"` // уверенность модели в действии (0..1)
	AITrained      bool    `json:"aiTrained,omitempty"`    // модель уже обучена (или «сбор данных»)
	AIIssue        string  `json:"aiIssue,omitempty"`
	AIStorageError string  `json:"aiStorageError,omitempty"`
	AIPrice        float64 `json:"aiPrice,omitempty"` // цена последнего бара в оценке модуля

	// Стратегия «ИИ-прогноз» (13-я в наборе): точки входа/выхода по прогнозной кривой
	// остатка дня (aistrat.ForecastTradePlan). Заполняется в apiMarketHandler из d.ai.
	AIProgOn        bool    `json:"aiProgOn,omitempty"`        // есть прибыльный сетап на прогнозе
	AIProgAction    string  `json:"aiProgAction,omitempty"`    // BUY / SELL / HOLD
	AIProgReturnPct float64 `json:"aiProgReturnPct,omitempty"` // ожидаемая доходность сетапа, %
	AIProgReason    string  `json:"aiProgReason,omitempty"`    // человекочитаемое обоснование
	AIProgEntry     string  `json:"aiProgEntry,omitempty"`     // HH:MM точки входа
	AIProgExit      string  `json:"aiProgExit,omitempty"`      // HH:MM точки выхода

	// Прогнозы python-ансамбля ИИ2 (predictions.json, main_ai2.go): «ИИ2-модуль» —
	// направление мета-модели, «ИИ2-прогноз» — ожидаемая доходность за горизонт.
	// Заполняется в apiMarketHandler из d.ai2 — справочно, заявки не создаёт.
	AI2On                bool       `json:"ai2On"` // есть прогноз ИИ2 по тикеру
	AI2ExecutionEligible bool       `json:"ai2ExecutionEligible"`
	AI2CandidateEligible bool       `json:"ai2CandidateEligible"`
	AI2ReleaseID         string     `json:"ai2ReleaseID,omitempty"`
	AI2ReleaseReason     string     `json:"ai2ReleaseReason,omitempty"`
	AI2ExecutionIssue    string     `json:"ai2ExecutionIssue,omitempty"`
	AI2PublishedAt       *time.Time `json:"ai2PublishedAt,omitempty"`
	AI2ValidUntil        *time.Time `json:"ai2ValidUntil,omitempty"`
	AI2Action            string     `json:"ai2Action,omitempty"` // BUY / SELL / HOLD («ИИ2-модуль»)
	AI2Issue             string     `json:"ai2Issue,omitempty"`
	AI2ValidationStatus  string     `json:"ai2ValidationStatus,omitempty"`
	AI2NoBuy             bool       `json:"ai2NoBuy,omitempty"`
	AI2Confidence        float64    `json:"ai2Confidence,omitempty"`    // уверенность мета-модели (0..1)
	AI2MetaPass          bool       `json:"ai2MetaPass"`                // мета-модель пропустила сигнал
	AI2Risk              float64    `json:"ai2Risk,omitempty"`          // risk_score (0..1)
	AI2ProgAction        string     `json:"ai2ProgAction,omitempty"`    // BUY / SELL / HOLD («ИИ2-прогноз»)
	AI2ProgReturnPct     *float64   `json:"ai2ProgReturnPct,omitempty"` // изменение подтверждённой точки к закрытию M15, %
	AI2ProgHorizon       int        `json:"ai2ProgHorizon,omitempty"`   // горизонт прогноза, баров M15
	AI2ProgIssue         string     `json:"ai2ProgIssue,omitempty"`

	// Применилась бы стратегия на самом деле (создалась бы заявка): EnterOK=true, если
	// все гейты нового входа в decide()/Cycle пройдены; Gates — не пройденные проверки
	// (пусто при EnterOK), каждая с коротким именем и пояснением. Это и есть ответ на
	// «почему при рекомендации «покупать» заявка не создаётся».
	EnterOK bool       `json:"enterOk"`
	Gates   []prepGate `json:"gates,omitempty"`
}

// prepGate — одна не пройденная проверка нового входа (для таблицы в блоке
// «подготовка заявок»): Name — короткий заголовок строки, Detail — пояснение.
type prepGate struct {
	Name   string `json:"name"`
	Detail string `json:"detail"`
}

// marketResp — сводка рынка: настроение (бычий/медвежий), волатильность,
// режимы и подготовка заявок по всему списку.
type marketResp struct {
	Updated            time.Time      `json:"updated"`
	AccountAvailable   bool           `json:"accountAvailable"`
	AccountValidUntil  *time.Time     `json:"accountValidUntil,omitempty"`
	Mood               string         `json:"mood"`      // историческое поле API, метка среднего балла сигналов
	MoodScore          float64        `json:"moodScore"` // средний подписанный балл сигналов
	Breadth            marketBreadth  `json:"breadth"`
	CalculationBreadth *marketBreadth `json:"calculationBreadth,omitempty"`
	SignalSessionNote  string         `json:"signalSessionNote,omitempty"`
	TrendBreadth       trendBreadth   `json:"trendBreadth"`
	Vol                marketVol      `json:"vol"`
	Regimes            map[string]int `json:"regimes"` // тренд/боковик/волатильность
	TopBuy             string         `json:"topBuy,omitempty"`
	TopSell            string         `json:"topSell,omitempty"`
	Prep               []prepResp     `json:"prep"`
	// Observed — рекомендации «слоя наблюдения» (trade execution layer): движок ведёт их,
	// но заявки ещё НЕ созданы — ждут подтверждения (--exec-confirm циклов + --exec-hold).
	Observed []obsInfo `json:"observed,omitempty"`
	// AIProgBuffer — буферные заявки ИИ-прогноза (engine_aibuf.go): отложенные вход/выход
	// по времени прогноза, которые «висят» до наступления времени. Цена не показывается —
	// она не фиксируется, только время.
	AIProgBuffer []aiBufInfo `json:"aiProgBuffer,omitempty"`
	// AI2Enabled — включён ли python-ансамбль ИИ2 (predictions.json): UI показывает
	// блоки «ИИ2-модуль»/«ИИ2-прогноз» в столбцах ИИ только при включённом ансамбле.
	AI2Enabled bool               `json:"ai2Enabled,omitempty"`
	AIModel    *aistrat.ModelInfo `json:"aiModel,omitempty"`
}

func (d *dashboard) apiMarketHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	account, accountErr := d.portfolioResponseContext(r.Context(), dashboardAccountPoll(r))
	free := 0.0
	if accountErr == nil {
		free = account.FreeCapital
	}
	now := time.Now()
	quotes, calculations := d.marketQuoteSnapshot(now)
	resp := marketSummaryAt(quotes, free, d.eng, now)
	if len(calculations) > 0 {
		breadth := marketBreadth{}
		for i := range resp.Prep {
			p := &resp.Prep[i]
			if calc, ok := calculations[p.Ticker]; ok {
				p.LastCalculation = &calc
				breadth.Total++
				switch calc.Signal {
				case strategy.Buy:
					breadth.Buy++
				case strategy.Sell:
					breadth.Sell++
				case strategy.Hold:
					breadth.Hold++
				}
			} else {
				breadth.Unavailable++
			}
		}
		resp.CalculationBreadth = &breadth
	}
	resp.AccountAvailable = accountErr == nil
	if accountErr == nil {
		resp.AccountValidUntil = &account.ValidUntil
	} else {
		for i := range resp.Prep {
			p := &resp.Prep[i]
			p.Ready, p.EnterOK = false, false
			p.BuyBudget, p.ShortBudget = 0, 0
			if p.SignalIssue == "" {
				p.Stage = "счёт не подтверждён"
			}
			p.Gates = append(p.Gates, prepGate{Name: "account", Detail: "Нет актуального подтверждённого состояния счёта"})
		}
	}
	if d.ai2 != nil {
		d.addMarketAI2(&resp, quotes, resp.Updated)
	}
	// Справочная рекомендация ИИ-модуля в блоке «подготовка заявок»: модуль считает
	// сигнал независимым фоном, поэтому подмешиваем его в prep по тикеру после сводки.
	if d.ai != nil {
		info := d.ai.Info()
		cfg, at := d.ai.Config(), resp.Updated
		resp.AIModel = &info
		for i := range resp.Prep {
			p := &resp.Prep[i]
			p.AIOn, p.AITrained, p.AIStorageError = true, info.Trained && info.StorageError == "", info.StorageError
			if info.StorageError == "" {
				rec, issue := classifierDisplayAt(d.ai.RecommendationByTicker(p.Ticker), cfg, at)
				p.AIIssue = issue
				if rec != nil {
					p.AIAction, p.AIConfidence, p.AIPrice = rec.Action, rec.Confidence, rec.Price
				}
			}
			if d.aiChartResearch != nil {
				p.AIProgAction = "HOLD"
				p.AIProgReason = "График показывает исследовательский диапазон цены и статус расчёта. Этот прогноз не формирует заявку."
			} else {
				p.setForecastPlan(d.ai.ForecastChartAt(at, p.Ticker, at), at)
			}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

func (p *prepResp) setForecastPlan(view aistrat.ForecastView, at time.Time) {
	p.AIProgAction = "HOLD"
	if view.Source.Issue != "" {
		p.AIProgReason = view.Source.Detail
		return
	}
	plan := view.Plan
	if plan == nil {
		p.AIProgReason = "На прогнозной кривой нет подходящей пары входа и выхода."
		return
	}
	p.AIProgReason = plan.Reason
	if plan.Issue != "" || (plan.Signal != "BUY" && plan.Signal != "SELL") {
		return
	}
	entry, entryErr := time.Parse(time.RFC3339Nano, plan.Entry.Time)
	exit, exitErr := time.Parse(time.RFC3339Nano, plan.Exit.Time)
	if entryErr != nil || exitErr != nil || !exit.After(entry) || !fillNumber(plan.ReturnPct) {
		p.AIProgReason = "Модель вернула несогласованные точки входа и выхода."
		return
	}
	// Immediate reversal plans may encode the current time to whole seconds.
	if entry.Before(at.Truncate(time.Second)) {
		p.AIProgReason = "Время входа по этому сценарию уже прошло."
		return
	}
	p.AIProgOn, p.AIProgAction, p.AIProgReturnPct = true, plan.Signal, plan.ReturnPct
	p.AIProgEntry, p.AIProgExit = entry.In(risk.MSK).Format("15:04"), exit.In(risk.MSK).Format("15:04")
}

func (d *dashboard) addMarketAI2(resp *marketResp, quotes []Quote, at time.Time) {
	resp.AI2Enabled = true
	profile := sync.OnceValues(func() (*executionprofile.Definition, error) {
		return d.eng.verifiedPortfolioDefinition(at)
	})
	for i := range resp.Prep {
		p := &resp.Prep[i]
		rec, issue := d.ai2.chartRecommendation(p.Ticker, at)
		p.AI2Issue = issue
		if rec == nil {
			continue
		}
		p.AI2On, p.AI2Action = true, "HOLD"
		p.AI2PublishedAt, p.AI2ValidUntil = &rec.publishedAt, &rec.ValidUntil
		p.AI2CandidateEligible = rec.entryEligible(at)
		p.AI2ValidationStatus = rec.ValidationStatus
		p.AI2NoBuy = rec.NoBuy
		p.AI2ReleaseID, p.AI2ReleaseReason = rec.ExecutionReleaseID, rec.ExecutionReleaseReason
		if rec.sandboxResearch() {
			p.AI2ExecutionIssue = "sandbox_independent_review_required"
		}
		if p.AI2CandidateEligible {
			if d.ai2.uncertain(rec) {
				p.AI2ExecutionIssue = "forecast_uncertainty"
			} else {
				p.AI2ExecutionIssue = marketAI2EntryIssue(d.eng, quotes[i], rec.ExecutionReleaseID, at, profile)
			}
			p.AI2ExecutionEligible = p.AI2ExecutionIssue == ""
		}
		if rec.ValidationStatus != "complete" || !rec.MetaPass {
			continue
		}
		p.AI2MetaPass, p.AI2Confidence, p.AI2Risk = true, rec.Confidence, rec.RiskScore
		switch {
		case rec.Direction > 0 && !rec.NoBuy:
			p.AI2Action = "BUY"
		case rec.Direction < 0:
			p.AI2Action = "SELL"
		}
		forecastRecord := ai2RuntimeRecord(rec)
		estimate, issue := forecastRecord.ForecastEstimateAt(at)
		if issue != "" {
			p.AI2ProgIssue = issue
			continue
		}
		phase := d.forecastPhase(p.Ticker, at)
		if phase.issue != "" || !phase.from.IsZero() && rec.SourceBar.Before(phase.from) ||
			!phase.until.IsZero() && estimate.Point.Time.After(phase.until) {
			p.AI2ProgIssue = "цель вне подтверждённой торговой фазы"
			continue
		}
		change := estimate.Return * 100
		p.AI2ProgReturnPct = &change
		p.AI2ProgHorizon = estimate.Minutes / 15
		_, forecast := ai2runtime.BuiltinPolicy(d.ai2.maxUnc).Signals(forecastRecord, rec.hasExecutionRelease(at), at)
		switch forecast.Signal {
		case strategy.Buy:
			p.AI2ProgAction = "BUY"
		case strategy.Sell:
			p.AI2ProgAction = "SELL"
		default:
			p.AI2ProgAction = "HOLD"
		}
	}
}

// Verify the AI2 source of the current proposed entry using the same evidence as submission.
func marketAI2EntryIssue(eng *Engine, q Quote, releaseID string, at time.Time, profile func() (*executionprofile.Definition, error)) string {
	if eng == nil {
		return "portfolio_profile_required"
	}
	definition, err := profile()
	if err != nil {
		return "portfolio_profile_unverified"
	}
	if definition == nil {
		return "portfolio_profile_required"
	}
	buy := q.Signal == strategy.Buy
	if !(buy && q.Held >= 0 || q.Signal == strategy.Sell && q.Held <= 0) {
		return "ai2_entry_missing"
	}
	a := Action{Ticker: q.Ticker, IsBuy: buy, Strategy: q.Strategy, Strats: q.Strats,
		AIDriven: q.AIDriven, AITarget: q.AITarget, EntryDecision: eng.entryAIForQuote(q, buy)}
	if a.EntryDecision == nil || entryActionAISources(a)&(entryAI2Module|entryAI2Forecast) == 0 {
		return "ai2_entry_missing"
	}
	if eng.checkEntryAI(at, a, definition) != nil ||
		definition.CheckCurrentAI2Release(q.Ticker, at, releaseID, "") != nil {
		return "ai2_entry_unverified"
	}
	return ""
}

func (d *dashboard) marketQuoteSnapshot(now time.Time) ([]Quote, map[string]marketCalculation) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	quotes := publishedQuotes(d.quotes, now)
	calculations := marketCalculationsAt(d.quotes, now)
	for ticker, calc := range d.lastMarketCalculations {
		if !calc.ObservedAt.After(now) {
			calculations[ticker] = newerMarketCalculation(calc, calculations[ticker])
		}
	}
	day := behaviorMidnight(now)
	for ticker, calc := range calculations {
		sourceAt := calc.ObservedAt
		if calc.BarClosedAt != nil {
			sourceAt = *calc.BarClosedAt
			closed := *calc.BarClosedAt
			calc.BarClosedAt = &closed
		}
		calc.PreviousDay = sourceAt.Before(day)
		calc.AwaitingBar = !calc.PreviousDay && calc.BarClosedAt != nil &&
			!now.Before(calc.BarClosedAt.Add(time.Duration(calc.Interval)*time.Minute))
		calc.StratsMap = maps.Clone(calc.StratsMap)
		calculations[ticker] = calc
	}
	return quotes, calculations
}

// Capture completed strategy results before publication applies the order expiry.
func marketCalculationsAt(quotes []Quote, now time.Time) map[string]marketCalculation {
	calculations := make(map[string]marketCalculation, len(quotes))
	counts := make(map[string]int, len(quotes))
	for _, q := range quotes {
		counts[q.Ticker]++
	}
	for _, q := range quotes {
		data := q.EntryMarket
		if counts[q.Ticker] != 1 || data == nil || q.SanityBad || signalCalculationIssue(q) != "" {
			continue
		}
		observed := data.ObservedAt
		for _, dependency := range data.Dependencies {
			if dependency.ObservedAt.After(observed) {
				observed = dependency.ObservedAt
			}
		}
		if data.ValidateFreshness(observed) != nil {
			continue
		}
		calc := marketCalculation{ObservedAt: observed, BarBegin: data.BarBegin, Interval: data.IntervalMinutes,
			Signal: q.Signal, Score: q.Score, Strategy: q.Strategy, StratsMap: q.StratsMap}
		closed := data.BarBegin.Add(time.Duration(data.IntervalMinutes) * time.Minute)
		if !closed.After(data.ObservedAt) {
			calc.BarClosedAt = &closed
		}
		if calc.validAt(now) {
			calc.StratsMap = maps.Clone(q.StratsMap)
			calculations[q.Ticker] = calc
		}
	}
	return calculations
}

func (c marketCalculation) validAt(now time.Time) bool {
	data := trades.EntryMarketData{BarBegin: c.BarBegin, ObservedAt: c.ObservedAt, IntervalMinutes: c.Interval}
	if data.ValidateFreshness(c.ObservedAt) != nil || c.ObservedAt.After(now) || !fillNumber(c.Score) ||
		(c.Signal != strategy.Buy && c.Signal != strategy.Sell && c.Signal != strategy.Hold) {
		return false
	}
	if c.BarClosedAt != nil && (c.BarClosedAt.After(c.ObservedAt) ||
		!c.BarClosedAt.Equal(c.BarBegin.Add(time.Duration(c.Interval)*time.Minute))) {
		return false
	}
	for _, value := range c.StratsMap {
		if !fillNumber(value) {
			return false
		}
	}
	return true
}

func mergeMarketCalculations(dst, src map[string]marketCalculation) {
	for ticker, next := range src {
		dst[ticker] = newerMarketCalculation(dst[ticker], next)
	}
}

func newerMarketCalculation(last, next marketCalculation) marketCalculation {
	if next.BarBegin.After(last.BarBegin) || next.BarBegin.Equal(last.BarBegin) && !next.ObservedAt.Before(last.ObservedAt) {
		return next
	}
	return last
}

func marketSummary(quotes []Quote, free float64, eng *Engine) marketResp {
	return marketSummaryAt(quotes, free, eng, time.Now())
}

func marketSummaryAt(quotes []Quote, free float64, eng *Engine, now time.Time) marketResp {
	resp := marketResp{Updated: now, Regimes: map[string]int{}}
	evaluated := make([]Quote, 0, len(quotes))
	var volN int
	var moodSum, volSum, volMax, topBuyScore, topSellScore float64
	topBuyScore, topSellScore = -2, 2
	for i := range quotes {
		q := &quotes[i]
		if signalCalculationIssue(*q) != "" {
			resp.Breadth.Unavailable++
			continue
		}
		evaluated = append(evaluated, *q)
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
	resp.TrendBreadth = measureTrendBreadth(evaluated)
	if resp.Breadth.Total > 0 {
		resp.MoodScore = moodSum / float64(resp.Breadth.Total)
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
	} else if eng != nil {
		venue := eng.sessionDecision("", now)
		if err := venue.entryError(); err != nil && !venue.marketOpen(now) {
			resp.SignalSessionNote = err.Error()
		}
	}
	resp.Prep = prepList(quotes, free, eng, now)
	// Рекомендации «слоя наблюдения»: заявки по ним ещё не созданы — движок ведёт их
	// и исполнит после подтверждения. Показываем, чтобы было видно, что «в работе».
	if eng != nil {
		resp.Observed = eng.observedSnapshot(now)
		// Буферные заявки ИИ-прогноза: отложенные вход/выход по времени прогноза, которые
		// «висят» до наступления времени. Показываем, чтобы было видно запланированное.
		if eng.forecastBuf != nil {
			resp.AIProgBuffer = eng.forecastBuf.snapshot(now)
		}
	}
	return resp
}

// prepList строит «подготовку заявок» по каждой бумаге: действие, текущую стадию
// (готова к исполнению либо причина ожидания/пропуска) и — главное — прошла бы заявка
// через ВСЕ гейты нового входа (см. prepEntryReason) или какая проверка её бы заблокировала.
// now — текущий момент (передаётся явно, чтобы тесты были детерминированы, а не зависели
// от времени суток).
func prepList(quotes []Quote, free float64, eng *Engine, now time.Time) []prepResp {
	// Считаем контекст рынка один раз для всех строк подготовки.
	allowEntries := true
	breadth := measureTrendBreadth(quotes)
	var policy tune.ParamProvider
	if eng != nil {
		eng.mu.Lock()
		cfg, provider := eng.cfg, eng.tuneP
		eng.mu.Unlock()
		if cfg.LastEntryMinute > 0 {
			msk := now.In(risk.MSK)
			if msk.Hour()*60+msk.Minute() >= cfg.LastEntryMinute {
				allowEntries = false
			}
		}
		if cfg.BreadthMin > 0 {
			_, policy, _, _ = prepareDecisionProfile(cfg, provider)
		}
	}

	// Копия времени последних сделок — для торгового cooldown (--cooldown). Копируем одну
	// карту на весь цикл, а не на каждую бумагу.
	lastTrade := map[string]time.Time{}
	if eng != nil {
		eng.mu.Lock()
		for k, v := range eng.lastTrade {
			lastTrade[k] = v
		}
		eng.mu.Unlock()
	}

	budgetHold := currentProactiveBudgetReason(eng, now)
	releaseDefinition := sync.OnceValues(func() (*executionprofile.Definition, error) {
		return eng.verifiedPortfolioDefinition(now)
	})
	modelID := ""
	if eng != nil {
		modelID = eng.inferenceModelAt(now).Info().ID
	}
	out := make([]prepResp, 0, len(quotes))
	for i := range quotes {
		q := &quotes[i]
		p := prepResp{Ticker: q.Ticker, Name: q.Name, Score: q.Score, Signal: string(q.Signal),
			Regime: q.Regime, Vol: q.Volatility, BuyLimit: q.BuyLimit, SellLimit: q.SellLimit,
			StopLoss: q.StopLoss, TakeProfit: q.TakeProfit,
			BuyBudget: q.BuyBudget, ShortBudget: q.ShortBudget, Reason: q.Reason,
			StratsMap: q.StratsMap, Strategy: q.Strategy}
		p.ProviderIssues = append([]strategy.ProviderIssue(nil), q.ProviderIssues...)
		// Рекомендация нейросети сделок по текущему сетапу (заполнены в Cycle перед
		// решительным вызовом decide), с флагом «включен ли блок».
		if modelID != "" && q.ExperienceModelID == modelID {
			p.ModelOn, p.ModelBias, p.ModelEdge = true, q.traceModel, q.traceEdge
		}
		if issue := signalCalculationIssue(*q); issue != "" {
			p.Action, p.Stage, p.Signal = "—", "Ожидает данных", ""
			p.SignalIssue, p.Reason = issue, ""
			if data := q.EntryMarket; data != nil && data.Validate() == nil {
				var expiry time.Time
				switch issue {
				case "entry_data_observation_expired":
					expiry = data.ObservedAt.Add(trades.EntrySignalTTL)
				case "entry_source_bar_expired":
					expiry = data.BarValidUntil()
				}
				if !expiry.IsZero() {
					p.QuoteObservedAt, p.QuoteValidUntil = &data.ObservedAt, &expiry
				}
			}
			p.Score, p.BuyBudget, p.ShortBudget, p.BuyLimit, p.SellLimit = 0, 0, 0, 0, 0
			p.Strategy, p.StratsMap, p.ModelOn = "", nil, false
			out = append(out, p)
			continue
		}
		increasing := (q.Signal == strategy.Buy && q.Held >= 0) || (q.Signal == strategy.Sell && q.Held <= 0)
		if eng != nil && increasing {
			if budgetHold != "" {
				p.Action, p.Stage = "—", "Проактивный бюджет закрыл вход"
				p.BuyBudget, p.ShortBudget = 0, 0
				p.Gates = []prepGate{{Name: "proactive_budget", Detail: budgetHold}}
				out = append(out, p)
				continue
			}
			if q.Signal == strategy.Buy {
				if err := eng.historicalLongEntryIssue(q.Ticker, now); err != nil {
					p.Action, p.Stage = "—", "NO_TRADE: исторический запрет покупки"
					p.Ready, p.EnterOK, p.BuyBudget, p.ShortBudget = false, false, 0, 0
					p.Gates = []prepGate{{Name: "historical_regime", Detail: err.Error()}}
					out = append(out, p)
					continue
				}
			}
			eng.mu.Lock()
			b, bErr := eng.behaviorQuoteEvidenceLocked(q.Ticker, q.BehaviorStateID, now)
			eng.mu.Unlock()
			if bErr != nil {
				p.Action, p.Stage = "—", "контекст поведения не подтверждён"
				p.Ready, p.EnterOK, p.BuyBudget, p.ShortBudget = false, false, 0, 0
				p.Gates = []prepGate{{Name: "behavior_context", Detail: bErr.Error()}}
				out = append(out, p)
				continue
			}
			a := Action{Ticker: q.Ticker, IsBuy: q.Signal == strategy.Buy, Strategy: q.Strategy, Strats: q.Strats, AIDriven: q.AIDriven, AITarget: q.AITarget}
			if b != nil {
				a.EntryDecision = &trades.EntryDecision{Behavior: b}
				if err := eng.checkBehaviorEntry(a, now); err != nil {
					p.Action, p.Stage = "—", "ограничение поведения"
					p.Ready, p.EnterOK, p.BuyBudget, p.ShortBudget = false, false, 0, 0
					p.Gates = []prepGate{{Name: "behavior_context", Detail: err.Error()}}
					out = append(out, p)
					continue
				}
			}
			if q.ExperienceModelID != "" {
				// Attribution only, for the common research hold. This is not a
				// sealed decision and is never submitted as an order.
				if a.EntryDecision == nil {
					a.EntryDecision = &trades.EntryDecision{}
				}
				a.EntryDecision.ExperienceModelID = q.ExperienceModelID
			}
			definition, err := releaseDefinition()
			if err != nil {
				p.Action, p.Stage = "—", "торговый профиль не подтверждён"
				p.Ready, p.EnterOK, p.BuyBudget, p.ShortBudget = false, false, 0, 0
				p.Gates = []prepGate{{Name: "portfolio_profile", Detail: "Выбранный торговый профиль не прошёл проверку"}}
				out = append(out, p)
				continue
			}
			if definition != nil && entryActionAISources(a) != 0 {
				if decision := eng.entryAIForQuote(*q, a.IsBuy); decision != nil {
					a.EntryDecision = decision
				}
			}
			if err := eng.checkResearchRelease(now, a, definition); err != nil {
				p.Action, p.Stage = "—", "контекст поведения не подтверждён"
				p.Ready, p.EnterOK, p.BuyBudget, p.ShortBudget = false, false, 0, 0
				p.Gates = []prepGate{{Name: "behavior_context", Detail: err.Error()}}
				if researchEntryReleaseDenied(err) {
					p.Stage = "только исследование"
					p.Gates = []prepGate{{Name: "independent_release", Detail: "Исследовательская модель не прошла независимый допуск полного торгового профиля"}}
					if definition != nil && errors.Is(err, errResearchForecastRelease) {
						p.Stage = "расчёт ИИ не подтверждён"
						p.Gates = []prepGate{{Name: "independent_release", Detail: strings.TrimPrefix(err.Error(), errResearchForecastRelease.Error()+": ")}}
					}
				}
				out = append(out, p)
				continue
			}
		}
		switch q.Signal {
		case strategy.Buy:
			p.Action = "купить"
			if q.Held > 0 {
				// Позиция по тикеру уже открыта — сигнал «купить» означает ДОКУПКУ
				// (наращивание) в рамках лимита капитала на бумагу, а не игнор. Показываем
				// те же гейты входа, что и для нового лонга, чтобы было видно, пройдёт ли
				// докупка. Выход по уже открытой позиции обрабатывается отдельно.
				ok, gates := prepEntryReason(q, free, eng, now, breadth, policy, allowEntries, lastTrade)
				p.EnterOK, p.Gates = ok, gates
				switch {
				case ok:
					p.Stage, p.Ready = "докупка готова", true
				case len(gates) > 0:
					p.Stage = "докупка: " + firstGate(gates)
				default:
					p.Stage = "докупка (позиция уже открыта)"
				}
			} else {
				// Новый длинный вход: показываем, какие гейты его пропускают или блокируют.
				ok, gates := prepEntryReason(q, free, eng, now, breadth, policy, allowEntries, lastTrade)
				p.EnterOK, p.Gates = ok, gates
				if ok {
					p.Stage, p.Ready = "готова", true
				} else {
					p.Stage = firstGate(gates)
				}
			}
		case strategy.Sell:
			p.Action = "продать"
			if q.Held == 0 {
				// Сигнал Sell без позиции — это шорт-кандидат: шорт-гейты движка решают,
				// открылась бы короткая позиция.
				ok, gates := prepEntryReason(q, free, eng, now, breadth, policy, allowEntries, lastTrade)
				p.EnterOK, p.Gates = ok, gates
				if ok {
					p.Stage, p.Ready = "готова", true
				} else {
					p.Stage = firstGate(gates)
				}
			} else {
				p.Stage, p.Ready = "готова", true // выход по позиции — входа не гейтит
			}
		default:
			p.Action, p.Stage = "держать", "наблюдение"
			if len(p.ProviderIssues) > 0 {
				p.Stage = "источник сигнала недоступен"
				for _, issue := range p.ProviderIssues {
					p.Gates = append(p.Gates, prepGate{Name: "signal_provider", Detail: issue.Source + ": " + issue.Detail})
				}
			}
		}
		out = append(out, p)
	}
	return out
}

// firstGate возвращает пояснение первой блокирующей проверки (или «—», если причин нет) —
// для ячейки «Стадия» в основной строке таблицы.
func firstGate(gates []prepGate) string {
	if len(gates) == 0 {
		return "—"
	}
	return gates[0].Detail
}

// prepEntryReason — «пройдёт ли эта бумага МИМО ЗАЯВКИ»: зеркало гейтов НОВОГО входа из
// decide() (engine_decide.go, buy/short-ветки) + ключевые гейты Cycle (engine_cycle.go). Это
// НЕ дублирует торговую логику как исполнитель — только показывает в web-блоке, применилась
// бы стратегия или какая проверка/ограничение её бы остановило. Возвращает ok = заявка
// создалась бы, и список не пройденных проверок (пуст при ok). каждая проверка — {Name, Detail}.
func prepEntryReason(q *Quote, free float64, eng *Engine, now time.Time, breadth trendBreadth, policy tune.ParamProvider, allowEntries bool, lastTrade map[string]time.Time) (ok bool, gates []prepGate) {
	if eng == nil {
		// Движок автоторговли не создан (нет --trade): рекомендации считаются, а заявки
		// не выставляются в принципе — это первая и частая причина «рекомендация есть, ордеров
		// нет». Отмечаем её явно, а не показываем обманчивую «готова».
		return false, []prepGate{{Name: "движок", Detail: "движок автоторговли не запущен (нет --trade) — заявки не создаются"}}
	}
	eng.mu.Lock()
	cfg, session, schedule := eng.cfg, eng.iday, eng.sessionSchedule
	eng.mu.Unlock()
	if q.Error != "" || q.Price <= 0 {
		return false, []prepGate{{Name: "данные", Detail: "нет данных по бумаге"}}
	}
	// Каждая не пройденная проверка — строка таблицы {Имя, Пояснение}.
	block := func(name, detail string) { gates = append(gates, prepGate{Name: name, Detail: detail}) }

	// Гейты Cycle, общие для любых новых входов.
	venue := schedule.decision(session, q.Ticker, now)
	if code, reason, _ := eng.entryRiskForDisplay(now, venue); code != "" {
		block("риск-стоп", "пауза по риску: "+reason)
	}
	if h, why := eng.ErrHalted(q.Ticker); h {
		block("ошибки заявок", "пауза входов по бумаге: "+why)
	}
	if !venue.EntryAllowed {
		block("внутридневной режим", venue.entryError().Error())
	}
	if reason := restingLimitReason(schedule, session, now); reason != "" {
		block("лимитный вход", reason)
	}
	if !allowEntries {
		block("дедлайн", fmt.Sprintf("входы закрыты после %.2d:%.2d МСК (--last-entry)", cfg.LastEntryMinute/60, cfg.LastEntryMinute%60))
	} else if reason := venue.configuredWindowReason(cfg, now); reason != "" {
		block("время входа", reason)
	}
	if lost, ago := eng.lostRecently(q.Ticker, now); lost {
		block("пауза после убытка", fmt.Sprintf("недавний стоп-лосс (%v назад) — повторный вход запрещён на %v", ago.Round(time.Second), cfg.AfterLossCooldown))
	}
	if lt, ok := lastTrade[q.Ticker]; ok && cfg.Cooldown > 0 && now.Sub(lt) < cfg.Cooldown {
		block("cooldown", fmt.Sprintf("с прошлой сделки прошло %v < %v (--cooldown)", now.Sub(lt).Round(time.Second), cfg.Cooldown))
	}

	// Дальше — только для кандидатов (нового) входа или ДОКУПКИ: покупка при нулевой
	// позиции ИЛИ при уже открытом лонге (наращивание), шорт при сигнале продажи без
	// позиции. Шорт через открытый лонг и прочие не-входы здесь не проходят — их входа
	// нет, возвращаем только общие гейты.
	isBuy := q.Signal == strategy.Buy && q.Held >= 0
	isShort := q.Signal == strategy.Sell && q.Held == 0
	if !isBuy && !isShort {
		return len(gates) == 0, gates
	}

	if isBuy {
		// Зеркало «раннего входа по ИИ» (decide, AIEarlyEntry): какие гейты снимаются
		// сильным BUY ИИ-модуля (уверенность ≥0.9), чтобы таблица не обещала блокировку,
		// которую движок на самом деле пропустит.
		aiEarly := cfg.AIEarlyEntry > 0 && q.Strategy == strategy.AIStrategyName && q.AIStrongBuy
		// Зеркало гейта пер-тикерной точности ИИ ([T320] пункт 5): таблица гейтов
		// не должна обещать ai-early проход, который движок отсечёт по истории.
		if cfg.AIEarlyMinAcc > 0 && aiEarly {
			minN := cfg.AIAccMinSamples
			if minN <= 0 {
				minN = 10
			}
			if q.AIAccN >= minN && q.AIAcc < cfg.AIEarlyMinAcc {
				block("ai-точность", fmt.Sprintf("историческая точность ИИ по тикеру %.0f%% (%d прогнозов) < порога %.0f%% — байпас запрещён", q.AIAcc*100, q.AIAccN, cfg.AIEarlyMinAcc*100))
			}
		}
		if q.Score <= 0 {
			block("сила сигнала", fmt.Sprintf("балл композита %.2f ≤ 0 — рекомендация без силы входа", q.Score))
		}
		if cfg.AvoidSideways && q.Regime == "боковик" && !aiEarly {
			block("боковик", "Движок определил боковик по этой бумаге")
		}
		if cfg.RangeGuard && q.Regime == "боковик" && cfg.RangeMinScore > 0 && q.Score < cfg.RangeMinScore && !aiEarly {
			block("боковик", fmt.Sprintf("балл %.2f ниже повышенного порога %.2f (--range-min-score)", q.Score, cfg.RangeMinScore))
		}
		if cfg.SidewaysTrendVeto && q.Regime == "боковик" && trendingStrategies[q.Strategy] {
			block("боковик-тренд", fmt.Sprintf("трендовая стратегия «%s» во флэте", q.Strategy))
		}
		if cfg.MinEntryScore > 0 && q.Score < cfg.MinEntryScore {
			block("min-score", fmt.Sprintf("балл %.2f < порога входа %.2f (--min-score)", q.Score, cfg.MinEntryScore))
		}
		if cfg.ContradictThr > 0 && !aiEarly {
			if opp := strongestOpposite(q, true); opp >= cfg.ContradictThr {
				block("конфликт", fmt.Sprintf("стратегии набора дают противоположный сигнал |балл| %.2f ≥ %.2f (--conflict-thr)", opp, cfg.ContradictThr))
			}
		}
		if cfg.BlockedTickers[q.Ticker] || (eng.adaptiveSource() != nil && eng.adaptiveSource().blocked(q.Ticker)) {
			block("блокировка тикера", "тикер заблокирован как устойчиво убыточный")
		}
		if cfg.TrendBars > 0 && !q.TrendOK && !aiEarly {
			block("тренд-фильтр", fmt.Sprintf("цена ниже SMA(%d) — «падающий нож» (--trend-filter)", cfg.TrendBars))
		}
		if cfg.HTFBars > 0 && !q.HTFOK && !aiEarly {
			block("HTF", "старший таймфрейм не восходящий (--htf-filter)")
		}
		if cfg.MomentumGate && !q.MomUp && q.Strategy != "моментум" && !aiEarly {
			block("моментум-гейт", "бычья структура не подтверждена")
		}
		var breadthAdd float64
		if policy != nil {
			th := policy.Active(decisionTuneContext(q, now))
			if th.Forbidden || tune.ValidateThresholds(th) != nil {
				block("автонастройка", "Торговый профиль закрыл вход для текущих условий")
			} else {
				breadthAdd = th.BreadthAdd
			}
		}
		if reason := breadth.longRefusal(cfg.BreadthMin, breadthAdd); reason != "" {
			block("широта", reason)
		}
		if cfg.RVOLMin > 0 && q.RVOL < cfg.RVOLMin && !aiEarly {
			block("RVOL", relativeVolumeRefusal(q, cfg.RVOLMin))
		}
		if impulseGuardBlocks(-q.DropPct, cfg.KnifePct, 0) {
			block("падающий нож", fmt.Sprintf("Падение %.2f%% за 10 свечей при пороге %.2f%%", -q.DropPct, cfg.KnifePct*100))
		}
		if impulseGuardBlocks(q.DropPct, cfg.PeakPct, 0) {
			block("пик", fmt.Sprintf("Рост %.2f%% за 10 свечей при пороге %.2f%%", q.DropPct, cfg.PeakPct*100))
		}
		if cfg.MaxVol > 0 && q.Volatility > cfg.MaxVol*100 {
			block("кап-vol", fmt.Sprintf("волатильность %.1f%% выше порога %.0f%% (--max-vol)", q.Volatility, cfg.MaxVol*100))
		}
	} else {
		// Шорт: продажа без позиции при включённой марже.
		if !cfg.Short {
			block("маржа", "шорты выключены (нужен --short)")
		}
		if q.Score >= 0 {
			block("сила сигнала", fmt.Sprintf("балл %.2f ≥ 0 — нет довода для шорта (нужен отрицательный)", q.Score))
		}
		if q.ShortBudget <= 0 {
			block("маржа", "шорт недоступен — нет свободной маржи")
		}
		if cfg.AvoidSideways && q.Regime == "боковик" {
			block("боковик", "Движок определил боковик по этой бумаге")
		}
		if cfg.RangeGuard && q.Regime == "боковик" && cfg.RangeMinScore > 0 && -q.Score < cfg.RangeMinScore {
			block("боковик", fmt.Sprintf("|балл| %.2f ниже повышенного порога %.2f (-range-min-score)", -q.Score, cfg.RangeMinScore))
		}
		if cfg.SidewaysTrendVeto && q.Regime == "боковик" && trendingStrategies[q.Strategy] {
			block("боковик-тренд", fmt.Sprintf("трендовая стратегия «%s» во флэте", q.Strategy))
		}
		if cfg.MinEntryScore > 0 && -q.Score < cfg.MinEntryScore {
			block("min-score", fmt.Sprintf("|балл| %.2f < порога входа %.2f (--min-score)", -q.Score, cfg.MinEntryScore))
		}
		if cfg.ContradictThr > 0 {
			if opp := strongestOpposite(q, false); opp >= cfg.ContradictThr {
				block("конфликт", fmt.Sprintf("стратегии набора дают противоположный сигнал |балл| %.2f ≥ %.2f (--conflict-thr)", opp, cfg.ContradictThr))
			}
		}
		if cfg.BlockedTickers[q.Ticker] || (eng.adaptiveSource() != nil && eng.adaptiveSource().blocked(q.Ticker)) {
			block("блокировка тикера", "тикер заблокирован как устойчиво убыточный")
		}
		if cfg.TrendBars > 0 && !q.TrendDown {
			block("тренд-фильтр", fmt.Sprintf("тренд не нисходящий (цена выше SMA(%d)) — (--trend-filter)", cfg.TrendBars))
		}
		if cfg.HTFBars > 0 && !q.HTFDown {
			block("HTF", "старший таймфрейм не нисходящий (--htf-filter)")
		}
		if cfg.RVOLMin > 0 && q.RVOL < cfg.RVOLMin {
			block("RVOL", relativeVolumeRefusal(q, cfg.RVOLMin))
		}
		if impulseGuardBlocks(q.DropPct, cfg.KnifePct, 0) {
			block("восходящий нож", fmt.Sprintf("Рост %.2f%% за 10 свечей при пороге %.2f%%", q.DropPct, cfg.KnifePct*100))
		}
		if cfg.MaxVol > 0 && q.Volatility > cfg.MaxVol*100 {
			block("кап-vol", fmt.Sprintf("волатильность %.1f%% выше порога %.0f%% (--max-vol)", q.Volatility, cfg.MaxVol*100))
		}
	}

	// Капитал/размер: бюджета и кратности лоту должно хватить на хоть один лот.
	lot := 0
	if eng.br != nil {
		lot = eng.br.Lot(q.Ticker)
	}
	if lot <= 0 {
		block("лот", "размер лота неизвестен — подготовка нового входа запрещена")
	}
	budget := free
	if isBuy && q.BuyBudget > 0 && q.BuyBudget < budget {
		budget = q.BuyBudget
	} else if isShort && q.ShortBudget > 0 && q.ShortBudget < budget {
		budget = q.ShortBudget
	}
	if budget <= 0 {
		block("капитал", "нет свободного капитала")
	} else if lot > 0 && roundToLot(lot, int(budget/q.Price)) <= 0 {
		block("капитал", fmt.Sprintf("бюджета %.0f ₽ меньше лота при цене %.2f — заявка не влезает", budget, q.Price))
	}

	return len(gates) == 0, gates
}
