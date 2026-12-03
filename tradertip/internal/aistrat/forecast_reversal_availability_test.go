package aistrat

import (
	"bytes"
	"math"
	"reflect"
	"testing"
	"time"
)

func reversalWindowFixture(t *testing.T, missing int) (*AIStrategy, time.Time) {
	t.Helper()
	var prices []float64
	for _, price := range []float64{100, 100, 100, 99, 97, 96, 97} {
		for j := 0; j < 5; j++ {
			prices = append(prices, price)
		}
	}
	s, day := forecastIntegritySource(t, prices, missing)
	s.cfg.Reversal = ReversalCfg{Enabled: true, LookbackBars: 4, DeclinePct: .01, BouncePct: .005, ChasePct: .05, LowWindowBars: 3, MinReturnPct: .01, MinMinima: 1}
	return s, day
}

func TestForecastReversalWindowRequiredAtLiveAndDetachedEntry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		missing int
		lag     time.Duration
		issue   string
	}{
		{"gap inside window", 12, 0, ForecastReversalWindowShort},
		{"gap before window", 2, 0, ""},
		{"one nanosecond before next close", -1, 5*time.Minute - time.Nanosecond, ""},
		{"missing next close", -1, 5 * time.Minute, ForecastReversalInputStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, day := reversalWindowFixture(t, tc.missing)
			at := day.Add(35*time.Minute + tc.lag)
			bars := barsAtOrBefore(s.DayBars(day, "SBER"), at)
			original := s.reversalPlanLocked(s.forecastInputAt(day, bars, at), day, "SBER", at)
			if original == nil || original.Signal != "BUY" {
				t.Fatal("old input did not produce the controlled false-direction candidate", original)
			}
			live := s.ReversalPlanAt(day, "SBER", at)
			if live == nil || live.Issue != tc.issue || (live.Signal == "BUY") != (tc.issue == "") {
				t.Fatal("reversal window not enforced", live)
			}
			view := s.ForecastViewAt(day, "SBER", at)
			if got := view.DecisionPlan(); got == nil || got.Signal != live.Signal || got.Issue != live.Issue ||
				got.Entry != live.Entry || got.Exit != live.Exit {
				t.Fatal("combined live plan differs from reversal admission", got, live)
			}
			params := mustAIParameters(t, s)
			input := ParametersInput{Day: day, At: at, Ticker: "SBER", Bars: bars}
			replay, err := params.ReplayForecast(input)
			if err != nil || replay.NetworkCheckedDecisionPlan().Signal != "BUY" || !reflect.DeepEqual(replay.DecisionPlan(), view.DecisionPlan()) {
				t.Fatal("detached replay decision differs or historical projection changed", err, replay.DecisionPlan())
			}
			if tc.issue == "" {
				return
			}
			for _, version := range []string{ForecastOriginSchema, forecastReversalOriginSchema} {
				origin, err := encodeForecastOriginVersion(params, input, replay, at.Add(time.Second), version)
				if err != nil {
					t.Fatal(err)
				}
				parsed, err := ParseForecastOrigin(origin.Artifact())
				if err != nil || !bytes.Equal(parsed.Artifact(), origin.Artifact()) || parsed.DecisionPlan().Issue != tc.issue {
					t.Fatal("stored receipt failed to reproduce or escaped admission", version, err)
				}
				if parsed.doc.Schema != version || (parsed.Plan().Signal == "BUY") != (version == ForecastOriginSchema) {
					t.Fatal("stored plan does not reflect its recorded policy", version, parsed.Plan())
				}
				if err := s.CheckSandboxForecastOrigin(parsed); err == nil || err.Error() != tc.issue {
					t.Fatal("stored reversal reached Sandbox admission", version, err)
				}
			}
		})
	}
}

func TestForecastReversalWindowDoesNotHideIndependentShape(t *testing.T) {
	s, input := forecastClockFixture(t)
	s.cfg.Reversal.LookbackBars = len(input.Bars)
	profile := s.shapes[input.Ticker]
	clear(profile.mean)
	for minute := 12*60 + 30; minute < 13*60; minute += profile.step {
		profile.mean[minute/profile.step] = math.Log(1.04)
	}
	p := mustAIParameters(t, s)
	v, err := p.ReplayForecast(input)
	if err != nil || v.Source.Method != "shape" || len(v.Forecast) == 0 || v.ReversalInput == nil ||
		v.ReversalInput.Issue != ForecastReversalWindowShort || v.DecisionPlan() == nil || v.DecisionPlan().Signal != "BUY" {
		t.Fatal("independent shape lost its valid plan", err, v.Source, v.ReversalInput, v.DecisionPlan())
	}
	origin, err := p.CaptureForecastOrigin(input, input.At.Add(time.Second))
	if err != nil || origin.doc.Schema != forecastReversalOriginSchema || origin.refusal != nil || !reflect.DeepEqual(origin.DecisionPlan(), v.DecisionPlan()) {
		t.Fatal("guarded shape origin lost its plan", err)
	}
}
