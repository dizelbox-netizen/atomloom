package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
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
	Points []histPoint        `json:"points"`
	Score  float64            `json:"score"`
	Signal strategy.Signal    `json:"signal"`
	Comps  map[string]float64 `json:"comps,omitempty"`
	Strats []float64          `json:"strats,omitempty"`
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

//go:embed webui/custom.css
var customCSS string

//go:embed webui/assets
var assetsFS embed.FS

// dashboard хранит актуальный снимок анализов по всем бумагам и портфель,
// раздаёт их через HTTP. Фоновый цикл опрашивает MOEX для всего списка параллельно.
type dashboard struct {
	stocks []Stock
	client CandleSource
	// histClient — отдельный источник для графика истории (/api/history). НЕ разделяет
	// rate-limiter с циклом опроса: иначе при опросе всех бумаг каждые --refresh секунд
	// запрос истории «голодает» в общей очереди и окно графика не заполняется.
	// nil → используется d.client.
	histClient CandleSource
	ind        interface{} // стратегия: legacy (ряд цен) или свечная (OHLC+объём)
	pf         *Portfolio

	// Брокер, журнал и движок автоторговли (nil, если автоторговля не включена).
	br      broker.Broker
	jn      *broker.Journal
	eng     *Engine
	tr      *trades.Store // хранилище сделок запущенного аккаунта для «Аналитики» (nil — недоступна)
	allTr   *trades.Store // хранилище сделок ВСЕХ аккаунтов для обучения модели (nil — fallback на tr)
	modelAn *model.Analyzer

	account string // идентификатор счёта --account, с которым работает программа

	// ai — ИИ-модуль (Блоки 4/5): рекомендации и страница отчёта /ai-strategy
	// (nil, если модуль выключен флагом --ai-strategy).
	ai *aistrat.AIStrategy

	// tune — провайдер контура самонастройки (страница /auto-tune; nil —
	// страница работает в офлайн-режиме над файлами данных). tuneDataDir —
	// корень data/ (enriched-архив, tune-live.json, журнал); tuneBases —
	// флаговые дефолты движка (база офлайн-инструментов).
	tune        *tune.LiveProvider
	tuneDataDir string
	optMu       sync.Mutex
	optJob      *optJob
	grid        *gridJob     // фоновый грид-перебор «Подобрать сейчас» (tune_grid_web.go)
	check       *checkCfgJob // фоновая проверка текущей конфигурации (tune_checkcfg.go)
	mine        *mineJob     // фоновый майнинг прибыльных ячеек (tune_mine.go)
	behJob      *behaviorJob // фоновое исследование поведения бумаг (behavior_web.go)
	tuneBases   tune.Bases

	// chartCacheMu / chartCache / chartRefreshing — кэш ГОТОВЫХ aiTickerForecast для блока
	// «Рынок · подготовка заявок» (/api/ai-strategy/forecasts) со stale-while-revalidate:
	// сбор баров дня (чтение файла + индикаторы), сделок и позиций дорог, а запрос идёт на
	// каждый 5-секундный опрос для всех бумаг. Ключ "день|тикер", TTL chartCacheTTL;
	// chartRefreshing — single-flight фонового освежения (одна горутина на ключ).
	chartCacheMu    sync.Mutex
	chartCache      map[string]aiTickerCacheItem
	chartRefreshing map[string]bool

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

	histMu    sync.Mutex
	histCache map[string]histEntry

	// Реальное время: SSE-хаб для "/api/stream" и счётчик реализованного P/L сессии
	// для "/metrics" (nil/выключено — если дашборд не создавался).
	hub *realtimeHub
	mtr *sessionMetrics

	snapPath string // файл снапшота дашборда ("", если персистентность выключена)
	// snapCache — сериализованные байты последней записанной записи снапшота:
	// SaveSnapshotIfChanged сравнивает с ними и пропускает запись без изменений.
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
	s, err := LoadSnapshot(d.snapPath)
	if err != nil {
		log.Printf("[web] восстановление снапшота: %v", err)
		return
	}
	if s == nil {
		return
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
	d.mu.Lock()
	d.quotes = quotes
	d.freeCapital = s.FreeCapital
	d.mu.Unlock()
	debugf("[персистентность] снапшот дашборда восстановлен: %d котировок (рабочий список — %d), свободный капитал %.0f (карта покажет данные до первого цикла)",
		len(quotes), len(d.stocks), s.FreeCapital)
}

// brokerStatusResp — состояние брокера/автоторговли для панели в UI.
type brokerStatusResp struct {
	Mode          string            `json:"mode"` // "local" (бумажный) или "broker" (tinkoff)
	Name          string            `json:"name"`
	Account       string            `json:"account,omitempty"`
	LaunchAccount string            `json:"launchAccount,omitempty"` // --account запущенной программы
	Balance       float64           `json:"balance"`
	MarketValue   float64           `json:"marketValue"` // стоимость счёта «по рынку»: свободные + рыночная стоимость позиций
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
		// «Баланс» показываем как полный депозит счёта: свободные средства +
		// вложенные в позиции (по цене покупки) + зарезервированные активными
		// заявками. Не по рыночной стоимости: она волатильна и при недоступной
		// текущей котировке занижает баланс, хотя сам счёт в плюсе.
		var ps []broker.Position
		if p, err := d.br.Positions(); err == nil {
			ps = p // порядок: сначала позиции — для расчёта вложенных средств
		} else if resp.Error == "" {
			resp.Error = err.Error()
		}
		if bal, err := d.br.Balance(); err == nil {
			balance := bal // свободные средства
			// Вложенные: для лонгов — сумма покупки (кол-во × средняя цена входа),
			// для шортов — залоговая маржа (стоимость позиции / плечо).
			for _, p := range ps {
				switch {
				case p.Qty > 0:
					balance += float64(p.Qty) * p.AvgPrice
				case p.Qty < 0:
					balance += -float64(p.Qty) * p.AvgPrice / d.engLeverage()
				}
			}
			// Зарезервированные активными покупками и маржой активных шортов.
			if d.eng != nil {
				balance += d.eng.Reserved()
			}
			resp.Balance = balance
			// «По рынку» — полная стоимость счёта по текущим котировкам
			// (свободные + рыночная стоимость позиций). Разница с депозитом —
			// нереализованная прибыль/убыток портфеля.
			resp.MarketValue = bal + d.positionMarketValue(ps)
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

func (d *dashboard) SetTradesStore(s *trades.Store) { d.tr = s }

// SetAI2 подключает хранилище прогнозов python-ансамбля ИИ2 (nil — выключен):
// розовая линия ИИ2-прогноз на графиках и данные стратегии «ИИ2-модуль».
func (d *dashboard) SetAI2(a *AI2) { d.ai2 = a }

func (d *dashboard) SetAllTradesStore(s *trades.Store) { d.allTr = s }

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

func (d *dashboard) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", d.indexHandler)
	mux.HandleFunc("/analytics", d.analyticsHandler)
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
	// Собственный JS приложения отдаётся без кэширования: браузер иначе держит старую
	// копию (embed.FS не даёт Last-Modified для 304), и правки графика не доходят до
	// пользователя без ручного ?v=-бампа во всех шаблонах (розовая линия /ai-forecast).
	mux.HandleFunc("/assets/ai_forecast.js", func(w http.ResponseWriter, r *http.Request) {
		noStore(w)
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		b, err := assetsFS.ReadFile("webui/assets/ai_forecast.js")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	})
	// JS страницы /auto-tune — тоже без кэша (правки должны доходить без ?v=-бампов).
	mux.HandleFunc("/assets/auto_tune.js", func(w http.ResponseWriter, r *http.Request) {
		noStore(w)
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		b, err := assetsFS.ReadFile("webui/assets/auto_tune.js")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	})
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
	mux.HandleFunc("/api/sell", d.apiPostHandler(d.handleSell))
	mux.HandleFunc("/api/sell/quick", d.apiPostHandler(d.handleQuickSell))
	mux.HandleFunc("/api/broker", d.apiBrokerStatusHandler)
	mux.HandleFunc("/api/risk", d.apiRiskHandler)
	mux.HandleFunc("/api/adaptive", d.apiAdaptiveHandler)
	mux.HandleFunc("/api/adaptive/unblock", d.apiAdaptiveUnblockHandler)
	mux.HandleFunc("/api/market", d.apiMarketHandler)
	mux.HandleFunc("/api/orders", d.apiOrdersHandler)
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
	mux.HandleFunc("/api/ai-strategy", d.apiAIStrategyHandler)
	mux.HandleFunc("/api/ai-strategy/forecasts", d.apiAIForecastsHandler)    // пачка прогнозов графика (блок рынка)
	mux.HandleFunc("/api/ai-strategy/forecast-at", d.apiAIForecastAtHandler) // прогноз на точку времени at (ИИ-прогноз)
	mux.HandleFunc("/api/ai-strategy/retrain", d.aiStrategyRetrainHandler)   // POST: переразметить raw и переобучить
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

	srv := &http.Server{
		Addr:              d.addr,
		Handler:           d.handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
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

// startupInfo — компактный срез параметров запуска, связанных со слоем исполнения
// (execution layer) и ключевыми гейтами входа. Отдаётся фронтенду GET /api/startup
// для цветной строки статуса в веб-интерфейсе (dup консольного отчёта из main.go).
type startupInfo struct {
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
	_ = json.NewEncoder(w).Encode(info)
}
