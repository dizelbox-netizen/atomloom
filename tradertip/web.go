package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/broker"
	"tradertip/internal/model"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

// historyRanges — набор горизонтов для всплывающего графика и рекомендации
// по сроку покупки. Каждый задаёт интервал свечи (минуты) и глубину истории (дней).

var historyRanges = []struct {
	Name     string
	Interval int
	Days     int
}{
	{"5м", 5, 5},      // 5-минутные свечи за ~неделю (основной график наведения)
	{"1ч", 1, 1},      // минутные свечи за день
	{"1д", 60, 2},     // часовые за ~2 дня
	{"1н", 1440, 90},  // дневные за ~90 дней
	{"1г", 1440, 400}, // дневные за ~1.3 года
}

type histPoint struct {
	T     int64   `json:"t"`
	Open  float64 `json:"open,omitempty"`
	High  float64 `json:"high,omitempty"`
	Low   float64 `json:"low,omitempty"`
	Close float64 `json:"close"`
	Vol   float64 `json:"vol,omitempty"`
}

type histSeries struct {
	VolumeUnit string             `json:"volumeUnit,omitempty"`
	DataIssue  string             `json:"dataIssue,omitempty"`
	Points     []histPoint        `json:"points"`
	Score      float64            `json:"score"`
	Signal     strategy.Signal    `json:"signal"`
	Comps      map[string]float64 `json:"comps,omitempty"`
	Strats     []float64          `json:"strats,omitempty"`
	// Trades — отметки сделок (покупка/продажа) ТОЛЬКО за видимый период этого горизонта
	// (вход/выход в пределах его окна свечей), а не за фиксированные 5 дней. NTrades —
	// число закрытых сделок в этом окне.
	Trades  []histMarker `json:"trades,omitempty"`
	NTrades int          `json:"nTrades,omitempty"`
}

// histMarker — отметка сделки на графике: где была покупка или продажа.
// Side: "покупка" | "продажа" (для шорта направление инвертировано).
type histMarker struct {
	T     int64   `json:"t"`
	Price float64 `json:"price"`
	Side  string  `json:"side"`
}

type histResp struct {
	Ticker string                `json:"ticker"`
	Day    string                `json:"day,omitempty"`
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

const sidebarMarker = "<!--SIDEBAR-->"

func pageWithSidebar(page string) string {
	if !strings.Contains(page, sidebarMarker) {
		return page
	}
	return strings.Replace(page, sidebarMarker, sidebarHTML, 1)
}

func (d *dashboard) renderPage(page string) string {
	if d.preview {
		if main := strings.Index(page, "<main "); main >= 0 {
			if end := strings.IndexByte(page[main:], '>'); end >= 0 {
				start := main + end + 1
				notice := "Предпросмотр на архивных данных. Доступен просмотр."
				if d.previewPublicHistory {
					notice = "Ценовые графики обновляются по данным MOEX ISS."
				}
				if d.previewPublicHistory && (d.previewPublicMarket || d.previewQuoteFeed != nil) {
					notice = "Карта и ценовые графики обновляются по данным MOEX ISS."
				}
				if d.previewPublicHistory {
					if d.ai != nil || d.ai2 != nil {
						notice += " Для расчётов ИИ используется архив."
					} else {
						notice += " Для расчётов ИИ нужна копия архива моделей."
					}
					notice += " Режим просмотра."
				}
				page = page[:start] + `<aside id="previewNotice" class="alert alert-secondary small mt-2" role="status">` + notice + `</aside>` + page[start:]
			}
		}
	}
	return pageWithSidebar(page)
}

//go:embed webui/custom.css
var customCSS string

//go:embed webui/assets
var assetsFS embed.FS

const defaultDashboardAddr = "127.0.0.1:18080"

// dashboard хранит актуальный снимок анализов по всем бумагам и портфель,
// раздаёт их через HTTP. Фоновый цикл опрашивает MOEX для всего списка параллельно.
type dashboard struct {
	preview                       bool
	previewPublicHistory          bool
	previewPublicMarket           bool
	previewQuoteFeed              *dashboardQuoteFeed
	proactiveStartupIssue         string                // frozen rejected source; file edits do not clear the runtime hold
	researchRoot                  string                // optional repository root for read-only research artifacts
	researchReportPath            string                // read-only sanitized research export
	researchArchiveSource         researchArchiveSource // separate, pinned read-only evidence catalogue
	researchExecutionReviewSource researchArchiveSource // separate review; never replaces experiment status
	researchLotReviewSource       researchArchiveSource // conditional daily-parameter comparison only
	researchPriceReviewSource     researchArchiveSource // exact saved price/tick review, separate from status

	submissionInspectionMu sync.Mutex
	sandboxBookReadMu      sync.Mutex
	stocks                 []Stock
	mapPrices              map[string]marketMapPrice    // under mu, display observations only
	lastMarketCalculations map[string]marketCalculation // under mu, display only
	marketMap              marketMapFeed
	sandboxCycleQuotes     chan sandboxQuoteSnapshot // set before launch, one producer and one dashboard consumer
	m5RangeJournal         *m5RangeJournal
	sandboxORB             *sandboxORBFeed
	client                 CandleSource
	// histClient — отдельный источник для графика истории (/api/history). НЕ разделяет
	// rate-limiter с циклом опроса: иначе при опросе всех бумаг каждые --refresh секунд
	// запрос истории «голодает» в общей очереди и окно графика не заполняется.
	// nil → используется d.client.
	histClient CandleSource
	ind        interface{} // стратегия: legacy (ряд цен) или свечная (OHLC+объём)
	pf         *Portfolio

	// Брокер, журнал и движок автоторговли (nil, если автоторговля не включена).
	br               broker.Broker
	jn               *broker.Journal
	eng              *Engine
	tr               *trades.Store // хранилище сделок запущенного аккаунта для «Аналитики» (nil — недоступна)
	allTr            *trades.Store // хранилище сделок ВСЕХ аккаунтов для обучения модели (nil — fallback на tr)
	modelAn          *model.Analyzer
	sandboxObservers *sandboxDashboardObservers

	accountReadMu sync.Mutex
	accountRead   *dashboardAccountRead

	account string // идентификатор счёта --account, с которым работает программа

	// ai — ИИ-модуль (Блоки 4/5): рекомендации и страница отчёта /ai-strategy
	// (nil, если модуль выключен флагом --ai-strategy).
	ai                   *aistrat.AIStrategy
	aiChartArchive       *aistrat.AIStrategy // verified archived parameters, chart access only
	aiChartResearch      *aistrat.ResearchChartForecast
	aiClassifierResearch *aistrat.ResearchClassifier
	aiChartSchedule      chartScheduleHistory

	// tune — провайдер контура самонастройки (страница /auto-tune; nil —
	// страница работает в офлайн-режиме над файлами данных). tuneDataDir —
	// корень data/ (enriched-архив, tune-live.json, журнал); tuneBases —
	// флаговые дефолты движка (база офлайн-инструментов).
	tune            *tune.LiveProvider
	tuneDataDir     string
	optMarket       optimizerMarketInputs
	optArchive      *optimizerArchive
	optArchiveIssue string
	optMu           sync.Mutex
	optJob          *optJob
	grid            *gridJob     // фоновый грид-перебор «Подобрать сейчас» (tune_grid_web.go)
	check           *checkCfgJob // фоновая проверка текущей конфигурации (tune_checkcfg.go)
	mine            *mineJob     // фоновый майнинг прибыльных ячеек (tune_mine.go)
	behJobMu        sync.Mutex
	behPaths        *behaviorPaths
	behStartup      *startupBehaviorConfiguration
	behJob          *behaviorJob // фоновое исследование поведения бумаг (behavior_web.go)
	tuneBases       tune.Bases

	// chartCacheMu / chartCache / chartRefreshing — кэш ГОТОВЫХ aiTickerForecast для блока
	// «Рынок · подготовка заявок» (/api/ai-strategy/forecasts) со stale-while-revalidate:
	// сбор баров дня (чтение файла + индикаторы), сделок и позиций дорог, а запрос идёт на
	// каждый 5-секундный опрос для всех бумаг. Ключ "день|тикер", TTL chartCacheTTL;
	// chartRefreshing — single-flight фонового освежения (одна горутина на ключ).
	chartCacheMu           sync.Mutex
	chartCache             map[string]aiTickerCacheItem
	chartRefreshing        map[string]bool
	chartTrajectoryMu      sync.Mutex
	forecastCache          forecastDayCache
	chartTrajectoryHistory map[string]chartTrajectoryHistory

	// agentOrdMu / agentOrdRecent — дедупликация агентских ордеров через
	// /api/agent/order: тот же тикер+сторона в окне 120 с отклоняется как
	// дубль (инцидент 19.10.2026 dup-probe: 5 входов исполнены дважды,
	// −3314 ₽). Движковая dedupeWorking ловит только заявки «в работе» —
	// мгновенно исполненный дубль ей не виден.
	agentOrdMu     sync.Mutex
	agentOrdRecent map[string]time.Time

	refresh    time.Duration
	interval   int
	history    int
	trendBars  int     // трендовый фильтр новых покупок (SMA(N)), 0 — выключен
	htfBars    int     // старший таймфрейм (MTF): SMA(N) по дневным закрытиям, 0 — выключен
	minStopPct float64 // нижняя граница стопа (пол), доля цены
	inverseVol bool    // риск-парити: распределять капитал обратно волатильности
	marketGate bool    // ограничивать входы торговыми часами МСК (выкл. при --intraday=false)
	buyBuf     float64
	sellBuf    float64
	addr       string
	ctx        context.Context

	mu          sync.RWMutex
	quotes      []Quote
	freeCapital float64

	histMu           sync.Mutex
	histCache        map[string]histEntry
	histPending      map[string]chan struct{}
	brokerChartCache map[string]*brokerChartRead

	// Реальное время: SSE-хаб для "/api/stream" и счётчик реализованного P/L сессии
	// для "/metrics" (nil/выключено — если дашборд не создавался).
	hub *realtimeHub
	mtr *sessionMetrics

	snapPath string // файл снапшота дашборда ("", если персистентность выключена)
	// snapCache — сериализованные байты последней записанной записи снапшота:
	// Сохранение сравнивает с ними и пропускает запись без изменений.
	snapCache []byte
	ai2       *AI2 // прогнозы python-ансамбля ИИ2 (predictions.json), nil — выключен
}

func newDashboard(stocks []Stock, client CandleSource, ind interface{}, pf *Portfolio,
	br broker.Broker, jn *broker.Journal, eng *Engine, account string, refreshSec, interval, history, trendBars, htfBars int, minStopPct float64, inverseVol, marketGate bool, buyBuf, sellBuf float64, addr string) *dashboard {
	d := &dashboard{
		stocks:          stocks,
		client:          client,
		ind:             ind,
		pf:              pf,
		br:              br,
		jn:              jn,
		eng:             eng,
		account:         account,
		refresh:         time.Duration(refreshSec) * time.Second,
		interval:        interval,
		history:         history,
		trendBars:       trendBars,
		htfBars:         htfBars,
		minStopPct:      minStopPct,
		inverseVol:      inverseVol,
		marketGate:      marketGate,
		buyBuf:          buyBuf,
		sellBuf:         sellBuf,
		addr:            addr,
		histCache:       make(map[string]histEntry),
		chartCache:      make(map[string]aiTickerCacheItem),
		chartRefreshing: make(map[string]bool),
	}
	// Сразу отдаем пустые карточки по рабочему списку: /api/quotes не будет ждать
	// первого цикла загрузки, а карта рынка покажет состояние “данные обновляются”.
	quotes := make([]Quote, len(stocks))
	for i, st := range stocks {
		quotes[i] = Quote{Ticker: st.Ticker, Name: st.Name, Sector: st.Sector}
	}
	d.quotes = quotes
	d.hub = newRealtimeHub()
	d.mtr = &sessionMetrics{}
	return d
}

func (d *dashboard) SetSnapshotPath(path string) { d.snapPath = path }

// SetModel подключает самообучаемый анализатор сделок напрямую. Это нужно и в
// web-режиме без --trade: анализатор создается по --model, но движка в этом режиме нет.
func (d *dashboard) SetModel(an *model.Analyzer) { d.modelAn = an }

// SetHistoryClient подключает отдельный клиент для /api/history (не конкурирующий
// за rate-limiter с циклом опроса). nil — история ходит через основной d.client.
func (d *dashboard) SetHistoryClient(c CandleSource) { d.histClient = c }

// historyClient возвращает источник истории: отдельный, если он задан, иначе основной.
func (d *dashboard) historyClient() CandleSource {
	if d.histClient != nil {
		return d.histClient
	}
	return d.client
}

func (d *dashboard) LoadSnapshot() {
	now := time.Now()
	if d.snapPath != "" && d.marketMap.client != nil {
		if err := d.marketMap.restore(filepath.Join(filepath.Dir(d.snapPath), "market-map-v1.json"), d.tradingStocks(), now); err != nil {
			log.Printf("[market-map] восстановление среза MOEX: %v", err)
		}
	}
	s, err := LoadSnapshot(d.snapPath)
	if err != nil {
		log.Printf("[web] восстановление снапшота: %v", err)
		return
	}
	if s == nil {
		return
	}
	cycleOnly := d.sandboxCycleQuotes != nil
	prices := make(map[string]marketMapPrice, len(d.stocks))
	for _, stock := range d.stocks {
		if price, ok := s.MapPrices[stock.Ticker]; ok && price.validAt(now, cycleOnly) {
			prices[stock.Ticker] = price
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.mapPrices = prices
	legacyCalculations := marketCalculationsAt(s.Quotes, now)
	d.lastMarketCalculations = make(map[string]marketCalculation, len(d.stocks))
	for _, stock := range d.stocks {
		if calc, ok := s.MarketCalculations[stock.Ticker]; ok && calc.validAt(now) {
			d.lastMarketCalculations[stock.Ticker] = calc
		}
		if calc, ok := legacyCalculations[stock.Ticker]; ok {
			d.lastMarketCalculations[stock.Ticker] = newerMarketCalculation(d.lastMarketCalculations[stock.Ticker], calc)
		}
	}
	if cycleOnly {
		return // Sandbox trading quotes and budgets come from completed cycles.
	}
	// Строим восстановленную карту ровно под ТЕКУЩИЙ рабочий список бумаг, а не
	// под снапшот «как есть»: список могли дополнить/изменить после сохранения
	// снапшота (например, расширить с 80 до 112). По знакомым тикерам сохраняем
	// уже рассчитанные поля (цена/балл/индикаторы), по новым — пустую карточку,
	// которую первый цикл заполнит свежими свечами.
	restored := make(map[string]Quote, len(s.Quotes))
	for _, q := range s.Quotes {
		restored[q.Ticker] = q
	}
	quotes := make([]Quote, len(d.stocks))
	for i, st := range d.stocks {
		if q, ok := restored[st.Ticker]; ok {
			quotes[i] = q
		} else {
			quotes[i] = Quote{Ticker: st.Ticker, Name: st.Name, Sector: st.Sector}
		}
	}
	d.quotes = quotes
	d.freeCapital = s.FreeCapital
	debugf("[персистентность] снапшот дашборда восстановлен: %d котировок (рабочий список — %d), свободный капитал %.0f (карта покажет данные до первого цикла)",
		len(quotes), len(d.stocks), s.FreeCapital)
}

// brokerStatusResp — состояние брокера/автоторговли для панели в UI.
type brokerStatusResp struct {
	RetrievedAt   time.Time         `json:"retrievedAt"`
	ValidUntil    time.Time         `json:"validUntil"`
	Valuation     string            `json:"valuation"`
	Mode          string            `json:"mode"` // "disconnected" или "broker" (tinkoff)
	Name          string            `json:"name"`
	Account       string            `json:"account,omitempty"`
	LaunchAccount string            `json:"launchAccount,omitempty"` // --account запущенной программы
	Balance       float64           `json:"balance"`
	MarketValue   float64           `json:"marketValue"` // стоимость счёта «по рынку»: свободные + рыночная стоимость позиций
	Cash          float64           `json:"cash"`
	BlockedCash   float64           `json:"blockedCash"`
	AvailableCash float64           `json:"availableCash"`
	Positions     []broker.Position `json:"positions"`
	Journal       []broker.Entry    `json:"journal"`
	Error         string            `json:"error,omitempty"`
}

func (d *dashboard) apiBrokerStatusHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	noStore(w)
	observation, err := d.readDashboardAccount(r.Context(), dashboardAccountPoll(r))
	if err != nil {
		writeAccountUnavailable(w)
		return
	}
	snapshot := observation.snapshot
	resp := brokerStatusResp{Mode: "broker", Name: d.br.Name(), LaunchAccount: d.account,
		Account: snapshot.AccountID, Balance: snapshot.Equity, MarketValue: snapshot.Equity,
		Cash: snapshot.Cash, BlockedCash: snapshot.BlockedCash, AvailableCash: snapshot.AvailableCash,
		Positions: snapshot.Positions, RetrievedAt: snapshot.RetrievedAt, Valuation: snapshot.Valuation,
		ValidUntil: snapshot.RetrievedAt.Add(broker.AccountSnapshotTTL)}
	if d.jn != nil {
		resp.Journal = d.jn.Snapshot()
		for i := range resp.Journal {
			entry := &resp.Journal[i]
			// Older working and rejected entries stored the planned fill and fee.
			// Preserve the journal on disk and hide those estimates in the account view.
			if entry.Status == statusWorking || entry.Status == statusError {
				entry.FillPrice, entry.Commission, entry.CommissionSource = 0, 0, ""
			}
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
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
	_, _ = w.Write([]byte(d.renderPage(indexHTML)))
}

func (d *dashboard) SetTradesStore(s *trades.Store) { d.tr = s }

// SetAI2 подключает хранилище прогнозов python-ансамбля ИИ2 (nil — выключен):
// розовая линия ИИ2-прогноз на графиках и данные стратегии «ИИ2-модуль».
func (d *dashboard) SetAI2(a *AI2) { d.ai2 = a }

func (d *dashboard) SetAllTradesStore(s *trades.Store) { d.allTr = s }

func (d *dashboard) analyticsHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(d.renderPage(analyticsHTML)))
}

// docsHandler отдаёт встроенную страницу «Документация» (статический технический
// справочник по всем подсистемам программы).
func (d *dashboard) docsHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(d.renderPage(docsHTML)))
}

func (d *dashboard) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", d.indexHandler)
	// An older server must not answer an unregistered API request with the HTML dashboard.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		noStore(w)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Метод API отсутствует в этой версии панели"})
	})
	mux.HandleFunc("/analytics", d.analyticsHandler)
	mux.HandleFunc("/research", d.researchPageHandler)
	mux.HandleFunc("/api/research", d.apiResearchHandler)
	mux.HandleFunc("/api/research/forward-collection", d.apiResearchForwardCollection)
	mux.HandleFunc("/api/research/archive", d.apiResearchArchiveHandler)
	mux.HandleFunc("/api/research/activity", d.apiResearchActivityHandler)
	mux.HandleFunc("/api/research/quotes", d.apiResearchQuotesHandler)
	mux.HandleFunc("/api/research/sandbox-book", d.apiResearchSandboxBookHandler)
	mux.HandleFunc("/api/research/sandbox-orb", d.apiSandboxORB)
	mux.HandleFunc("/api/research/sandbox-orb/archive", d.apiSandboxORBArchive)
	mux.HandleFunc("/api/research/rejected-entry-outcomes", d.apiRejectedEntryOutcomes)
	mux.HandleFunc("/api/research/prospective-quality", d.apiResearchProspectiveQualityHandler)
	mux.HandleFunc("/api/research/m5-range", d.apiResearchM5RangeHandler)
	mux.HandleFunc("/api/research/ai2-range", d.apiResearchAI2RangeHandler)
	mux.HandleFunc("/api/research/classifier", d.apiResearchClassifierHandler)
	mux.HandleFunc("/docs", d.docsHandler)
	mux.HandleFunc("/ai-strategy", d.aiStrategyPageHandler)
	mux.HandleFunc("/ai-forecast", d.aiForecastPageHandler)
	mux.HandleFunc("/auto-tune", d.autoTunePageHandler)
	mux.HandleFunc("/proactive", d.proactivePageHandler)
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
	// Serve graphs with the scripts from the same release as their HTML.
	for _, name := range []string{"ai_model_state.js", "ai_forecast.js", "forecast_history.js", "auto_tune.js", "candles.js", "price_history.js", "market_map.js", "cycle_decision.js"} {
		name := name
		mux.HandleFunc("/assets/"+name, func(w http.ResponseWriter, r *http.Request) {
			noStore(w)
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			b, err := assetsFS.ReadFile("webui/assets/" + name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(b)
		})
	}
	mux.HandleFunc("/api/stocks", d.apiStocksHandler)
	mux.HandleFunc("/api/analytics", d.apiAnalyticsHandler)
	mux.HandleFunc("/api/analytics/trades", d.apiAnalyticsTradesHandler)
	mux.HandleFunc("/api/model", d.apiModelHandler)
	mux.HandleFunc("/api/model/learn", d.apiModelLearnHandler)
	mux.HandleFunc("/api/quotes", d.apiQuotesHandler)
	mux.HandleFunc("/api/portfolio", d.apiPortfolioHandler)
	mux.HandleFunc("/api/history", d.apiHistoryHandler)
	mux.HandleFunc("/api/deposit", d.apiPostHandler(d.handleDeposit))
	mux.HandleFunc("/api/buy", d.apiPostHandler(d.handleBuy))
	mux.HandleFunc("/api/buy/constraints", d.apiBuyConstraintsHandler)
	mux.HandleFunc("/api/sell", d.apiPostHandler(d.handleSell))
	mux.HandleFunc("/api/sell/quick", d.apiPostHandler(d.handleQuickSell))
	mux.HandleFunc("/api/positions/reduce", d.apiPostHandler(d.handleReducePosition))
	mux.HandleFunc("/api/accounting/reconcile-quantity", d.apiPostHandler(d.handleReconcileQuantity))
	mux.HandleFunc("/api/accounting/reconcile-adaptive-attribution", d.apiPostHandler(d.handleReconcileAdaptiveAttribution))
	mux.HandleFunc("/api/accounting/reconcile-startup-read", d.apiPostHandler(d.handleReconcileStartupRead))
	mux.HandleFunc("/api/accounting/verify-imported-quantity", d.apiPostHandler(d.handleVerifyImportedQuantity))
	mux.HandleFunc("/api/broker", d.apiBrokerStatusHandler)
	mux.HandleFunc("/api/risk", d.apiRiskHandler)
	mux.HandleFunc("/api/adaptive", d.apiAdaptiveHandler)
	mux.HandleFunc("/api/adaptive/unblock", d.apiAdaptiveUnblockHandler)
	mux.HandleFunc("/api/market", d.apiMarketHandler)
	mux.HandleFunc("/api/market-map", d.apiMarketMapHandler)
	mux.HandleFunc("/api/orders", d.apiOrdersHandler)
	mux.HandleFunc("/api/reconciliation/day-orders", d.apiSandboxDayOrders)
	mux.HandleFunc("/api/reconciliation/submissions", d.apiSubmissionInspectionHandler)
	mux.HandleFunc("/api/orders/confirm", d.apiOrderConfirmHandler)
	mux.HandleFunc("/api/orders/cancel", d.apiOrderCancelHandler)
	// API ИИ-агента (web_agent.go): данные для решений + исполнение с атрибуцией.
	mux.HandleFunc("/api/agent/universe", d.agentUniverseHandler)
	mux.HandleFunc("/api/agent/market", d.agentMarketHandler)
	mux.HandleFunc("/api/agent/positions", d.agentPositionsHandler)
	mux.HandleFunc("/api/agent/orders", d.agentOrdersHandler)
	mux.HandleFunc("/api/agent/stock", d.agentStockHandler)
	mux.HandleFunc("/api/agent/candles", d.agentCandlesHandler)
	mux.HandleFunc("/api/agent/history", d.agentHistoryHandler)
	mux.HandleFunc("/api/agent/my-stats", d.agentMyStatsHandler)
	mux.HandleFunc("/api/agent/state", d.agentStateHandler)
	mux.HandleFunc("/api/agent/doc", d.agentDocHandler)
	mux.HandleFunc("/api/agent/precheck", wrapBodyPost(d.agentPrecheckBody))
	mux.HandleFunc("/api/agent/order", wrapBodyPost(d.agentOrderBody))
	mux.HandleFunc("/api/agent/protect", wrapBodyPost(d.agentProtectBody))
	mux.HandleFunc("/api/orders/clear", d.apiOrderClearHandler)
	mux.HandleFunc("/api/mode", d.apiModeHandler)
	// Контур самонастройки (страница /auto-tune).
	mux.HandleFunc("/api/tune/state", d.apiTuneStateHandler)
	mux.HandleFunc("/api/tune/rejected-policy", d.apiScheduledRejectedPolicy)
	mux.HandleFunc("/api/tune/mode", d.apiTuneModeHandler)
	mux.HandleFunc("/api/tune/rollback", d.apiTuneRollbackHandler)
	mux.HandleFunc("/api/tune/enrich", d.apiTuneEnrichHandler)
	mux.HandleFunc("/api/tune/report", d.apiTuneReportHandler)
	mux.HandleFunc("/api/tune/replay", d.apiTuneReplayHandler)
	mux.HandleFunc("/api/tune/night", d.apiTuneNightHandler)
	mux.HandleFunc("/api/tune/meta", d.apiTuneMetaHandler)
	mux.HandleFunc("/api/tune/branchmine", d.apiTuneBranchMineHandler)
	mux.HandleFunc("/api/tune/journal", d.apiTuneJournalHandler)
	// Фоновый грид-перебор «Подобрать сейчас» (tune_grid_web.go).
	mux.HandleFunc("/api/tune/grid", d.apiTuneGridStartHandler)
	mux.HandleFunc("/api/tune/grid/state", d.apiTuneGridStateHandler)
	mux.HandleFunc("/api/tune/grid/cancel", d.apiTuneGridCancelHandler)
	mux.HandleFunc("/api/tune/grid/apply", d.apiTuneGridApplyHandler)
	// Слоёный оптимизатор (06.10.2026): слои TPE/ГА + walk-forward + профили.
	mux.HandleFunc("/api/tune/opt", d.apiTuneOptStartHandler)
	mux.HandleFunc("/api/tune/opt/state", d.apiTuneOptStateHandler)
	mux.HandleFunc("/api/tune/opt/retry", d.apiTuneOptRetryHandler)
	mux.HandleFunc("/api/tune/opt/runs", d.apiTuneOptRunsHandler)
	mux.HandleFunc("/api/tune/opt/cancel", d.apiTuneOptCancelHandler)
	mux.HandleFunc("/api/tune/opt/cfg", d.apiTuneOptCfgHandler)
	mux.HandleFunc("/api/tune/opt/apply", d.apiTuneOptApplyHandler)
	// Проверка текущей применённой конфигурации на эмуляции (tune_checkcfg.go).
	mux.HandleFunc("/api/tune/check", d.apiTuneCheckStartHandler)
	mux.HandleFunc("/api/tune/check/state", d.apiTuneCheckStateHandler)
	mux.HandleFunc("/api/tune/check/cancel", d.apiTuneCheckCancelHandler)
	// Майнинг прибыльных ячеек контекста (tune_mine.go).
	mux.HandleFunc("/api/tune/mine", d.apiTuneMineStartHandler)
	mux.HandleFunc("/api/tune/mine/state", d.apiTuneMineStateHandler)
	mux.HandleFunc("/api/tune/mine/cancel", d.apiTuneMineCancelHandler)
	// Проактивный контур (страница /proactive): состояние модуля, конфиг,
	// последний A/B-отчёт с вердиктом и реестр веток.
	mux.HandleFunc("/api/proactive/state", d.apiProactiveStateHandler)
	// Поведенческий слой (страница /proactive, блок «Поведение бумаг»):
	// запуск/отмена/состояние фонового исследования 10-летнего поведения.
	mux.HandleFunc("/api/behavior/study", d.apiBehaviorStartHandler)
	mux.HandleFunc("/api/behavior/cancel", d.apiBehaviorCancelHandler)
	mux.HandleFunc("/api/behavior/state", d.apiBehaviorStateHandler)
	mux.HandleFunc("/api/startup", d.apiStartupHandler)
	mux.HandleFunc("/api/execution/status", d.apiExecutionStatusHandler)
	mux.HandleFunc("/api/execution/configuration", d.apiExecutionConfigurationHandler)
	mux.HandleFunc("/api/execution/profile", d.apiCandidateProfileHandler)
	mux.HandleFunc("/api/behavior/runtime", d.apiBehaviorRuntimeHandler)
	mux.HandleFunc("/api/ai-strategy", d.apiAIStrategyHandler)
	mux.HandleFunc("/api/ai-strategy/forecasts", d.apiAIForecastsHandler)    // пачка прогнозов графика (блок рынка)
	mux.HandleFunc("/api/ai-strategy/forecast-at", d.apiAIForecastAtHandler) // прогноз на точку времени at (ИИ-прогноз)
	mux.HandleFunc("/api/ai-strategy/retrain", d.aiStrategyRetrainHandler)   // POST: переразметить raw и переобучить
	mux.HandleFunc("/api/short", d.apiShortHandler)
	mux.HandleFunc("/api/stream", d.apiStreamHandler) // SSE: real-time торговля/рекомендации
	mux.HandleFunc("/metrics", d.metricsHandler)      // Prometheus: метрики сделок
	if d.preview {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-TraderTip-Mode", "dashboard-preview")
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				noStore(w)
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "В предпросмотре доступен просмотр данных.", http.StatusMethodNotAllowed)
				return
			}
			mux.ServeHTTP(w, r)
		})
	}
	return protectDashboardMutations(mux)
}

func runWeb(ctx context.Context, d *dashboard, trade func(context.Context)) error {
	listener, err := net.Listen("tcp", d.addr)
	if err != nil {
		return err
	}

	fmt.Printf("%sWeb-дашборд запущен%s\n", colorYellow, colorReset)
	fmt.Printf("Откройте в браузере:   http://%s\n", listener.Addr())
	if d.preview {
		fmt.Printf("Панель просмотра · бумаг в списке %d\n", len(d.stocks))
		if d.previewPublicHistory {
			fmt.Println("Свечи для графиков загружаются из MOEX ISS.")
		}
	} else {
		fmt.Printf("Бумаг в списке: %d | интервал свечи: %d мин | опрос каждые %d с\n",
			len(d.stocks), d.interval, int(d.refresh.Seconds()))
		fmt.Printf("Портфель: %s\n", d.pf.path)
	}
	return serveDashboard(ctx, d, listener, trade)
}

// Join the trade loop before the caller closes its stores and decision log.
func serveDashboard(ctx context.Context, d *dashboard, listener net.Listener, trade func(context.Context)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d.ctx = ctx
	var workers sync.WaitGroup
	start := func(run func()) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			run()
		}()
	}
	if trade != nil {
		start(func() { trade(ctx) })
	}
	if !d.preview || d.previewPublicMarket {
		start(func() { d.refreshLoop(ctx) })
	} else if d.client != nil {
		start(func() { d.refreshOnce(ctx) })
	}
	d.startRealtime(ctx)
	srv := &http.Server{
		Handler:           d.handler(),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	shutdown := make(chan error, 1)
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		err := srv.Shutdown(shutdownCtx)
		if err != nil {
			_ = srv.Close()
		}
		shutdown <- err
	}()
	err := srv.Serve(listener)
	cancel()
	shutdownErr := <-shutdown
	workers.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return shutdownErr
	}
	return err
}

// startupInfo — компактный срез параметров запуска, связанных со слоем исполнения
// (execution layer) и ключевыми гейтами входа. Отдаётся фронтенду GET /api/startup
// для цветной строки статуса в веб-интерфейсе (dup консольного отчёта из main.go).
type startupInfo struct {
	AccountMode string  `json:"accountMode"`
	Enabled     bool    `json:"enabled"`     // движок автоторговли запущен (--trade); иначе строку скрыть
	ExecLayer   bool    `json:"execLayer"`   // включён ли слой наблюдения (exec-confirm/hold > 0)
	ExecConfirm int     `json:"execConfirm"` // сколько циклов подряд решение держится от decide()
	ExecHold    string  `json:"execHold"`    // минимальное время наблюдения до исполнения
	ExecMode    string  `json:"execMode"`    // auto / manual (текущий режим исполнения)
	LivePrice   bool    `json:"livePrice"`   // дотаскивать лимитную цену до живой котировки
	MaxOrderErr int     `json:"maxOrderErr"` // пауза новых входов после N ошибок размещения (0 — выкл)
	OrderErrCd  string  `json:"orderErrCd"`  // кулдаун паузы входов после ошибок
	Short       bool    `json:"short"`       // маржа/шорты разрешены
	MinScore    float64 `json:"minScore"`    // минимальный балл входа (min-score)
	MinStopPct  float64 `json:"minStopPct"`  // нижняя граница стопа (пол), доля цены
}

// apiStartupHandler — GET /api/startup: параметры слоя исполнения и ключевых гейтов.
// Работает и без автоторговли (выключенный движок → пустой/выключенный статус).
func (d *dashboard) apiStartupHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	noStore(w)
	info := startupInfo{}
	if d.eng != nil {
		cfg := d.eng.cfg
		layer := cfg.ExecConfirm > 0 && cfg.ExecHold > 0
		info = startupInfo{
			Enabled:     true,
			ExecLayer:   layer,
			ExecConfirm: cfg.ExecConfirm,
			ExecHold:    cfg.ExecHold.String(),
			ExecMode:    "auto",
			LivePrice:   cfg.LivePrice,
			MaxOrderErr: cfg.MaxOrderErrors,
			OrderErrCd:  cfg.OrderErrorCooldown.String(),
			Short:       cfg.Short,
			MinScore:    cfg.MinEntryScore,
			MinStopPct:  cfg.MinStopPct,
		}
		if d.eng.isManual() {
			info.ExecMode = "manual"
		}
	}
	info.AccountMode = "unknown"
	switch environment := executionEnvironment(d.br); environment {
	case "DISCONNECTED":
		info.AccountMode = "disconnected"
	case "SANDBOX", "LIVE":
		selected := submissionAccountSHA256(d.br)
		if selected != "" && (d.account == "" || selected == adaptiveSourceHash([]byte(d.account))) {
			info.AccountMode = strings.ToLower(environment)
		}
	}
	_ = json.NewEncoder(w).Encode(info)
}
