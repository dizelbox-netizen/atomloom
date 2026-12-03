package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"tradertip/internal/ai2"
	"tradertip/internal/ai2runtime"
	"tradertip/internal/moex"
	"tradertip/internal/release"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

// AI2Rec — прогноз питон-ансамбля (trading_system/) по одному тикеру.
// Файл predictions.json пишет python main.py (см. trading_system/README.md);
// движок читает его лениво с контролем mtime.
type AI2Rec struct {
	executionProof         *ai2ReleaseProof
	publishedAt            time.Time
	archived               bool
	marketPath             []AI2Point
	ExecutionReleaseID     string                 `json:"execution_release_id,omitempty"`
	ExecutionReleaseReason string                 `json:"execution_release_reason,omitempty"`
	SchemaVersion          string                 `json:"schema_version"`
	SourceBar              time.Time              `json:"source_bar,omitempty"`
	AsOf                   time.Time              `json:"as_of"`
	PublishedAt            *time.Time             `json:"published_at,omitempty"`
	ValidUntil             time.Time              `json:"valid_until"`
	ValidationStatus       string                 `json:"validation_status"`
	ExecutionApproval      string                 `json:"execution_approval"`
	NoBuy                  bool                   `json:"no_buy"`
	NoBuyReason            string                 `json:"no_buy_reason"`
	Regime                 string                 `json:"regime"`
	HistoricalNoBuyPeriods []AI2NoBuyPeriod       `json:"historical_no_buy_periods,omitempty"`
	Direction              int                    `json:"direction"`       // 1 buy | -1 sell | 0 hold
	Confidence             float64                `json:"confidence"`      // 0..1 уверенность мета-модели
	ExpectedReturn         float64                `json:"expected_return"` // ожидаемая доходность за гор., доля
	ExpectedHorizonMinutes int                    `json:"expected_return_horizon_minutes,omitempty"`
	SourceClose            float64                `json:"source_close,omitempty"`
	RiskScore              float64                `json:"risk_score"`         // 0..1
	PositionSizeHint       float64                `json:"position_size_hint"` // 0..1 подсказка размера
	SignalAgreement        bool                   `json:"signal_agreement"`   // подмодели согласны
	MetaPass               bool                   `json:"meta_pass"`          // мета-модель пропустила сигнал (threshold)
	EntryCheck             *ai2runtime.EntryCheck `json:"entry_check,omitempty"`
	PathUncertainty        float64                `json:"path_uncertainty"`   // ширина конуса 10-90% на гор.сигнала, доля
	Forecast               []AI2Point             `json:"forecast,omitempty"` // путь прогноза (гор. баров) — розовая линия
	ForecastQuality        *AI2ForecastQuality    `json:"forecast_quality,omitempty"`
	Models                 map[string]float64     `json:"models,omitempty"` // прогнозы подмоделей
}

type AI2ForecastQuality = ai2runtime.ForecastQuality
type AI2ForecastHorizonQuality = ai2runtime.ForecastHorizonQuality

// AI2NoBuyPeriod records decisions computed on held-out historical timestamps.
type AI2NoBuyPeriod struct {
	From      string `json:"from"`
	Through   string `json:"through"`
	Reason    string `json:"reason"`
	Regime    string `json:"regime"`
	Effective string `json:"effective"`
}

func (r *AI2Rec) entryEligible(now time.Time) bool {
	return ai2runtime.Eligible(ai2RuntimeRecord(r), r.hasExecutionRelease(now), now)
}

// AI2Point — точка прогнозного пути ИИ2-прогноз (для графика). Lo/Hi — конус
// неопределённости (квантили 10/90% будущей доходности) — рисуется полосой
// вокруг розовой линии; 0 — старый прогноз без конуса.
type AI2Point = ai2runtime.Point

// ai2File — корень данных ИИ2 (predictions.json и csv/).
type ai2File struct {
	sourceRaw   string            // immutable exact accepted bytes, not a producer field
	GeneratedAt string            `json:"generated_at"`
	Timeframe   string            `json:"timeframe"`
	Horizon     int               `json:"horizon"`
	Tickers     map[string]AI2Rec `json:"tickers"`
}

// AI2 — потокобезопасное хранилище прогнозов ИИ2 с ленивой перезагрузкой по mtime.
type AI2 struct {
	mu            sync.Mutex
	release       *ai2ReleaseTrust
	chartResearch *AI2 // optional alternative publication for charts
	sandboxRange  string
	path          string
	maxUnc        float64 // гейт входов по ширине конуса (0 — выкл)
	mtime         time.Time
	loggedMtime   time.Time // mtime, о котором уже писали в лог — иначе спам на каждый вызов load()
	data          *ai2File
	fails         int
	loadIssue     string
	inputStatus   ai2InputStatus
}

type ai2InputStatus struct {
	ObservedAt time.Time         `json:"observed_at"`
	Issues     map[string]string `json:"issues"`
	mtime      time.Time
}

func (a *AI2) producerInputIssue(ticker string, at time.Time) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	path := strings.TrimSuffix(a.path, ".json") + ".inputs.json"
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if !st.ModTime().Equal(a.inputStatus.mtime) {
		raw, err := researchstore.ReadFile(path, 64<<10)
		if err != nil || release.CheckJSON(raw) != nil {
			return ""
		}
		var status ai2InputStatus
		if json.Unmarshal(raw, &status) != nil || status.ObservedAt.IsZero() || len(status.Issues) > 1024 {
			return ""
		}
		status.mtime = st.ModTime()
		a.inputStatus = status
	}
	if status := a.inputStatus; !at.Before(status.ObservedAt) && at.Sub(status.ObservedAt) < ai2runtime.MaxAge {
		switch issue := status.Issues[ticker]; issue {
		case "prediction_insufficient_history", "prediction_insufficient_training", "prediction_input_coverage_unconfirmed",
			"prediction_input_stale", "prediction_features_missing", "prediction_calculation_failed":
			return issue
		}
	}
	return ""
}

// NewAI2 создаёт хранилище прогнозов ИИ2 (path — файл predictions.json).
// maxUnc — порог ширины конуса неопределённости (path_uncertainty, доля
// цены): прогнозы с более широким конусом не ведут к входам ИИ2-стратегий
// (0 — гейт выключен).
func NewAI2(path string, maxUnc float64) *AI2 { return &AI2{path: path, maxUnc: maxUnc} }

// uncertain — конус шире порога (модель «не видит» ход; гейт входов).
func (a *AI2) uncertain(r *AI2Rec) bool {
	return r != nil && ai2runtime.Uncertain(a.maxUnc, r.PathUncertainty)
}

// forecastAt screens point estimates at their original prices and timestamps.
func (r *AI2Rec) forecastAt(at time.Time) ([]AI2Point, string) {
	return ai2RuntimeRecord(r).ForecastAt(at, r.sandboxResearch())
}

func (r *AI2Rec) sandboxResearch() bool {
	return r != nil && r.ForecastQuality != nil && r.ForecastQuality.InputContract == ai2.SandboxHistoryContract &&
		r.ValidationStatus == "unvalidated" && r.ExecutionApproval == "research_only" && r.ExecutionReleaseID == ""
}

// The research producer publishes these model estimates separately from the
// screened forecast. Only a market chart may consume them.
func (a *AI2) marketResearchPath(ticker string, at time.Time, phase chartTradingPhase, closes chartCloseSeries) []AI2Point {
	if a == nil || phase.issue != "" || !phase.until.After(at) {
		return nil
	}
	source := a.chartResearch
	if source == nil && a.sandboxRange != "" {
		source = a
	}
	r, _ := source.chartRecommendation(ticker, at)
	const step = 15 * time.Minute
	if !r.sandboxResearch() || r.ForecastQuality.IntervalMinutes != 15 ||
		!r.SourceBar.Equal(r.SourceBar.Truncate(step)) || !r.SourceBar.Add(step).Equal(r.AsOf) ||
		r.SourceBar.Before(phase.from) || !fillNumber(r.SourceClose) || r.SourceClose <= 0 || r.chartSourceIssue(closes) != "" {
		return nil
	}
	points := []AI2Point{{Time: r.AsOf, Price: r.SourceClose}}
	previous := r.AsOf
	for _, point := range r.marketPath {
		if !point.Time.After(previous) || point.Time.Sub(r.AsOf)%step != 0 || !fillNumber(point.Price) || point.Price <= 0 {
			return nil
		}
		previous = point.Time
		if point.Time.After(at) && !point.Time.After(phase.until) {
			points = append(points, AI2Point{Time: point.Time, Price: point.Price})
		}
	}
	if len(points) < 2 {
		return nil
	}
	return points
}

// load перечитывает predictions.json, если файл обновился. Ошибки не фатальны:
// питон может писать файл в момент чтения или ещё не создать его.
func (a *AI2) load() *ai2File {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := os.Stat(a.path)
	if err != nil {
		a.fails++
		a.loadIssue = "prediction_file_unavailable"
		if os.IsNotExist(err) {
			a.loadIssue = "prediction_file_missing"
		}
		return a.data
	}
	if a.data != nil && st.ModTime().Equal(a.mtime) {
		a.loadIssue = ""
		return a.data
	}
	raw, err := os.ReadFile(a.path)
	if err != nil {
		a.fails++
		a.loadIssue = "prediction_file_unavailable"
		return a.data
	}
	if release.CheckJSON(raw) != nil {
		a.fails++
		a.loadIssue = "prediction_file_invalid"
		log.Printf("[ai2] predictions.json: некорректный или неоднозначный JSON")
		return a.data
	}
	var publication struct {
		ai2File
		Tickers map[string]struct {
			AI2Rec
			MarketPath json.RawMessage `json:"market_research_path"`
		} `json:"tickers"`
	}
	if err := json.Unmarshal(raw, &publication); err != nil {
		// Возможно, файл в момент записи частично не дописан — не портим старые данные.
		a.fails++
		a.loadIssue = "prediction_file_invalid"
		log.Printf("[ai2] predictions.json не читается: %v", err)
		return a.data
	}
	if len(publication.Tickers) == 0 {
		// Файл без тикеров (мусор вроде «{}» от прерванного/неудавшегося прогона) — прежние
		// прогнозы НЕ затираем: лучше немного устаревшие данные, чем молчащие стратегии.
		a.fails++
		a.loadIssue = "prediction_file_empty"
		log.Printf("[ai2] predictions.json без тикеров — игнорирую, держу прежние прогнозы")
		return a.data
	}
	f := publication.ai2File
	f.Tickers = make(map[string]AI2Rec, len(publication.Tickers))
	for ticker, decoded := range publication.Tickers {
		record := decoded.AI2Rec
		if record.sandboxResearch() && len(decoded.MarketPath) > 0 {
			var points []AI2Point
			if json.Unmarshal(decoded.MarketPath, &points) == nil {
				record.marketPath = points
			}
		}
		f.Tickers[ticker] = record
	}
	f.sourceRaw = string(raw)
	a.data, a.mtime, a.fails = &f, st.ModTime(), 0
	a.loadIssue = ""
	return a.data
}

// RecommendationByTicker — прогноз ИИ2 по тикеру (nil, если данных нет).
func (a *AI2) RecommendationByTicker(ticker string) *AI2Rec {
	return a.RecommendationByTickerAt(ticker, time.Now())
}

// One explicit clock is shared by release verification and signal eligibility.
func (a *AI2) RecommendationByTickerAt(ticker string, at time.Time) *AI2Rec {
	r, _, _ := a.recommendationObservedAt(ticker, at, false)
	return r
}
func (a *AI2) recommendationObservedAt(ticker string, at time.Time, capture bool) (*AI2Rec, *ai2runtime.Snapshot, error) {
	if a == nil {
		return nil, nil, nil
	}
	f := a.load()
	if f == nil {
		if !capture {
			return nil, nil, nil
		}
		s, err := a.tryRuntimeSnapshot()
		return nil, s, err
	}
	if r, ok := f.Tickers[ticker]; ok {
		// Detach all nested data before exposing the diagnostic cache to callers.
		if r.PublishedAt != nil {
			stamp := *r.PublishedAt
			r.PublishedAt = &stamp
		}
		r.publishedAt = ai2runtime.RecordPublicationAt(f.GeneratedAt, r.AsOf, r.PublishedAt)
		r.Forecast = append([]AI2Point(nil), r.Forecast...)
		r.marketPath = append([]AI2Point(nil), r.marketPath...)
		if r.EntryCheck != nil {
			check := *r.EntryCheck
			r.EntryCheck = &check
		}
		if q := r.ForecastQuality; q != nil {
			copied := *q
			copied.Horizons = make(map[int]AI2ForecastHorizonQuality, len(q.Horizons))
			for h, evidence := range q.Horizons {
				if evidence.ModelRMSE != nil {
					value := *evidence.ModelRMSE
					evidence.ModelRMSE = &value
				}
				copied.Horizons[h] = evidence
			}
			r.ForecastQuality = &copied
		}
		r.HistoricalNoBuyPeriods = append([]AI2NoBuyPeriod(nil), r.HistoricalNoBuyPeriods...)
		if r.Models != nil {
			models := make(map[string]float64, len(r.Models))
			for name, value := range r.Models {
				models[name] = value
			}
			r.Models = models
		}
		var inputs *ai2runtime.Inputs
		if capture {
			inputs = &ai2runtime.Inputs{Display: ai2DisplayRaw(f)}
		}
		r = a.executionRecommendationObserved(ticker, r, at, inputs)
		if !capture {
			return &r, nil, nil
		}
		s, err := ai2runtime.Capture(*inputs)
		return &r, s, err
	}
	if !capture {
		return nil, nil, nil
	}
	s, err := a.tryRuntimeSnapshot()
	return nil, s, err
}

func (a *AI2) chartRecommendation(ticker string, at time.Time) (*AI2Rec, string) {
	if a == nil {
		return nil, ""
	}
	if at.IsZero() {
		return nil, "prediction_observation_time_unavailable"
	}
	r := a.RecommendationByTickerAt(ticker, at)
	if r == nil {
		archived, archiveIssue := a.findArchivedChartRecommendation(ticker, at, nil)
		if archived != nil {
			return archived, ""
		}
		if archiveIssue != "" {
			return nil, archiveIssue
		}
		a.mu.Lock()
		issue := a.loadIssue
		a.mu.Unlock()
		if issue == "" || issue == "prediction_file_missing" {
			if inputIssue := a.producerInputIssue(ticker, at); inputIssue != "" {
				return nil, inputIssue
			}
		}
		if issue == "" {
			issue = "prediction_ticker_missing"
		}
		return nil, issue
	}
	issue := chartRecommendationIssue(r, at)
	switch issue {
	case "":
		return r, ""
	case "prediction_after_selected_time", "prediction_clock_invalid":
		archived, archiveIssue := a.findArchivedChartRecommendation(ticker, at, nil)
		if archived != nil {
			return archived, ""
		}
		if archiveIssue != "" {
			return nil, archiveIssue
		}
		if issue == "prediction_after_selected_time" && r.AsOf.After(at) {
			return nil, "prediction_archive_gap"
		}
	case "prediction_expired":
		if inputIssue := a.producerInputIssue(ticker, at); inputIssue != "" {
			return nil, inputIssue
		}
	}
	return nil, issue
}

func chartRecommendationIssue(r *AI2Rec, at time.Time) string {
	switch {
	case r.SchemaVersion != "causal-v2" || r.AsOf.IsZero() || r.publishedAt.IsZero() ||
		r.publishedAt.Before(r.AsOf) || !r.ValidUntil.After(r.AsOf):
		return "prediction_clock_invalid"
	case r.publishedAt.After(at):
		return "prediction_after_selected_time"
	case !at.Before(r.ValidUntil) || at.Sub(r.AsOf) > ai2runtime.MaxAge:
		return "prediction_expired"
	default:
		return ""
	}
}

type ai2ChartRecord struct {
	*AI2Rec
	phase               chartTradingPhase
	SourceIssue         string            `json:"source_issue,omitempty"`
	EntryAssessment     string            `json:"entry_assessment,omitempty"`
	Archived            bool              `json:"archived,omitempty"`
	Outcomes            []ai2Outcome      `json:"outcomes,omitempty"`
	ModuleOutcome       *ai2ModuleOutcome `json:"module_outcome,omitempty"`
	ForecastPublication *ai2ChartRecord   `json:"forecast_publication,omitempty"`
}

func (a *AI2) chartForecast(ticker string, at time.Time) (*ai2ChartRecord, []AI2Point, string, string) {
	return a.chartForecastInPhase(ticker, at, chartTradingPhase{}, nil)
}

// A publication with a remaining target takes precedence. A publication with
// elapsed, verified targets still provides evidence for the outcomes table.
func ai2ChartRemainingTargets(points []AI2Point, at time.Time) ([]AI2Point, int) {
	for i, point := range points {
		if point.Time.After(at) {
			return points[i:], 2
		}
	}
	if len(points) > 0 {
		return nil, 1
	}
	return nil, 0
}

func (a *AI2) chartForecastInPhase(ticker string, at time.Time, phase chartTradingPhase, closes chartCloseSeries) (*ai2ChartRecord, []AI2Point, string, string) {
	project := func(rec *AI2Rec) ([]AI2Point, []AI2Point, int, string) {
		points, issue := phase.ai2PointsAt(rec, at)
		if sourceIssue := rec.chartSourceIssue(closes); sourceIssue != "" {
			return points, nil, 0, sourceIssue
		}
		remaining, priority := ai2ChartRemainingTargets(points, at)
		if priority == 1 {
			issue = "forecast_targets_elapsed_at_selection"
		}
		return points, remaining, priority, issue
	}
	r, issue := a.chartRecommendation(ticker, at)
	source := a
	points, remaining, priority, forecastIssue := project(r)
	module, modulePoints := r, points
	if a != nil && a.chartResearch != nil {
		research, publicationIssue := a.chartResearch.chartRecommendation(ticker, at)
		if research.sandboxResearch() {
			researchPoints, researchRemaining, researchPriority, researchIssue := project(research)
			if r == nil || researchPriority > priority || researchPriority == priority && research.AsOf.After(r.AsOf) {
				r, points, issue, forecastIssue = research, researchPoints, "", researchIssue
				source = a.chartResearch
				remaining = researchRemaining
			}
		} else if r == nil {
			switch publicationIssue {
			case "", "prediction_file_missing", "prediction_ticker_missing":
				// Keep the main source's reason when there is no chart information.
			default:
				issue = publicationIssue
			}
		}
	}
	if r == nil {
		return nil, nil, issue, ""
	}
	if module == nil {
		module = r
	}
	view := &ai2ChartRecord{AI2Rec: module, Archived: module.archived, phase: phase}
	if module.sandboxResearch() {
		view.EntryAssessment = "допуск к сделкам ещё не подтверждён"
	} else if module.EntryCheck != nil {
		result, _ := ai2runtime.BuiltinPolicy(a.maxUnc).Signals(ai2RuntimeRecord(module), module.hasExecutionRelease(at), at)
		view.EntryAssessment = strings.TrimPrefix(result.Detail, "ИИ2-модуль: ")
	}
	if module != r {
		// The chart can select another publication without changing the module's recommendation.
		module.Forecast = modulePoints
		view.ForecastPublication = &ai2ChartRecord{AI2Rec: r, Archived: r.archived, phase: phase}
	}
	r.Forecast = points
	if phase.issue == "" && !phase.until.IsZero() && len(remaining) == 0 {
		// Keep the latest module direction and look only within the same
		// provider's still-valid archived publications for the plotted path.
		var archivedPoints []AI2Point
		archived, _ := source.findArchivedChartRecommendation(ticker, at, func(rec *AI2Rec) bool {
			if !rec.AsOf.Before(r.AsOf) {
				return false
			}
			points, future, _, _ := project(rec)
			if len(future) == 0 {
				return false
			}
			archivedPoints, remaining = points, future
			return true
		})
		if archived != nil {
			archived.Forecast = archivedPoints
			view.ForecastPublication = &ai2ChartRecord{AI2Rec: archived, phase: phase, Archived: true}
			forecastIssue = ""
		}
	}
	return view, remaining, "", forecastIssue
}

// Stale — давность predictions.json (0, если файл не читался).
func (a *AI2) Stale() time.Duration {
	f := a.load()
	if f == nil {
		return 0
	}
	t, err := time.Parse(time.RFC3339, f.GeneratedAt)
	if err != nil {
		return 0
	}
	return time.Since(t)
}

// ai2Signals obtains one AI2 record, receipt time and release observation for
// the module and forecast features consumed by one ticker evaluation.
func ai2Signals(a *AI2, capture ...bool) func(string) (strategy.Result, strategy.Result) {
	return func(ticker string) (strategy.Result, strategy.Result) {
		if len(capture) == 1 && capture[0] {
			return ai2ObservedSignalsAt(a, ticker, time.Now())
		}
		return ai2ResultsAt(a, ticker, time.Now(), nil)
	}
}

// Legacy single-component adapters remain available to explicit callers.
// The application binds ai2Signals so a ticker evaluation cannot mix reads.
func ai2StrategySignal(a *AI2) func(string) strategy.Result {
	return func(ticker string) strategy.Result { m, _ := ai2ResultsAt(a, ticker, time.Now(), nil); return m }
}

func ai2ProgSignal(a *AI2) func(string) strategy.Result {
	return func(ticker string) strategy.Result { _, p := ai2ResultsAt(a, ticker, time.Now(), nil); return p }
}

// Optional research trace captures this actual call, never probes a provider twice.
func ai2ResultsAt(a *AI2, ticker string, at time.Time, trace *ai2ProviderTrace) (strategy.Result, strategy.Result) {
	var r *AI2Rec
	max := 0.0
	if trace != nil {
		*trace = ai2ProviderTrace{Ticker: ticker, At: at}
	}
	if a != nil {
		max = a.maxUnc
		if trace == nil {
			r = a.RecommendationByTickerAt(ticker, at)
		} else {
			var state *ai2runtime.Snapshot
			var err error
			r, state, err = a.recommendationObservedAt(ticker, at, true)
			if err != nil || state == nil {
				trace.Issue = "snapshot_unavailable"
			} else {
				trace.State = string(state.Artifact())
			}
		}
	}
	m, p := ai2runtime.BuiltinPolicy(max).Signals(ai2RuntimeRecord(r), r.hasExecutionRelease(at), at)
	if trace != nil {
		trace.Module, trace.Forecast = m, p
	}
	return m, p
}

// runAI2Export — фоновый экспорт собранных ИИ-модулем 1-минутных баров
// (ai_strategy_data/raw/ГГГГ/ММ/ДД/<ТИКЕР>.txt) в M15-CSV для питон-системы:
// <ai2dir>/csv/<ТИКЕР>.csv с колонками date,open,high,low,close,volume.
// Каждые 30 минут дописывает новые дни (инкрементально по датам в файле).
func exportAI2Candles(rawDir, csvDir string, days int, tickers []string) {
	if days <= 0 {
		days = 400
	}
	if n := ai2.ExportCompleteOnce(rawDir, csvDir, days, tickers, 120); n > 0 {
		log.Printf("[ai2] экспорт CSV: %d тикеров → %s", n, csvDir)
	}
}

func runAI2Export(ctx context.Context, rawDir, csvDir string, days int, tickers []string) {
	exportAI2Candles(rawDir, csvDir, days, tickers)
	tk := time.NewTicker(30 * time.Minute)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			exportAI2Candles(rawDir, csvDir, days, tickers)
		}
	}
}

// writeAI2CSV — обёртка над internal/ai2.WriteCSV (формат CSV движка ИИ2).
func writeAI2CSV(path string, bars []moex.Candle) error {
	return ai2.WriteCSV(path, bars)
}
