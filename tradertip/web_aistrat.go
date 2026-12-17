package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
)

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
	_, _ = w.Write([]byte(d.renderPage(string(b))))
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
	_, _ = w.Write([]byte(d.renderPage(string(b))))
}

type aiReportBar struct {
	aistrat.BarRecord
	ClosedAt  time.Time `json:"closedAt"`
	GapBefore bool      `json:"gapBefore,omitempty"`
}

func aiDashboardModelInfo(info aistrat.ModelInfo, job aistrat.DailyResearchStatus) aistrat.ModelInfo {
	if job.State != "review_required" || job.Issue == "" || info.Finalization.Policy.Mode != "previous_civil_day" {
		return info
	}
	v := &info.Finalization
	if job.BlockedByDay != "" && job.BlockedByDay != v.TargetDay {
		v.TargetDay, v.ArchiveFiles = job.BlockedByDay, 0
	}
	v.State, v.Issue = job.State, job.Issue
	v.SuccessfulPolls, v.QuietSince, v.NotBefore = 0, time.Time{}, time.Time{}
	return info
}

// apiAIStrategyHandler — JSON-ответ для страницы: рекомендации + метрики + точки.
func (d *dashboard) apiAIStrategyHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	noStore(w)
	requestView := r.URL.Query().Get("view")
	if d.ai == nil && requestView != "report" {
		if d.ai2 == nil || requestView == "jobs" {
			_, _ = w.Write([]byte(`{"enabled":false}`))
			return
		}
		if requestView == "status" {
			_, _ = w.Write([]byte(`{"enabled":false,"ai2Configured":true}`))
			return
		}
	}
	if requestView == "jobs" {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		day, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("day"), risk.MSK)
		if err != nil {
			http.Error(w, "invalid day", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(d.ai.DailyResearchStatus(r.Context(), day))
		return
	}
	if requestView == "status" {
		work := d.ai.CatchUpWorkStatus(r.Context())
		job := d.ai.LatestResearchStatus(r.Context())
		_ = json.NewEncoder(w).Encode(struct {
			Enabled       bool                        `json:"enabled"`
			AI2Configured bool                        `json:"ai2Configured"`
			Info          aistrat.ModelInfo           `json:"info"`
			Stocks        []Stock                     `json:"stocks"`
			CatchUp       aistrat.WorkStatus          `json:"catchup"`
			DailyResearch aistrat.DailyResearchStatus `json:"daily_research"`
		}{true, d.ai2 != nil, aiDashboardModelInfo(d.ai.Info(), job), d.tradingStocks(), work, job})
		return
	}
	ticker := r.URL.Query().Get("ticker")
	now := time.Now().In(risk.MSK)
	dayStr := r.URL.Query().Get("day")
	latestSession := requestView == "report" && dayStr == "" && r.URL.Query().Get("session") == "latest"
	if dayStr == "" {
		// «Сегодня» — по ТОРГОВОМУ МСК-дню, а не по локальной таймзоне процесса: график
		// нового дня перерисовывается сразу после МСК-полуночи, а не ждёт смены локальной
		// даты (иначе блок «Рынок · подготовка заявок» сутки показывает вчерашний день).
		dayStr = now.Format(time.DateOnly)
	}
	day, err := time.ParseInLocation(time.DateOnly, dayStr, risk.MSK)
	if err != nil {
		http.Error(w, "Неверная дата прогноза", http.StatusBadRequest)
		return
	}
	resp := struct {
		DailyResearch       aistrat.DailyResearchStatus  `json:"daily_research"`
		CatchUp             aistrat.WorkStatus           `json:"catchup"`
		NoBuyPeriods        []aistrat.NoBuyPeriod        `json:"no_buy_periods,omitempty"`
		Enabled             bool                         `json:"enabled"`
		Info                aistrat.ModelInfo            `json:"info"`
		Recommendations     []aistrat.Recommendation     `json:"recommendations"`
		Stocks              []Stock                      `json:"stocks"`                   // весь рабочий список акций, по которым идёт торговля
		AvailableDays       []string                     `json:"available_days,omitempty"` // даты с сырыми данными по выбранной акции
		PreviousSession     string                       `json:"previousSession,omitempty"`
		Bars                []aiReportBar                `json:"bars,omitempty"`
		AnnotationIssue     string                       `json:"annotationIssue,omitempty"`
		Points              []aistrat.LabeledBar         `json:"points,omitempty"` // размеченные BUY/SELL точки
		ForecastSource      *aistrat.ForecastSource      `json:"forecastSource,omitempty"`
		ForecastAlternative *aistrat.ForecastAlternative `json:"forecastAlternative,omitempty"`
		RangeChecks         []aiRangeCheck               `json:"rangeChecks,omitempty"`
		RangeObservation    *ai2RangeObservation         `json:"rangeObservation,omitempty"`
		EveningRange        *ai2RangeObservation         `json:"eveningRangeObservation,omitempty"`
		ClassifierArchive   *classifierChartObservation  `json:"classifierArchive,omitempty"`
		ReversalInput       *aistrat.ForecastInputIssue  `json:"reversalInput,omitempty"`
		Forecast            []aistrat.ForecastPoint      `json:"forecast,omitempty"`           // прогноз цены на оставшуюся часть сессии (жёлтая линия)
		Forecast2           []AI2Point                   `json:"forecast2,omitempty"`          // прогноз ИИ2 (python-ансамбль, розовая линия)
		Forecast3           []AI2Point                   `json:"forecast3,omitempty"`          // консенсус «ИИ + ИИ2» (циановая линия)
		ForecastDivergence  float64                      `json:"forecastDivergence,omitempty"` // среднее расхождение моделей, п.п.
		AI2Rec              *ai2ChartRecord              `json:"ai2,omitempty"`                // направление/уверенность ИИ2
		AI2Comparison       *ai2ChartRecord              `json:"ai2Comparison,omitempty"`
		AI2Configured       bool                         `json:"ai2Configured"`
		AI2Issue            string                       `json:"ai2Issue,omitempty"`
		AI2ForecastIssue    string                       `json:"ai2ForecastIssue,omitempty"`
		TickerAI            aiTickerConsensus            `json:"tickerAI,omitempty"` // сводный ИИ по выбранной акции (все нейросети)
		Day                 string                       `json:"day"`
		Ticker              string                       `json:"ticker"`
	}{
		Enabled:       d.ai != nil,
		Stocks:        d.tradingStocks(),
		AI2Configured: d.ai2 != nil,

		Day:    dayStr,
		Ticker: ticker,
	}
	if d.ai != nil {
		resp.DailyResearch = d.ai.LatestResearchStatus(r.Context())
		resp.Info = aiDashboardModelInfo(d.ai.Info(), resp.DailyResearch)
		resp.CatchUp = d.ai.CatchUpWorkStatus(r.Context())
		cfg := d.ai.Config()
		resp.Recommendations = slices.DeleteFunc(d.ai.Recommendations(), func(r aistrat.Recommendation) bool {
			return !aistrat.RecommendationFreshAt(&r, cfg, now)
		})
	}
	hasSelection := ticker != "" || requestView != "report"
	var history aiChartData
	if hasSelection {
		day, history, resp.PreviousSession = d.aiChartSession(r.Context(), day, ticker, now, latestSession)
		dayStr = day.Format(time.DateOnly)
		resp.Day = dayStr
		if d.ai != nil && !day.After(now) && (ticker == "" || requestView != "report") {
			resp.Points = d.ai.DayPoints(day, ticker)
			resp.NoBuyPeriods = d.ai.DayNoBuyPeriods(day, ticker)
		}
	}
	if d.ai != nil && ticker != "" && requestView != "report" {
		resp.AvailableDays = d.ai.AvailableDays(ticker)
	}
	if day.After(now) {
		resp.ForecastSource, resp.AI2Issue = unavailableFutureAIForecasts(day, resp.AI2Configured)
	} else if hasSelection {
		ai2At := chartObservationTime(dayStr, history.bars, now)
		view := d.aiChartForecast(r.Context(), day, ticker, time.Time{}, ai2At, history.closes, true)
		view, _ = d.closedPhaseComparison(r.Context(), day, ticker, history, ai2At, view)
		if d.aiChartResearch == nil && len(view.ChartBars) > 0 {
			history = history.withBrokerBars(view.ChartBars, ticker, dayStr, now)
		}
		ai2At = chartObservationTime(dayStr, history.bars, now)
		if len(history.bars) >= 2 {
			resp.PreviousSession = ""
		}
		resp.RangeChecks = view.rangeChecks(history.closes, now)
		resp.Forecast, resp.ForecastSource = view.Forecast, &view.Source
		resp.ForecastAlternative = view.Alternative
		resp.ReversalInput = view.ReversalInput
		resp.AI2Rec, resp.Forecast2, resp.AI2Issue, resp.AI2ForecastIssue = d.ai2ForecastForChart(ticker, ai2At, history.closes, now)
		resp.AI2Comparison = d.ai2ClosedComparison(r.Context(), ticker, ai2At, history, now)
		// The archived range has its own publication clock. The comparison
		// for the Go forecast can start earlier in the same session.
		resp.RangeObservation, resp.EveningRange = d.ai2ChartRanges(ticker, day, time.Time{}, now, history.closes)
		resp.ClassifierArchive = d.classifierForDay(ticker, day, now)
	}
	for _, bar := range history.bars {
		closedAt := aiChartClosedAt(bar).In(risk.MSK)
		if !closedAt.After(now) && closedAt.Format(time.DateOnly) == dayStr {
			resp.Bars = append(resp.Bars, aiReportBar{BarRecord: bar, ClosedAt: closedAt, GapBefore: history.gaps[closedAt.UnixNano()]})
		}
	}
	if requestView == "report" && ticker != "" && d.ai != nil && !day.After(now) {
		// Use the final chart after any fallback. Reading the entire archive
		// here made an unrelated ticker's bad volume erase valid annotations.
		observed := make([]aistrat.BarRecord, 0, len(resp.Bars))
		for _, row := range resp.Bars {
			if !history.closes.conflictsAt(row.ClosedAt) {
				observed = append(observed, row.BarRecord)
			}
		}
		resp.Points, resp.NoBuyPeriods, resp.AnnotationIssue = d.ai.ChartLabels(day, ticker, observed, now)
	}
	resp.TickerAI = d.aiTickerConsensus(ticker, dayStr)
	resp.TickerAI.Forecast = aiPriceForecastSummary(history.bars, resp.Forecast, resp.ForecastAlternative, resp.ForecastSource)
	_ = json.NewEncoder(w).Encode(resp)
}

// Latest is an opt-in for the initial chart. Explicit days and times always
// use their own prices, model inputs and publication date.
func (d *dashboard) aiChartSession(ctx context.Context, day time.Time, ticker string, now time.Time, latest bool) (time.Time, aiChartData, string) {
	var history aiChartData
	if !day.After(now) {
		history = d.aiChartHistory(ctx, day, ticker, now)
	}
	if len(history.bars) >= 2 || ticker == "" {
		return day, history, ""
	}
	today := now.In(risk.MSK).Format(time.DateOnly)
	var days []string
	if d.ai != nil {
		days = d.ai.AvailableDays(ticker)
	}
	previous := previousAISession(days, day.Format(time.DateOnly), today)
	if latest && day.Format(time.DateOnly) == today {
		archiveCtx, stop := context.WithTimeout(ctx, 3*time.Second)
		defer stop()
		for i := len(days) - 1; i >= 0 && archiveCtx.Err() == nil; i-- {
			if days[i] >= today {
				continue
			}
			archived, err := time.ParseInLocation(time.DateOnly, days[i], risk.MSK)
			if err == nil {
				if historical := d.aiChartHistory(archiveCtx, archived, ticker, now); len(historical.bars) >= 2 {
					return archived, historical, ""
				}
			}
		}
		if source, ok := d.historyClient().(interface {
			LatestMinuteCandle(context.Context, string) (time.Time, error)
		}); ok && slices.ContainsFunc(d.tradingStocks(), func(stock Stock) bool { return stock.Ticker == ticker }) {
			if last, err := source.LatestMinuteCandle(archiveCtx, ticker); err == nil && !last.IsZero() &&
				last.In(risk.MSK).Format(time.DateOnly) < today {
				archived := behaviorMidnight(last)
				if historical := d.aiChartHistory(archiveCtx, archived, ticker, now); len(historical.bars) >= 2 {
					return archived, historical, ""
				}
			}
		}
	}
	return day, history, previous
}

// Exchange prices shown alongside an independent AI2 publication are display
// observations. They are never forwarded as inputs to the published model.
func (d *dashboard) aiChartHistory(ctx context.Context, day time.Time, ticker string, now time.Time) aiChartData {
	dayKey := day.Format(time.DateOnly)
	if d.ai != nil {
		bars := d.ai.DayBars(day, ticker)
		var brokerBars []aistrat.BarRecord
		if d.aiChartResearch != nil || len(bars) < 2 {
			brokerBars = d.readAISandboxChartBars(ctx, d.ai, day, ticker, time.Time{})
		}
		return mergeChartHistory(bars, brokerBars, ticker, dayKey, now)
	}
	if d.historyClient() == nil || !slices.ContainsFunc(d.tradingStocks(), func(stock Stock) bool { return stock.Ticker == ticker }) {
		return aiChartData{}
	}
	// The independent publication should remain visible even during a slow
	// price read. The dedicated price chart can keep waiting on its own request.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	hist, err := d.cachedHistory(ctx, ticker+"|"+dayKey, ticker, day)
	if err != nil {
		return aiChartData{}
	}
	return mergeChartHistory(ai2DisplayBars(hist, dayKey, now), nil, ticker, dayKey, now)
}

func ai2DisplayBars(hist histResp, day string, now time.Time) []aistrat.BarRecord {
	interval := historyRanges[0].Interval
	var bars []aistrat.BarRecord
	for _, point := range hist.Ranges[historyRanges[0].Name].Points {
		at := time.Unix(point.T, 0).In(risk.MSK)
		if at.Format(time.DateOnly) != day || at.Add(time.Duration(interval)*time.Minute).After(now) {
			continue
		}
		bars = append(bars, aistrat.BarRecord{Ticker: hist.Ticker, Bar: aistrat.Bar{
			Time: at, DurationMinutes: interval, Open: point.Open, High: point.High,
			Low: point.Low, Close: point.Close, Volume: point.Vol,
		}})
	}
	return bars
}

type aiChartRange struct {
	aistrat.ForecastView
	publication *m5ChartPublication
}

type m5ChartPublication struct {
	row      m5RangePublication
	path, id string
}

func (j *m5RangeJournal) chartPublication(day time.Time, ticker string, at time.Time) *m5ChartPublication {
	if j == nil || at.IsZero() || at.After(j.clock()) || !behaviorMidnight(at).Equal(day) ||
		!m5RangeEligibleTicker(ticker, day) {
		return nil
	}
	for _, schema := range []string{m5RangePublicationSchema, m5RangePhaseSchema} {
		path := filepath.Join(j.directory(day, ticker), m5RangePublicationName(at, schema))
		row, id, err := j.readPublication(path, day, ticker)
		if os.IsNotExist(err) {
			continue
		}
		// Use the same hourly precedence as the research report. The saved
		// range is the one visible after capture until the next M5 closes.
		if err != nil || row.CapturedAt.After(at) || !row.Anchor.Equal(at.Truncate(m5RangeStep)) {
			return nil
		}
		return &m5ChartPublication{row: row, path: path, id: id}
	}
	return nil
}

func (p *m5ChartPublication) view(at time.Time) aiChartRange {
	row := p.row
	points := make([]aistrat.ForecastPoint, 1, 1+len(row.Targets))
	points[0] = aistrat.ForecastPoint{Time: row.Anchor.In(risk.MSK).Format(time.RFC3339),
		Price: row.Price, Lo: row.Price, Hi: row.Price}
	for _, target := range row.Targets {
		points = append(points, aistrat.ForecastPoint{Time: target.At.In(risk.MSK).Format(time.RFC3339),
			Price: row.Price, Lo: target.Candidate[0], Hi: target.Candidate[1]})
	}
	published := row.CapturedAt.In(risk.MSK)
	detail := "Сохранённый диапазон ИИ-прогноза. Опубликован в " + published.Format("15:04:05") + " МСК."
	return aiChartRange{publication: p, ForecastView: aistrat.ForecastView{
		Source: aistrat.ForecastSource{Method: aistrat.PriceRangeMethod, At: at, Scope: "research_chart_published_m5",
			InputsAvailableThrough: row.ObservedAt, InputBoundKnown: true, Detail: detail,
			PublicationSHA256: p.id, PublishedAt: &published},
		Alternative: &aistrat.ForecastAlternative{Method: aistrat.PriceRangeMethod, Points: points},
		Plan:        &aistrat.ForecastTradePlan{Signal: "HOLD", Reason: detail},
	}}
}

func (p *m5ChartPublication) sourceCloseMismatch(closes chartCloseSeries) (float64, bool) {
	price, present := closes[p.row.Anchor.UnixNano()]
	return price, present && !sameChartClose(price, p.row.Price)
}

func (v *aiChartRange) rangeChecks(closes chartCloseSeries, now time.Time) []aiRangeCheck {
	var sourceIssue string
	if p := v.publication; p != nil {
		// Score from the journal only. A disagreement with the chart
		// withholds the score until the close can be reconciled.
		checked := make(chartCloseSeries)
		var detail string
		if chartPrice, disputed := p.sourceCloseMismatch(closes); disputed {
			sourceIssue = forecastSourceCloseConflict
			anchor := p.row.Anchor.In(risk.MSK).Format("15:04")
			detail = fmt.Sprintf("Опорная цена на %s МСК расходится между источниками.", anchor)
			if chartPrice > 0 {
				detail = fmt.Sprintf("Опорная цена прогноза на %s МСК составляет %.8g ₽, на графике %.8g ₽.", anchor, p.row.Price, chartPrice)
			}
		}
		if outcome, err := readM5RangeLatest(p.path, p.id, p.row, now); err == nil && outcome != nil {
			if outcome.Issue == m5RangeCorrectedInputs {
				if sourceIssue == "" {
					sourceIssue = m5RangeCorrectedInputs
					detail = "Брокер уточнил исходные свечи после публикации."
				}
			} else {
				for i, close := range outcome.Closes {
					if close > 0 {
						checked[p.row.Targets[i].At.UnixNano()] = close
					}
				}
			}
		}
		if sourceIssue != "" {
			v.Source.Issue = sourceIssue
			v.Source.Detail += " " + detail + " Точность по этой публикации не рассчитана."
			v.Plan.Issue, v.Plan.Reason = v.Source.Issue, v.Source.Detail
		}
		for _, target := range p.row.Targets {
			key := target.At.UnixNano()
			if chartPrice, present := closes[key]; present && (chartPrice == 0 || checked[key] > 0 && !sameChartClose(chartPrice, checked[key])) {
				checked[key] = 0
			}
		}
		closes = checked
	}
	return aiRangeChecks(v.Alternative, closes, now, sourceIssue)
}

func (d *dashboard) aiChartForecast(ctx context.Context, day time.Time, ticker string, at, observation time.Time, closes chartCloseSeries, allowEarlier bool) aiChartRange {
	if d.ai != nil {
		if d.aiChartResearch != nil {
			if at.IsZero() {
				at = observation
				if end := day.AddDate(0, 0, 1).Add(-time.Second); at.IsZero() || at.After(end) {
					at = end
				}
			}
			if published := d.m5RangeJournal.chartPublication(day, ticker, at); published != nil {
				return published.view(at)
			}
			return aiChartRange{ForecastView: d.aiPriceRange(ctx, day, ticker, at, closes, allowEarlier)}
		}
		model := d.ai
		view := model.ForecastChartAt(day, ticker, at)
		if d.aiChartArchive != nil && view.Source.Method == "fallback" {
			model = d.aiChartArchive
			view = model.ForecastChartAt(day, ticker, at)
		}
		view = d.aiBrokerChartFallback(ctx, model, day, ticker, view)
		if model == d.aiChartArchive {
			view.Source.Detail += " Модель из архива. Журнал обучения ожидает сверки."
			if len(view.Forecast) > 0 {
				view.Alternative = &aistrat.ForecastAlternative{Method: "network_archived", Points: view.Forecast}
				view.Forecast = nil
			}
			view.Plan = &aistrat.ForecastTradePlan{Signal: "HOLD", Issue: view.Source.Issue, Reason: view.Source.Detail}
		}
		return aiChartRange{ForecastView: view}
	}
	detail := "ИИ-прогноз отключён. Доступна история цен."
	if d.ai2 != nil {
		detail = "ИИ-прогноз отключён. История цен и публикация ИИ2 доступны отдельно."
	}
	return aiChartRange{ForecastView: aistrat.ForecastView{Source: aistrat.ForecastSource{
		At: observation, Method: "unavailable", Issue: "forecast_provider_disabled",
		Detail: detail, Scope: "diagnostic_current_parameters",
	}}}
}

func (d *dashboard) aiPriceRange(ctx context.Context, day time.Time, ticker string, at time.Time, closes chartCloseSeries, allowEarlier bool) aistrat.ForecastView {
	phase := d.forecastPhase(ticker, at)
	if phase.issue != "" {
		detail := forecastCalendarMessage(phase.issue)
		return aistrat.ForecastView{Source: aistrat.ForecastSource{At: at, Method: "unavailable",
			Scope: "research_chart_price_range", Issue: phase.issue, Detail: detail},
			Plan: &aistrat.ForecastTradePlan{Signal: "HOLD", Issue: phase.issue, Reason: detail}}
	}
	if close := at.Truncate(m5RangeStep); closes.conflictsAt(close) {
		detail := fmt.Sprintf("Локальный архив и данные брокера расходятся по цене закрытия в %s МСК. Диапазон на это время недоступен.", close.In(risk.MSK).Format("15:04"))
		return aistrat.ForecastView{Source: aistrat.ForecastSource{At: at, Method: "unavailable",
			Scope: "research_chart_price_range", Issue: forecastSourceCloseConflict, Detail: detail},
			Plan: &aistrat.ForecastTradePlan{Signal: "HOLD", Issue: forecastSourceCloseConflict, Reason: detail}}
	}
	local := closes.withoutConflicts(phase.rangeBars(d.ai.DayBars(day, ticker)))
	view, ok := d.aiChartResearch.PriceRange(d.ai, day, at, local, false)
	if ok || view.Source.Issue != "forecast_range_window_unavailable" {
		return phase.limitRange(view)
	}
	bars := d.readAISandboxChartBars(ctx, d.ai, day, ticker, at)
	phaseBars := closes.withoutConflicts(phase.rangeBars(bars))
	brokerView := func(candidate aistrat.ForecastView) aistrat.ForecastView {
		candidate.ChartBars = bars
		candidate.Source.Detail += " Закрытые свечи Т-Инвестиций."
		return phase.limitRange(candidate)
	}
	complete, ready := d.aiChartResearch.PriceRange(d.ai, day, at, phaseBars, false)
	if ready {
		return brokerView(complete)
	}
	if shorter, ready := d.aiChartResearch.GapPriceRange(d.ai, day, at, phaseBars); ready {
		return brokerView(shorter)
	}
	if shorter, ready := d.aiChartResearch.GapPriceRange(d.ai, day, at, local); ready {
		return phase.limitRange(shorter)
	}
	if len(complete.ChartBars) != 0 {
		dayKey := day.Format(time.DateOnly)
		brokerClose := lastAIChartClose(dayKey, complete.ChartBars, at)
		localClose := lastAIChartClose(dayKey, view.ChartBars, at)
		if brokerClose.After(localClose) || brokerClose.Equal(localClose) && len(complete.ChartBars) > len(view.ChartBars) {
			view = brokerView(complete)
		}
	}
	if !allowEarlier {
		return view
	}
	past, localReady := d.aiChartResearch.PriceRange(d.ai, day, at, local, true)
	if previous, ready := d.aiChartResearch.PriceRange(d.ai, day, at, phaseBars, true); ready &&
		(!localReady || previous.Source.At.After(past.Source.At)) {
		return brokerView(previous)
	}
	if localReady {
		return phase.limitRange(past)
	}
	return view
}

func previousAISession(days []string, selected, today string) string {
	// AvailableDays returns the dates in chronological order.
	for i := len(days) - 1; i >= 0; i-- {
		if days[i] < selected && days[i] <= today {
			return days[i]
		}
	}
	return ""
}

func unavailableFutureAIForecasts(at time.Time, ai2Configured bool) (*aistrat.ForecastSource, string) {
	source := &aistrat.ForecastSource{At: at, Method: "unavailable", Issue: "forecast_after_current_time",
		Detail: "Выбранное время ещё не наступило.", Scope: "diagnostic_current_parameters"}
	if ai2Configured {
		return source, "prediction_after_current_time"
	}
	return source, ""
}

func chartObservationTime(day string, bars []aistrat.BarRecord, now time.Time) time.Time {
	if day == now.In(risk.MSK).Format(time.DateOnly) {
		return now
	}
	return lastAIChartClose(day, bars, now)
}

func lastAIChartClose(day string, bars []aistrat.BarRecord, through time.Time) time.Time {
	var latest time.Time
	for _, bar := range bars {
		closedAt := aiChartClosedAt(bar)
		if closedAt.After(latest) && closedAt.In(risk.MSK).Format(time.DateOnly) == day &&
			(through.IsZero() || !closedAt.After(through)) && bar.Bar.Close > 0 && fillNumber(bar.Bar.Close) {
			latest = closedAt
		}
	}
	return latest
}

func aiChartClosedAt(bar aistrat.BarRecord) time.Time {
	minutes := bar.Bar.DurationMinutes
	if minutes == 0 {
		minutes = bar.Observation.IntervalMinutes
	}
	return bar.Bar.Time.Add(time.Duration(max(1, minutes)) * time.Minute)
}

// A coarse candle can cover an apparent gap between two finer ones. Merge
// the observed intervals first, then break the line at the first plotted
// close after each uncovered interval.
func chartPriceGaps(local, broker []aistrat.BarRecord, ticker, day string, now time.Time) map[int64]bool {
	if ticker == "" {
		return nil
	}
	type span struct{ begin, end time.Time }
	spans := make([]span, 0, len(local)+len(broker))
	add := func(bar aistrat.BarRecord, end time.Time) {
		if bar.Ticker == ticker && !bar.Bar.Time.IsZero() && !end.IsZero() && bar.Bar.Close > 0 && !math.IsInf(bar.Bar.Close, 0) &&
			!end.After(now) && end.In(risk.MSK).Format(time.DateOnly) == day {
			spans = append(spans, span{bar.Bar.Time, end})
		}
	}
	for _, bar := range local {
		add(bar, aiChartClosedAt(bar))
	}
	for _, bar := range broker {
		add(bar, aiChartClosedAt(bar))
	}
	slices.SortFunc(spans, func(a, b span) int { return a.begin.Compare(b.begin) })
	var firstCloses []time.Time
	var coveredThrough time.Time
	for _, interval := range spans {
		if interval.begin.After(coveredThrough) {
			firstCloses = append(firstCloses, interval.end)
		} else if i := len(firstCloses) - 1; interval.end.Before(firstCloses[i]) {
			firstCloses[i] = interval.end
		}
		if interval.end.After(coveredThrough) {
			coveredThrough = interval.end
		}
	}
	if len(firstCloses) < 2 {
		return nil
	}
	gaps := make(map[int64]bool, len(firstCloses)-1)
	for _, closeTime := range firstCloses[1:] {
		gaps[closeTime.UnixNano()] = true
	}
	return gaps
}

// aiTickerConsensus — сводный результат всех нейросетей по одному тикеру:
// рекомендация ИИ-модуля (GBM), прогноз цены (forecast_net) и пер-тикерный сигнал
// движкового MLP сделок (Bias/Edge/ModelFactor) и последнее решение движка.
type aiTickerConsensus struct {
	Ticker             string                          `json:"ticker"`
	Model              *aistrat.Recommendation         `json:"model,omitempty"` // aistrat GBM: BUY/SELL/HOLD + уверенность
	ModelIssue         string                          `json:"modelIssue,omitempty"`
	ClassifierResearch *aistrat.ClassifierResearchView `json:"classifierResearch,omitempty"`
	ClassifierResults  *classifierDailyReport          `json:"classifierResults,omitempty"`
	Forecast           aiForecastSummary               `json:"forecast"` // головной итог forecast_net
	Engine             aiEngineSignal                  `json:"engine"`   // движковый MLP сделок
	Decision           *cycleDecisionReport            `json:"decision,omitempty"`
	Cycle              *cycleObservation               `json:"cycle,omitempty"`
	CycleMessage       string                          `json:"cycleMessage,omitempty"`
	Strategies         *aiStrategySnapshot             `json:"strategies,omitempty"`
}

type aiStrategySnapshot struct {
	Raw        string             `json:"raw"`
	Winner     string             `json:"winner,omitempty"`
	Scores     map[string]float64 `json:"scores,omitempty"`
	DataIssue  string             `json:"dataIssue,omitempty"`
	ObservedAt time.Time          `json:"observedAt"`
}

// A range reports the bounds at TargetAt. A point forecast also reports the
// change from the last closed candle available at its calculation time.
type aiForecastSummary struct {
	Method       string  `json:"method,omitempty"`
	AnchorAt     string  `json:"anchorAt,omitempty"`
	TargetAt     string  `json:"targetAt,omitempty"`
	CalculatedAt string  `json:"calculatedAt,omitempty"`
	Current      float64 `json:"current"`    // опорное закрытие
	EndOfDay     float64 `json:"end_of_day"` // последняя прогнозная (≈ конец дня)
	ChangePct    float64 `json:"change_pct"` // ожидаемое изменение к концу дня, %
	Direction    string  `json:"direction"`  // "up"/"down"/"flat"
	RangeLow     float64 `json:"range_low"`  // минимум прогноза
	RangeHigh    float64 `json:"range_high"` // максимум прогноза
	Points       int     `json:"points"`     // число точек прогноза
}

func aiPriceForecastSummary(bars []aistrat.BarRecord, curve []aistrat.ForecastPoint, alternative *aistrat.ForecastAlternative, source *aistrat.ForecastSource) aiForecastSummary {
	if len(curve) == 0 && alternative != nil && alternative.Method == aistrat.PriceRangeMethod && len(alternative.Points) >= 2 {
		anchor, target := alternative.Points[0], alternative.Points[len(alternative.Points)-1]
		summary := aiForecastSummary{Method: alternative.Method, AnchorAt: anchor.Time, TargetAt: target.Time,
			Current: anchor.Price, RangeLow: target.Lo, RangeHigh: target.Hi, Points: len(alternative.Points) - 1}
		if source != nil && !source.At.IsZero() {
			summary.CalculatedAt = source.At.Format(time.RFC3339)
		}
		return summary
	}
	if len(curve) == 0 {
		return aiForecastSummary{}
	}
	first, err := time.Parse(time.RFC3339, curve[0].Time)
	if err != nil {
		return aiForecastSummary{}
	}
	anchorPrice, anchorAt := 0.0, time.Time{}
	for _, bar := range bars {
		at := aiChartClosedAt(bar)
		if at.Before(first) && at.After(anchorAt) && (source == nil || source.At.IsZero() || !at.After(source.At)) &&
			fillNumber(bar.Bar.Close) && bar.Bar.Close > 0 {
			anchorPrice, anchorAt = bar.Bar.Close, at
		}
	}
	if anchorAt.IsZero() {
		return aiForecastSummary{}
	}
	target := curve[len(curve)-1]
	summary := aiForecastSummary{AnchorAt: anchorAt.Format(time.RFC3339), TargetAt: target.Time,
		Current: anchorPrice, EndOfDay: target.Price, RangeLow: curve[0].Price, RangeHigh: curve[0].Price,
		Points: len(curve), ChangePct: (target.Price/anchorPrice - 1) * 100, Direction: "flat"}
	for _, pt := range curve[1:] {
		summary.RangeLow = math.Min(summary.RangeLow, pt.Price)
		summary.RangeHigh = math.Max(summary.RangeHigh, pt.Price)
	}
	switch {
	case summary.ChangePct > 0.15:
		summary.Direction = "up"
	case summary.ChangePct < -0.15:
		summary.Direction = "down"
	}
	return summary
}

// aiEngineSignal — пер-тикерный сигнал движковой нейросети сделок.
type aiEngineSignal struct {
	Enabled     bool    `json:"enabled"`      // движковая модель включена и есть опыт
	Bias        float64 `json:"bias"`         // гибридное смещение рекомендации по тикеру [-1,1]
	Edge        float64 `json:"edge"`         // «чистая» оценка сети именно этого сетапа [-1,1]
	ModelFactor float64 `json:"model_factor"` // риск-ориентированный размер входа ~[0.25,1.5]
}

// aiTickerConsensus собирает сводный результат всех нейросетей по одному тикеру
// (эийи handler /api/ai-strategy?ticker=…). Движковый сигнал берём из последних
// котировок дашборда (traceModel/traceEdge — уже посчитаны в refreshOnce), чтобы не
// пересобирать признаки модели.
func (d *dashboard) aiTickerConsensus(ticker, day string) aiTickerConsensus {
	c := aiTickerConsensus{Ticker: ticker}
	now := time.Now()
	today := now.In(risk.MSK).Format(time.DateOnly)
	if d.ai != nil && ticker != "" {
		if day == today {
			var current *aistrat.Recommendation
			if d.aiClassifierResearch != nil && m5RangeEligibleTicker(ticker, now) {
				recommendation, comparison := d.ai.CompareResearchClassifier(d.aiClassifierResearch, ticker, now)
				current, c.ClassifierResearch = recommendation, &comparison
			} else {
				current = d.ai.RecommendationByTicker(ticker)
				if d.aiClassifierResearch != nil {
					comparison := d.aiClassifierResearch.View("excluded")
					c.ClassifierResearch = &comparison
				}
			}
			c.Model, c.ModelIssue = classifierDisplayAt(current, d.ai.Config(), now)
		} else {
			c.ModelIssue = "Рекомендации ИИ-модуля доступны за текущий день."
			if d.aiClassifierResearch != nil {
				comparison := d.aiClassifierResearch.View("current_session_only")
				c.ClassifierResearch = &comparison
			}
		}
	}
	if d.m5RangeJournal != nil && d.m5RangeJournal.classifier != nil {
		date, err := time.ParseInLocation(time.DateOnly, day, risk.MSK)
		if err == nil && !date.After(now) && m5RangeEligibleTicker(ticker, date) {
			report, err := d.m5RangeJournal.classifier.daily(date, now, []string{ticker})
			if err != nil {
				report = classifierDailyReport{Status: "unavailable"}
			}
			c.ClassifierResults = &report
		}
	}
	cycle, report := d.eng.cycleStatusSnapshot()
	if report != nil && report.At.In(risk.MSK).Format(time.DateOnly) == day {
		for _, decision := range report.Symbols {
			if decision.Ticker == ticker {
				view := *report
				view.Symbols = []cycleSymbolDecision{decision}
				if report.PlanChecks != nil {
					checks := make([]cyclePlanCheck, 0)
					for _, check := range *report.PlanChecks {
						if check.Ticker == ticker {
							checks = append(checks, check)
						}
					}
					view.PlanChecks = &checks
				}
				c.Decision = &view
				break
			}
		}
	}
	if day == today {
		c.Cycle, c.CycleMessage = &cycle, cycleObservationText(cycle)
		if an := d.modelAnalyzer(); an != nil {
			c.Engine.Enabled = an.Enabled()
		}
		d.mu.RLock()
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
			if q.EntryMarket != nil && q.EntryMarket.ObservedAt.In(risk.MSK).Format("2006-01-02") == day {
				c.Strategies = &aiStrategySnapshot{Raw: string(q.Raw), Winner: q.Strategy, Scores: maps.Clone(q.StratsMap),
					DataIssue: q.PriceDataIssue, ObservedAt: q.EntryMarket.ObservedAt}
			}
			break
		}
		d.mu.RUnlock()
	}
	return c
}

func classifierDisplayAt(rec *aistrat.Recommendation, cfg aistrat.Config, at time.Time) (*aistrat.Recommendation, string) {
	if aistrat.RecommendationFreshAt(rec, cfg, at) {
		return rec, ""
	}
	if rec == nil || rec.Time.IsZero() || rec.Time.After(at) ||
		rec.Time.In(risk.MSK).Format(time.DateOnly) != at.In(risk.MSK).Format(time.DateOnly) {
		return nil, "Расчёт по этой бумаге ещё не поступил."
	}
	if rec.Price == 0 && rec.VetoReason != "" {
		atClose := rec.Coverage.LatestAvailableAt
		if !atClose.IsZero() && !atClose.After(at) {
			return nil, rec.VetoReason + ". Последняя полная свеча закрылась в " + atClose.In(risk.MSK).Format("15:04") + " МСК."
		}
		return nil, rec.VetoReason
	}
	if aistrat.RecommendationFreshAt(rec, cfg, rec.Time) {
		return nil, "Расчёт по свече, закрытой в " + rec.DataAvailableAt.In(risk.MSK).Format("15:04") + " МСК, устарел. Нужна новая закрытая свеча."
	}
	return nil, "Расчёт по этой бумаге ещё не поступил."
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
	confirmedAt time.Time
	T           string    `json:"t"`   // время бара в RFC 3339 (JS toMin считывает HH:MM)
	C           float64   `json:"c"`   // цена закрытия
	Ind         []float64 `json:"ind"` // 14 индикаторов, порядок см. internal/aistrat/indicators.go
	GapBefore   bool      `json:"gapBefore,omitempty"`
}

// aiTickerForecast — бары + прогноз графика дня для одного тикера (для блока «Рынок»).
// Bars — компактные aiLeanBar; имена индикаторов (IndN) отдаём ОДИН раз на тикер,
// а не на каждом баре, чтобы не дублировать и не раздувать ответ. Plan — найденные
// по прогнозной кривой точки входа/выхода (стратегия «ИИ-прогноз»).
type aiTickerForecast struct {
	ai2HistoricalAt     time.Time
	chartCloses         chartCloseSeries
	ForecastSource      *aistrat.ForecastSource      `json:"forecastSource,omitempty"`
	ForecastAlternative *aistrat.ForecastAlternative `json:"forecastAlternative,omitempty"`
	RangeChecks         []aiRangeCheck               `json:"rangeChecks,omitempty"`
	RangeObservation    *ai2RangeObservation         `json:"rangeObservation,omitempty"`
	EveningRange        *ai2RangeObservation         `json:"eveningRangeObservation,omitempty"`
	ClassifierArchive   *classifierChartObservation  `json:"classifierArchive,omitempty"`
	ReversalInput       *aistrat.ForecastInputIssue  `json:"reversalInput,omitempty"`
	Bars                []aiLeanBar                  `json:"bars,omitempty"`     // реальные бары дня (синяя линия)
	IndN                []string                     `json:"indN,omitempty"`     // имена 14 индикаторов (для сетки графиков)
	Forecast            []aistrat.ForecastPoint      `json:"forecast,omitempty"` // прогноз ИИ на остаток сессии (жёлтая линия)
	MarketResearchPath  []aistrat.ForecastPoint      `json:"marketResearchPath,omitempty"`
	MarketAI2Path       []AI2Point                   `json:"marketAI2Path,omitempty"`
	TrajectoryInfo      *chartTrajectoryInfo         `json:"trajectoryInfo,omitempty"`
	MarketWindowEnd     *time.Time                   `json:"marketWindowEnd,omitempty"`
	Plan                *aistrat.ForecastTradePlan   `json:"plan,omitempty"` // точки входа/выхода «ИИ-прогноз»
	// Forecast2 — путь прогноза python-ансамбля ИИ2 («ИИ2-прогноз») на гор. баров
	// (розовая пунктирная линия на тех же графиках, что и жёлтый ИИ-прогноз).
	Forecast2 []AI2Point `json:"forecast2,omitempty"`
	// Forecast3 — консенсусная линия «ИИ + ИИ2» (web_forecast_consensus.go): агрегат
	// двух прогнозов в относительных доходностях с обратно-дисперсионными весами по
	// ширине конусов (циановая линия на графиках). ForecastDivergence — среднее
	// расхождение моделей в п.п. доходности (большое = верить нельзя ни той, ни другой).
	Forecast3          []AI2Point      `json:"forecast3,omitempty"`
	ForecastDivergence float64         `json:"forecastDivergence,omitempty"`
	AI2Rec             *ai2ChartRecord `json:"ai2,omitempty"` // направление/уверенность/ожид. доходность ИИ2
	AI2Comparison      *ai2ChartRecord `json:"ai2Comparison,omitempty"`
	AI2Configured      bool            `json:"ai2Configured"`
	AI2Issue           string          `json:"ai2Issue,omitempty"`
	AI2ForecastIssue   string          `json:"ai2ForecastIssue,omitempty"`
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
	latest := dayStr == ""
	if latest {
		// «Сегодня» — по ТОРГОВОМУ МСК-дню, а не по локальной таймзоне процесса: график
		// нового дня перерисовывается сразу после МСК-полуночи, а не ждёт смены локальной
		// даты (иначе блок «Рынок · подготовка заявок» сутки показывает вчерашний день).
		dayStr = time.Now().In(risk.MSK).Format("2006-01-02")
	}
	day, err := time.ParseInLocation(time.DateOnly, dayStr, risk.MSK)
	if err != nil {
		http.Error(w, "Неверная дата прогноза", http.StatusBadRequest)
		return
	}
	resp := struct {
		Enabled       bool                        `json:"enabled"`
		AI2Configured bool                        `json:"ai2Configured"`
		Day           string                      `json:"day"`
		Forecasts     map[string]aiTickerForecast `json:"forecasts"`
	}{
		Enabled:       d.ai != nil,
		AI2Configured: d.ai2 != nil,
		Day:           dayStr,
		Forecasts:     map[string]aiTickerForecast{},
	}
	detail := r.URL.Query().Get("detail")
	if resp.Enabled || resp.AI2Configured || detail != "" {
		now := time.Now().In(risk.MSK)
		for _, t := range strings.Split(r.URL.Query().Get("tickers"), ",") {
			t = strings.TrimSpace(t)
			if t == "" || !resp.Enabled && !resp.AI2Configured && t != detail {
				continue
			}
			switch {
			case day.After(now):
				source, issue := unavailableFutureAIForecasts(day, resp.AI2Configured)
				resp.Forecasts[t] = aiTickerForecast{Day: dayStr, Ticker: t, AI2Configured: resp.AI2Configured,
					ForecastSource: source, AI2Issue: issue}
			case t == detail:
				resp.Forecasts[t] = d.aiMarketDetail(r.Context(), day, t, now, latest)
			case d.ai != nil:
				resp.Forecasts[t] = d.aiTickerForecastCached(day, t)
			default:
				resp.Forecasts[t] = d.ai2MarketChart(day, t, now)
			}
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// The expanded row uses the same selected session and close clock as the AI
// pages. Its requested date is kept separately for clients following today.
func (d *dashboard) aiMarketDetail(ctx context.Context, day time.Time, ticker string, now time.Time, latest bool) aiTickerForecast {
	f := aiTickerForecast{Day: day.Format(time.DateOnly), Ticker: ticker, AI2Configured: d.ai2 != nil}
	shown, history, _ := d.aiChartSession(ctx, day, ticker, now, latest)
	shownDate := shown.Format(time.DateOnly)
	if shownDate != f.Day {
		f.DayShown = shownDate
	}
	at := chartObservationTime(shownDate, history.bars, now)
	view := d.aiChartForecast(ctx, shown, ticker, time.Time{}, at, history.closes, true)
	view, _ = d.closedPhaseComparison(ctx, shown, ticker, history, at, view)
	if d.aiChartResearch == nil && len(view.ChartBars) > 0 {
		history = history.withBrokerBars(view.ChartBars, ticker, shownDate, now)
		at = chartObservationTime(shownDate, history.bars, now)
	}
	f.RangeChecks = view.rangeChecks(history.closes, now)
	f.Forecast, f.ForecastSource, f.Plan = view.Forecast, &view.Source, view.Plan
	f.ForecastAlternative, f.ReversalInput = view.Alternative, view.ReversalInput
	f.AI2Rec, f.Forecast2, f.AI2Issue, f.AI2ForecastIssue = d.ai2ForecastForChart(ticker, at, history.closes, now)
	f.AI2Comparison = d.ai2ClosedComparison(ctx, ticker, at, history, now)
	f.RangeObservation, f.EveningRange = d.ai2ChartRanges(ticker, shown, time.Time{}, now, history.closes)
	if shownDate == now.In(risk.MSK).Format(time.DateOnly) {
		phase := d.forecastPhase(ticker, at)
		if phase.issue == "" && phase.until.After(at) {
			f.MarketWindowEnd = &phase.until
			f.MarketAI2Path = d.ai2.marketResearchPath(ticker, at, phase, history.closes)
			if d.aiChartResearch != nil && d.ai != nil {
				local := history.closes.withoutConflicts(phase.rangeBars(d.ai.DayBars(shown, ticker)))
				f.MarketResearchPath = d.aiChartResearch.MarketPath(d.ai, shown, at, phase.until, local)
				if len(f.MarketResearchPath) == 0 {
					bars := view.ChartBars
					if len(bars) == 0 {
						bars = d.readAISandboxChartBars(ctx, d.ai, shown, ticker, at)
					}
					broker := history.closes.withoutConflicts(phase.rangeBars(bars))
					f.MarketResearchPath = d.aiChartResearch.MarketPath(d.ai, shown, at, phase.until, broker)
				}
			}
		}
	}
	d.addChartTrajectories(ctx, &f, ticker, at, now, history)
	f.ClassifierArchive = d.classifierForDay(ticker, shown, now)
	f.setChartBars(history, d.aiChartResearch != nil, now)
	d.addMarketChartTrades(&f, shown)
	return f
}

func (d *dashboard) ai2MarketChart(day time.Time, ticker string, now time.Time) aiTickerForecast {
	date := day.Format(time.DateOnly)
	// A market poll covers the whole watchlist. Reuse the price history of
	// charts the user has opened without starting one fetch per ticker.
	d.histMu.Lock()
	entry, ok := d.histCache[ticker+"|"+date]
	if !ok || now.Sub(entry.at) >= time.Minute {
		entry = d.histCache[ticker]
	}
	d.histMu.Unlock()
	var bars []aistrat.BarRecord
	if !entry.at.IsZero() && now.Sub(entry.at) < time.Minute {
		bars = ai2DisplayBars(entry.resp, date, now)
	}
	at := chartObservationTime(date, bars, now)
	f := aiTickerForecast{Day: date, Ticker: ticker, AI2Configured: true}
	view := d.aiChartForecast(context.Background(), day, ticker, time.Time{}, at, nil, true)
	f.ForecastSource = &view.Source
	f.setBars(bars)
	f.AI2Rec, f.Forecast2, f.AI2Issue, f.AI2ForecastIssue = d.ai2ForecastForChart(ticker, at, f.ai2ChartCloses(date, now), now)
	return f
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
		return d.withMarketAI2(d.aiTickerForecastCompute(day, t))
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
		f := c.f
		shown := day
		if f.DayShown != "" {
			if parsed, err := time.Parse("2006-01-02", f.DayShown); err == nil {
				shown = parsed
			}
		}
		source := d.ai.ForecastSourceAt(shown, t, time.Time{})
		if source.Issue != "" || f.ForecastSource == nil || f.ForecastSource.Generation != source.Generation {
			f.Forecast, f.Plan, f.ForecastAlternative = nil, nil, nil
			f.ReversalInput = nil
			if source.Issue == "" {
				source.Issue = "forecast_refresh_pending"
				source.Detail = "Прогноз обновляется после смены параметров; показана фактическая цена."
			}
			f.ForecastSource = &source
		}
		return d.withMarketAI2(f)
	}
	return d.withMarketAI2(aiTickerForecast{Day: day.Format(time.DateOnly), Ticker: t, AI2Configured: d.ai2 != nil})
}

// AI2 publications expire independently of the cached Go chart and quotes.
func (d *dashboard) withMarketAI2(f aiTickerForecast) aiTickerForecast {
	day := f.Day
	if f.DayShown != "" {
		day = f.DayShown
	}
	at, now := f.ai2HistoricalAt, time.Now()
	if day == now.In(risk.MSK).Format(time.DateOnly) {
		at = now
	}
	f.AI2Rec, f.Forecast2, f.AI2Issue, f.AI2ForecastIssue = d.ai2ForecastForChart(f.Ticker, at, f.ai2ChartCloses(day, now), now)
	return f
}

// aiTickerForecastCompute — собственно расчёт набора «бары + прогноз + план + сделки» по тикеру
// (без кэша); выделен из apiAIForecastsHandler, чтобы обернуть его коротким кэшем.
func (d *dashboard) aiTickerForecastCompute(day time.Time, t string) aiTickerForecast {
	dayStr := day.Format("2006-01-02")
	// Нормализуем день к МСК: иначе DayBars/Forecast читают файл дня по UTC-полночи, а бары
	// и сделки дня лежат по МСК (свд -> единый торговый день для графика).
	day = day.In(time.FixedZone("MSK", 3*60*60))
	f := aiTickerForecast{Day: dayStr, Ticker: t, AI2Configured: d.ai2 != nil}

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

	view := d.ai.ForecastChartAt(day, t, time.Time{})
	f.Forecast, f.Plan, f.ForecastSource = view.Forecast, view.Plan, &view.Source
	f.ForecastAlternative = view.Alternative
	f.ReversalInput = view.ReversalInput
	f.ai2HistoricalAt = chartObservationTime(day.Format(time.DateOnly), bars, time.Time{})
	d.addMarketChartTrades(&f, day)
	f.setBars(bars)
	return f
}

func (d *dashboard) addMarketChartTrades(f *aiTickerForecast, day time.Time) {
	// Фактические сделки за день выбранного графика (из движкового хранилища закрытых
	// сделок — то, что real-время исполнилось по этому тикеру): вход/выход с ценой и
	// временем. Рисуем их как «реальные» маркеры на графике подготовки заявок.
	fromDay := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, risk.MSK)
	toDay := fromDay.AddDate(0, 0, 1)
	if d.tr != nil {
		if tr, terr := d.tr.Range(fromDay, toDay); terr == nil {
			f.Trades = histMarkersFor(tr, f.Ticker, fromDay, toDay)
		}
	}
	// Открытые позиции движка: даже если сделка ещё НЕ закрыта (покупка есть, а продажа
	// не совершена), показываем вход на графике — основа открыта сегодня или позже
	// (нулевое время входа — позиция принята от брокера, ставим в начало дня).
	if d.eng != nil {
		for _, op := range d.eng.OpenPositions() {
			if op.Ticker != f.Ticker {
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
}

func (f *aiTickerForecast) setBars(bars []aistrat.BarRecord) {
	f.setChartBars(aiChartData{bars: bars}, false, time.Now())
}

func (f *aiTickerForecast) setChartBars(history aiChartData, atClose bool, now time.Time) {
	f.chartCloses = history.closes
	shown := f.Day
	if f.DayShown != "" {
		shown = f.DayShown
	}
	for _, b := range history.bars {
		closedAt := aiChartClosedAt(b).In(risk.MSK)
		at := b.Bar.Time
		if atClose {
			at = closedAt
			if at.After(now) || at.Format(time.DateOnly) != shown {
				continue
			}
		}
		if f.IndN == nil && len(b.IndN) > 0 {
			f.IndN = b.IndN
		}
		f.Bars = append(f.Bars, aiLeanBar{
			confirmedAt: confirmedChartClose(b, f.Ticker),
			T:           at.Format(time.RFC3339),
			C:           b.Bar.Close,
			Ind:         b.Ind,
			GapBefore:   history.gaps[closedAt.UnixNano()],
		})
	}
}

// aiForecastAtResp содержит наблюдения за сессию и оценки на момент At (HH:MM МСК).
type aiForecastAtResp struct {
	HistoryForecast *historyForecast `json:"historyForecast,omitempty"`
	aiTickerForecast
	Enabled           bool   `json:"enabled"`
	At                string `json:"at"`                      // HH:MM (МСК) точки прогноза
	ObservationAt     string `json:"observationAt,omitempty"` // HH:MM (МСК) наблюдения при автоматическом сравнении
	MaxBar            string `json:"maxBar"`                  // время последнего закрытия (HH:MM МСК)
	SelectableThrough string `json:"selectableThrough,omitempty"`
	PreviousSession   string `json:"previousSession,omitempty"`
}

func (resp *aiForecastAtResp) setTimeBounds(lastClose, now time.Time) {
	if lastClose.IsZero() {
		return
	}
	resp.MaxBar = lastClose.In(risk.MSK).Format("15:04")
	latest := lastClose
	include := func(published time.Time) {
		// A manual selection reads at the start of its minute.
		minute := published.Truncate(time.Minute)
		if minute.Before(published) {
			minute = minute.Add(time.Minute)
		}
		if minute.After(latest) && !minute.After(now) && minute.In(risk.MSK).Format(time.DateOnly) == resp.Day {
			latest = minute
		}
	}
	if source := resp.ForecastSource; source != nil && source.PublishedAt != nil {
		include(*source.PublishedAt)
	}
	if rec := resp.AI2Rec; rec != nil {
		if rec.PublishedAt != nil {
			include(*rec.PublishedAt)
		}
		if publication := rec.ForecastPublication; publication != nil && publication.PublishedAt != nil {
			include(*publication.PublishedAt)
		}
	}
	for _, observation := range []*ai2RangeObservation{resp.RangeObservation, resp.EveningRange} {
		if observation != nil && observation.Publication != nil {
			include(observation.Publication.PublishedAt)
		}
	}
	if classifier := resp.ClassifierArchive; classifier != nil && classifier.Publication != nil {
		include(classifier.Publication.CapturedAt)
	}
	if latest.After(lastClose) {
		resp.SelectableThrough = latest.In(risk.MSK).Format("15:04")
	}
}

type aiRangeCheck struct {
	Minutes    int                        `json:"minutes"`
	Time       string                     `json:"time"`
	Low        float64                    `json:"low"`
	High       float64                    `json:"high"`
	Status     string                     `json:"status"`
	Actual     float64                    `json:"actual,omitempty"`
	Inside     *bool                      `json:"inside,omitempty"`
	Miss       *float64                   `json:"miss,omitempty"` // signed distance to the nearest bound; zero inside
	Comparison *aiRangeIntervalComparison `json:"intervalComparison,omitempty"`
}

type aiRangeIntervalComparison struct {
	ModelScoreBP     float64 `json:"modelScoreBP"`
	LastCloseScoreBP float64 `json:"lastCloseScoreBP"`
}

func aiRangeChecks(alt *aistrat.ForecastAlternative, closes chartCloseSeries, now time.Time, sourceIssue string) []aiRangeCheck {
	if alt == nil || alt.Method != aistrat.PriceRangeMethod || len(alt.Points) < 2 {
		return nil
	}
	anchor, err := time.Parse(time.RFC3339, alt.Points[0].Time)
	if err != nil {
		return nil
	}
	price := alt.Points[0].Price
	checks := make([]aiRangeCheck, 0, len(alt.Points)-1)
	for _, point := range alt.Points[1:] {
		target, err := time.Parse(time.RFC3339, point.Time)
		if err != nil || !target.After(anchor) || !fillNumber(point.Lo) || !fillNumber(point.Hi) || point.Lo <= 0 || point.Hi < point.Lo {
			continue
		}
		minutes := int(target.Sub(anchor) / time.Minute)
		row := aiRangeCheck{Minutes: minutes, Time: target.In(risk.MSK).Format("15:04"), Low: point.Lo, High: point.Hi}
		switch actual := closes[target.UnixNano()]; {
		case target.After(now):
			row.Status = "pending"
		case sourceIssue != "":
			row.Status = sourceIssue
		case closes.conflictsAt(anchor):
			row.Status = forecastSourceCloseConflict
		case closes.conflictsAt(target):
			row.Status = forecastOutcomeCloseConflict
		case !fillNumber(actual) || actual <= 0:
			row.Status = "close_unavailable"
		default:
			inside := point.Lo <= actual && actual <= point.Hi
			miss := actual - math.Min(math.Max(actual, point.Lo), point.Hi)
			row.Status, row.Actual, row.Inside, row.Miss = "observed", actual, &inside, &miss
			if price > 0 && fillNumber(price) {
				_, score := forecastIntervalScore(price, actual, [2]float64{point.Lo, point.Hi})
				lastClose := forecastLastCloseIntervalScore(price, actual, point.Hi-point.Lo)
				if fillNumber(score) && fillNumber(lastClose) {
					row.Comparison = &aiRangeIntervalComparison{ModelScoreBP: score, LastCloseScoreBP: lastClose}
				}
			}
		}
		checks = append(checks, row)
	}
	return checks
}

// apiAIForecastAtHandler отдаёт данные для выбранной точки ползунка.
// Без t используется текущее время для сегодняшней сессии и время последнего
// закрытия последней записанной свечи для прошлой.
//
//	/api/ai-strategy/forecast-at?ticker=SBER&day=YYYY-MM-DD[&t=HH:MM]
//
// t — время в Москве. Для расчёта берутся интервалы, закрытые к этому времени.
func (d *dashboard) apiAIForecastAtHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	noStore(w)
	now := time.Now().In(risk.MSK)
	dayStr := r.URL.Query().Get("day")
	tStr := r.URL.Query().Get("t")
	latestSession := dayStr == "" && tStr == "" && r.URL.Query().Get("session") == "latest"
	if dayStr == "" {
		// «Сегодня» — по ТОРГОВОМУ МСК-дню, а не по локальной таймзоне процесса: график
		// нового дня перерисовывается сразу после МСК-полуночи, а не ждёт смены локальной
		// даты (иначе блок «Рынок · подготовка заявок» сутки показывает вчерашний день).
		dayStr = now.Format(time.DateOnly)
	}
	day, err := time.ParseInLocation(time.DateOnly, dayStr, risk.MSK)
	if err != nil {
		http.Error(w, "Неверная дата прогноза", http.StatusBadRequest)
		return
	}
	ticker := r.URL.Query().Get("ticker")
	at := time.Time{}
	if tStr != "" {
		clock, err := time.Parse("15:04", tStr)
		if err != nil || clock.Format("15:04") != tStr {
			http.Error(w, "Неверное время прогноза", http.StatusBadRequest)
			return
		}
		at = day.Add(time.Duration(clock.Hour())*time.Hour + time.Duration(clock.Minute())*time.Minute)
	}
	rangeAt := at

	resp := aiForecastAtResp{Enabled: d.ai != nil, At: "", MaxBar: ""}
	resp.aiTickerForecast = aiTickerForecast{Day: dayStr, Ticker: ticker, AI2Configured: d.ai2 != nil}
	day, history, previous := d.aiChartSession(r.Context(), day, ticker, now, latestSession)
	dayStr = day.Format(time.DateOnly)
	resp.Day, resp.PreviousSession = dayStr, previous
	if at.IsZero() {
		at = chartObservationTime(dayStr, history.bars, now)
	}
	if at.IsZero() && day.After(now) {
		at = day
	}
	if !at.IsZero() {
		resp.At = at.In(risk.MSK).Format("15:04")
	}
	if at.After(now) {
		resp.ForecastSource, resp.AI2Issue = unavailableFutureAIForecasts(at, resp.AI2Configured)
	} else {
		view := d.aiChartForecast(r.Context(), day, ticker, at, at, history.closes, tStr == "")
		pathAt := at
		if tStr == "" {
			var comparisonAt time.Time
			view, comparisonAt = d.closedPhaseComparison(r.Context(), day, ticker, history, at, view)
			if !comparisonAt.IsZero() {
				resp.At = comparisonAt.In(risk.MSK).Format("15:04")
				pathAt = comparisonAt
			}
		}
		if d.aiChartResearch == nil && len(view.ChartBars) > 0 {
			history = history.withBrokerBars(view.ChartBars, ticker, dayStr, now)
		}
		if len(history.bars) >= 2 {
			resp.PreviousSession = ""
		}
		if at.IsZero() {
			at = chartObservationTime(dayStr, history.bars, now)
			if !at.IsZero() {
				resp.At = at.In(risk.MSK).Format("15:04")
			}
		}
		resp.AI2Rec, resp.Forecast2, resp.AI2Issue, resp.AI2ForecastIssue = d.ai2ForecastForChart(ticker, at, history.closes, now)
		resp.AI2Comparison = d.ai2ClosedComparison(r.Context(), ticker, at, history, now)
		if len(history.bars) > 0 || view.publication != nil {
			resp.RangeChecks = view.rangeChecks(history.closes, now)
			resp.Forecast, resp.Plan, resp.ForecastAlternative = view.Forecast, view.Plan, view.Alternative
			if tStr == "" && view.Alternative != nil && view.Alternative.Method == aistrat.PriceRangeMethod && view.Source.At.Before(at) {
				resp.At = view.Source.At.In(risk.MSK).Format("15:04")
			}
		}
		resp.ForecastSource = &view.Source
		resp.ReversalInput = view.ReversalInput
		if pathAt.IsZero() {
			pathAt = at
		}
		d.addChartTrajectories(r.Context(), &resp.aiTickerForecast, ticker, pathAt, now, history)
		if tStr == "" && resp.TrajectoryInfo == nil && !at.IsZero() && !sameChartDay(at, now) {
			// A completed session has no future points at its final close.
			// Show a comparison from an earlier close on the selected day.
			earlier := at.Add(-30 * time.Minute)
			if sameChartDay(earlier, at) {
				d.addChartTrajectories(r.Context(), &resp.aiTickerForecast, ticker, earlier, now, history)
				if resp.TrajectoryInfo != nil {
					resp.At = resp.TrajectoryInfo.At.In(risk.MSK).Format("15:04")
				}
			}
		}
	}

	// Бары дня — ВСЕ (полный день), НЕ режем по at: реальная линия цены на странице рисуется
	// «как состоявшийся» весь известный день и НЕ перестраивается при движении ползунка.
	// at лишь указывает, от какой точки истории строить прогноз и точки BUY/SELL — реальный
	// график остаётся полным (для завершённого прошлого дня — всё до конца сессии, для
	// текущего — до последнего реального бара). Имена индикаторов — один раз на тикер.
	resp.RangeObservation, resp.EveningRange = d.ai2ChartRanges(ticker, day, rangeAt, now, history.closes)
	if tStr == "" {
		resp.ClassifierArchive = d.classifierForDay(ticker, day, now)
		if !at.IsZero() {
			if clock := at.In(risk.MSK).Format("15:04"); clock != resp.At {
				resp.ObservationAt = clock
			}
		}
	} else {
		resp.ClassifierArchive = d.classifierForChart(ticker, day, at, now)
	}
	historyAt := at
	if resp.TrajectoryInfo != nil {
		historyAt = resp.TrajectoryInfo.SelectedAt
	}
	resp.HistoryForecast = d.historicalForecast(r.Context(), ticker, historyAt, now, history)
	resp.setTimeBounds(lastAIChartClose(dayStr, history.bars, now), now)
	resp.setChartBars(history, d.aiChartResearch != nil, now)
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
	result, _ := d.ai.LabelAllAndRetrainContext(r.Context())
	_ = json.NewEncoder(w).Encode(result)
}
