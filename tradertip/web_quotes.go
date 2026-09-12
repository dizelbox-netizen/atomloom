package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"tradertip/internal/broker"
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
		case <-t.C:
			d.refreshOnce(ctx)
		}
	}
}

func (d *dashboard) refreshOnce(ctx context.Context) {
	quotes := make([]Quote, len(d.stocks))
	var wg sync.WaitGroup
	for i, s := range d.stocks {
		wg.Add(1)
		go func(i int, s Stock) {
			defer wg.Done()
			from := time.Now().AddDate(0, 0, -d.history)
			candles, err := d.client.Candles(ctx, s.Ticker, d.interval, from, time.Now())
			if err != nil {
				quotes[i] = Quote{Ticker: s.Ticker, Name: s.Name, Sector: s.Sector, Error: err.Error()}
				return
			}
			// Старший таймфрейм (MTF): дневные закрытия для фильтра направления новых входов.
			var htfCloses []float64
			if d.htfBars > 0 && d.interval < 1440 {
				if daily, derr := d.client.Candles(ctx, s.Ticker, 1440,
					time.Now().AddDate(0, 0, -400), time.Now()); derr == nil {
					htfCloses = mtfDailyCloses(daily)
				}
			}
			quotes[i] = baseQuote(d.ind, s, candles, d.buyBuf, d.sellBuf, d.trendBars, d.htfBars, htfCloses, d.minStopPct, strategy.MTFCandles{})
		}(i, s)
	}
	wg.Wait()

	// Применяем смещения самообучаемой модели сделок и новостного фона к котировкам
	// (те же методы, что движок зовёт в Cycle), чтобы карточки дашборда показывали
	// реальную оценку «Нейросеть сделок / новостной фон», а не фиксированный +0.00.
	if d.eng != nil {
		d.eng.applyModelToQuotes(quotes, time.Now())
		d.eng.applyNewsToQuotes(quotes)
	}

	shortOn := d.eng != nil && d.eng.ShortEnabled()
	// Вне торговых часов рекомендации не предлагают новых входов (лонг-покупку и
	// шорт-продажу) — см. finalize.
	maxShare := 0.0
	if d.eng != nil {
		maxShare = d.eng.cfg.MaxShare
	}
	quotes, freeCapital := finalize(quotes, d.pf, shortOn, d.marketOpen(), d.inverseVol, d.engLeverage(), maxShare)
	allocateShorts(quotes, d.pf.GetDeposit(), freeCapital, d.engLeverage(), maxShare, d.inverseVol)
	d.mu.Lock()
	d.quotes = quotes
	d.freeCapital = freeCapital
	d.mu.Unlock()
	d.publishQuotes() // real-time: обновление котировок/рекомендаций подписчикам
	if d.snapPath != "" {
		// Персистентность: промежуточные значения (цены, баллы, индикаторы, стоп/тейк,
		// режим) сохраняются после каждого цикла, чтобы переживали рестарт.
		if err := SaveSnapshot(d.snapPath, quotes, freeCapital); err != nil {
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
	d.mu.RLock()
	defer d.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(d.quotes); err != nil {
		// Например, нечисловое значение (NaN) у котировки — ловим явно, иначе
		// фронт молча не получает результат.
		log.Printf("[web] /api/quotes: %v", err)
	}
}

type portfolioResp struct {
	Deposit     float64    `json:"deposit"`
	FreeCapital float64    `json:"freeCapital"`
	Reserved    float64    `json:"reserved,omitempty"` // зарезервировано заявками на покупку «в работе»
	Positions   []Position `json:"positions"`
	Live        bool       `json:"live,omitempty"` // данные реального счёта брокера
	Name        string     `json:"name,omitempty"`
}

func (d *dashboard) liveBroker() bool {
	_, ok := d.br.(*broker.Tinkoff)
	return ok
}

// marketOpen — можно ли сейчас входить по рекомендациям. При --intraday=false
// (рыночное гейтирование выключено) всегда true — заявки по рекомендациям создаются
// и вне торговых часов МСК 10:00–22:45; иначе — фактическое состояние биржи.
func (d *dashboard) marketOpen() bool {
	if !d.marketGate {
		return true
	}
	return risk.MarketOpen(time.Now())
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
	ps, err := br.Positions()
	if err != nil {
		return fmt.Errorf("чтение позиций брокера: %w", err)
	}
	bal, err := br.Balance()
	if err != nil {
		return fmt.Errorf("чтение баланса брокера: %w", err)
	}
	// Portfolio.Deposit — общий капитал, а не свободные деньги. Если записать сюда
	// только cash, finalize вычтет стоимость позиций еще раз и занизит капитал.
	// Шорты не добавляем: неизвестно, входят ли proceeds в cash; занижение депозита
	// безопаснее завышения риска.
	equity := bal
	for _, p := range ps {
		if p.Qty > 0 {
			equity += float64(p.Qty) * p.AvgPrice
		}
	}
	return pf.Sync(toMainPositions(ps), equity)
}

// positionMarketValue — рыночная стоимость позиций счёта по текущим котировкам
// (d.quotes), для вычисления депозита живого брокера как equity.
func (d *dashboard) positionMarketValue(ps []broker.Position) float64 {
	d.mu.RLock()
	prices := make(map[string]float64, len(d.quotes))
	for _, q := range d.quotes {
		if q.Price > 0 {
			prices[q.Ticker] = q.Price
		}
	}
	d.mu.RUnlock()
	return holdingsMarketValue(ps, prices)
}

func (d *dashboard) apiPortfolioHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	resp := portfolioResp{}
	// Реальная торговля: баланс и позиции берём из API брокерского счёта.
	if d.liveBroker() {
		resp.Live = true
		resp.Name = d.br.Name()
		if bal, err := d.br.Balance(); err == nil {
			// Часть средств зарезервирована активными покупками и маржой активных
			// шортов «в работе» — их нельзя потратить на новые входы, поэтому
			// вычитаем из «Свободного капитала». Депозит их не теряет.
			reserved := 0.0
			if d.eng != nil {
				reserved = d.eng.Reserved()
			}
			resp.Reserved = reserved
			free := bal - reserved
			if free < 0 {
				free = 0
			}
			resp.FreeCapital = free
			resp.Deposit = bal // равен «свободному капиталу»; ниже добавляем вложенные средства
		}
		if ps, err := d.br.Positions(); err == nil {
			resp.Positions = toMainPositions(ps)
			// Депозит = свободные средства + вложенные в позиции (по цене покупки,
			// не по рыночной — чтобы недоступная котировка не занижала депозит).
			for _, p := range ps {
				switch {
				case p.Qty > 0:
					resp.Deposit += float64(p.Qty) * p.AvgPrice
				case p.Qty < 0:
					resp.Deposit += -float64(p.Qty) * p.AvgPrice / d.engLeverage()
				}
			}
		}
		_ = json.NewEncoder(w).Encode(resp)
		return
	}
	d.mu.RLock()
	fc := d.freeCapital
	d.mu.RUnlock()
	_ = json.NewEncoder(w).Encode(portfolioResp{
		Deposit:     d.pf.GetDeposit(),
		FreeCapital: fc,
		Positions:   d.pf.Snapshot(),
	})
}

// buildHistory загружает свечи по всем горизонтам параллельно и считает для
// каждого сигнал, балл и компоненты индикаторов.
func (d *dashboard) buildHistory(ctx context.Context, ticker string) histResp {
	resp := histResp{Ticker: ticker, Ranges: map[string]histSeries{}}
	type res struct {
		name string
		s    histSeries
	}
	ch := make(chan res, len(historyRanges))
	var wg sync.WaitGroup
	for _, rg := range historyRanges {
		wg.Add(1)
		go func(rg struct {
			Name     string
			Interval int
			Days     int
		}) {
			defer wg.Done()
			from := time.Now().AddDate(0, 0, -rg.Days)
			candles, err := d.historyClient().Candles(ctx, ticker, rg.Interval, from, time.Now())
			s := histSeries{}
			if err == nil {
				cs := make([]strategy.Candle, len(candles))
				for i, c := range candles {
					cs[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
				}
				// Единая точка вызова стратегии (свечной/legacy) для всплывающего графика.
				s.Signal, _, s.Score = strategy.Evaluate(d.ind, cs)
				if st, ok := d.ind.(*strategy.Set); ok {
					s.Comps = st.ComponentsMap(cs)
					s.Strats = st.Scores(cs)
				} else if com, ok := d.ind.(*strategy.Composite); ok {
					s.Comps = com.ComponentsMap(cs)
				}
				for _, c := range candles {
					s.Points = append(s.Points, histPoint{T: c.Begin.Unix(), Open: c.Open, High: c.High, Low: c.Low, Close: c.Close, Vol: float64(c.Volume)})
				}
			}
			// Отметки сделок ТОЛЬКО за сегодняшний день (по МСК), независимо от ширины
			// окна выбранного горизонта: пользователь хочет видеть сделки, совершённые
			// сегодня, а не всю историю. Нужно при подключённом хранилище сделок (--trade/--data).
			if d.tr != nil {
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
	// Лучший горизонт для покупки — максимальный (бычий) балл.
	best, bestScore := "", -2.0
	for name, s := range resp.Ranges {
		if s.Score > bestScore {
			bestScore, best = s.Score, name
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
	ticker := strings.ToUpper(r.URL.Query().Get("ticker"))
	if ticker == "" {
		http.Error(w, "нужен параметр ?ticker=", http.StatusBadRequest)
		return
	}
	d.histMu.Lock()
	var e histEntry
	if ent, ok := d.histCache[ticker]; ok && time.Since(ent.at) < time.Minute {
		e = ent
	} else {
		e.at = time.Now()
		e.resp = d.buildHistory(r.Context(), ticker)
		d.histCache[ticker] = e
	}
	d.histMu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(e.resp)
}
