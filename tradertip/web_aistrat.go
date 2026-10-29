package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
)

// ai2PlanFrom — свинг-план по пути ИИ2 (точки с source="ai2"): те же маркеры вход/выход,
// что у жёлтой «ИИ-прогноз», но построенные по розовому пути python-ансамбля.
func ai2PlanFrom(fc []AI2Point) *aistrat.ForecastTradePlan {
	if len(fc) < 4 {
		return nil
	}
	pts := make([]aistrat.ForecastPoint, len(fc))
	for i, p := range fc {
		pts[i] = aistrat.ForecastPoint{Time: p.Time.Format(time.RFC3339), Price: p.Price}
	}
	return aistrat.ForecastTradePlanFromAI2(pts)
}

// concatPlanPoints — для ОТРИСОВКИ: добавляет точки плана ИИ2 к точкам жёлтого плана
// (в отличие от mergePlans выборки «один из», маркеры обоих источников видны вместе).
func concatPlanPoints(base, extra *aistrat.ForecastTradePlan) *aistrat.ForecastTradePlan {
	if extra == nil || extra.Signal == "HOLD" || extra.Signal == "" || len(extra.Points) == 0 {
		return base
	}
	if base == nil || base.Signal == "HOLD" || base.Signal == "" {
		return extra
	}
	base.Points = append(base.Points, extra.Points...)
	return base
}

// web_aistrat.go — страница и API ИИ-модуля (Блоки 4/5/6).
//
// Страница /ai-strategy оформлена как полноценный шаблон webui/ai_strategy.html
// (по образцу webui/analytics.html): общий сайдбар (шаблон sidebar.html),
// dark-hero-шапка, тот же Bootstrap/custom.css. Данные — инлайн-SVG-график цены
// за день с зелёными маркерами оптимальных точек входа и красными — выхода,
// таблица рекомендаций и состояние модели — рендерит JS из /api/ai-strategy.
//
// API: /api/ai-strategy?ticker=X&day=YYYY-MM-DD → JSON.
//
//go:embed webui/ai_strategy.html
var aiStrategyFS embed.FS

//go:embed webui/ai_forecast.html
var aiForecastFS embed.FS

// SetAI подключает ИИ-модуль к дашборду (nil — JS покажет «ИИ-модуль выключен»).
func (d *dashboard) SetAI(ai *aistrat.AIStrategy) { d.ai = ai }

// tradingStocks возвращает рабочий список акций, по которым идёт торговля
// (тикер + имя). Используется страницей ИИ-модуля для выпадающего списка акций.
func (d *dashboard) tradingStocks() []Stock {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]Stock, len(d.stocks))
	copy(out, d.stocks)
	return out
}

// aiStrategyPageHandler отдаёт встроенную страницу отчёта ИИ-модуля.
func (d *dashboard) aiStrategyPageHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	b, err := aiStrategyFS.ReadFile("webui/ai_strategy.html")
	if err != nil {
		http.Error(w, "шаблон не найден", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write([]byte(pageWithSidebar(string(b))))
}

// aiForecastPageHandler отдаёт страницу «ИИ-прогноз» (график прогноза акции на точку
// времени + ползунок). Оформлена как ai_strategy.html: общий сайдбар, dark-hero-шапка.
func (d *dashboard) aiForecastPageHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	b, err := aiForecastFS.ReadFile("webui/ai_forecast.html")
	if err != nil {
		http.Error(w, "шаблон не найден", http.StatusInternalServerError)
		return
	}
	_, _ = w.Write([]byte(pageWithSidebar(string(b))))
}

// apiAIStrategyHandler — JSON-ответ для страницы: рекомендации + метрики + точки.
func (d *dashboard) apiAIStrategyHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	noStore(w)
	if d.ai == nil {
		_, _ = w.Write([]byte(`{"enabled":false}`))
		return
	}
	ticker := r.URL.Query().Get("ticker")
	dayStr := r.URL.Query().Get("day")
	if dayStr == "" {
		// «Сегодня» — по ТОРГОВОМУ МСК-дню, а не по локальной таймзоне процесса: график
		// нового дня перерисовывается сразу после МСК-полуночи, а не ждёт смены локальной
		// даты (иначе блок «Рынок · подготовка заявок» сутки показывает вчерашний день).
		dayStr = time.Now().In(risk.MSK).Format("2006-01-02")
	}
	day, _ := time.Parse("2006-01-02", dayStr)
	resp := struct {
		Enabled            bool                     `json:"enabled"`
		Info               aistrat.ModelInfo        `json:"info"`
		Recommendations    []aistrat.Recommendation `json:"recommendations"`
		Stocks             []Stock                  `json:"stocks"`                       // весь рабочий список акций, по которым идёт торговля
		AvailableDays      []string                 `json:"available_days,omitempty"`     // даты с сырыми данными по выбранной акции
		Bars               []aistrat.BarRecord      `json:"bars,omitempty"`               // все бары дня по тикеру (для линии цены)
		Points             []aistrat.LabeledBar     `json:"points,omitempty"`             // размеченные BUY/SELL точки
		Forecast           []aistrat.ForecastPoint  `json:"forecast,omitempty"`           // прогноз цены на оставшуюся часть сессии (жёлтая линия)
		Forecast2          []AI2Point               `json:"forecast2,omitempty"`          // прогноз ИИ2 (python-ансамбль, розовая линия)
		Forecast3          []AI2Point               `json:"forecast3,omitempty"`          // консенсус «ИИ + ИИ2» (циановая линия)
		ForecastDivergence float64                  `json:"forecastDivergence,omitempty"` // среднее расхождение моделей, п.п.
		AI2Rec             *AI2Rec                  `json:"ai2,omitempty"`                // направление/уверенность ИИ2
		TickerAI           aiTickerConsensus        `json:"tickerAI,omitempty"`           // сводный ИИ по выбранной акции (все нейросети)
		Day                string                   `json:"day"`
		Ticker             string                   `json:"ticker"`
	}{
		Enabled:         true,
		Info:            d.ai.Info(),
		Recommendations: d.ai.Recommendations(),
		Stocks:          d.tradingStocks(),
		AvailableDays:   d.ai.AvailableDays(ticker),
		Bars:            d.ai.DayBars(day, ticker),
		Points:          d.ai.DayPoints(day, ticker),
		Forecast:        d.ai.Forecast(day, ticker),
		TickerAI:        d.aiTickerConsensus(day, ticker),
		Day:             dayStr,
		Ticker:          ticker,
	}
	// Прогноз ИИ2: путь будущих цен из predictions.json + метаданные рекомендации.
	// Якорь прогона статичен и к середине дня отстаёт от рынка — реплеим форму пути
	// на последний реальный бар запрошенного дня (чужой день — как есть, для реплея
	// формы на странице /ai-forecast).
	if d.ai2 != nil {
		if rec := d.ai2.RecommendationByTicker(ticker); rec != nil {
			r := *rec
			resp.AI2Rec = &r
			if bars := resp.Bars; len(bars) > 0 {
				last := bars[len(bars)-1]
				// График: свежий прогон — точный реплей, чужой день — перенос формы
				// на последний бар (ai2ChartForecast), иначе при застарелом прогоне
				// питона розовая линия и консенсус пропадают (уточнение 28.10).
				resp.Forecast2 = ai2ChartForecast(r.Forecast, last.Bar.Close, last.Bar.Time)
			} else {
				resp.Forecast2 = r.Forecast
			}
			// Консенсусная линия «ИИ + ИИ2» (третья, циановая) + метрика расхождения.
			if c := forecastConsensus(resp.Forecast, resp.Forecast2); c != nil {
				resp.Forecast3 = c.Points
				resp.ForecastDivergence = c.DivergencePct
			}
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// aiTickerConsensus — сводный результат всех нейросетей по одному тикеру:
// рекомендация ИИ-модуля (GBM), прогноз цены (forecast_net) и пер-тикерный сигнал
// движкового MLP сделок (Bias/Edge/ModelFactor), плюс итоговый комбинированный вердикт.
type aiTickerConsensus struct {
	Ticker   string                  `json:"ticker"`
	Model    *aistrat.Recommendation `json:"model,omitempty"` // aistrat GBM: BUY/SELL/HOLD + уверенность
	Forecast aiForecastSummary       `json:"forecast"`        // головной итог forecast_net
	Engine   aiEngineSignal          `json:"engine"`          // движковый MLP сделок
	Verdict  aiVerdict               `json:"verdict"`         // комбинированный вердикт всех сетей
}

// aiForecastSummary — сжатая сводка прогноза цены на день по выбранной акции.
type aiForecastSummary struct {
	Current   float64 `json:"current"`    // последняя реальная цена
	EndOfDay  float64 `json:"end_of_day"` // последняя прогнозная (≈ конец дня)
	ChangePct float64 `json:"change_pct"` // ожидаемое изменение к концу дня, %
	Direction string  `json:"direction"`  // "up"/"down"/"flat"
	RangeLow  float64 `json:"range_low"`  // минимум прогноза
	RangeHigh float64 `json:"range_high"` // максимум прогноза
	Points    int     `json:"points"`     // число точек прогноза
}

// aiEngineSignal — пер-тикерный сигнал движковой нейросети сделок.
type aiEngineSignal struct {
	Enabled     bool    `json:"enabled"`      // движковая модель включена и есть опыт
	Bias        float64 `json:"bias"`         // гибридное смещение рекомендации по тикеру [-1,1]
	Edge        float64 `json:"edge"`         // «чистая» оценка сети именно этого сетапа [-1,1]
	ModelFactor float64 `json:"model_factor"` // риск-ориентированный размер входа ~[0.25,1.5]
}

// aiVerdict — комбинированный вердикт всех нейросетей по выбранной акции.
type aiVerdict struct {
	Action   string  `json:"action"`   // BUY/SELL/HOLD по знаку суммы сигналов
	Strength float64 `json:"strength"` // сила согласия сетей в [0,1]
	Reason   string  `json:"reason"`   // человекочитаемое объяснение
}

// aiTickerConsensus собирает сводный результат всех нейросетей по одному тикеру
// (эийи handler /api/ai-strategy?ticker=…). Движковый сигнал берём из последних
// котировок дашборда (traceModel/traceEdge — уже посчитаны в refreshOnce), чтобы не
// пересобирать признаки модели.
func (d *dashboard) aiTickerConsensus(day time.Time, ticker string) aiTickerConsensus {
	c := aiTickerConsensus{Ticker: ticker}
	// 1) рекомендация ИИ-модуля (GBM).
	if rec := d.ai.RecommendationByTicker(ticker); rec != nil {
		r := *rec
		c.Model = &r
	}
	// 2) прогноз цены: текущая реальная цена (последний бар дня) + прогноз к концу дня.
	lastClose := 0.0
	for _, b := range d.ai.DayBars(day, ticker) {
		if b.Bar.Close > 0 {
			lastClose = b.Bar.Close // бары идут по возрастанию времени — остаётся последний
		}
	}
	fc := d.ai.Forecast(day, ticker)
	c.Forecast.Points = len(fc)
	if len(fc) > 0 {
		lo, hi := fc[0].Price, fc[0].Price
		for i := 1; i < len(fc); i++ {
			if fc[i].Price < lo {
				lo = fc[i].Price
			}
			if fc[i].Price > hi {
				hi = fc[i].Price
			}
		}
		c.Forecast.Current = lastClose
		c.Forecast.EndOfDay = fc[len(fc)-1].Price
		c.Forecast.RangeLow, c.Forecast.RangeHigh = lo, hi
		if lastClose > 0 {
			c.Forecast.ChangePct = (c.Forecast.EndOfDay/lastClose - 1) * 100
		}
		switch {
		case c.Forecast.ChangePct > 0.15:
			c.Forecast.Direction = "up"
		case c.Forecast.ChangePct < -0.15:
			c.Forecast.Direction = "down"
		default:
			c.Forecast.Direction = "flat"
		}
	}
	// 3) движковая нейросеть сделок: сигнал из последней котировки дашборда.
	if an := d.modelAnalyzer(); an != nil {
		c.Engine.Enabled = an.Enabled()
	}
	for _, q := range d.quotes {
		if q.Ticker != ticker {
			continue
		}
		c.Engine.Bias = q.traceModel
		c.Engine.Edge = q.traceEdge
		c.Engine.ModelFactor = q.ModelFactor
		if q.traceEdge != 0 || q.traceModel != 0 {
			c.Engine.Enabled = true
		}
		break
	}
	// 4) итоговый вердикт: суммируем согласованные сигналы сетей.
	c.Verdict = combineAIVerdict(c)
	return c
}

// combineAIVerdict сводит сигналы всех нейросетей по акции в один вердикт.
func combineAIVerdict(c aiTickerConsensus) aiVerdict {
	var score float64
	var reasons []string
	var strength float64

	// Вклад ИИ-модуля (GBM).
	if c.Model != nil && c.Model.Trained {
		switch c.Model.Action {
		case "BUY":
			score += c.Model.Confidence
			reasons = append(reasons, "ИИ: покупка (увер. "+pct(c.Model.Confidence)+")")
		case "SELL":
			score -= c.Model.Confidence
			reasons = append(reasons, "ИИ: продажа (увер. "+pct(c.Model.Confidence)+")")
		default:
			reasons = append(reasons, "ИИ: нейтрально")
		}
	}
	// Вклад прогноза цены (forecast_net).
	if c.Forecast.Points > 0 {
		switch c.Forecast.Direction {
		case "up":
			score += 0.5
			reasons = append(reasons, "прогноз: рост к "+fmt2(c.Forecast.EndOfDay))
		case "down":
			score -= 0.5
			reasons = append(reasons, "прогноз: снижение к "+fmt2(c.Forecast.EndOfDay))
		default:
			reasons = append(reasons, "прогноз: флэт")
		}
	}
	// Вклад движковой модели сделок (пер-тикерный Bias).
	if c.Engine.Enabled {
		if c.Engine.Bias > 0.15 {
			score += c.Engine.Bias
			reasons = append(reasons, "модель сделок: опытно +")
		} else if c.Engine.Bias < -0.15 {
			score += c.Engine.Bias
			reasons = append(reasons, "модель сделок: опытно −")
		}
	}

	act := "HOLD"
	if score > 0.25 {
		act = "BUY"
	} else if score < -0.25 {
		act = "SELL"
	}
	switch len(reasons) {
	case 0:
		reasons = append(reasons, "нет данных сетей")
	case 1, 2:
		// естественная запятая
	default:
		reasons[len(reasons)-1] = "и " + reasons[len(reasons)-1]
	}
	reason := strings.Join(reasons, ", ")
	// Сила согласия: нормируем |score| по числу источников.
	if score < 0 {
		strength = clampF32(-score / float64(minI(len(reasons), 3)))
	} else {
		strength = clampF32(score / float64(minI(len(reasons), 3)))
	}
	if strength > 1 {
		strength = 1
	}
	return aiVerdict{Action: act, Strength: strength, Reason: reason}
}

func pct(v float64) string { return fmt.Sprintf("%.0f%%", v*100) }
func fmt2(v float64) string {
	if v == 0 {
		return "0"
	}
	return fmt.Sprintf("%.2f", v)
}
func clampF32(v float64) float64 {
	if v > 1 {
		return 1
	}
	if v < 0 {
		return 0
	}
	return v
}
func minI(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// chartCacheTTL — срок жизни кэша ГОТОВЫХ aiTickerForecast для блока «Рынок · подготовка
// заявок» (см. dashboard.chartCache). Прогноз сам по себе кэшируется в aistrat (fcTTL), но
// сбор БАРОВ дня (DayBars — чтение файла тикера + индикаторы), сделок и позиций делался на
// каждый 5-секундный опрос для всех 112 бумаг без кэша. Короткий TTL убирает этот расход.
const chartCacheTTL = 15 * time.Second

// aiTickerCacheItem — запись кэша графика рынка: момент расчёта и готовый ответ по тикеру.
type aiTickerCacheItem struct {
	at time.Time
	f  aiTickerForecast
}

// aiLeanBar — компактный бар дня для графика рынка: время, цена закрытия и вектор
// 14 индикаторов. СОЗНАТЕЛЬНО НЕ несёт тяжёлых полей полной записи BarRecord
// (High/Low/Volume, ticker, выходы всех стратегий strats, повторяющийся indN):
// иначе пачка прогнозов по 15 тикерам раздувалась до десятков МБ и блок «Рынок»
// долго висел на «загрузка» — batch-запрос стоял на await ДО отрисовки строк.
type aiLeanBar struct {
	T   string    `json:"t"`   // время бара в RFC 3339 (JS toMin считывает HH:MM)
	C   float64   `json:"c"`   // цена закрытия
	Ind []float64 `json:"ind"` // 14 индикаторов, порядок см. internal/aistrat/indicators.go
}

// aiTickerForecast — бары + прогноз графика дня для одного тикера (для блока «Рынок»).
// Bars — компактные aiLeanBar; имена индикаторов (IndN) отдаём ОДИН раз на тикер,
// а не на каждом баре, чтобы не дублировать и не раздувать ответ. Plan — найденные
// по прогнозной кривой точки входа/выхода (стратегия «ИИ-прогноз»).
type aiTickerForecast struct {
	Bars     []aiLeanBar                `json:"bars,omitempty"`     // реальные бары дня (синяя линия)
	IndN     []string                   `json:"indN,omitempty"`     // имена 14 индикаторов (для сетки графиков)
	Forecast []aistrat.ForecastPoint    `json:"forecast,omitempty"` // прогноз ИИ на остаток сессии (жёлтая линия)
	Plan     *aistrat.ForecastTradePlan `json:"plan,omitempty"`     // точки входа/выхода «ИИ-прогноз»
	// Forecast2 — путь прогноза python-ансамбля ИИ2 («ИИ2-прогноз») на гор. баров
	// (розовая пунктирная линия на тех же графиках, что и жёлтый ИИ-прогноз).
	Forecast2 []AI2Point `json:"forecast2,omitempty"`
	// Forecast3 — консенсусная линия «ИИ + ИИ2» (web_forecast_consensus.go): агрегат
	// двух прогнозов в относительных доходностях с обратно-дисперсионными весами по
	// ширине конусов (циановая линия на графиках). ForecastDivergence — среднее
	// расхождение моделей в п.п. доходности (большое = верить нельзя ни той, ни другой).
	Forecast3          []AI2Point `json:"forecast3,omitempty"`
	ForecastDivergence float64    `json:"forecastDivergence,omitempty"`
	AI2Rec             *AI2Rec    `json:"ai2,omitempty"` // направление/уверенность/ожид. доходность ИИ2
	// Trades — фактически совершённые сегодня сделки по тикеру (покупка/продажа с ценой
	// и временем), чтобы на графике подготовки заявок было видно, ГДЕ реально вошли/вышли.
	Trades []histMarker `json:"trades,omitempty"` // реальные входы/выходы позиций
	Day    string       `json:"day"`
	// DayShown — реальная дата, по которой показаны данные, когда запрошенный день (обычно
	// «сегодня») ещё не имеет собранных баров (сбор не начался / рынок закрыт). Тогда график
	// отдаёт ближайший прошлый день, чтобы не выглядеть пустым; UI подписывает фактическую дату.
	DayShown string `json:"dayShown,omitempty"`
	Ticker   string `json:"ticker"`
}

// apiAIForecastsHandler — JSON прогнозов графика для ПАЧКИ тикеров за один запрос
// (использует блок «Рынок · подготовка заявок», чтобы не слать N запросов каждые 5с):
//
//	?tickers=SBER,GAZP&day=YYYY-MM-DD → { enabled, day, forecasts:{<ticker>:{bars,indN,forecast}} }
//
// Точки BUY/SELL в пачке не отдаём (для рынка достаточно линии цены + прогноза —
// разметка дня тяжелее и здесь не нужна). Бары ужимаем до aiLeanBar, чтобы пачка
// оставалась лёгкой (см. aiLeanBar).
func (d *dashboard) apiAIForecastsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	noStore(w)
	dayStr := r.URL.Query().Get("day")
	if dayStr == "" {
		// «Сегодня» — по ТОРГОВОМУ МСК-дню, а не по локальной таймзоне процесса: график
		// нового дня перерисовывается сразу после МСК-полуночи, а не ждёт смены локальной
		// даты (иначе блок «Рынок · подготовка заявок» сутки показывает вчерашний день).
		dayStr = time.Now().In(risk.MSK).Format("2006-01-02")
	}
	day, _ := time.Parse("2006-01-02", dayStr)
	resp := struct {
		Enabled   bool                        `json:"enabled"`
		Day       string                      `json:"day"`
		Forecasts map[string]aiTickerForecast `json:"forecasts"`
	}{
		Enabled:   d.ai != nil,
		Day:       dayStr,
		Forecasts: map[string]aiTickerForecast{},
	}
	if d.ai != nil {
		for _, t := range strings.Split(r.URL.Query().Get("tickers"), ",") {
			t = strings.TrimSpace(t)
			if t == "" {
				continue
			}
			resp.Forecasts[t] = d.aiTickerForecastCached(day, t)
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// aiTickerForecastCached — готовый набор «бары + прогноз + план + сделки» по тикеру для блока
// «Рынок · подготовка заявок», ПОЛНОСТЬЮ неблокирующий (stale-while-revalidate). Сбор бара
// (DayBars — чтение файла дня + индикаторы), сделок и позиций относительно дорог и звался бы
// по 5-секундному опросу для всех ~112 бумаг. Чтобы график РАЗ И НАВСЕГДА не «зависал» на
// холодном расчёте всех тикеров в одном запросе, метод:
//   - сразу отдаёт свежий кэш (chartCacheTTL) — либо устаревший, не пересчитывая синхронно;
//   - на пустой/просроченный кэш НЕ блокирует запрос: возвращает пустой набор мгновенно и
//     запускает ФОНОВЫЙ пересчёт (одна горутина на ключ, single-flight chartRefreshing).
//
// Так /api/ai-strategy/forecasts отвечает мгновенно всегда, а графики появляются через
// 1–2 опроса после старта.
func (d *dashboard) aiTickerForecastCached(day time.Time, t string) aiTickerForecast {
	if d.chartCache == nil {
		return d.aiTickerForecastCompute(day, t) // кэш не инициализирован (напр. тестовый дашборд)
	}
	key := day.Format("2006-01-02") + "|" + t
	d.chartCacheMu.Lock()
	c, ok := d.chartCache[key]
	fresh := ok && time.Since(c.at) <= chartCacheTTL
	needRefresh := !ok || !fresh
	if needRefresh && d.chartRefreshing[key] {
		needRefresh = false // уже пересчитывается фоновой горутиной
	}
	if needRefresh {
		d.chartRefreshing[key] = true
	}
	d.chartCacheMu.Unlock()

	if needRefresh {
		day2, t2, k2 := day, t, key
		go func() {
			f := d.aiTickerForecastCompute(day2, t2)
			d.chartCacheMu.Lock()
			if len(d.chartCache) > 1024 {
				for k, v := range d.chartCache {
					if time.Since(v.at) > chartCacheTTL {
						delete(d.chartCache, k)
					}
				}
			}
			d.chartCache[k2] = aiTickerCacheItem{at: time.Now(), f: f}
			delete(d.chartRefreshing, k2)
			d.chartCacheMu.Unlock()
		}()
	}
	if ok {
		return c.f // свежий либо устаревший — отдаём мгновенно, не блокируя
	}
	return aiTickerForecast{Day: day.Format("2006-01-02"), Ticker: t} // ещё нет данных — придёт фоново
}

// aiTickerForecastCompute — собственно расчёт набора «бары + прогноз + план + сделки» по тикеру
// (без кэша); выделен из apiAIForecastsHandler, чтобы обернуть его коротким кэшем.
func (d *dashboard) aiTickerForecastCompute(day time.Time, t string) aiTickerForecast {
	dayStr := day.Format("2006-01-02")
	// Нормализуем день к МСК: иначе DayBars/Forecast читают файл дня по UTC-полночи, а бары
	// и сделки дня лежат по МСК (свд -> единый торговый день для графика).
	day = day.In(time.FixedZone("MSK", 3*60*60))
	f := aiTickerForecast{Day: dayStr, Ticker: t}

	// Фолбэк даты: если за запрошенный «день» (обычно сегодня) баров по тикеру ещё нет —
	// сбор не начался / рынок закрыт — берём ближайший ПРОШЛЫЙ день, у которого есть сырые
	// бары, чтобы график блока рынка показывал данные, а не пустоту. Реальная дата отдаётся
	// в DayShown, чтобы UI честно подписал: это не текущий день, а ближайший с данными.
	bars := d.ai.DayBars(day, t)
	dayShown := day
	if len(bars) == 0 {
		for d2 := day.AddDate(0, 0, -1); ; d2 = d2.AddDate(0, 0, -1) {
			if rows := d.ai.DayBars(d2, t); len(rows) > 0 {
				bars = rows
				dayShown = d2
				f.DayShown = d2.Format("2006-01-02")
				break
			}
			if time.Since(d2) > 400*24*time.Hour {
				break // глубже ~1.3 года не ищем — оставляем честный пустой график
			}
		}
	}
	day = dayShown

	f.Forecast = d.ai.Forecast(day, t)
	f.Plan = d.ai.ForecastTradePlan(day, t)
	// Прогноз ИИ2 (python-ансамбль): путь будущих цен на гор. баров — рисуем розовым
	// рядом с жёлтым ИИ-прогнозом; rec — направление/уверенность мета-модели.
	// Прогон питона статичен (якорь — последний CSV-бар на момент прогона, к середине
	// дня отстаёт на часы) — реплеим форму пути на последний реальный бар дня.
	if d.ai2 != nil {
		if rec := d.ai2.RecommendationByTicker(t); rec != nil {
			r := *rec
			f.AI2Rec = &r
			if len(r.Forecast) > 0 {
				if n := len(bars); n > 0 {
					// График блока «Рынок»: свежий прогон — точный реплей, чужой день —
					// перенос формы на последний бар (ai2ChartForecast), иначе при
					// застарелом прогоне питона розовая линия и консенсус пропадают
					// (уточнение 28.10).
					f.Forecast2 = ai2ChartForecast(r.Forecast, bars[n-1].Bar.Close, bars[n-1].Bar.Time)
				} else {
					f.Forecast2 = r.Forecast
				}
				// Точки входа/выхода ИИ2: свинг-цепочка по реплеенному пути — маркеры
				// совпадают с розовой линией на графике (раньше ИИ2 давал только линию).
				f.Plan = concatPlanPoints(f.Plan, ai2PlanFrom(f.Forecast2))
			}
		}
	}
	// Консенсусная линия «ИИ + ИИ2» (третья, циановая): агрегат там, где обе линии есть.
	if c := forecastConsensus(f.Forecast, f.Forecast2); c != nil {
		f.Forecast3 = c.Points
		f.ForecastDivergence = c.DivergencePct
	}
	// Фактические сделки за день выбранного графика (из движкового хранилища закрытых
	// сделок — то, что real-время исполнилось по этому тикеру): вход/выход с ценой и
	// временем. Рисуем их как «реальные» маркеры на графике подготовки заявок.
	fromDay := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, risk.MSK)
	toDay := fromDay.AddDate(0, 0, 1)
	if d.tr != nil {
		if tr, terr := d.tr.Range(fromDay, toDay); terr == nil {
			f.Trades = histMarkersFor(tr, t, fromDay, toDay)
		}
	}
	// Открытые позиции движка: даже если сделка ещё НЕ закрыта (покупка есть, а продажа
	// не совершена), показываем вход на графике — основа открыта сегодня или позже
	// (нулевое время входа — позиция принята от брокера, ставим в начало дня).
	if d.eng != nil {
		for _, op := range d.eng.OpenPositions() {
			if op.Ticker != t {
				continue
			}
			et := op.EntryTime
			if et.IsZero() {
				et = fromDay // вход неизвестен — показываем на старте дня
			}
			// Вход попадает в пределы выбранного дня.
			if et.Before(fromDay) || !et.Before(toDay) {
				continue
			}
			side := "покупка"
			if op.Qty < 0 {
				side = "продажа" // шорт — открыт продажей
			}
			f.Trades = append(f.Trades, histMarker{T: et.Unix(), Price: op.AvgPrice, Side: side})
		}
	}
	for _, b := range bars {
		if f.IndN == nil && len(b.IndN) > 0 {
			f.IndN = b.IndN
		}
		f.Bars = append(f.Bars, aiLeanBar{
			T:   b.Bar.Time.Format(time.RFC3339),
			C:   b.Bar.Close,
			Ind: b.Ind,
		})
	}
	return f
}

// parseHHMM — "HH:MM" → (часы, минуты). Используется страницей «ИИ-прогноз» для приёма
// точки времени с ползунка.
func parseHHMM(s string) (int, int, error) {
	hh, mm := 0, 0
	h, err := fmt.Sscanf(strings.TrimSpace(s), "%d:%d", &hh, &mm)
	if err != nil || h != 2 {
		return 0, 0, fmt.Errorf("неверный формат времени %q", s)
	}
	if hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, 0, fmt.Errorf("время вне диапазона %q", s)
	}
	return hh, mm, nil
}

// aiForecastAtResp — ответ /api/ai-strategy/forecast-at: реальные бары ≤ at + прогноз от at
// до 00:00 + план точек входа/выхода, пересчитанный «на момент at». At — строковая точка
// времени (HH:MM МСК), на которую построен прогноз (нужна заголовку и ползунку страницы).
type aiForecastAtResp struct {
	aiTickerForecast
	Enabled bool   `json:"enabled"`
	At      string `json:"at"`     // HH:MM (МСК) точки прогноза
	MaxBar  string `json:"maxBar"` // HH:MM последнего реального бара дня (для ползунка)
}

// apiAIForecastAtHandler — JSON для страницы «ИИ-прогноз» («график прогноза акции на точку
// времени»). Один запрос закрывает и начальное состояние (t пусто → прогноз по всем барам
// дня, at = последний реальный бар), и каждое перемещение ползунка.
//
//	/api/ai-strategy/forecast-at?ticker=SBER&day=YYYY-MM-DD[&t=HH:MM]
//
// t — точка времени МСК, «на которую» строится прогноз: используются только бары ≤ t,
// прогноз и точки BUY/SELL считаются от t до 00:00 (без заглядывания в будущее дня).
func (d *dashboard) apiAIForecastAtHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	noStore(w)
	dayStr := r.URL.Query().Get("day")
	if dayStr == "" {
		// «Сегодня» — по ТОРГОВОМУ МСК-дню, а не по локальной таймзоне процесса: график
		// нового дня перерисовывается сразу после МСК-полуночи, а не ждёт смены локальной
		// даты (иначе блок «Рынок · подготовка заявок» сутки показывает вчерашний день).
		dayStr = time.Now().In(risk.MSK).Format("2006-01-02")
	}
	day, _ := time.Parse("2006-01-02", dayStr)
	ticker := r.URL.Query().Get("ticker")

	resp := aiForecastAtResp{Enabled: d.ai != nil, At: "", MaxBar: ""}
	resp.aiTickerForecast = aiTickerForecast{Day: dayStr, Ticker: ticker}
	if d.ai == nil {
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	all := d.ai.DayBars(day, ticker)
	if len(all) == 0 {
		_ = json.NewEncoder(w).Encode(resp)
		return
	}
	// Последний реальный бар дня — правая граница ползунка и точка at по умолчанию.
	maxBar := all[0].Bar.Time
	for _, b := range all {
		if b.Bar.Time.After(maxBar) {
			maxBar = b.Bar.Time
		}
	}
	resp.MaxBar = maxBar.Format("15:04")

	// Точка at из параметра t, иначе — последний бар дня (прогноз «как сейчас»).
	at := time.Time{}
	if tStr := r.URL.Query().Get("t"); tStr != "" {
		if hh, mm, err := parseHHMM(tStr); err == nil {
			at = time.Date(day.Year(), day.Month(), day.Day(), hh, mm, 0, 0, risk.MSK)
		}
	}
	if at.IsZero() {
		at = maxBar
	}
	resp.At = at.In(risk.MSK).Format("15:04")

	resp.Forecast = d.ai.ForecastAt(day, ticker, at)
	resp.Plan = d.ai.ForecastTradePlanAt(day, ticker, at)

	// Прогноз ИИ2 (python-ансамбль): розовый путь на гор. M15-баров от последнего CSV-бара.
	// Прогон питона ОДИН на последний CSV-бар, точки датированы днём прогона. На странице
	// /ai-forecast путь РЕПЛЕИТСЯ на точку ползунка at СЕРВЕРОМ (pageAI2Replay): форма
	// прогона переносится на якорь «последний реальный бар ≤ at» и РАСТЯГИВАЕТСЯ на весь
	// остаток дня — иначе путь фиксированной длины (~8 ч) обрывался задолго до 00:00 и
	// розовая линия не покрывала график («не строится за весь промежуток»). Линия и точки
	// плана строятся из ОДНОГО реплеенного пути — маркеры всегда лежат на линии.
	if d.ai2 != nil {
		if rec := d.ai2.RecommendationByTicker(ticker); rec != nil {
			r := *rec
			resp.AI2Rec = &r
			anchorPrice := 0.0
			for i := range all {
				if all[i].Bar.Time.After(at) {
					break
				}
				anchorPrice = all[i].Bar.Close
			}
			if anchorPrice > 0 {
				if fc2at := pageAI2Replay(r.Forecast, anchorPrice, at); len(fc2at) >= 4 {
					resp.Forecast2 = fc2at
					resp.Plan = concatPlanPoints(resp.Plan, ai2PlanFrom(fc2at))
				} else {
					resp.Forecast2 = append(resp.Forecast2, r.Forecast...)
				}
			} else {
				resp.Forecast2 = append(resp.Forecast2, r.Forecast...)
			}
			// Консенсус «ИИ + ИИ2» на точке at (третья, циановая линия страницы) —
			// из реплеенного на at розового пути и жёлтого прогноза на тот же at.
			if c := forecastConsensus(resp.Forecast, resp.Forecast2); c != nil {
				resp.Forecast3 = c.Points
				resp.ForecastDivergence = c.DivergencePct
			}
		}
	}

	// Бары дня — ВСЕ (полный день), НЕ режем по at: реальная линия цены на странице рисуется
	// «как состоявшийся» весь известный день и НЕ перестраивается при движении ползунка.
	// at лишь указывает, от какой точки истории строить прогноз и точки BUY/SELL — реальный
	// график остаётся полным (для завершённого прошлого дня — всё до конца сессии, для
	// текущего — до последнего реального бара). Имена индикаторов — один раз на тикер.
	for _, b := range all {
		if resp.IndN == nil && len(b.IndN) > 0 {
			resp.IndN = b.IndN
		}
		resp.Bars = append(resp.Bars, aiLeanBar{
			T:   b.Bar.Time.Format(time.RFC3339),
			C:   b.Bar.Close,
			Ind: b.Ind,
		})
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// aiStrategyRetrainHandler — POST /api/ai-strategy/retrain: принудительно размечает
// все сырые данные в raw (включая ещё не размеченные) и переобучает модель по
// рекомендованным точкам покупки/продажи. Кнопка на странице ИИ-модуля.
func (d *dashboard) aiStrategyRetrainHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	noStore(w)
	if r.Method != http.MethodPost {
		http.Error(w, "только POST", http.StatusMethodNotAllowed)
		return
	}
	if d.ai == nil {
		_, _ = w.Write([]byte(`{"error":"ИИ-модуль выключен (запустите с --ai-strategy)"}`))
		return
	}
	_ = json.NewEncoder(w).Encode(d.ai.LabelAllAndRetrain())
}
