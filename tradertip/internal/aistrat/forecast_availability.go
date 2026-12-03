package aistrat

import (
	"fmt"
	"slices"
	"time"
)

// ForecastSource describes a necessary time check, never a release or a proof of
// complete provenance. Accuracy and full decision lineage are still outside
// this diagnostic contract. All authority flags stay false.
type ForecastSource struct {
	Generation             uint64     `json:"generation"`
	Method                 string     `json:"method"`
	At                     time.Time  `json:"at"`
	InputsAvailableThrough time.Time  `json:"inputsAvailableThrough,omitempty"`
	InputBoundKnown        bool       `json:"inputBoundKnown"`
	Issue                  string     `json:"issue,omitempty"`
	Detail                 string     `json:"detail"`
	Scope                  string     `json:"scope"`
	PublicationSHA256      string     `json:"publicationSHA256,omitempty"`
	PublishedAt            *time.Time `json:"publishedAt,omitempty"`
	OnlyTrainingTicker     string     `json:"onlyTrainingTicker,omitempty"`
	ValidatedOOS           bool       `json:"validatedOOS"`
	ExecutionAuthorized    bool       `json:"executionAuthorized"`
	LiveAuthorized         bool       `json:"liveAuthorized"`
}

type ForecastView struct {
	Forecast      []ForecastPoint      `json:"forecast,omitempty"`
	Alternative   *ForecastAlternative `json:"forecastAlternative,omitempty"`
	Plan          *ForecastTradePlan   `json:"plan,omitempty"`
	Source        ForecastSource       `json:"forecastSource"`
	ReversalInput *ForecastInputIssue  `json:"reversalInput,omitempty"`
	ChartBars     []BarRecord          `json:"-"`

	networkInputRefusal *ForecastTradePlan
	reversalCheckedPlan *ForecastTradePlan
}

// ForecastAlternative is a chart-only comparison. It never becomes a model
// output, an input to consensus or a trade plan.
type ForecastAlternative struct {
	Method string          `json:"method"`
	Points []ForecastPoint `json:"points"`
}

type ForecastInputIssue struct {
	Issue  string `json:"issue"`
	Detail string `json:"detail"`
}

const ForecastNetworkSaturated = "forecast_network_saturated"
const ForecastNetworkWindowShort = "forecast_network_window_short"
const ForecastNetworkInputStale = "forecast_network_input_stale"
const ForecastNetworkFailedPriceCheck = "forecast_network_failed_price_check"
const forecastNetworkSaturatedDetail = "Прогноз недоступен. Расчёт достиг численного предела модели."
const forecastNetworkFailedPriceCheckDetail = "Эта версия сети ИИ-прогноза отключена. На свечах FESH её ошибка оказалась выше, чем у прогноза по последней цене."

// The exact weights failed on later exchange closes. See
// research/fesh-network-forward-2026-12-01. The effective time keeps earlier
// forecast and decision receipts reproducible.
const rejectedFESHNetworkWeights = "03b8cb55862b70394d0b17271e0932cd049f0d848ee5a2b81f23e6e092a4af86"

var rejectedFESHNetworkFrom = time.Date(2026, 12, 1, 1, 26, 0, 0, time.UTC)

func (m *fnet) failedPriceCheck(at time.Time) bool {
	return m != nil && m.Fit != nil && m.Fit.WeightsSHA256 == rejectedFESHNetworkWeights && !at.Before(rejectedFESHNetworkFrom)
}

func forecastNetworkSaturated(points []ForecastPoint) bool {
	return slices.ContainsFunc(points, func(p ForecastPoint) bool { return p.networkSaturated })
}

func saturatedForecastPlan() *ForecastTradePlan {
	return &ForecastTradePlan{Signal: "HOLD", Issue: ForecastNetworkSaturated, Reason: forecastNetworkSaturatedDetail}
}

// DecisionPlan applies the current admission rule to a reproducible model view.
func (v ForecastView) DecisionPlan() *ForecastTradePlan {
	if v.reversalCheckedPlan != nil {
		return v.reversalCheckedPlan
	}
	return v.NetworkCheckedDecisionPlan()
}

// NetworkCheckedDecisionPlan is the projection used by receipts that check
// the network input window and predate the independent reversal check.
func (v ForecastView) NetworkCheckedDecisionPlan() *ForecastTradePlan {
	if refusal := v.decisionRefusal(); refusal != nil {
		return refusal
	}
	return v.Plan
}

// RecordedDecisionPlan preserves the saturation check used by earlier receipts.
func (v ForecastView) RecordedDecisionPlan() *ForecastTradePlan {
	if forecastNetworkSaturated(v.Forecast) {
		return saturatedForecastPlan()
	}
	return v.Plan
}

func (v ForecastView) decisionRefusal() *ForecastTradePlan {
	if v.networkInputRefusal != nil {
		refusal := *v.networkInputRefusal
		return &refusal
	}
	if forecastNetworkSaturated(v.Forecast) {
		return saturatedForecastPlan()
	}
	return nil
}

// Training uses fnetK returns from consecutive candles in one session. At
// inference a new gap starts a new window, even when earlier candles existed.
func forecastNetworkInputRefusal(closed []BarRecord, stepMin int, at time.Time) *ForecastTradePlan {
	step := time.Duration(stepMin) * time.Minute
	required := fnetK + 1
	count, lastClose := recentClosedWindow(closed, step, required)
	if count < required {
		return &ForecastTradePlan{Signal: "HOLD", Issue: ForecastNetworkWindowShort,
			Reason: fmt.Sprintf("Для прогноза нужно %d закрытых %d-минутных свечей подряд. Доступно %d.", required, stepMin, count)}
	}
	if !at.IsZero() && !at.Before(lastClose.Add(step)) {
		return &ForecastTradePlan{Signal: "HOLD", Issue: ForecastNetworkInputStale,
			Reason: fmt.Sprintf("Последняя полная %d-минутная свеча закрылась в %s МСК. К выбранному времени уже должна была закрыться следующая.", stepMin, lastClose.In(mskZone).Format("15:04"))}
	}
	return nil
}

func recentClosedWindow(closed []BarRecord, step time.Duration, required int) (int, time.Time) {
	var lastClose time.Time
	count := 0
	if len(closed) > 0 {
		lastClose = closed[len(closed)-1].Bar.Time.Add(step)
		count = 1
		for i := len(closed) - 1; i > 0 && count < required; i-- {
			if !closed[i-1].Bar.Time.Add(step).Equal(closed[i].Bar.Time) {
				break
			}
			count++
		}
	}
	return count, lastClose
}

// The caller holds forecastMu. Shape publication follows the same lock order.
// Return the exact selected profile so the guard and mathematics cannot select
// different sources. An unused future-trained network does not veto a shape.
func (s *AIStrategy) forecastSourceLocked(day time.Time, ticker string, at time.Time) (ForecastSource, *shapeProfile) {
	r := ForecastSource{Generation: s.forecastEpoch.Load(), Method: "fallback", At: forecastClock(day, at), Scope: "diagnostic_current_parameters", Detail: "Сценарий цены по последним данным. Точность на независимой истории не подтверждена."}
	if s.forecastStoreError != "" || !s.shapeHistoryAvailable() {
		r.Method = "unavailable"
		r.Issue = "forecast_source_unavailable"
		r.Detail = "Прогноз недоступен: хранилище параметров или история профиля не прошли проверку."
		return r, nil
	}
	sp := s.shape(ticker)
	if sp != nil && sp.nDays >= s.cfg.Shape.MinDays {
		r.Method = "shape"
		r.InputsAvailableThrough = sp.selectionThrough
		if c := s.sCalib; s.cfg.Shape.BiasStrength != 0 && c != nil && c.Fit != nil {
			if _, used := c.Per[ticker]; used {
				if c.Fit.ApplicationSHA256 != shapeConfigurationHash(s.cfg.Shape) {
					r.Issue = "forecast_calibration_context_changed"
					r.Detail = "NO_TRADE: калибровка прогноза рассчитана для другой конфигурации."
				}
				if c.Fit.AvailableThrough.After(r.InputsAvailableThrough) {
					r.InputsAvailableThrough = c.Fit.AvailableThrough
				}
			}
		}
		if retainedThrough := shapeSelectionThrough(sp.days, sp.step); retainedThrough.After(r.InputsAvailableThrough) {
			r.InputsAvailableThrough = retainedThrough
		}
	} else {
		sp = nil
		if s.fnet != nil {
			r.Method = "network"
			if s.fnet.Fit != nil {
				r.InputsAvailableThrough = s.fnet.Fit.AvailableThrough
			}
			if c := s.fCalib; c != nil && c.NetworkFit != nil {
				if _, used := c.Per[ticker]; used {
					if err := checkNetworkCalibrationPair(s.fnet, c); err != nil {
						r.Issue = "forecast_calibration_model_changed"
						r.Detail = "NO_TRADE: калибровка прогноза рассчитана для другой сети."
					}
					if c.NetworkFit.AvailableThrough.After(r.InputsAvailableThrough) {
						r.InputsAvailableThrough = c.NetworkFit.AvailableThrough
					}
				}
			}
		}
	}
	r.InputBoundKnown = !r.InputsAvailableThrough.IsZero()
	if r.Issue == "" && r.InputBoundKnown && r.InputsAvailableThrough.After(r.At) {
		r.Issue = "forecast_inputs_after_request"
		r.Detail = "NO_TRADE: выбранный источник прогноза использует данные, доступные позже выбранного момента."
	}
	if r.Issue == "" && r.Method == "network" && s.fnet.failedPriceCheck(r.At) {
		r.Issue = ForecastNetworkFailedPriceCheck
		r.Detail = forecastNetworkFailedPriceCheckDetail
	}
	return r, sp
}

// ForecastSourceAt is a cheap preflight for buffered proposals. It grants no
// trading permission and must not replace execution-time risk/release checks.
func (s *AIStrategy) ForecastSourceAt(day time.Time, ticker string, at time.Time) ForecastSource {
	s.forecastMu.RLock()
	defer s.forecastMu.RUnlock()
	r, _ := s.forecastSourceLocked(day.In(mskZone), ticker, at)
	return r
}

func forecastUnavailablePlan(source ForecastSource) *ForecastTradePlan {
	if source.Issue != "" {
		return &ForecastTradePlan{Signal: "HOLD", Issue: source.Issue, Reason: source.Detail}
	}
	return nil
}

// ForecastViewAt binds visible curve, combined plan and time status to one model
// read. Never serve a stale actionable plan while revalidating it in background.
// The expensive curve retains its short cache, checked only after source bounds.
func (s *AIStrategy) ForecastViewAt(day time.Time, ticker string, at time.Time) ForecastView {
	return s.forecastViewAt(day, ticker, at, false)
}

// ForecastChartAt exposes only estimates from a fitted source. Replay still
// uses the original mathematical path for its recorded parameters.
func (s *AIStrategy) ForecastChartAt(day time.Time, ticker string, at time.Time) ForecastView {
	return s.forecastViewAt(day, ticker, at, true)
}

// ForecastNetworkChartFromBars evaluates independently acquired closes for
// the chart. Its output never populates Forecast or an actionable plan.
func (s *AIStrategy) ForecastNetworkChartFromBars(day time.Time, ticker string, at time.Time, bars []BarRecord) (ForecastView, bool) {
	s.forecastMu.RLock()
	defer s.forecastMu.RUnlock()
	source, _ := s.forecastSourceLocked(day.In(mskZone), ticker, at)
	if source.Method != "network" || source.Issue != "" || at.IsZero() {
		return ForecastView{}, false
	}
	closed := s.forecastInputAt(day, bars, at)
	if forecastNetworkInputRefusal(closed, s.cfg.AnalysisIntervalMin, at) != nil {
		return ForecastView{}, false
	}
	curve := forecastAfter(s.forecastFromClosedInput(day, ticker, at, closed, nil), at)
	if len(curve) == 0 {
		return ForecastView{}, false
	}
	source.OnlyTrainingTicker = s.fnet.Fit.singleTrainingTicker()
	source.Detail = "Исследовательский прогноз по закрытым свечам Т-Инвестиций."
	plan := &ForecastTradePlan{Signal: "HOLD", Reason: "Расчёт на свечах брокера доступен для просмотра."}
	last := closed[len(closed)-1].Bar
	anchor := ForecastPoint{Time: last.Time.Add(time.Duration(s.cfg.AnalysisIntervalMin) * time.Minute).Format(time.RFC3339), Price: last.Close}
	alternative := &ForecastAlternative{Method: "network_sandbox_candles", Points: append([]ForecastPoint{anchor}, curve...)}
	if forecastNetworkSaturated(curve) {
		source.Issue = ForecastNetworkSaturated
		var detail string
		alternative, detail = s.forecastAlternative(day, ticker, at, closed, curve)
		source.Detail += " " + detail
		plan = saturatedForecastPlan()
	}
	return ForecastView{Source: source, Alternative: alternative, Plan: plan, ReversalInput: s.reversalInputIssue(closed, at)}, true
}

func (s *AIStrategy) forecastViewAt(day time.Time, ticker string, at time.Time, chart bool) ForecastView {
	s.forecastMu.RLock()
	defer s.forecastMu.RUnlock()
	day = day.In(mskZone)
	source, sp := s.forecastSourceLocked(day, ticker, at)
	r := ForecastView{Source: source}
	if source.Issue != "" {
		r.Plan = forecastUnavailablePlan(source)
		return r
	}
	closed := s.forecastInputAt(day, s.DayBars(day, ticker), source.At)
	inputAt := source.At
	if at.IsZero() && source.At.Equal(SessionEnd(day)) {
		inputAt = time.Time{} // retrospective full-day view
	}
	r.ReversalInput = s.reversalInputIssue(closed, inputAt)
	if chart {
		if source.Method == "network" {
			r.Source.OnlyTrainingTicker = s.fnet.Fit.singleTrainingTicker()
		}
		switch {
		case len(closed) == 0:
			r.Source.Issue = "forecast_no_closed_input"
			r.Source.Detail = "Для выбранного времени нет полного закрытого интервала анализа."
		case source.Method == "fallback":
			r.Source.Issue = "forecast_model_unavailable"
			r.Source.Detail = "Для этой бумаги пока нет обученного прогноза цены."
		}
		if r.Source.Issue != "" {
			r.Plan = forecastUnavailablePlan(r.Source)
			return r
		}
	}
	if source.Method == "network" {
		if refusal := forecastNetworkInputRefusal(closed, s.cfg.AnalysisIntervalMin, inputAt); refusal != nil {
			r.Source.Issue, r.Source.Detail, r.Plan = refusal.Issue, refusal.Reason, refusal
			return r
		}
		curve := s.forecastFromClosedInput(day, ticker, source.At, closed, sp)
		cutoff := forecastCutoff(day, at, source.At)
		r.Forecast = forecastAfter(curve, cutoff)
		if chart && forecastNetworkSaturated(r.Forecast) {
			r.Source.Issue = ForecastNetworkSaturated
			r.Alternative, r.Source.Detail = s.forecastAlternative(day, ticker, cutoff, closed, r.Forecast)
			r.Forecast, r.Plan = nil, saturatedForecastPlan()
			return r
		}
	} else {
		r.Forecast = s.forecastAtLocked(day, ticker, at, sp)
	}
	if chart {
		if len(r.Forecast) == 0 {
			r.Source.Issue = "forecast_no_points"
			r.Source.Detail = "Для выбранного времени прогнозных точек нет."
			r.Plan = forecastUnavailablePlan(r.Source)
			return r
		}
	}
	curvePlan := forecastTradePlanFrom(r.Forecast)
	if r.ReversalInput != nil {
		r.Plan = forecastPlanWithoutReversal(curvePlan, r.ReversalInput, at)
	} else {
		r.Plan = selectPlanNear(mergePlans(curvePlan, s.reversalPlanLocked(closed, day, ticker, source.At)), at)
	}
	return r
}

func (s *AIStrategy) forecastAlternative(day time.Time, ticker string, cutoff time.Time, closed []BarRecord, rejected []ForecastPoint) (*ForecastAlternative, string) {
	step := s.cfg.AnalysisIntervalMin
	last := closed[len(closed)-1].Bar
	anchor := ForecastPoint{Time: last.Time.Add(time.Duration(step) * time.Minute).Format(time.RFC3339), Price: last.Close}
	if !coreFinite(anchor.Price) || anchor.Price <= 0 {
		return nil, "Нейросеть рассчитала слишком резкое изменение цены."
	}
	if s.calibRead(ticker) != nil {
		closes, minutes := analysisCloses(closed, step)
		points := forecastAfter(s.fnet.forecastDay(day, closes, minutes, step, nil), cutoff)
		if len(points) > 0 && !forecastNetworkSaturated(points) {
			return &ForecastAlternative{Method: "network_uncalibrated", Points: append([]ForecastPoint{anchor}, points...)},
				"Поправка вывела прогноз за допустимый диапазон. Показан исследовательский сценарий сети без поправки."
		}
	}
	firstLimit := slices.IndexFunc(rejected, func(p ForecastPoint) bool { return p.networkSaturated })
	stoppedAt, _ := time.Parse(time.RFC3339, rejected[firstLimit].Time)
	if firstLimit > 0 {
		// Only the first prediction uses observed candles throughout its input.
		target := rejected[0]
		shownThrough, _ := time.Parse(time.RFC3339, target.Time)
		return &ForecastAlternative{Method: "network_one_step", Points: []ForecastPoint{anchor, target}},
			fmt.Sprintf("Длинный прогноз вышел за допустимый диапазон на точке %s МСК. Показан расчёт на следующую свечу до %s МСК.",
				stoppedAt.In(mskZone).Format("15:04"), shownThrough.In(mskZone).Format("15:04"))
	}
	return &ForecastAlternative{Method: "flat_baseline", Points: []ForecastPoint{
		anchor, {Time: rejected[len(rejected)-1].Time, Price: anchor.Price},
	}}, fmt.Sprintf("Модель вышла за предел допустимого изменения в %s МСК. Пунктир показывает сценарий неизменной цены от последней закрытой свечи.",
		stoppedAt.In(mskZone).Format("15:04"))
}

// Selection examines all candidate days before dropping outliers. Keep that
// maximum closed-input time even if the corresponding day is not retained.
func shapeSelectionThrough(days []dayL, step int) time.Time {
	var through time.Time
	if step <= 0 {
		return through
	}
	for _, day := range days {
		if day.date.IsZero() {
			continue
		}
		y, m, d := day.date.In(mskZone).Date()
		begin := time.Date(y, m, d, 0, 0, 0, 0, mskZone)
		for _, minute := range day.mins {
			end := begin.Add(time.Duration(minute+step) * time.Minute)
			if end.After(through) {
				through = end
			}
		}
	}
	return through
}
