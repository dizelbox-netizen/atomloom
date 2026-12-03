package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// aiProgSignal возвращает провайдера 13-й стратегии «ИИ-прогноз» для набора движка: по
// тикеру отдаёт Result из aistrat.ForecastTradePlan (BUY/SELL по прибыльной кругосветке
// на прогнозной кривой остатка дня), чтобы сигнал влиял на композитный балл и набор.
// Без прибыльного сетапа на прогнозе — Hold без сигнала.
//
// Если подключён буфер заявок ИИ-прогноза (forecastBuffer, автоторговля): сначала
// спрашиваем его — когда «время входа по прогнозу» наступило, предлагаем отложенную
// заявку как 13-ю стратегию (дальше движок гонит её через ВСЕ обычные гейты входа).
// Иначе берём обычный живой прогноз.
func aiProgSignal(ai *aistrat.AIStrategy, buf *forecastBuffer, capture ...bool) func(string) strategy.Result {
	return func(ticker string) strategy.Result {
		if len(capture) == 1 && capture[0] {
			return aiObservedForecast(ai, buf, ticker, time.Now())
		}
		return aiProgResultAt(ai, buf, ticker, time.Now())
	}
}

func aiProgResultAt(ai *aistrat.AIStrategy, buf *forecastBuffer, ticker string, now time.Time) strategy.Result {
	return aiProgResultTraceAt(ai, buf, ticker, now, nil)
}
func aiProgResultTraceAt(ai *aistrat.AIStrategy, buf *forecastBuffer, ticker string, now time.Time, trace *bufferProviderTrace) strategy.Result {
	if trace != nil {
		return aiProgObservedResultAt(ai, buf, ticker, now, trace)
	}
	if ai == nil {
		return strategy.UnavailableProviderResult(strategy.AIProgName, "provider_source_unavailable")
	}
	p, err := ai.TradingParametersForTickerAt(ticker, now)
	if err != nil {
		return strategy.UnavailableProviderResult(strategy.AIProgName, "provider_source_unavailable")
	}
	source, err := p.ForecastSourceAt(now, ticker, now)
	if err != nil {
		return strategy.UnavailableProviderResult(strategy.AIProgName, "provider_source_unavailable")
	}
	if source.Issue != "" {
		code := "provider_source_unavailable"
		if source.Issue == "forecast_inputs_after_request" {
			code = "provider_inputs_after_request"
		}
		return strategy.UnavailableProviderResult(strategy.AIProgName, code)
	}
	if buf != nil {
		entry, _, err := checkedSandboxBufferOffer(ai, p, buf, ticker, now)
		if err != nil {
			return strategy.UnavailableProviderResult(strategy.AIProgName, "provider_source_unavailable")
		}
		if entry.Offered {
			return forecastEntryResult(entry)
		}
	}
	_, input, err := ai.SandboxForecastInputAt(now, ticker, now)
	if err != nil {
		return strategy.UnavailableProviderResult(strategy.AIProgName, "provider_source_unavailable")
	}
	view, err := p.ReplayForecast(input)
	if err != nil {
		return strategy.UnavailableProviderResult(strategy.AIProgName, "provider_source_unavailable")
	}
	return forecastPlanResult(view.DecisionPlan())
}

// aiStrategySignal возвращает провайдера 12-й стратегии «ИИ-модуль» для набора движка:
// по тикеру отдаёт Result рекомендации обученной ИИ-модели (BUY → +уверенность,
// SELL → −уверенность), чтобы её сигнал влиял на композитный балл и строку [стратегии].
// Пока модель не обучена (нет сделок/данных) — результат Hold без сигнала (не мешает).
func aiStrategySignal(ai *aistrat.AIStrategy, capture ...bool) func(string) strategy.Result {
	return func(ticker string) strategy.Result {
		if len(capture) == 1 && capture[0] {
			return aiObservedRecommendation(ai, ticker, time.Now())
		}
		if ai == nil {
			return strategy.UnavailableProviderResult(strategy.AIStrategyName, "provider_source_unavailable")
		}
		inputs, err := ai.ReadTradeInputs(ticker, nil)
		if err != nil || !aistrat.RecommendationFreshAt(inputs.Recommendation, inputs.Config, time.Now()) {
			return strategy.UnavailableProviderResult(strategy.AIStrategyName, "provider_source_unavailable")
		}
		return aiRecommendationResult(inputs.Recommendation)
	}
}

func aiRecommendationResult(r *aistrat.Recommendation) strategy.Result {
	sig := strategy.Hold
	var score float64
	fired := false
	if r != nil && r.Trained {
		switch r.Action {
		case "BUY":
			sig, score, fired = strategy.Buy, r.Confidence, true
		case "SELL":
			sig, score, fired = strategy.Sell, -r.Confidence, true
		}
		if fired {
			return strategy.Result{Name: strategy.AIStrategyName, Signal: sig, Score: score, Fired: true,
				Detail: fmt.Sprintf("ИИ-модуль: %s (увер. %.0f%%)", r.Action, r.Confidence*100)}
		}
	}
	return strategy.Result{Name: strategy.AIStrategyName, Signal: sig, Score: score, Fired: fired}
}

// main_aistrat.go — интеграция ИИ-модуля (Блоки 4/5/6) в основной процесс.
//
// ИИ-стратегия живёт независимым фоновым циклом поверх общего источника свечей
// (CandleSource), не вторгаясь во внутренности движка: движок торгует своим
// композитом, а ИИ-модуль рядом собирает данные, предсказывает и учится.
// Такая изоляция соответствует ТЗ (Блок 1 — автономный сбор данных) и не
// рискует сломать существующий конвейер заявок.
//
// Цикл:
//   - каждые refresh секунд — fetch свечей баров по каждому тикеру рабочего списка
//     за окно (нужно ≥60 баров для индикаторов), отдать в ai.ProcessCandles:
//     запись бара (Блок 1) + реально-временная рекомендация (Блок 5);
//   - после стабильных успешных опросов — исследование предыдущей даты МСК;
//     сбор сырых данных при этом продолжается. Это не аттестация биржевой сессии.

// needAIAnalysisBars — сколько последних АНАЛИЗ-баров на тикер держим для
// индикаторов/прогноза (индикаторам нужно ≥60; берём 90 с запасом).
const needAIAnalysisBars = 90

// runAI запускает фоновый цикл ИИ-модуля до отмены ctx.
func runAI(ctx context.Context, src CandleSource, stocks []Stock, ai *aistrat.AIStrategy, interval int, refresh time.Duration) {
	runAIClock(ctx, src, stocks, ai, interval, refresh, time.Now)
}

// Explicit clock keeps schedule/lifecycle tests independent of wall-clock hour.
func runAIClock(ctx context.Context, src CandleSource, stocks []Stock, ai *aistrat.AIStrategy, interval int, refresh time.Duration, clock func() time.Time) {
	runAIStartupClock(ctx, aiCollector{raw: src}, stocks, ai, interval, refresh, false, clock)
}

func runAIStartupClock(ctx context.Context, sources aiCollector, stocks []Stock, ai *aistrat.AIStrategy, interval int, refresh time.Duration, catchUpOnStart bool, clock func() time.Time) {
	// Сбор идёт мельче (1м), но индикаторы/прогноз — на шаге ананаза cfg.AnalysisIntervalMin.
	// Окно загрузки 1-м свечей должно покрыть ≥60 анализ-баров, но оставаться в рамках
	// одного запроса MOEX (≤500 свечей): берём needAIAnalysisBars×анализ-шаг.
	anMin := ai.Config().AnalysisIntervalMin
	needBars := needAIAnalysisBars * anMin // 1-м свечей на тикер за опрос
	if needBars > 490 {
		needBars = 490
	}
	stopShared := sources.startSharedM5(ctx, ai, interval, time.Duration(needBars*interval+1440)*time.Minute, clock)
	log.Printf("[ai-strategy] цикл: %d тикеров, сбор=%dм, анализ=%dм, окно=%d 1-м баров, интервал=%s",
		len(stocks), interval, anMin, needBars, refresh)

	policy, policyErr := ai.Config().Finalization.Normalized(anMin)
	finalizer := aiFinalizationController{policy: policy}
	var recDay string // МСК-день, на который открыта запись ИИ-модуля
	var eod aiDayWorker
	var startup aiDayWorker
	startupTask := func(ctx context.Context, _ time.Time) error {
		return ai.StartupResearchContext(ctx, catchUpOnStart)
	}
	startup.start(ctx, clock(), startupTask)

	tick := time.NewTicker(refresh)
	defer tick.Stop()
	stop := func() {
		log.Printf("[ai-strategy] остановка цикла")
		stopShared()
		if result, ok := startup.stop(); ok && result.err != nil {
			log.Printf("[ai-strategy] стартовая обработка остановлена до flush: %v", result.err)
		}
		if result, ok := eod.stop(); ok && result.err != nil {
			log.Printf("[ai-strategy] EOD остановлен до финального flush: %v", result.err)
		}
		// Shutdown flush has its own configured bounded budget. A canceled poll
		// must not start historical labeling or another model-training cycle.
		if err := ai.FlushRecordingContext(context.WithoutCancel(ctx)); err != nil {
			log.Printf("[ai-strategy] ERROR незаписанные raw остались в памяти: %v", err)
		}
	}
	for {
		if ctx.Err() != nil {
			stop()
			return
		}
		now := clock()
		if result, ok := startup.poll(); ok && result.err != nil {
			log.Printf("[ai-strategy] стартовая обработка не завершена: %v", result.err)
			if (errors.Is(result.err, aistrat.ErrShapeRefreshPending) || errors.Is(result.err, aistrat.ErrHistoricalReadPending)) &&
				!errors.Is(result.err, aistrat.ErrDailyResearchReview) {
				startup.start(ctx, now, startupTask)
			}
		}
		if result, ok := eod.poll(); ok {
			finalizer.finished(result)
			if result.err != nil {
				log.Printf("[ai-strategy] исследование дня не завершено; повтор после стабилизации: %v", result.err)
			}
		}

		// Recording is independent of historical research. Dates are selected
		// from bar timestamps, so midnight does not require stopping the writer.
		if eod.done == nil && startup.done == nil {
			recDay = reopenAIRecordingDayContext(ctx, ai, now.In(risk.MSK).Format("2006-01-02"), recDay)
		}

		target, enabled := policy.TargetAt(now)
		if policyErr != nil {
			ai.SetFinalizationStatus(aistrat.FinalizationStatus{State: "invalid_policy", Issue: "invalid_finalization_policy", ObservedAt: now.UTC()})
		} else {
			var observation aistrat.ArchivedDayObservation
			if enabled {
				observation = ai.ObserveArchivedDay(ctx, target)
			}
			if eod.done != nil {
				workObservation := observation
				if !target.Equal(finalizer.workDay) {
					workObservation = ai.ObserveArchivedDay(ctx, finalizer.workDay)
				}
				if finalizer.invalidateWork(workObservation) {
					eod.cancel()
				}
			}
			status, ready := finalizer.observe(now, observation)
			if enabled && ready && startup.done == nil && eod.done == nil && ctx.Err() == nil {
				if eod.start(ctx, target, func(ctx context.Context, day time.Time) error {
					return ai.ResearchObservedDayContext(ctx, day, observation)
				}) {
					finalizer.started(target, observation)
					status.State = "running"
				}
			} else if ready && startup.done != nil {
				status.State = "waiting_startup"
			}
			ai.SetFinalizationStatus(status)
		}
		sources.poll(ctx, stocks, ai, interval, needBars, 6, clock)

		select {
		case <-ctx.Done():
			stop()
			return
		case <-tick.C:
		}
	}
}

// A bounded recovery may commit part of its backlog and defer the rest.
// Do not consume the day's retry token until recording actually starts.
func reopenAIRecordingDay(ai *aistrat.AIStrategy, day, previous string) string {
	return reopenAIRecordingDayContext(context.Background(), ai, day, previous)
}

func reopenAIRecordingDayContext(ctx context.Context, ai *aistrat.AIStrategy, day, previous string) string {
	if day == previous {
		return previous
	}
	status := ai.RawRecordingStatus()
	if !status.Available && status.Issue == "raw_recording_busy" {
		return previous
	}
	if err := ai.ReopenDayContext(ctx); err != nil {
		log.Printf("[ai-strategy] запись не возобновлена; повтор на следующем опросе: %v", err)
		return ""
	}
	return day
}

type aiCollector struct {
	raw         CandleSource
	sandbox     CandleSource // verified exchange analysis candles with volume receipts
	sandboxGate *aiSandboxFallbackGate
	sandboxM5   *aiSandboxM5Windows
}

// The native fallback shares the broker's candle journal with the trade loop.
// Limit it to one attempt per published candle slot and require the same
// instrument-level session evidence as the AI2 collector when configured.
type aiSandboxFallbackGate struct {
	schedule *runtimeSessionSchedule
	mu       sync.Mutex
	lastRead map[string]time.Time
}

func (g *aiSandboxFallbackGate) reserve(ticker string, step time.Duration, at time.Time) bool {
	closed := at.Add(-sandboxClosedM5StartDelay).Truncate(step)
	if g.schedule != nil && !g.schedule.closedObservation(ticker, closed, at, step).Allowed {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !closed.After(g.lastRead[ticker]) {
		return false
	}
	g.lastRead[ticker] = closed
	return true
}

func (s aiCollector) poll(ctx context.Context, stocks []Stock, ai *aistrat.AIStrategy, interval, needBars, workers int, clock func() time.Time) bool {
	if len(stocks) == 0 {
		return false
	}
	// Include the preceding session so the first analysis of the current
	// session also has a lookback for its indicators.
	lookback := time.Duration(needBars*interval+1440) * time.Minute
	analysis := ai.Config().AnalysisIntervalMin
	complete := make([]bool, len(stocks))
	jobs := make(chan int)
	var active sync.WaitGroup
	for i := 0; i < min(workers, len(stocks)); i++ {
		active.Add(1)
		go func() {
			defer active.Done()
			for i := range jobs {
				complete[i] = s.pollTicker(ctx, stocks[i].Ticker, ai, interval, analysis, lookback, clock)
			}
		}()
	}
dispatch:
	for i := range stocks {
		select {
		case <-ctx.Done():
			break dispatch
		case jobs <- i:
		}
	}
	close(jobs)
	active.Wait()
	if s.sandboxM5 != nil {
		reused, direct := s.sandboxM5.reusedReads.Swap(0), s.sandboxM5.directReads.Swap(0)
		if reused+direct != 0 {
			log.Printf("[ai-strategy] свечи Sandbox M5: из торгового цикла=%d, отдельные запросы=%d", reused, direct)
		}
	}
	return ctx.Err() == nil && !slices.Contains(complete, false)
}

func (s aiCollector) pollTicker(ctx context.Context, ticker string, ai *aistrat.AIStrategy, interval, analysis int, lookback time.Duration, clock func() time.Time) bool {
	raw := readAICandleWindow(ctx, s.raw, ticker, interval, lookback, clock)
	if ctx.Err() != nil {
		return false
	}
	var fallback func() aistrat.CandleWindow
	if s.sandbox != nil && interval < analysis {
		fallback = func() aistrat.CandleWindow {
			at := clock()
			if s.sandboxM5 != nil {
				if window, direct := s.readSandboxM5(ticker, at, lookback); !direct {
					return window
				}
			}
			if s.sandboxGate != nil && !s.sandboxGate.reserve(ticker, time.Duration(analysis)*time.Minute, at) {
				return aistrat.CandleWindow{}
			}
			if s.sandboxM5 != nil {
				s.sandboxM5.directReads.Add(1)
			}
			call, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			return readAICandleWindow(call, s.sandbox, ticker, analysis, lookback, clock)
		}
	}
	closed, _, err := aistrat.ResampleClosed(raw.Bars, interval, interval, raw.Through)
	if s.sandboxM5 != nil {
		state := s.sandboxM5.reconciliation(ticker)
		state.mu.Lock()
		defer state.mu.Unlock()
		if ctx.Err() != nil {
			return false
		}
		if at := clock(); at.After(raw.At) {
			raw.At = at
		}
		state.remember(raw, closed, err != nil)
		raw.KnownClose = state.minuteClose
	}
	ai.ProcessCandleWindow(ticker, raw, fallback)
	return err == nil && len(closed) > 0
}

func readAICandleWindow(ctx context.Context, source CandleSource, ticker string, interval int, lookback time.Duration, clock func() time.Time) aistrat.CandleWindow {
	through := clock()
	candles, receipt, err := readCandlesWithVolumeReceipt(ctx, source, ticker, interval, through.Add(-lookback), through)
	window := aistrat.CandleWindow{Minutes: interval, Through: through, At: clock(), ReceiptID: receipt}
	if err != nil || ctx.Err() != nil || moex.ShareVolumeIssue(candles) != "" {
		return window
	}
	window.Bars = aiWindowBars(candles)
	return window
}

func aiWindowBars(candles []moex.Candle) []aistrat.Bar {
	bars := make([]aistrat.Bar, 0, len(candles))
	for _, candle := range candles {
		bars = append(bars, aistrat.Bar{
			Time: candle.Begin, Open: candle.Open, High: candle.High,
			Low: candle.Low, Close: candle.Close, Volume: float64(candle.Volume),
		})
	}
	return bars
}
