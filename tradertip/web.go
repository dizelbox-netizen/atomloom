package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/model"
	"tradertip/internal/moex"
	"tradertip/internal/news"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// historyRanges — набор горизонтов для всплывающего графика и рекомендации
// по сроку покупки. Каждый задаёт интервал свечи (минуты) и глубину истории (дней).
var historyRanges = []struct {
	Name     string
	Interval int
	Days     int
}{
	{"1ч", 1, 1},    // минутные свечи за день
	{"1д", 60, 2},   // часовые за ~2 дня
	{"1н", 24, 90},  // дневные за ~90 дней
	{"1г", 24, 400}, // дневные за ~1.3 года
}

type histPoint struct {
	T     int64   `json:"t"`
	Close float64 `json:"close"`
}

type histSeries struct {
	Points []histPoint        `json:"points"`
	Score  float64            `json:"score"`
	Signal strategy.Signal    `json:"signal"`
	Comps  map[string]float64 `json:"comps,omitempty"`
}

type histResp struct {
	Ticker string                `json:"ticker"`
	Ranges map[string]histSeries `json:"ranges"`
	Best   string                `json:"best"`
}

type histEntry struct {
	at   time.Time
	resp histResp
}

//go:embed webui/index.html
var indexHTML string

//go:embed webui/analytics.html
var analyticsHTML string

//go:embed webui/docs.html
var docsHTML string

//go:embed webui/sidebar.html
var sidebarHTML string

// sidebarMarker — маркер, на место которого в страницу вставляется общий блок сайдбара
// (webui/sidebar.html). Так один и тот же блок шаблона переиспользуется на всех страницах:
// Карта рынка (/), Аналитика (/analytics) и Документация (/docs).
const sidebarMarker = "<!--SIDEBAR-->"

// pageWithSidebar подставляет общий сайдбар вместо маркера в страницу.
func pageWithSidebar(page string) string {
	if !strings.Contains(page, sidebarMarker) {
		return page
	}
	return strings.Replace(page, sidebarMarker, sidebarHTML, 1)
}

//go:embed webui/custom.css
var customCSS string

//go:embed webui/assets
var assetsFS embed.FS

// dashboard хранит актуальный снимок анализов по всем бумагам и портфель,
// раздаёт их через HTTP. Фоновый цикл опрашивает MOEX для всего списка параллельно.
type dashboard struct {
	stocks []Stock
	client *moex.Client
	ind    interface{} // стратегия: legacy (ряд цен) или свечная (OHLC+объём)
	pf     *Portfolio

	// Брокер, журнал и движок автоторговли (nil, если автоторговля не включена).
	br    broker.Broker
	jn    *broker.Journal
	eng   *Engine
	tr    *trades.Store // хранилище сделок запущенного аккаунта для «Аналитики» (nil — недоступна)
	allTr *trades.Store // хранилище сделок ВСЕХ аккаунтов для обучения модели (nil — fallback на tr)
	// Анализатор новостного фона (nil — выключен); нужен и без --trade, поэтому
	// хранится на дашборде напрямую.
	newsAn *news.Analyzer

	account string // идентификатор счёта --account, с которым работает программа

	refresh    time.Duration
	interval   int
	history    int
	trendBars  int  // трендовый фильтр новых покупок (SMA(N)), 0 — выключен
	htfBars    int  // старший таймфрейм (MTF): SMA(N) по дневным закрытиям, 0 — выключен
	inverseVol bool // риск-парити: распределять капитал обратно волатильности
	marketGate bool // ограничивать входы торговыми часами МСК (выкл. при --intraday=false)
	buyBuf     float64
	sellBuf    float64
	addr       string
	ctx        context.Context

	mu          sync.RWMutex
	quotes      []Quote
	freeCapital float64

	histMu    sync.Mutex
	histCache map[string]histEntry

	// Реальное время: SSE-хаб для "/api/stream" и счётчик реализованного P/L сессии
	// для "/metrics" (nil/выключено — если дашборд не создавался).
	hub *realtimeHub
	mtr *sessionMetrics

	snapPath string // файл снапшота дашборда ("", если персистентность выключена)
}

func newDashboard(stocks []Stock, client *moex.Client, ind interface{}, pf *Portfolio,
	br broker.Broker, jn *broker.Journal, eng *Engine, account string, refreshSec, interval, history, trendBars, htfBars int, inverseVol, marketGate bool, buyBuf, sellBuf float64, addr string) *dashboard {
	d := &dashboard{
		stocks:     stocks,
		client:     client,
		ind:        ind,
		pf:         pf,
		br:         br,
		jn:         jn,
		eng:        eng,
		account:    account,
		refresh:    time.Duration(refreshSec) * time.Second,
		interval:   interval,
		history:    history,
		trendBars:  trendBars,
		htfBars:    htfBars,
		inverseVol: inverseVol,
		marketGate: marketGate,
		buyBuf:     buyBuf,
		sellBuf:    sellBuf,
		addr:       addr,
		histCache:  make(map[string]histEntry),
	}
	d.hub = newRealtimeHub()
	d.mtr = &sessionMetrics{}
	return d
}

// SetSnapshotPath включает персистентность снапшота дашборда (путь; "" — выключено).
func (d *dashboard) SetSnapshotPath(path string) { d.snapPath = path }

// LoadSnapshot восстанавливает последний снапшот дашборда после рестарта, чтобы
// карта рынка мгновенно показывала прошлые котировки/баллы/индикаторы (до первого
// полного цикла). Вызывается до старта refreshLoop.
func (d *dashboard) LoadSnapshot() {
	s, err := LoadSnapshot(d.snapPath)
	if err != nil {
		log.Printf("[web] восстановление снапшота: %v", err)
		return
	}
	if s == nil {
		return
	}
	d.mu.Lock()
	d.quotes = s.Quotes
	d.freeCapital = s.FreeCapital
	d.mu.Unlock()
	debugf("[персистентность] снапшот дашборда восстановлен: %d котировок, свободный капитал %.0f (карта покажет данные до первого цикла)",
		len(s.Quotes), s.FreeCapital)
}

// brokerStatusResp — состояние брокера/автоторговли для панели в UI.
type brokerStatusResp struct {
	Mode          string            `json:"mode"` // "local" (бумажный) или "broker" (tinkoff)
	Name          string            `json:"name"`
	Account       string            `json:"account,omitempty"`
	LaunchAccount string            `json:"launchAccount,omitempty"` // --account запущенной программы
	Balance       float64           `json:"balance"`
	Positions     []broker.Position `json:"positions"`
	Journal       []broker.Entry    `json:"journal"`
	Error         string            `json:"error,omitempty"`
}

func (d *dashboard) apiBrokerStatusHandler(w http.ResponseWriter, r *http.Request) {
	resp := brokerStatusResp{Mode: "local", Name: "paper", LaunchAccount: d.account}
	if d.br != nil {
		resp.Mode = "broker"
		resp.Name = d.br.Name()
		if accs, err := d.br.Accounts(); err == nil && len(accs) > 0 {
			resp.Account = accs[0].ID
		}
		// «Баланс» показываем как весь капитал счёта: свободные средства +
		// рыночная стоимость позиций по текущим котировкам. Иначе при вложенных
		// в бумаги деньгах свободные уходят в минус и баланс выглядит отрицательным,
		// хотя сам счёт в прибыли/плюсе.
		var ps []broker.Position
		if p, err := d.br.Positions(); err == nil {
			ps = p // порядок: сначала позиции — для оценки стоимости при расчёте баланса
		} else if resp.Error == "" {
			resp.Error = err.Error()
		}
		if bal, err := d.br.Balance(); err == nil {
			resp.Balance = bal + d.positionMarketValue(ps)
		} else if resp.Error == "" {
			resp.Error = err.Error()
		}
		if ps != nil {
			resp.Positions = ps
		}
	}
	if d.jn != nil {
		resp.Journal = d.jn.Snapshot()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

// refreshLoop периодически пересчитывает все бумаги.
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

// refreshOnce опрашивает все бумаги параллельно и обновляет снимок.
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
					htfCloses = make([]float64, len(daily))
					for j, dc := range daily {
						htfCloses[j] = dc.Close
					}
				}
			}
			quotes[i] = baseQuote(d.ind, s, candles, d.buyBuf, d.sellBuf, d.trendBars, d.htfBars, htfCloses)
		}(i, s)
	}
	wg.Wait()

	shortOn := d.eng != nil && d.eng.ShortEnabled()
	// Вне торговых часов рекомендации не предлагают новых входов (лонг-покупку и
	// шорт-продажу) — см. finalize.
	quotes, freeCapital := finalize(quotes, d.pf, shortOn, d.marketOpen(), d.inverseVol)
	allocateShorts(quotes, d.pf.GetDeposit(), d.engLeverage(), d.inverseVol)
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

// engLeverage — плечо маржи из движка (1, если движка нет или плечо не задано).
func (d *dashboard) engLeverage() float64 {
	if d.eng != nil {
		return d.eng.ShortLeverage()
	}
	return 1
}

// noStore запрещает браузеру кешировать персональные страницы/CSS: ассеты
// встроены в бинарь и меняются вместе с кодом, поэтому клиент всегда должен
// запрашивать свежую версию (иначе обновления UI «застревают» в кеше).
func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
}

func (d *dashboard) indexHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(pageWithSidebar(indexHTML)))
}

// SetTradesStore подключает хранилище закрытых сделок запущенного аккаунта
// (для страницы «Аналитика»).
func (d *dashboard) SetTradesStore(s *trades.Store) { d.tr = s }

// SetAllTradesStore подключает хранилище закрытых сделок ВСЕХ аккаунтов — им
// пользуется кнопка «Обучить сейчас» (модель обучается на общих данных).
func (d *dashboard) SetAllTradesStore(s *trades.Store) { d.allTr = s }

// SetNewsAnalyzer подключает анализатор новостного фона (для блока «Новостной фон»).
func (d *dashboard) SetNewsAnalyzer(n *news.Analyzer) { d.newsAn = n }

func (d *dashboard) analyticsHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(pageWithSidebar(analyticsHTML)))
}

// docsHandler отдаёт встроенную страницу «Документация» (статический технический
// справочник по всем подсистемам программы).
func (d *dashboard) docsHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(pageWithSidebar(docsHTML)))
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

// liveBroker — идёт ли работа с реальным брокерским счётом (Т-Инвестиции),
// а не с локальным «бумажным» портфелем.
func (d *dashboard) liveBroker() bool {
	_, ok := d.br.(*broker.Tinkoff)
	return ok
}

// marketOpen — можно ли сейчас входить по рекомендациям. При --intraday=false
// (рыночное гейтирование выключено) всегда true — заявки по рекомендациям создаются
// и вне торговых часов МСК 10:00–18:50; иначе — фактическое состояние биржи.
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

// holdingsMarketValue — рыночная стоимость позиций по текущим ценам: Σ кол-во×цена.
// Тикер без цены не учитывается (даёт 0).
func holdingsMarketValue(ps []broker.Position, price map[string]float64) float64 {
	var v float64
	for _, p := range ps {
		v += float64(p.Qty) * price[p.Ticker]
	}
	return v
}

// syncPortfolioFromBroker считывает фактические позиции и баланс со счёта
// брокера и записывает их в локальный профиль portfolio.json, чтобы при запуске
// с реальным токеном список купленных бумаг в профиле совпадал с реальным счётом.
func syncPortfolioFromBroker(pf *Portfolio, br broker.Broker) error {
	ps, err := br.Positions()
	if err != nil {
		return fmt.Errorf("чтение позиций брокера: %w", err)
	}
	bal, err := br.Balance()
	if err != nil {
		return fmt.Errorf("чтение баланса брокера: %w", err)
	}
	return pf.Sync(toMainPositions(ps), bal)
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
			// Часть свободных средств зарезервирована активными заявками на покупку
			// «в работе» у брокера — их нельзя потратить на новые заявки, поэтому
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
			resp.Deposit = bal // равен «свободному капиталу»; ниже добавляем стоимость позиций
		}
		if ps, err := d.br.Positions(); err == nil {
			resp.Positions = toMainPositions(ps)
			// Депозит = свободный капитал + рыночная стоимость позиций (по текущим котировкам).
			resp.Deposit += d.positionMarketValue(ps)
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
			candles, err := d.client.Candles(ctx, ticker, rg.Interval, from, time.Now())
			s := histSeries{}
			if err == nil {
				cs := make([]strategy.Candle, len(candles))
				for i, c := range candles {
					cs[i] = strategy.Candle{High: c.High, Low: c.Low, Close: c.Close, Volume: float64(c.Volume)}
				}
				// Единая точка вызова стратегии (свечной/legacy) для всплывающего графика.
				s.Signal, _, s.Score = strategy.Evaluate(d.ind, cs)
				if com, ok := d.ind.(*strategy.Composite); ok {
					s.Comps = com.ComponentsMap(cs)
				}
				for _, c := range candles {
					s.Points = append(s.Points, histPoint{T: c.Begin.Unix(), Close: c.Close})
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

// apiPostHandler — общий обработчик мутирующих POST-эндпоинтов: разбирает тело,
// вызывает fn, при ошибке отвечает 400, при успехе — принудительно обновляет снимок.
// Контекст запроса передаётся в fn, чтобы выполняемая заявка отменялась вместе с запросом.
func (d *dashboard) apiPostHandler(fn func(ctx context.Context, body []byte) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "ошибка чтения тела", http.StatusBadRequest)
			return
		}
		if err := fn(r.Context(), body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		d.refreshOnce(d.ctx)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}
}

func (d *dashboard) handleDeposit(ctx context.Context, body []byte) error {
	_ = ctx
	if d.liveBroker() {
		return fmt.Errorf("при реальной торговле баланс берётся из API счёта — менять его нельзя")
	}
	var in struct {
		Amount float64 `json:"amount"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	return d.pf.SetDeposit(in.Amount)
}

// handleBuy — ручная покупка. С бумажным портфелем правит локальный portfolio.json,
// с живым брокером (Т-Инвестиции) выставляет реальную заявку через API счёта.
func (d *dashboard) handleBuy(ctx context.Context, body []byte) error {
	var in struct {
		Ticker string  `json:"ticker"`
		Qty    int     `json:"qty"`
		Price  float64 `json:"price"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	if d.liveBroker() {
		qty := roundToLot(d.br.Lot(in.Ticker), in.Qty)
		if qty <= 0 {
			return fmt.Errorf("%s: %d шт меньше одного лота (%d шт)", in.Ticker, in.Qty, d.br.Lot(in.Ticker))
		}
		if in.Price <= 0 {
			return fmt.Errorf("укажите цену лимитной заявки (в поле «Цена»)")
		}
		if err := d.placeManual(ctx, true, in.Ticker, qty, in.Price, "ручная покупка из веб-интерфейса"); err != nil {
			return friendlyOrderErr(in.Ticker, err)
		}
		return nil
	}
	return d.pf.Buy(in.Ticker, in.Qty, in.Price)
}

// handleSell — ручная продажа. С бумажным портфелем правит локальный portfolio.json,
// с живым брокером выставляет рыночную заявку на продажу через API счёта (цена не
// передаётся формой — продаём по рынку).
func (d *dashboard) handleSell(ctx context.Context, body []byte) error {
	var in struct {
		Ticker string `json:"ticker"`
		Qty    int    `json:"qty"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	return d.sellPosition(ctx, in.Ticker, in.Qty, "ручная продажа из веб-интерфейса")
}

// sellPosition исполняет продажу позиции. Для бумажного портфеля сразу правит локальный
// portfolio.json; для живого брокера выставляет маркет-заявку на продажу (цена 0 —
// лучшая доступная цена, мгновенный выход), округлив количество до лота.
func (d *dashboard) sellPosition(ctx context.Context, ticker string, qty int, reason string) error {
	if d.liveBroker() {
		qty := roundToLot(d.br.Lot(ticker), qty)
		if qty <= 0 {
			return fmt.Errorf("%s: %d шт меньше одного лота (%d шт)", ticker, qty, d.br.Lot(ticker))
		}
		if err := d.placeManual(ctx, false, ticker, qty, 0, reason); err != nil {
			return friendlyOrderErr(ticker, err)
		}
		return nil
	}
	// Для бумажного портфеля ценой открытия (в т.ч. шорта) берём текущую по рынку.
	return d.pf.Sell(ticker, qty, d.quotePrice(ticker))
}

// quotePrice возвращает последнюю цену бумаги из текущего снимка дашборда (0, если нет).
func (d *dashboard) quotePrice(ticker string) float64 {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, q := range d.quotes {
		if q.Ticker == ticker {
			return q.Price
		}
	}
	return 0
}

// handleQuickSell — «Продать быстро»: отменяет все текущие заявки (покупки и продажи)
// по выбранной акции, чтобы они не мешали выходу, и выставляет продажу по лучшей цене
// (маркет-заявка — мгновенный выход из позиции).
func (d *dashboard) handleQuickSell(ctx context.Context, body []byte) error {
	var in struct {
		Ticker string `json:"ticker"`
		Qty    int    `json:"qty"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	// Снимаем текущие заявки по акции. Частичный/неудачный отзыв не блокирует продажу —
	// просто логируем; висящие заявки движок снимет в следующем цикле (expireWorking).
	if d.eng != nil {
		n, err := d.eng.CancelTicker(in.Ticker)
		if err != nil {
			fmt.Printf("[web] быстрая продажа: снято заявок по %s: %d (остальные с ошибкой): %v\n", in.Ticker, n, err)
		} else {
			debugf("быстрая продажа: снято заявок по %s: %d", in.Ticker, n)
		}
	}
	return d.sellPosition(ctx, in.Ticker, in.Qty, "быстрая продажа из веб-интерфейса")
}

// roundToLot округляет количество вниз до кратного лоту (безопасно и для продажи).
func roundToLot(lot, qty int) int {
	if lot <= 0 {
		return qty
	}
	return (qty / lot) * lot
}

// friendlyOrderErr переводит отказ Т-Инвестиций при выставлении заявки в
// человекочитаемое сообщение: достаёт из текста числовой код ошибки и подставляет
// его официальную расшифровку из tinkoffErrCodes (название + что не так + совет).
// Если код неизвестен или его нет — возвращает исходную ошибку.
func friendlyOrderErr(ticker string, err error) error {
	msg := err.Error()
	if code, ok := parseTinkoffCode(msg); ok {
		if e, known := tinkoffErrCodes[code]; known {
			s := fmt.Sprintf("%s: заявка отклонена — код %d: %s", ticker, code, e.Desc)
			if e.Hint != "" {
				s += " " + e.Hint
			}
			return fmt.Errorf("%s", s)
		}
		// Код есть, но он не из нашего справочника — показываем код и исходный текст.
		return fmt.Errorf("%s: заявка отклонена (код %d): %s", ticker, code, msg)
	}
	if strings.Contains(msg, "недостаточно") || strings.Contains(msg, "INSUFFICIENT") {
		return fmt.Errorf("%s: недостаточно свободных средств на счёте", ticker)
	}
	return err
}

// placeManual — ручная заявка на реальный брокерский счёт. Если автоторговля запущена,
// заявка проходит через движок (отслеживается в списке заявок и пишется в журнал);
// иначе — напрямую через брокера + запись в журнал.
func (d *dashboard) placeManual(ctx context.Context, isBuy bool, ticker string, qty int, price float64, reason string) error {
	debugf("ручная заявка: %s %d шт по %.2f (%s)", ticker, qty, price, reason)
	if d.eng != nil {
		return d.eng.ManualOrder(ctx, isBuy, ticker, qty, price, reason)
	}
	var o *broker.Order
	var err error
	if isBuy {
		o, err = d.br.Buy(ticker, qty, price)
	} else {
		o, err = d.br.Sell(ticker, qty, price)
	}
	if err != nil {
		return err
	}
	if d.jn != nil {
		st := broker.StatusWorking
		if o != nil && o.Status != "" {
			st = o.Status
		}
		d.jn.Add(broker.Entry{Ticker: ticker, IsBuy: isBuy, Shares: qty, Price: price,
			FillPrice: price, Status: st, Message: reason})
	}
	return nil
}

// ordersResp — все отслеживаемые заявки, предложенные на подтверждение и
// последние события автоторговли.
type ordersResp struct {
	Manual     bool            `json:"manual"` // подтверждать заявки вручную
	Short      bool            `json:"short"`  // разрешена маржинальная торговля (шорты)
	Live       bool            `json:"live"`
	TradeOn    bool            `json:"tradeOn"`    // автоторговля запущена (--trade)
	MarketOpen bool            `json:"marketOpen"` // биржа MOEX сейчас в торговые часы
	Status     string          `json:"status"`     // почему заявки (не) создаются
	Pending    []*PendingOrder `json:"pending"`    // предложенные (ждут подтверждения)
	Orders     []*orderView    `json:"orders"`     // заявки сессии + связка с портфелем
	Recent     []broker.Entry  `json:"recent"`     // последние события журнала
}

// orderView — заявка в блоке «Заявки и автоторговля»: к полям PendingOrder (в т.ч.
// дата создания Created) добавляются средняя цена тикера в портфеле (PfAvg) и дельта
// между ценой заявки и портфельной ценой (DeltaTotal = (цена − портфель) × кол-во),
// чтобы видеть, дороже или дешевле текущей позиции выставляется заявка.
type orderView struct {
	*PendingOrder
	PfAvg      float64 `json:"pfAvg,omitempty"`      // средняя цена покупки тикера в портфеле
	DeltaTotal float64 `json:"deltaTotal,omitempty"` // дельта общей суммы (цена заявки − портфель) × кол-во
	DeltaPct   float64 `json:"deltaPct,omitempty"`   // относительная дельта к портфельной цене, %
}

// enrichOrders добавляет каждой заявке связку с портфелем: среднюю цену тикера и
// дельту общей суммы. Если тикера нет в портфеле или цена неизвестна — поля отсутствуют.
func enrichOrders(orders []*PendingOrder, positions []Position) []*orderView {
	out := make([]*orderView, 0, len(orders))
	for _, p := range orders {
		v := &orderView{PendingOrder: p}
		if p.Price > 0 {
			avg := avgFor(positions, p.Ticker)
			if avg > 0 {
				v.PfAvg = avg
				v.DeltaTotal = (p.Price - avg) * float64(p.Shares)
				v.DeltaPct = (p.Price/avg - 1) * 100
			}
		}
		out = append(out, v)
	}
	return out
}

// tradeStatus — человекочитаемое резюме, почему сейчас не создаются заявки
// (или что автоторговля готова). Собирается из наличия движка, состояния рынка
// и рискового движка, чтобы UI не выглядел «багом», когда сигналы есть, а заявок нет.
func tradeStatus(eng *Engine, marketOpen bool) string {
	switch {
	case eng == nil:
		return "автоторговля не запущена — добавьте --trade, чтобы заявки создавались"
	case !marketOpen:
		return "рынок закрыт — покупки только в торговые часы МСК 10:00–18:50"
	case eng.RiskState().Halted:
		return "пауза по риску: " + eng.RiskState().HaltReason
	case eng.Manual():
		return "режим «вручную»: сигналы создают «предложенные» заявки — подтверждайте их в этой карточке"
	default:
		return "автоторговля готова: заявки по сигналам будут создаваться"
	}
}

// riskResp — состояние рискового движка для карточки «Риски» в UI.
type riskResp struct {
	Halted       bool    `json:"halted"` // робот остановлен до конца дня
	Reason       string  `json:"reason,omitempty"`
	ErrHalted    bool    `json:"errHalted"`           // пауза новых входов из-за ошибок заявок
	ErrReason    string  `json:"errReason,omitempty"` // причина паузы входов по ошибкам
	DayPnL       float64 `json:"dayPnl"`              // дневная просадка/прибыль, доля
	MaxDailyLoss float64 `json:"maxDailyLoss"`
	MaxPosShare  float64 `json:"maxPosShare"`
	PerTradeRisk float64 `json:"perTradeRisk"`
	Intraday     bool    `json:"intraday"`               // включён внутридневной режим
	IntradayNote string  `json:"intradayNote,omitempty"` // человекочитаемая строка режима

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
		Halted:       st.Halted,
		Reason:       st.HaltReason,
		ErrHalted:    eh,
		ErrReason:    eReason,
		DayPnL:       st.DayPnL,
		MaxDailyLoss: cfg.MaxDailyLoss,
		MaxPosShare:  cfg.MaxPosShare,
		PerTradeRisk: cfg.PerTradeRisk,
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

// ---- Сводка рынка и подготовка заявок (/api/market) ----

// marketBreadth — широта рынка: сколько бумаг на покупку/продажу/держание.
type marketBreadth struct {
	Buy   int `json:"buy"`
	Sell  int `json:"sell"`
	Hold  int `json:"hold"`
	Total int `json:"total"`
}

// marketVol — сводные характеристики волатильности, %.
type marketVol struct {
	Avg     float64 `json:"avg"`     // средняя реализованная волатильность по бумагам
	Max     float64 `json:"max"`     // максимальная
	MostVol string  `json:"mostVol"` // тикер с максимальной волатильностью
}

// prepResp — подготовка заявки по одной бумаге в реальном времени: что движок
// собирается сделать и на какой стадии (готова / ждёт / причина пропуска).
type prepResp struct {
	Ticker     string  `json:"ticker"`
	Name       string  `json:"name"`
	Action     string  `json:"action"` // купить | продать | держать
	Stage      string  `json:"stage"`  // готова / набюдение / причина пропуска
	Ready      bool    `json:"ready"`  // готова ли заявка к исполнению сейчас
	Score      float64 `json:"score"`  // композитный балл силы [-1,1]
	Signal     string  `json:"signal"` // ПОКУПАТЬ | ПРОДАВАТЬ | НЕ ТОРГОВАТЬ
	Regime     string  `json:"regime,omitempty"`
	Vol        float64 `json:"vol,omitempty"` // волатильность, %
	BuyLimit   float64 `json:"buyLimit,omitempty"`
	SellLimit  float64 `json:"sellLimit,omitempty"`
	StopLoss   float64 `json:"stopLoss,omitempty"`
	TakeProfit float64 `json:"takeProfit,omitempty"`
	BuyBudget  float64 `json:"buyBudget,omitempty"`
	Reason     string  `json:"reason,omitempty"`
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

// marketSummary агрегирует котировки в сводку рынка и список подготовки заявок.
// eng может быть nil (web-режим без автоторговли) — тогда гейты движка не
// учитываются, карточка работает по котировкам и свободному капиталу.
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
			StopLoss: q.StopLoss, TakeProfit: q.TakeProfit, BuyBudget: q.BuyBudget, Reason: q.Reason}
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
			if q.Held <= 0 {
				p.Stage = "не в портфеле"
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

func (d *dashboard) apiOrdersHandler(w http.ResponseWriter, r *http.Request) {
	open := d.marketOpen()
	resp := ordersResp{Live: d.liveBroker(), MarketOpen: open, Status: tradeStatus(d.eng, open)}
	if d.eng != nil {
		resp.TradeOn = true
		resp.Manual = d.eng.Manual()
		resp.Short = d.eng.ShortEnabled()
		resp.Pending = d.eng.PendingOrders()
		// Новейшие заявки — сверху; исполненные старше минуты скрываем из списка
		// (в памяти движка и в журнале они остаются — просто не отдаются в UI).
		var positions []Position
		if d.pf != nil {
			positions = d.pf.Snapshot()
		}
		resp.Orders = enrichOrders(recentOrders(d.eng.Orders(), time.Now()), positions)
	}
	if d.jn != nil {
		resp.Recent = cleanEvents(d.jn.Snapshot(), 25)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

// recentOrders готовит список заявок для веб-блока «Заявки и автоторговля»: новейшие
// созданные — сверху, а исполненные старше минуты скрываются из списка (лента заявок в
// памяти движка и журнале не теряется). Отсчёт минуты после исполнения идёт от
// таймстампа изменения статуса (Updated), а не создания — лимитная заявка может висеть
// «в работе» долго и исполниться позже.
// cleanEvents готовит последние n «жизненных» событий журнала для чистой ленты в UI:
// пропускает спамовые записи об ошибках отклонения заявок (код 30034 и т.п.), которые
// повторяются каждый цикл и засоряли блок «Заявки». Жизненные события — создание,
// исполнение и отмена (в т.ч. снятые застарелые и по кнопке «Очистить в работе») —
// остаются видны. Консоль и журнал journal.json фиксируют всё без фильтра.
// Возвращаются в обратном хронологическом порядке (самые новые — первыми).
func cleanEvents(j []broker.Entry, n int) []broker.Entry {
	out := make([]broker.Entry, 0, len(j))
	for _, e := range j {
		if e.Status == statusError {
			continue
		}
		out = append(out, e)
	}
	if n < len(out) {
		out = out[len(out)-n:]
	}
	// Самое новое событие — в начало ленты UI.
	for i, k := 0, len(out)-1; i < k; i, k = i+1, k-1 {
		out[i], out[k] = out[k], out[i]
	}
	return out
}

func recentOrders(orders []*PendingOrder, now time.Time) []*PendingOrder {
	sorted := make([]*PendingOrder, len(orders))
	copy(sorted, orders)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Created.After(sorted[j].Created)
	})
	cutoff := now.Add(-time.Minute)
	out := make([]*PendingOrder, 0, len(sorted))
	for _, p := range sorted {
		if p.Status == statusFilled && p.Updated.Before(cutoff) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// apiModeHandler — переключает режим исполнения (вручную / автоматически).
func (d *dashboard) apiModeHandler(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Manual bool `json:"manual"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "неверный JSON", http.StatusBadRequest)
		return
	}
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	d.eng.SetManual(in.Manual)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// apiShortHandler — включает/выключает маржинальную торговлю (шорты).
func (d *dashboard) apiShortHandler(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Short bool `json:"short"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "неверный JSON", http.StatusBadRequest)
		return
	}
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	d.eng.SetShort(in.Short)
	// У «бумажного» брокера шорт разрешается и в локальном портфеле, иначе pf.Sell
	// отвергнет продажу без позиции вопреки включённому переключателю.
	if d.pf != nil {
		d.pf.SetShort(in.Short)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// apiOrderConfirmHandler — подтверждает и исполняет предложенную заявку.
func (d *dashboard) apiOrderConfirmHandler(w http.ResponseWriter, r *http.Request) {
	d.handleOrderAction(w, r, false)
}

// apiOrderCancelHandler — отменяет предложенную заявку.
func (d *dashboard) apiOrderCancelHandler(w http.ResponseWriter, r *http.Request) {
	d.handleOrderAction(w, r, true)
}

// apiOrderClearHandler — отменяет все заявки «в работе», ещё не исполненные (кнопка
// «Очистить»). Неудачно снятые остаются в списке и вернутся в отчёте cancelled < всех.
func (d *dashboard) apiOrderClearHandler(w http.ResponseWriter, r *http.Request) {
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	n, _ := d.eng.CancelAllWorking()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":true,"cancelled":%d}`, n)))
}

func (d *dashboard) handleOrderAction(w http.ResponseWriter, r *http.Request, cancel bool) {
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.ID == "" {
		http.Error(w, "нужен id заявки", http.StatusBadRequest)
		return
	}
	var err error
	if cancel {
		err = d.eng.Cancel(in.ID)
	} else {
		err = d.eng.Confirm(d.ctx, in.ID)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// modelRec — текущая рекомендация нейросети по одной бумаге.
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
	if d.eng == nil {
		return nil
	}
	return d.eng.Model()
}

// apiModelHandler — «Машинное обучение и рекомендации»: что выучила нейросеть,
// сколько данных проанализировала, насколько точны её рекомендации и что она
// рекомендует в текущий момент по каждой бумаге.
func (d *dashboard) apiModelHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	an := d.modelAnalyzer()
	resp := modelResp{Enabled: an != nil && an.Enabled()}

	tradesList, _ := tradesRange(d.tr)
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

// apiModelLearnHandler — принудительный запуск самообучения нейросети на всей
// накопленной истории сделок (дообучение + пересчёт статистики). В отличие от
// «Аналитики» модель обучается на данных ВСЕХ аккаунтов (d.allTr), чтобы общие
// веса учитывали общий опыт; при отсутствии allTr — на сделки аккаунта d.tr.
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

// newsAnalyzer возвращает анализатор новостного фона: напрямую подключённый к
// дашборду, либо через движок (nil, если анализатор не включён).
func (d *dashboard) newsAnalyzer() *news.Analyzer {
	if d.newsAn != nil {
		return d.newsAn
	}
	if d.eng != nil {
		return d.eng.NewsAnalyzer()
	}
	return nil
}

// newsRec — новостной фон одной бумаги для панели.
type newsRec struct {
	Ticker    string  `json:"ticker"`
	Sector    string  `json:"sector,omitempty"`
	Sentiment float64 `json:"sentiment"` // -1..1 по новостям
	Count     int     `json:"count"`     // сколько свежих новостей по бумаге
	Score     float64 `json:"score"`     // текущий балл рекомендации
	Effect    string  `json:"effect"`
}

// newsResp — ответ блока «Новостной фон».
type newsResp struct {
	Enabled bool      `json:"enabled"`
	Info    news.Info `json:"info"`
	Recs    []newsRec `json:"recs"`
}

// apiNewsHandler отдаёт снимок анализатора новостного фона для панели «Новостной фон».
func (d *dashboard) apiNewsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	an := d.newsAnalyzer()
	resp := newsResp{Enabled: an != nil && an.Enabled()}

	tradesList, _ := tradesRange(d.tr)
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

// tradesRange удобный доступ к сделкам хранилища (пусто, если хранилища нет).
func tradesRange(tr *trades.Store) ([]trades.Trade, error) {
	if tr == nil {
		return nil, nil
	}
	return tr.All()
}

// parseRange разбирает параметры from/to (YYYY-MM-DD, необязательные) из запроса.
func parseRange(r *http.Request) (from, to time.Time) {
	if v := r.URL.Query().Get("from"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02", v, risk.MSK); err == nil {
			from = t
		}
	}
	if v := r.URL.Query().Get("to"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02", v, risk.MSK); err == nil {
			// «to» — эксклюзивная верхняя граница: берём следующий день.
			to = t.AddDate(0, 0, 1)
		}
	}
	return
}

// analyticsResp — ответ страницы «Аналитика»: период, сводка, equity, группы, сделки.
type analyticsResp struct {
	Summary trades.Summary       `json:"summary"`
	Equity  []trades.EquityPoint `json:"equity"`
	Groups  []trades.Group       `json:"groups"`
	Trades  []trades.Trade       `json:"trades"`
	Deposit float64              `json:"deposit"`
}

func (d *dashboard) apiAnalyticsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if d.tr == nil {
		http.Error(w, "хранилище сделок не подключено (запустите с --trade и --data)", http.StatusNotFound)
		return
	}
	from, to := parseRange(r)
	tr, err := d.tr.Range(from, to)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	group := r.URL.Query().Get("group")
	if group == "" {
		group = "ticker"
	}
	resp := analyticsResp{
		Summary: trades.SummaryTrades(tr),
		Equity:  trades.Equity(tr, d.analyticsDeposit()),
		Groups:  trades.GroupTrades(tr, group),
		Trades:  tr,
		Deposit: d.analyticsDeposit(),
	}
	// Фильтр по тикеру для таблицы сделок.
	if tk := r.URL.Query().Get("ticker"); tk != "" {
		filtered := resp.Trades[:0]
		for _, t := range resp.Trades {
			if t.Ticker == tk {
				filtered = append(filtered, t)
			}
		}
		resp.Trades = filtered
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// analyticsDeposit — базовый депозит для кривой equity: из движка, иначе из портфеля.
func (d *dashboard) analyticsDeposit() float64 {
	if d.pf != nil {
		return d.pf.GetDeposit()
	}
	return 0
}

func (d *dashboard) apiAnalyticsTradesHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if d.tr == nil {
		http.Error(w, "хранилище сделок не подключено", http.StatusNotFound)
		return
	}
	from, to := parseRange(r)
	tr, err := d.tr.Range(from, to)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if tk := r.URL.Query().Get("ticker"); tk != "" {
		filtered := tr[:0]
		for _, t := range tr {
			if t.Ticker == tk {
				filtered = append(filtered, t)
			}
		}
		tr = filtered
	}
	_ = json.NewEncoder(w).Encode(tr)
}

// handler строит корневой http.Handler дашборда со всеми маршрутами и статикой.
// Используется и web-режимом (--web), и графической оболочкой (--gui): единая
// точка регистрации «контроллеров» REST-API и раздачи webui/*.
func (d *dashboard) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", d.indexHandler)
	mux.HandleFunc("/analytics", d.analyticsHandler)
	mux.HandleFunc("/docs", d.docsHandler)
	// Статика: Bootstrap-ассеты и пользовательский CSS (отдаются с /assets/...).
	sub, err := fs.Sub(assetsFS, "webui/assets")
	if err == nil {
		mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(sub))))
	}
	mux.HandleFunc("/assets/custom.css", func(w http.ResponseWriter, r *http.Request) {
		noStore(w)
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write([]byte(customCSS))
	})
	mux.HandleFunc("/api/analytics", d.apiAnalyticsHandler)
	mux.HandleFunc("/api/analytics/trades", d.apiAnalyticsTradesHandler)
	mux.HandleFunc("/api/model", d.apiModelHandler)
	mux.HandleFunc("/api/model/learn", d.apiModelLearnHandler)
	mux.HandleFunc("/api/news", d.apiNewsHandler)
	mux.HandleFunc("/api/quotes", d.apiQuotesHandler)
	mux.HandleFunc("/api/portfolio", d.apiPortfolioHandler)
	mux.HandleFunc("/api/history", d.apiHistoryHandler)
	mux.HandleFunc("/api/deposit", d.apiPostHandler(d.handleDeposit))
	mux.HandleFunc("/api/buy", d.apiPostHandler(d.handleBuy))
	mux.HandleFunc("/api/sell", d.apiPostHandler(d.handleSell))
	mux.HandleFunc("/api/sell/quick", d.apiPostHandler(d.handleQuickSell))
	mux.HandleFunc("/api/broker", d.apiBrokerStatusHandler)
	mux.HandleFunc("/api/risk", d.apiRiskHandler)
	mux.HandleFunc("/api/market", d.apiMarketHandler)
	mux.HandleFunc("/api/orders", d.apiOrdersHandler)
	mux.HandleFunc("/api/orders/confirm", d.apiOrderConfirmHandler)
	mux.HandleFunc("/api/orders/cancel", d.apiOrderCancelHandler)
	mux.HandleFunc("/api/orders/clear", d.apiOrderClearHandler)
	mux.HandleFunc("/api/mode", d.apiModeHandler)
	mux.HandleFunc("/api/short", d.apiShortHandler)
	mux.HandleFunc("/api/stream", d.apiStreamHandler) // SSE: real-time торговля/рекомендации
	mux.HandleFunc("/metrics", d.metricsHandler)      // Prometheus: метрики сделок
	return mux
}

// runWeb запускает HTTP-сервер дашборда до завершения ctx.
func runWeb(ctx context.Context, d *dashboard) {
	d.ctx = ctx
	go d.refreshLoop(ctx)
	d.startRealtime(ctx) // SSE-поток status/quote/trade

	fmt.Printf("%sWeb-дашборд запущен%s\n", colorYellow, colorReset)
	fmt.Printf("Откройте в браузере:   http://%s\n", d.addr)
	fmt.Printf("Бумаг в списке: %d | интервал свечи: %d мин | опрос каждые %d с\n",
		len(d.stocks), d.interval, int(d.refresh.Seconds()))
	fmt.Printf("Портфель: %s\n", d.pf.path)

	srv := &http.Server{Addr: d.addr, Handler: d.handler()}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
