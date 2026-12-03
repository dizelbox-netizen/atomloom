package aistrat

import (
	"bytes"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func forecastAvailabilityFixture(t *testing.T) (*AIStrategy, time.Time, time.Time) {
	t.Helper()
	s, _, days, _ := forecastFitFixture(t)
	s.cfg.Reversal.Enabled = false
	root, err := s.cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	day := days[len(days)-1].date
	forecastTrainingFile(t, root, day, "SBER", 5, -1)
	if err := s.rec.startRecording(); err != nil {
		t.Fatal(err)
	}
	// An explicit test calibration makes the invalid network visibly directional.
	var bias [24]float64
	for i := range bias {
		bias[i] = -.1
	}
	s.fCalib = &fCalibStore{Step: 5, Per: map[string][24]float64{"SBER": bias}}
	return s, day, day.Add(14 * time.Hour)
}

func TestForecastAvailabilityExactBoundaryTimezoneAndOwnership(t *testing.T) {
	s, day, _ := forecastAvailabilityFixture(t)
	bound := s.fnet.Fit.AvailableThrough
	before := s.ForecastViewAt(day, "SBER", bound.Add(-time.Nanosecond))
	if before.Source.Issue != "forecast_inputs_after_request" || before.Plan == nil || before.Plan.Issue != before.Source.Issue || before.Alternative != nil {
		t.Fatal("lost precise refusal", before.Source, before.Plan)
	}
	a := s.ForecastViewAt(day, "SBER", bound)
	b := s.ForecastViewAt(day, "SBER", bound.UTC())
	if len(a.Forecast) == 0 || a.Source.Issue != "" || !a.Source.InputBoundKnown || !reflect.DeepEqual(a.Forecast, b.Forecast) {
		t.Fatal("exact boundary/timezone control", a.Source, len(a.Forecast))
	}
	if a.Source.ValidatedOOS || a.Source.ExecutionAuthorized || a.Source.LiveAuthorized {
		t.Fatal("availability fabricated approval")
	}
	a.Forecast[0].Price = 1
	if got := s.ForecastViewAt(day, "SBER", bound); got.Forecast[0].Price == 1 {
		t.Fatal("curve aliases caller")
	}
}

func TestForecastChartAlternativesStayOutsideTheDecision(t *testing.T) {
	s, day, at := forecastAvailabilityFixture(t)
	s.fnet = &fnet{B2: .0005}
	t.Run("remove the saturating adjustment", func(t *testing.T) {
		r := s.ForecastChartAt(day, "SBER", at)
		if r.Alternative == nil || r.Alternative.Method != "network_uncalibrated" || len(r.Alternative.Points) < 2 {
			t.Fatal("a usable unadjusted scenario was lost", r.Alternative)
		}
		points := r.Alternative.Points
		anchor := points[0]
		if anchor.Time != at.Format(time.RFC3339) || points[1].Price <= anchor.Price || forecastNetworkSaturated(points) {
			t.Fatal("unadjusted scenario has a wrong anchor or exceeded the guard", points[:2])
		}
		if len(r.Forecast) != 0 || r.Plan.Signal != "HOLD" || r.Plan.Issue != ForecastNetworkSaturated ||
			s.ForecastViewAt(day, "SBER", at).Alternative != nil || s.ForecastTradePlanAt(day, "SBER", at).Signal != "HOLD" {
			t.Fatal("chart comparison escaped into trading", r.Plan)
		}
	})
	t.Run("network still exceeds the guard", func(t *testing.T) {
		s.fnet = &fnet{B2: .08}
		r := s.ForecastChartAt(day, "SBER", at)
		if r.Alternative == nil || r.Alternative.Method != "flat_baseline" || len(r.Alternative.Points) != 2 {
			t.Fatal("no flat comparison for an unstable network", r.Alternative)
		}
		anchor, target := r.Alternative.Points[0], r.Alternative.Points[1]
		last := s.forecastInputAt(day, s.DayBars(day, "SBER"), at)
		if anchor.Time != at.Format(time.RFC3339) || anchor.Price != last[len(last)-1].Bar.Close ||
			target.Price != anchor.Price || target.Time <= anchor.Time || len(r.Forecast) != 0 || r.Plan.Signal != "HOLD" {
			t.Fatal("baseline used a noncausal price or became a trade", anchor, target, r.Plan)
		}
	})
}

func TestForecastChartKeepsOnlyFirstPredictionWhenLongPathSaturates(t *testing.T) {
	s, day, at := forecastAvailabilityFixture(t)
	s.fnet = &fnet{B2: -.015}
	s.fCalib = nil
	at = at.Add(time.Minute)
	chart := s.ForecastChartAt(day, "SBER", at)
	if chart.Alternative == nil || chart.Alternative.Method != "network_one_step" {
		t.Fatal("chart lost the unsaturated short horizon", chart.Alternative)
	}
	points := chart.Alternative.Points
	if len(points) != 2 || points[0].Time != day.Add(14*time.Hour).Format(time.RFC3339) ||
		points[1].Time != day.Add(14*time.Hour+5*time.Minute).Format(time.RFC3339) || points[1].Price >= points[0].Price ||
		forecastNetworkSaturated(points) {
		t.Fatal("chart must use the last closed candle and show just one prediction", points)
	}
	if !strings.Contains(chart.Source.Detail, "16:50 МСК") || !strings.Contains(chart.Source.Detail, "до 14:05 МСК") {
		t.Fatal("chart did not distinguish the first rejected point and displayed horizon", chart.Source.Detail)
	}
	decision := s.ForecastTradePlanAt(day, "SBER", at)
	if len(chart.Forecast) != 0 || chart.Plan == nil || chart.Plan.Signal != "HOLD" ||
		!reflect.DeepEqual(decision, chart.Plan) {
		t.Fatal("chart comparison changed the trade decision", chart.Plan, decision)
	}

}

func TestForecastAvailabilityLegacyIsExplicitlyDiagnostic(t *testing.T) {
	s, day, at := forecastAvailabilityFixture(t)
	s.fnet.Fit = nil // explicit synthetic legacy network with unknown input lineage
	r := s.ForecastViewAt(day, "SBER", at)
	if len(r.Forecast) == 0 || r.Source.Method != "network" || r.Source.InputBoundKnown || r.Source.Scope != "diagnostic_current_parameters" || r.Source.Detail == "" {
		t.Fatal("legacy diagnostics hidden or mislabelled", r.Source)
	}
}

func TestForecastChartDoesNotPresentFallbackAsPrediction(t *testing.T) {
	s, day, at := forecastAvailabilityFixture(t)
	s.fnet = nil
	if model := s.ForecastViewAt(day, "SBER", at); len(model.Forecast) == 0 || model.Source.Method != "fallback" {
		t.Fatal("fallback control missing", model.Source)
	}
	chart := s.ForecastChartAt(day, "SBER", at)
	if len(chart.Forecast) != 0 || chart.Source.Issue != "forecast_model_unavailable" ||
		chart.Plan == nil || chart.Plan.Signal != "HOLD" || chart.Plan.Issue != chart.Source.Issue {
		t.Fatalf("fallback shown as forecast: %+v", chart)
	}
}

func TestForecastChartReportsSingleTickerTrainingOnAnotherStock(t *testing.T) {
	s := NewAIStrategy(trainingTestConfig(t), nil)
	day := forecastTrainingDay().AddDate(0, 0, -1)
	training := t.TempDir()
	forecastTrainingFile(t, training, day.AddDate(0, 0, -1), "FESH", 5, -1)
	if _, err := s.buildForecastNet(training, time.Time{}); err != nil {
		t.Fatal(err)
	}
	raw, err := s.cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	forecastTrainingFile(t, raw, day, "YDEX", 5, -1)
	at := day.Add(14 * time.Hour)
	chart := s.ForecastChartAt(day, "YDEX", at)
	if chart.Source.OnlyTrainingTicker != "FESH" || chart.Source.ValidatedOOS || len(chart.Forecast) == 0 {
		t.Fatal("chart lost its single-stock training scope", chart.Source)
	}
	if decision := s.ForecastViewAt(day, "YDEX", at); decision.Source.OnlyTrainingTicker != "" || !reflect.DeepEqual(decision.Plan, chart.Plan) {
		t.Fatal("chart's training note affected the trading view", decision.Source, decision.Plan, chart.Plan)
	}
}

func TestForecastChartAndDecisionSuppressNetworkAtNumericalLimit(t *testing.T) {
	s, day, at := forecastAvailabilityFixture(t)
	s.fnet.Fit = nil
	model := s.ForecastViewAt(day, "SBER", at)
	chart := s.ForecastChartAt(day, "SBER", at)
	if len(model.Forecast) == 0 || len(chart.Forecast) != 0 || chart.Source.Issue != "forecast_network_saturated" ||
		chart.Plan == nil || chart.Plan.Signal != "HOLD" || chart.Plan.Issue != chart.Source.Issue {
		t.Fatalf("chart lost its numerical quality check: model=%d chart=%d source=%+v plan=%+v",
			len(model.Forecast), len(chart.Forecast), chart.Source, chart.Plan)
	}
	if plan := s.ForecastTradePlanAt(day, "SBER", at); !reflect.DeepEqual(plan, chart.Plan) {
		t.Fatal("trading plan differs from the chart refusal", plan)
	}
	parameters := mustAIParameters(t, s)
	input := ParametersInput{Day: day, At: at, Ticker: "SBER", Bars: barsAtOrBefore(s.DayBars(day, "SBER"), at)}
	view, err := parameters.ReplayForecast(input)
	if err != nil || !reflect.DeepEqual(view.DecisionPlan(), chart.Plan) {
		t.Fatal("detached forecast differs from the chart refusal", err, view.DecisionPlan())
	}
	origin, err := parameters.CaptureForecastOrigin(input, at.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	restored, err := ParseForecastOrigin(origin.Artifact())
	if err != nil || !reflect.DeepEqual(restored.DecisionPlan(), chart.Plan) ||
		!reflect.DeepEqual(restored.Plan(), origin.Plan()) {
		t.Fatal("restored calculation lost the refusal or its original plan", err)
	}
	if err := s.CheckSandboxForecastOrigin(restored); err == nil || err.Error() != ForecastNetworkSaturated {
		t.Fatal("saturated receipt reached the sandbox admission path", err)
	}
	s.fnet = &fnet{}
	s.fCalib = nil
	s.forecastEpoch.Add(1)
	chart = s.ForecastChartAt(day, "SBER", at)
	if len(chart.Forecast) == 0 || chart.Source.Issue != "" {
		t.Fatal("chart discarded an available stable path", chart.Source)
	}
}

func TestForecastNetworkMarksFirstOutOfRangeReturn(t *testing.T) {
	for _, r := range []float64{-0.06, 0.06} {
		m := &fnet{B2: r}
		path := m.predictPath([]float64{100}, []int{600}, 605, 5, 610, 0, 0, nil)
		if len(path) != 1 || !path[0].networkSaturated {
			t.Fatalf("return %f reached the bound without refusal: %+v", r, path)
		}
	}
}

func TestForecastNetworkRequiresContiguousClosedInput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		minute int
		skip   int
		issue  string
		detail string
	}{
		{"short before next candle closes", 804, -1, ForecastNetworkWindowShort, "Доступно 40."},
		{"minimum at close", 805, -1, "", ""},
		{"gap inside window", 900, 19, ForecastNetworkWindowShort, "Доступно 40."},
		{"gap before window", 900, 18, "", ""},
		{"fresh before next close", 904, -1, "", ""},
		{"stale at next close", 905, -1, ForecastNetworkInputStale, "15:00 МСК"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewAIStrategy(trainingTestConfig(t), nil)
			s.cfg.Reversal.Enabled = false
			s.fnet = &fnet{}
			day := forecastTrainingDay().AddDate(0, 0, -1)
			root, err := s.cfg.Dir("raw")
			if err != nil {
				t.Fatal(err)
			}
			forecastTrainingFile(t, root, day, "SBER", 5, tc.skip)
			at := day.Add(time.Duration(tc.minute) * time.Minute)
			chart := s.ForecastChartAt(day, "SBER", at)
			if chart.Source.Method != "network" || chart.Source.Issue != tc.issue || (len(chart.Forecast) > 0) != (tc.issue == "") {
				t.Fatalf("curve and source differ from expected admission: %+v (%d points)", chart.Source, len(chart.Forecast))
			}
			trade := s.ForecastTradePlanAt(day, "SBER", at.UTC())
			if !reflect.DeepEqual(trade, chart.Plan) {
				t.Fatal("trading and chart plans differ", trade, chart.Plan)
			}
			input := ParametersInput{Day: day, At: at, Ticker: "SBER", Bars: barsAtOrBefore(s.DayBars(day, "SBER"), at)}
			origin, err := mustAIParameters(t, s).CaptureForecastOrigin(input, at.Add(time.Second))
			if err != nil {
				t.Fatal(err)
			}
			restored, err := ParseForecastOrigin(origin.Artifact())
			if err != nil || !bytes.Equal(restored.Artifact(), origin.Artifact()) || !reflect.DeepEqual(restored.DecisionPlan(), trade) {
				t.Fatal("stored origin did not reproduce the decision", err)
			}
			if tc.issue == "" {
				return
			}
			if trade == nil || trade.Signal != "HOLD" || trade.Issue != tc.issue || !strings.Contains(trade.Reason, tc.detail) {
				t.Fatal("decision lost coverage reason", trade)
			}
			if original := restored.Plan(); original != nil && original.Issue != "" {
				t.Fatal("admission rule changed the original receipt", original)
			}
			if err := s.CheckSandboxForecastOrigin(restored); err == nil || err.Error() != tc.issue {
				t.Fatal("ineligible stored origin reached Sandbox admission", err)
			}
		})
	}
}

func TestForecastAvailabilitySelectedShapeAndUnusedNetwork(t *testing.T) {
	s, day, _ := forecastAvailabilityFixture(t)
	at := day.Add(12 * time.Hour)
	profile := func(date time.Time) *shapeProfile {
		d := dayL{date: date, dow: date.Weekday(), closes: []float64{100, 101, 102}, mins: []int{600, 605, 610}}
		return buildShapeProfile("SBER", []dayL{d}, 5, 1, 1, 0, 0)
	}
	s.cfg.Shape.MinDays = 1
	s.applyShapeHistory(map[string]*shapeProfile{"SBER": profile(day.AddDate(0, 0, -1))}, ShapeHistoryQuality{}, "")
	r := s.ForecastViewAt(day, "SBER", at)
	if r.Source.Method != "shape" || r.Source.Issue != "" || len(r.Forecast) == 0 {
		t.Fatal("unused network blocked independent prior shape", r.Source)
	}
	s.fnet = nil // no fallback may hide the selected future profile
	s.applyShapeHistory(map[string]*shapeProfile{"SBER": profile(day.AddDate(0, 0, 1))}, ShapeHistoryQuality{}, "")
	r = s.ForecastViewAt(day, "SBER", at)
	if r.Source.Method != "shape" || r.Source.Issue != "forecast_inputs_after_request" || len(r.Forecast) != 0 || r.Plan == nil || r.Plan.Signal != "HOLD" {
		t.Fatal("future shape not rejected", r.Source, r.Plan)
	}
	if len(s.forecastFromInput(day, "SBER", at, s.DayBars(day, "SBER"))) != 0 {
		t.Fatal("shared mathematical path bypassed selected-source guard")
	}
}

func TestForecastAvailabilityCombinedRefusalAndPlanCache(t *testing.T) {
	s, day, at := forecastAvailabilityFixture(t)
	p := &ForecastTradePlan{Signal: "BUY", Score: .8, Points: []ForecastTradePoint{{Price: 100}, {Price: 110}}}
	s.planCachePut(fcKey{epoch: s.forecastEpoch.Load(), day: day.Format("2006-01-02"), ticker: "SBER", at: "p"}, p)
	// Zero at for a finished day is midnight. Move the bound to a future day
	// only in this in-memory fixture, to exercise the old zero-at plan cache.
	s.fnet.Fit.AvailableThrough = day.AddDate(0, 0, 2)
	r := s.ForecastTradePlan(day, "SBER")
	if r == nil || r.Signal != "HOLD" || r.Score != 0 || len(r.Points) != 0 || r.Issue == "" {
		t.Fatal("cached plan bypassed refusal", r)
	}
	refusal := s.ForecastTradePlanAt(day, "SBER", at)
	if got := mergePlans(refusal, p); got != refusal {
		t.Fatal("independent reversal masked refused combined forecast")
	}
	if got := mergePlans(&ForecastTradePlan{Signal: "HOLD"}, p); got != p {
		t.Fatal("ordinary no-edge HOLD disabled valid independent reversal")
	}
}

func TestForecastAvailabilityConcurrentSwapIsCoherent(t *testing.T) {
	s, day, at := forecastAvailabilityFixture(t)
	future := s.fnet
	legacy := *future
	legacy.Fit = nil
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 12; j++ {
				r := s.ForecastViewAt(day, "SBER", at)
				if r.Source.Issue != "" {
					if len(r.Forecast) != 0 || r.Plan == nil || r.Plan.Signal != "HOLD" || len(r.Plan.Points) != 0 {
						t.Error("mixed unavailable/curve/plan snapshot")
					}
				} else if r.Source.InputBoundKnown || len(r.Forecast) == 0 {
					t.Error("mixed legacy/source snapshot")
				}
			}
		}()
	}
	for i := 0; i < 24; i++ {
		s.forecastMu.Lock()
		if i%2 == 0 {
			s.fnet = &legacy
		} else {
			s.fnet = future
		}
		s.forecastEpoch.Add(1)
		s.forecastMu.Unlock()
	}
	wg.Wait()
}

func TestForecastAvailabilityOrdinaryPathRejectsKnownFutureFit(t *testing.T) {
	s, day, at := forecastAvailabilityFixture(t)
	if got := s.ForecastAt(day, "SBER", at); len(got) != 0 {
		t.Fatal("ordinary forecast used a network whose training inputs are not yet available", len(got))
	}
}

func TestForecastAvailabilityCacheCannotRestoreKnownFutureFit(t *testing.T) {
	s, day, at := forecastAvailabilityFixture(t)
	key := fcKey{epoch: s.forecastEpoch.Load(), day: day.Format("2006-01-02"), ticker: "SBER", at: at.UTC().Format(time.RFC3339Nano)}
	s.forecastCachePut(key, []ForecastPoint{{Time: at.Add(5 * time.Minute).Format(time.RFC3339), Price: 123}})
	if got := s.ForecastAt(day, "SBER", at); len(got) != 0 {
		t.Fatal("cached curve bypassed future-fit rejection", got)
	}
}

func TestForecastAvailabilityPlanCannotUseKnownFutureFit(t *testing.T) {
	s, day, at := forecastAvailabilityFixture(t)
	plan := s.ForecastTradePlanAt(day, "SBER", at)
	if plan != nil && (plan.Signal != "HOLD" || plan.Score != 0 || len(plan.Points) != 0) {
		t.Fatal("known unavailable model became an actionable plan", plan.Signal, plan.Score, len(plan.Points))
	}
}

func TestForecastNetworkChartFromBarsKeepsExternalClosesOutOfDecisions(t *testing.T) {
	s, day, at := forecastAvailabilityFixture(t)
	s.fnet = &fnet{B2: .0002}
	s.fCalib = nil
	closed := s.forecastInputAt(day, s.DayBars(day, "SBER"), at)
	f := s.ForecastTradePlanAt(day, "SBER", at)
	view, ok := s.ForecastNetworkChartFromBars(day, "SBER", at, closed)
	if !ok || view.Alternative == nil || view.Alternative.Method != "network_sandbox_candles" ||
		len(view.Forecast) != 0 || view.Plan.Signal != "HOLD" || view.Source.ExecutionAuthorized {
		t.Fatalf("broker candles did not produce an isolated chart: %+v", view)
	}
	for name, bars := range map[string][]BarRecord{
		"short": closed[len(closed)-fnetK:],
		"stale": closed[:len(closed)-1],
	} {
		if _, ok := s.ForecastNetworkChartFromBars(day, "SBER", at, bars); ok {
			t.Fatalf("%s input produced a forecast", name)
		}
	}
	if !reflect.DeepEqual(f, s.ForecastTradePlanAt(day, "SBER", at)) {
		t.Fatal("read-only chart changed the trading plan")
	}
}
