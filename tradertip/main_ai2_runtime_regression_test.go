package main

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/ai2runtime"
	"tradertip/internal/strategy"
)

func TestAI2RuntimeForecastUsesVerifiedPriceAtTheDeclaredHorizon(t *testing.T) {
	known := time.Date(2026, 11, 27, 16, 0, 0, 0, mskZone)
	at := known.Add(time.Minute)
	for _, tc := range []struct {
		name   string
		change func(*AI2Rec)
		want   strategy.Signal
		detail string
	}{
		{"price opposes module return", func(*AI2Rec) {}, strategy.Sell, "150 мин"},
		{"only another horizon passed", func(r *AI2Rec) { r.Forecast = r.Forecast[1:] }, strategy.Hold, "150 мин"},
		{"invalid anchor", func(r *AI2Rec) { r.SourceClose = 0 }, strategy.Hold, "опорной цены"},
		{"target interval too wide", func(r *AI2Rec) { r.Forecast[0].Lo = 80 }, strategy.Hold, "интервал"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := releaseAuthorityRecord(at)
			r.AsOf, r.SourceBar = known, known.Add(-15*time.Minute)
			r.SourceClose, r.ExpectedHorizonMinutes = 100, 150
			r.ForecastQuality = ai2ForecastQualityFixture(10, 12)
			r.Forecast = []AI2Point{{Time: known.Add(150 * time.Minute), Price: 99, Lo: 98, Hi: 100},
				{Time: known.Add(180 * time.Minute), Price: 104, Lo: 103, Hi: 105}}
			tc.change(&r)
			a := signedAI2RecordsFixture(t, map[string]AI2Rec{"BSPB": r}, at)
			a.maxUnc = .1
			var trace ai2ProviderTrace
			module, forecast := ai2ResultsAt(a, "BSPB", at, &trace)
			if module.Signal != strategy.Buy || forecast.Signal != tc.want ||
				forecast.Fired != (tc.want != strategy.Hold) || !strings.Contains(forecast.Detail, tc.detail) {
				t.Fatalf("module=%+v forecast=%+v", module, forecast)
			}
			if forecast.Fired && math.Abs(forecast.Score-(-.01/.012)) > 1e-12 || !forecast.Fired && forecast.Score != 0 {
				t.Fatalf("forecast score=%v", forecast.Score)
			}
			state, err := ai2runtime.Parse([]byte(trace.State))
			if err != nil {
				t.Fatal(err)
			}
			replayed, err := state.At("BSPB", at)
			if err != nil || !reflect.DeepEqual(replayed.Forecast, forecast) || !reflect.DeepEqual(replayed.Module, module) {
				t.Fatal("runtime receipt changed the result", replayed, err)
			}
			legacyRaw := strings.Replace(trace.State, "verified-price-horizon-v2", "uncertainty-all-entry-paths-v1", 1)
			legacy, err := ai2runtime.Parse([]byte(legacyRaw))
			if err != nil {
				t.Fatal(err)
			}
			prior, err := legacy.At("BSPB", at)
			if err != nil || prior.Forecast.Signal != strategy.Buy || prior.Forecast.Score != .01/.012 ||
				prior.Forecast.Detail != "ИИ2-прогноз: гор. 10 баров ≈ 1.00% (увер. 90%, согласие false)" ||
				!reflect.DeepEqual(prior.Module, module) || state.Rules().ID() == legacy.Rules().ID() {
				t.Fatal("historical result or version binding changed", prior, err)
			}
			if _, err := ai2runtime.ParseRules(legacy.Rules().Artifact()); err != nil {
				t.Fatal("legacy rules are unreadable", err)
			}
		})
	}
}

func ai2RuntimeWideConeRecord(at time.Time) AI2Rec {
	r := releaseAuthorityRecord(at)
	r.PathUncertainty = .15
	r.Forecast = []AI2Point{{Time: at.Add(time.Minute), Price: 100}, {Time: at.Add(2 * time.Minute), Price: 99}, {Time: at.Add(3 * time.Minute), Price: 101}, {Time: at.Add(4 * time.Minute), Price: 102}}
	return r
}

func TestAI2RuntimeWideConeCannotEnterThroughBuffer(t *testing.T) {
	at := time.Now()
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": ai2RuntimeWideConeRecord(at)}, at)
	a.maxUnc = .1
	if ai2StrategySignal(a)("SBER").Fired || ai2ProgSignal(a)("SBER").Fired {
		t.Fatal("positive refusal control failed")
	}
	b := newForecastBuffer()
	b.refreshAI2(a, "SBER", 100, at)
	if task := b.tasks["SBER"]; task != nil {
		if _, _, _, ok := b.offerEntry("SBER", task.EntryAt); ok {
			t.Fatal("wide-cone forecast bypassed uncertainty gate through delayed buffer entry")
		}
	}
}

func TestAI2VerifiedPointEstimatesCannotCreateSwingPlan(t *testing.T) {
	known := time.Date(2026, 10, 2, 10, 0, 0, 0, mskZone)
	at := known.Add(time.Minute)
	r := releaseAuthorityRecord(at)
	r.AsOf, r.SourceBar = known, known.Add(-15*time.Minute)
	r.ForecastQuality = ai2ForecastQualityFixture(1, 2, 3, 4, 5)
	for i, price := range []float64{100, 99, 100, 101, 100} {
		r.Forecast = append(r.Forecast, AI2Point{Time: known.Add(time.Duration(i+1) * 15 * time.Minute), Price: price, Lo: price - 1, Hi: price + 1})
	}
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": r}, at)
	stored := a.RecommendationByTickerAt("SBER", at)
	points, issue := stored.forecastAt(at)
	if !stored.entryEligible(at) || issue != "" || len(points) != 5 {
		t.Fatal("fixture must have independent release and verified price points", stored, issue, points)
	}
	b := newForecastBuffer()
	b.tasks["SBER"] = &aiBufTask{Source: "ai2"}
	b.refreshAI2(a, "SBER", 100, at)
	if b.tasks["SBER"] != nil {
		t.Fatal("point estimates left a delayed entry or created a new one")
	}
}

func TestAI2RuntimeInvalidUncertaintyConfigurationFailsClosed(t *testing.T) {
	for _, limit := range []float64{-1, math.NaN(), math.Inf(1)} {
		at := time.Now()
		a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": ai2RuntimeWideConeRecord(at)}, at)
		a.maxUnc = limit
		if ai2StrategySignal(a)("SBER").Fired || ai2ProgSignal(a)("SBER").Fired {
			t.Fatal("invalid uncertainty configuration disabled the entry gate", limit)
		}
	}
}

func TestAI2RuntimeNegativeUncertaintyCannotAuthorizeEntry(t *testing.T) {
	at := time.Now()
	r := ai2RuntimeWideConeRecord(at)
	r.PathUncertainty = -.1
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": r}, at)
	a.maxUnc = .1
	if ai2StrategySignal(a)("SBER").Fired || ai2ProgSignal(a)("SBER").Fired {
		t.Fatal("negative forecast uncertainty accepted as a safe cone")
	}
}

func TestAI2RuntimeProfileCapturesConfiguredSource(t *testing.T) {
	at := time.Now()
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": releaseAuthorityRecord(at)}, at)
	_ = a.RecommendationByTicker("SBER")
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetAI2Store(a)
	source, err := e.captureCandidateProfileAt(at)
	if err != nil {
		t.Fatal(err)
	}
	if part := candidatePart(t, source, "ai2"); part.State != "CAPTURED" || part.ID == "" {
		t.Fatal("configured AI2 has no reproducible runtime adapter", part)
	}
}
