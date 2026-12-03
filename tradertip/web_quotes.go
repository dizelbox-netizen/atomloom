package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// Файл web_quotes.go — живой цикл дашборда и чтение данных: опрос MOEX по всем
// бумагам, котировки, портфель и история цен (REST-обработчики /api/quotes и др.).

func (d *dashboard) refreshLoop(ctx context.Context) {
	d.refreshOnce(ctx)
	t := time.NewTicker(d.refresh)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case snapshot := <-d.sandboxCycleQuotes:
			if snapshot.quotes == nil {
				d.publishDashboardSnapshot(nil, 0, snapshot.mapPrices, snapshot.calculations)
				continue
			}
			sanitizePriceQuotes(snapshot.quotes, time.Now(), true)
			d.storeDashboardQuotes(snapshot.quotes, snapshot.mapPrices, snapshot.calculations)
		case <-t.C:
			d.refreshOnce(ctx)
		}
	}
}

type sandboxQuoteSnapshot struct {
	quotes       []Quote
	mapPrices    map[string]marketMapPrice
	calculations map[string]marketCalculation
}

// A cycle that stops after reading verified closes supplies map prices only.
// Keep the latest pending publication without blocking the trading cycle.
func (d *dashboard) enqueueSandboxCycleQuotes(quotes []Quote, prices map[string]marketMapPrice) {
	snapshot := sandboxQuoteSnapshot{mapPrices: prices}
	if quotes != nil {
		now := time.Now()
		snapshot.calculations = marketCalculationsAt(quotes, now)
		snapshot.quotes = publishedQuotes(quotes, now)
	}
	select {
	case pending := <-d.sandboxCycleQuotes:
		if snapshot.quotes == nil {
			snapshot.quotes = pending.quotes
		}
		snapshot.mapPrices = mergeMapCloses(pending.mapPrices, prices)
		if pending.calculations != nil {
			mergeMarketCalculations(pending.calculations, snapshot.calculations)
			snapshot.calculations = pending.calculations
		}
	default:
	}
	select {
	case d.sandboxCycleQuotes <- snapshot:
	default:
	}
}

func mergeMapCloses(pending, next map[string]marketMapPrice) map[string]marketMapPrice {
	if len(pending) == 0 {
		return next
	}
	merged := maps.Clone(pending)
	for ticker, price := range next {
		if !price.BarBegin.Before(merged[ticker].BarBegin) {
			merged[ticker] = price
		}
	}
	return merged
}

// The map can show a recorded close after it has expired for trading.
func sandboxMapCloses(quotes []Quote, candlesBy map[string][]moex.Candle, now time.Time) map[string]marketMapPrice {
	prices := make(map[string]marketMapPrice, len(quotes))
	for _, q := range quotes {
		issue := sourceQuotePriceIssue(q, now, true)
		if q.SanityBad || issue != "" && issue != "entry_source_bar_expired" && issue != "entry_data_observation_expired" {
			continue
		}
		market := q.EntryMarket
		bars := candlesBy[q.Ticker]
		if market == nil || market.Validate() != nil || market.ObservedAt.After(now) ||
			market.IntervalMinutes != 5 || !decisionValidHash(market.VolumeReceiptID) || len(bars) == 0 {
			continue
		}
		last := bars[len(bars)-1]
		closeAt := last.Begin.Add(5 * time.Minute)
		if !last.Begin.Equal(market.BarBegin) || !last.Begin.Equal(last.Begin.Truncate(5*time.Minute)) ||
			closeAt.After(market.ObservedAt) || !fillNumber(last.Close) || last.Close <= 0 {
			continue
		}
		prices[q.Ticker] = marketMapPrice{Price: last.Close, BarBegin: last.Begin, ClosedAt: &closeAt}
	}
	return prices
}

func (d *dashboard) refreshOnce(ctx context.Context) {
	// На живом счете позиции и баланс меняются брокером/вручную. Обновляем
	// локальный профиль перед расчетом бюджетов, иначе рекомендации используют
	// устаревший портфель до следующего рестарта.
	if d.pf != nil && d.liveBroker() {
		if err := syncPortfolioFromBrokerContext(ctx, d.pf, d.br); err != nil {
			log.Printf("[web] синхронизация портфеля с брокером: %v", err)
		}
	}
	if d.sandboxCycleQuotes != nil {
		return // Positions still refresh on their own cadence.
	}
	quotes := make([]Quote, len(d.stocks))
	mapPrices := make([]marketMapPrice, len(d.stocks))
	var wg sync.WaitGroup
	for i, s := range d.stocks {
		wg.Add(1)
		go func(i int, s Stock) {
			defer wg.Done()
			from := historyFrom(time.Now(), d.interval, d.history)
			observation, volumeReceiptID, err := readQuoteCandles(ctx, d.client, s.Ticker, d.interval, from, time.Now())
			if err != nil {
				quotes[i] = Quote{Ticker: s.Ticker, Name: s.Name, Sector: s.Sector, Error: err.Error(), PriceDataIssue: candleReadPriceIssue(err)}
				return
			}
			candles, receivedAt := observation.Candles, observation.ObservedAt
			// Старший таймфрейм (MTF): дневные закрытия для фильтра направления новых входов.
			marketData, priceIssue := entryMarketFromCandles(candles, d.interval, receivedAt)
			if marketData != nil {
				marketData.VolumeReceiptID = volumeReceiptID
				mapPrices[i] = marketMapPrice{Price: candles[len(candles)-1].Close, BarBegin: marketData.BarBegin}
			}
			marketIssue := priceIssue
			readDependency := func(tf int, from time.Time) ([]moex.Candle, error) {
				obs, receiptID, err := readCandleObservation(ctx, d.client, s.Ticker, tf, from, time.Now())
				if marketIssue == "" {
					marketIssue = recordEntryMarketDependency(marketData, obs.Candles, tf, obs.ObservedAt, receiptID, err)
				}
				return obs.Candles, err
			}
			var htfCloses []float64
			if d.htfBars > 0 && d.interval < 1440 {
				daily, derr := readDependency(1440, time.Now().AddDate(0, 0, -400))
				if derr == nil {
					htfCloses = mtfDailyCloses(daily)
				}
			}
			// Часовой ТФ (MTF-H1): настройка живёт в конфиге движка (eng может быть
			// nil в тестах/вебе без автоторговли — тогда фильтр не активен).
			var h1Closes []float64
			if d.eng != nil && d.eng.cfg.H1Bars > 0 && d.interval < 60 {
				h1, herr := readDependency(60, time.Now().AddDate(0, 0, -30))
				if herr == nil {
					h1Closes = hourlyCloses(h1)
				}
			}
			h1Bars := 0
			if d.eng != nil {
				h1Bars = d.eng.cfg.H1Bars
			}
			quotes[i] = baseQuote(d.ind, s, candles, d.buyBuf, d.sellBuf, d.trendBars, d.htfBars, htfCloses, h1Bars, h1Closes, d.minStopPct, strategy.MTFCandles{},
				intraday.VWAPContext{IntervalMinutes: d.interval, AsOf: receivedAt})
			quotes[i].EntryMarket, quotes[i].EntryDataIssue, quotes[i].PriceDataIssue = marketData, marketIssue, priceIssue
		}(i, s)
	}
	wg.Wait()
	sanitizePriceQuotes(quotes, time.Now(), true)

	// Применяем смещения самообучаемой модели сделок и новостного фона к котировкам
	// (те же методы, что движок зовёт в Cycle), чтобы карточки дашборда показывали
	// реальную оценку «Нейросеть сделок», а не фиксированный +0.00.
	if d.eng != nil {
		d.eng.stampAITradeInputs(quotes, time.Now(), false)
		d.eng.applyModelToQuotes(quotes, time.Now())
	} else {
		applyDashboardModelToQuotes(quotes, time.Now(), d.modelAnalyzer(), false)
	}
	sanitizePriceQuotes(quotes, time.Now(), true)
	prices := make(map[string]marketMapPrice, len(quotes))
	for i, stock := range d.stocks {
		if price := mapPrices[i]; price.Price > 0 {
			prices[stock.Ticker] = price
		}
	}
	d.storeDashboardQuotes(quotes, prices, nil)
}

func (d *dashboard) storeDashboardQuotes(quotes []Quote, mapPrices map[string]marketMapPrice, calculations map[string]marketCalculation) {
	// Вне торговых часов рекомендации не предлагают новых входов (лонг-покупку и
	// шорт-продажу) — см. finalize. Плечо берем из риск-движка: это один источник
	// истины для маржи и размеров шортов.
	leverage := d.engLeverage()
	shortOn := d.eng != nil && d.eng.ShortEnabled()
	maxShare := 0.0
	shortMaxShare := 0.0
	if d.eng != nil {
		maxShare = d.eng.cfg.MaxShare
		shortMaxShare = d.eng.RiskConfig().MaxShortShare
	}
	quotes, freeCapital := finalize(quotes, d.pf, shortOn, d.marketOpen(), d.inverseVol, leverage, maxShare)
	if d.eng != nil && d.eng.cfg.VWAPFilter {
		applyVWAPDisplayFilter(quotes)
		quotes = allocateBuys(quotes, d.pf.GetDeposit(), freeCapital, d.inverseVol, maxShare)
	}
	// Для шортов действуют оба лимита: общий на бумагу и отдельный лимит номинала шорта.
	shortShareLimit := maxShare
	if shortMaxShare > 0 && (shortShareLimit <= 0 || shortMaxShare < shortShareLimit) {
		shortShareLimit = shortMaxShare
	}
	// Оба лимита = 0 означают «без отдельного лимита концентрации», а не запрет шортов.
	if shortShareLimit <= 0 {
		shortShareLimit = 1
	}
	allocateShorts(quotes, d.pf.GetDeposit(), freeCapital, leverage, shortShareLimit, d.inverseVol)
	d.publishDashboardSnapshot(quotes, freeCapital, mapPrices, calculations)
}

// A map-only update keeps the last completed cycle's quotes and capital.
func (d *dashboard) publishDashboardSnapshot(quotes []Quote, freeCapital float64, mapPrices map[string]marketMapPrice, calculations map[string]marketCalculation) {
	finalized := marketCalculationsAt(quotes, time.Now())
	d.mu.Lock()
	if quotes != nil {
		d.quotes = quotes
		d.freeCapital = freeCapital
	}
	if d.lastMarketCalculations == nil {
		d.lastMarketCalculations = make(map[string]marketCalculation, len(quotes))
	}
	mergeMarketCalculations(d.lastMarketCalculations, calculations)
	mergeMarketCalculations(d.lastMarketCalculations, finalized)
	if d.mapPrices == nil {
		d.mapPrices = make(map[string]marketMapPrice, len(d.stocks))
	}
	for ticker, price := range mapPrices {
		if !price.BarBegin.Before(d.mapPrices[ticker].BarBegin) {
			d.mapPrices[ticker] = price
		}
	}
	var snapshot dashboardSnapshot
	if d.snapPath != "" {
		snapshot = dashboardSnapshot{FreeCapital: d.freeCapital, Quotes: d.quotes, MapPrices: maps.Clone(d.mapPrices),
			MarketCalculations: maps.Clone(d.lastMarketCalculations)}
	}
	d.mu.Unlock()
	d.publishQuotes() // real-time: обновление котировок/рекомендаций подписчикам
	if d.snapPath != "" {
		// Персистентность: промежуточные значения (цены, баллы, индикаторы, стоп/тейк,
		// режим) сохраняются после каждого цикла, чтобы переживали рестарт. Запись —
		// только при изменении содержимого (в затишье снапшот идентичен прошлому).
		if err := saveDashboardSnapshot(d.snapPath, snapshot, &d.snapCache); err != nil {
			log.Printf("[web] сохранение снапшота: %v", err)
		}
	}
}

func (d *dashboard) engLeverage() float64 {
	if d.eng != nil {
		return d.eng.ShortLeverage()
	}
	return 1
}

func (d *dashboard) apiQuotesHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if d.previewQuoteFeed != nil {
		raw, err := d.previewQuoteFeed.load(r.Context())
		if err != nil {
			http.Error(w, "Публичные котировки недоступны.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("X-TraderTip-Quote-Source", "moex-public-view")
		_, _ = w.Write(raw)
		return
	}
	if d.previewPublicMarket {
		w.Header().Set("X-TraderTip-Quote-Source", "moex-public-view")
	}
	if d.sandboxCycleQuotes != nil {
		w.Header().Set("X-TraderTip-Quote-Source", "sandbox-trading-cycle")
	}
	if err := json.NewEncoder(w).Encode(d.publishedQuoteSnapshot()); err != nil {
		log.Printf("[web] /api/quotes: %v", err)
	}
}

func (d *dashboard) publishedQuoteSnapshot() []publishedQuote {
	d.mu.RLock()
	defer d.mu.RUnlock()
	quotes := quoteTransport(publishedQuotes(d.quotes, time.Now()))
	for i := range quotes {
		if price, ok := d.mapPrices[quotes[i].Ticker]; ok {
			quotes[i].LastMapPrice = &price
		}
	}
	return quotes
}

type portfolioResp struct {
	PositionReferences map[string]positionReferenceView `json:"positionReferences,omitempty"`
	RetrievedAt        time.Time                        `json:"retrievedAt"`
	ValidUntil         time.Time                        `json:"validUntil"`
	Valuation          string                           `json:"valuation"`
	Deposit            float64                          `json:"deposit"`
	FreeCapital        float64                          `json:"freeCapital"`
	Reserved           float64                          `json:"reserved"` // зарезервировано заявками на покупку «в работе»
	Positions          []Position                       `json:"positions"`
	MarketPricesRUB    map[string]float64               `json:"marketPricesRub,omitempty"`
	Live               bool                             `json:"live"`    // broker-backed account (including sandbox)
	Sandbox            bool                             `json:"sandbox"` // explicit false distinguishes LIVE from missing state
	Name               string                           `json:"name,omitempty"`
	// Buyers — атрибуция входов по тикерам: кто и по какой стратегии купил
	// (несколько входов — несколько записей). Источник — леджер движка.
	Buyers map[string][]EntryBuyer `json:"buyers,omitempty"`
}

func (d *dashboard) liveBroker() bool {
	tb, ok := d.br.(*broker.Tinkoff)
	return ok && tb != nil
}

// marketOpen — можно ли сейчас входить по рекомендациям. При --intraday=false
// (рыночное гейтирование выключено) всегда true — заявки по рекомендациям создаются
// и вне торговых часов МСК 10:00–22:45. При включённой проверке берём часы
// движка. Биржевые фазы и остановки инструмента проверяются отдельно.
func (d *dashboard) marketOpen() bool {
	return d.marketOpenAt(time.Now())
}

func (d *dashboard) marketOpenAt(at time.Time) bool {
	if !d.marketGate {
		return true
	}
	if d.eng != nil {
		return d.eng.tradingMarketOpen(at)
	}
	return risk.MarketOpen(at)
}

func toMainPositions(bps []broker.Position) []Position {
	out := make([]Position, 0, len(bps))
	for _, p := range bps {
		out = append(out, Position{Ticker: p.Ticker, Qty: p.Qty, AvgPrice: p.AvgPrice})
	}
	return out
}

func holdingsMarketValue(ps []broker.Position, price map[string]float64) float64 {
	var v float64
	for _, p := range ps {
		v += float64(p.Qty) * price[p.Ticker]
	}
	return v
}

func syncPortfolioFromBroker(pf *Portfolio, br broker.Broker) error {
	return syncPortfolioFromBrokerContext(context.Background(), pf, br)
}

func syncPortfolioFromBrokerContext(ctx context.Context, pf *Portfolio, br broker.Broker) error {
	snapshot, err := broker.ReadAccountSnapshotContext(ctx, br)
	if err != nil {
		return err
	}
	return pf.Sync(toMainPositions(snapshot.Positions), snapshot.Equity)
}

// positionMarketValue — рыночная стоимость позиций счёта по текущим котировкам
// (d.quotes), для вычисления депозита живого брокера как equity.
func (d *dashboard) positionMarketValue(ps []broker.Position) float64 {
	d.mu.RLock()
	prices := make(map[string]float64, len(d.quotes))
	for _, q := range d.quotes {
		if sourceQuotePriceIssue(q, time.Now(), d.liveBroker()) == "" {
			prices[q.Ticker] = q.Price
		}
	}
	d.mu.RUnlock()
	return holdingsMarketValue(ps, prices)
}

func (d *dashboard) apiPortfolioHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	noStore(w)
	resp, err := d.portfolioResponseContext(r.Context(), dashboardAccountPoll(r))
	if err != nil {
		writeAccountUnavailable(w)
		return
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// REST and SSE share the same verified account valuation and cash calculation.
// No fallback to persisted portfolio/freeCapital is permitted after a failure.
func (d *dashboard) portfolioResponse() (portfolioResp, error) {
	return d.portfolioResponseContext(context.Background(), false)
}

func (d *dashboard) portfolioResponseContext(ctx context.Context, poll bool) (portfolioResp, error) {
	account, err := d.readDashboardAccount(ctx, poll)
	if err != nil {
		return portfolioResp{}, err
	}
	snapshot := account.snapshot
	resp := portfolioResp{Deposit: snapshot.Equity, Positions: toMainPositions(snapshot.Positions), Live: true,
		ValidUntil: snapshot.RetrievedAt.Add(broker.AccountSnapshotTTL),
		Name:       d.br.Name(), RetrievedAt: snapshot.RetrievedAt, Valuation: snapshot.Valuation}
	if snapshot.ReconcileMarkedEquity() {
		resp.MarketPricesRUB = snapshot.MarketPricesRUB
	}
	if tb, ok := d.br.(*broker.Tinkoff); ok {
		resp.Sandbox = !tb.Live()
	}
	reserved := 0.0
	if d.eng != nil {
		resp.PositionReferences = d.eng.publishPositionReferences(snapshot, account.basis, time.Now())
		resp.Buyers = d.eng.EntryBuyersAll()
		reserved = d.eng.Reserved()
	}
	shortNotional, shortMargin := broker.ShortCollateral(snapshot.Positions, d.accountPrices(), d.engLeverage())
	resp.FreeCapital = snapshot.Spendable(reserved, shortNotional, shortMargin)
	resp.Reserved = math.Max(snapshot.BlockedCash, reserved) + shortMargin
	if reserved < 0 || math.IsNaN(resp.Reserved) || math.IsInf(resp.Reserved, 0) {
		return portfolioResp{}, fmt.Errorf("invalid account reservation")
	}
	if err := snapshot.Validate(time.Now()); err != nil {
		return portfolioResp{}, err
	}
	return resp, nil
}

func writeAccountUnavailable(w http.ResponseWriter) {
	w.WriteHeader(http.StatusServiceUnavailable)
	// Do not expose SDK/transport details or return partial financial fields.
	_ = json.NewEncoder(w).Encode(map[string]string{"error": "Актуальное состояние счёта не подтверждено. Новые входы недоступны."})
}

func (d *dashboard) accountPrices() map[string]float64 {
	d.mu.RLock()
	defer d.mu.RUnlock()
	prices := make(map[string]float64, len(d.quotes))
	for _, q := range d.quotes {
		if sourceQuotePriceIssue(q, time.Now(), d.liveBroker()) == "" {
			prices[q.Ticker] = q.Price
		}
	}
	return prices
}

// buildHistory загружает свечи по всем горизонтам параллельно и считает для
// каждого сигнал, балл и компоненты индикаторов.
func (d *dashboard) buildHistory(ctx context.Context, ticker string) histResp {
	return d.buildHistoryWindow(ctx, ticker, time.Time{})
}

func (d *dashboard) buildHistoryWindow(ctx context.Context, ticker string, day time.Time) histResp {
	resp := histResp{Ticker: ticker, Ranges: map[string]histSeries{}}
	ranges := historyRanges
	now := time.Now()
	if !day.IsZero() {
		resp.Day = day.Format(time.DateOnly)
		// A selected-day chart only needs closed M5 prices. The all-ranges
		// response remains available for the history popup and analytics.
		ranges = ranges[:1]
	}
	source := d.historyClient()
	if source == nil {
		for _, rg := range ranges {
			resp.Ranges[rg.Name] = histSeries{DataIssue: "history_source_unavailable", Signal: strategy.Hold}
		}
		return resp
	}
	type res struct {
		name string
		s    histSeries
	}
	ch := make(chan res, len(ranges))
	var wg sync.WaitGroup
	for _, rg := range ranges {
		wg.Add(1)
		go func(rg struct {
			Name     string
			Interval int
			Days     int
		}) {
			defer wg.Done()
			from, until := now.AddDate(0, 0, -rg.Days), now
			if !day.IsZero() {
				from = day
				if end := day.AddDate(0, 0, 1); end.Before(until) {
					until = end
				}
			}
			var candles []moex.Candle
			var err error
			if until.After(from) {
				// Source calendar dates are inclusive. Keep the next session out
				// of the request when querying a finished day.
				till := until
				if !day.IsZero() {
					till = until.Add(-time.Nanosecond)
				}
				candles, err = source.Candles(ctx, ticker, rg.Interval, from, till)
			}
			if err == nil && !day.IsZero() {
				closed := make([]moex.Candle, 0, len(candles))
				width := time.Duration(rg.Interval) * time.Minute
				for _, candle := range candles {
					if !candle.Begin.Before(from) && !candle.Begin.Add(width).After(until) {
						closed = append(closed, candle)
					}
				}
				candles = closed
			}
			s := histSeries{Signal: strategy.Hold}
			switch {
			case err != nil:
				s.DataIssue = "history_source_unavailable"
			case len(candles) == 0:
				s.DataIssue = "history_no_bars"
			default:
				s.DataIssue = moex.ShareVolumeIssue(candles)
				s.VolumeUnit = "shares"
				if s.DataIssue != "" {
					s.VolumeUnit = "unavailable"
				}
				// Единая точка вызова стратегии (свечной/legacy) для всплывающего графика.
				if s.DataIssue == "" && day.IsZero() {
					cs := make([]strategy.Candle, len(candles))
					for i, c := range candles {
						cs[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
					}
					s.Signal, _, s.Score = strategy.Evaluate(d.ind, cs)
					switch ind := d.ind.(type) {
					case *strategy.Set:
						s.Comps = ind.ComponentsMap(cs)
						s.Strats = ind.Scores(cs)
					case *strategy.Composite:
						s.Comps = ind.ComponentsMap(cs)
					}
				}
				for _, c := range candles {
					volume := 0.
					if s.DataIssue == "" {
						volume = float64(c.Volume)
					}
					s.Points = append(s.Points, histPoint{T: c.Begin.Unix(), Open: c.Open, High: c.High, Low: c.Low, Close: c.Close, Vol: volume})
				}
			}
			// Отметки сделок ТОЛЬКО за сегодняшний день (по МСК), независимо от ширины
			// окна выбранного горизонта: пользователь хочет видеть сделки, совершённые
			// сегодня, а не всю историю. Нужно при подключённом хранилище сделок (--trade/--data).
			if d.tr != nil && day.IsZero() {
				if tr, terr := d.tr.Range(from, time.Now()); terr == nil {
					s.Trades, s.NTrades = histMarkersForToday(tr, ticker)
				}
			}
			ch <- res{rg.Name, s}
		}(rg)
	}
	wg.Wait()
	close(ch)
	for r := range ch {
		resp.Ranges[r.name] = r.s
	}
	if !day.IsZero() {
		return resp
	}
	// Лучший горизонт для покупки — максимальный (бычий) балл.
	best, bestScore := "", -2.0
	for _, rg := range ranges {
		s := resp.Ranges[rg.Name]
		if s.DataIssue == "" && len(s.Points) > 0 && s.Score > bestScore {
			bestScore, best = s.Score, rg.Name
		}
	}
	resp.Best = best
	return resp
}

// histMarkersFor превращает закрытые сделки тикера в отметки для графика: для каждой
// сделки до двух маркеров — на вход и на выход позиции. Для лонга вход = покупка, выход =
// продажа; для шорта (IsShort) вход = продажа (открытие), выход = покупка (покрытие).
// Включаются только отметки, попадающие в полуинтервал [from, to).
func histMarkersFor(tr []trades.Trade, ticker string, from, to time.Time) []histMarker {
	var out []histMarker
	for _, t := range tr {
		if t.Ticker != ticker {
			continue
		}
		// Лонг: вход — покупка, выход — продажа; шорт — наоборот.
		inSide, outSide := "покупка", "продажа"
		if t.IsShort {
			inSide, outSide = "продажа", "покупка"
		}
		if e, err := time.Parse(time.RFC3339, t.EntryTime); err == nil {
			if !e.Before(from) && e.Before(to) {
				out = append(out, histMarker{T: e.Unix(), Price: t.EntryPrice, Side: inSide})
			}
		}
		if x, err := time.Parse(time.RFC3339, t.ExitTime); err == nil {
			if !x.Before(from) && x.Before(to) {
				out = append(out, histMarker{T: x.Unix(), Price: t.ExitPrice, Side: outSide})
			}
		}
	}
	return out
}

// histMarkersForToday — отметки сделок ТОЛЬКО за сегодняшний календарный день (по МСК),
// от его начала до текущего момента, независимо от ширины окна выбранного горизонта.
// Сделкой «за сегодня» считается та, у которой вход ИЛИ выход попадает в сегодня.
// Возвращает отметки (вход/выход с направлениями, как histMarkersFor) и число таких сделок.
func histMarkersForToday(tr []trades.Trade, ticker string) ([]histMarker, int) {
	return histMarkersForTodayAt(tr, ticker, time.Now().In(risk.MSK))
}

// histMarkersForTodayAt — чистая форма фильтра с подставляемым временем, чтобы
// поведение на границе суток можно было проверять без зависимости от запуска теста.
func histMarkersForTodayAt(tr []trades.Trade, ticker string, now time.Time) ([]histMarker, int) {
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, risk.MSK)
	var markers []histMarker
	count := 0
	for _, t := range tr {
		if t.Ticker != ticker {
			continue
		}
		entry, eerr := time.Parse(time.RFC3339, t.EntryTime)
		exit, xerr := time.Parse(time.RFC3339, t.ExitTime)
		entryToday := eerr == nil && !entry.Before(start) && entry.Before(now)
		exitToday := xerr == nil && !exit.Before(start) && exit.Before(now)
		if !entryToday && !exitToday {
			continue // сделка не про сегодня — не показываем
		}
		count++
		// Лонг: вход — покупка, выход — продажа; шорт — наоборот.
		inSide, outSide := "покупка", "продажа"
		if t.IsShort {
			inSide, outSide = "продажа", "покупка"
		}
		if entryToday {
			markers = append(markers, histMarker{T: entry.Unix(), Price: t.EntryPrice, Side: inSide})
		}
		if exitToday {
			markers = append(markers, histMarker{T: exit.Unix(), Price: t.ExitPrice, Side: outSide})
		}
	}
	return markers, count
}

func (d *dashboard) apiHistoryHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	ticker := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("ticker")))
	if ticker == "" {
		http.Error(w, "нужен параметр ?ticker=", http.StatusBadRequest)
		return
	}
	var day time.Time
	key := ticker
	if date := r.URL.Query().Get("day"); date != "" {
		var err error
		day, err = time.ParseInLocation(time.DateOnly, date, risk.MSK)
		if err != nil || day.Format(time.DateOnly) != date || day.After(time.Now()) {
			http.Error(w, "Нужна существующая дата в формате ГГГГ-ММ-ДД.", http.StatusBadRequest)
			return
		}
		key = ticker + "|" + date
	}
	result, err := d.cachedHistory(r.Context(), key, ticker, day)
	if err != nil {
		http.Error(w, "Запрос истории завершён по таймауту.", http.StatusRequestTimeout)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(result)
}

func (d *dashboard) cachedHistory(ctx context.Context, key, ticker string, day time.Time) (histResp, error) {
	for ctx.Err() == nil {
		d.histMu.Lock()
		if entry, ok := d.histCache[key]; ok && time.Since(entry.at) < time.Minute {
			d.histMu.Unlock()
			return entry.resp, nil
		}
		if pending := d.histPending[key]; pending != nil {
			d.histMu.Unlock()
			select {
			case <-ctx.Done():
			case <-pending:
			}
			continue
		}
		if d.histPending == nil {
			d.histPending = make(map[string]chan struct{})
		}
		pending := make(chan struct{})
		d.histPending[key] = pending
		d.histMu.Unlock()

		result := d.buildHistoryWindow(ctx, ticker, day)
		d.histMu.Lock()
		if ctx.Err() == nil {
			for _, series := range result.Ranges {
				if len(series.Points) > 0 {
					d.cacheHistoryLocked(key, result, time.Now())
					break
				}
			}
		}
		delete(d.histPending, key)
		close(pending)
		d.histMu.Unlock()
		return result, ctx.Err()
	}
	return histResp{}, ctx.Err()
}

func (d *dashboard) cacheHistoryLocked(key string, result histResp, now time.Time) {
	const maxHistoryCache = 512
	if len(d.histCache) >= maxHistoryCache {
		for k, entry := range d.histCache {
			if now.Sub(entry.at) >= time.Minute {
				delete(d.histCache, k)
			}
		}
	}
	if len(d.histCache) >= maxHistoryCache {
		return
	}
	if d.histCache == nil {
		d.histCache = make(map[string]histEntry)
	}
	d.histCache[key] = histEntry{at: now, resp: result}
}
