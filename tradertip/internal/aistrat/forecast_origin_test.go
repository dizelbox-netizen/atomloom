package aistrat

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestForecastOriginReplayOriginalMathOwnershipAndNoAuthority(t *testing.T) {
	s, in := forecastClockFixture(t)
	p := mustAIParameters(t, s)
	origin, err := p.CaptureForecastOrigin(in, in.At.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	view, err := p.ReplayForecast(in)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(view.Plan)
	got, _ := json.Marshal(origin.Plan())
	if !bytes.Equal(want, got) {
		t.Fatal("original plan differs")
	}
	if origin.doc.Source.ValidatedOOS || origin.doc.Source.ExecutionAuthorized || origin.doc.Source.LiveAuthorized {
		t.Fatal("origin granted authority")
	}
	raw := origin.Artifact()
	id := origin.ID()
	in.Bars[0].Bar.Close = 999
	s.shapes["SBER"].mean[0] = 999
	copy := origin.Input()
	copy.Bars[0].Bar.Close = 888
	if plan := origin.Plan(); plan != nil {
		plan.Score = .123
	}
	raw[0] = '['
	parsed, err := ParseForecastOrigin(origin.Artifact())
	if err != nil || parsed.ID() != id || origin.Input().Bars[0].Bar.Close != 100 {
		t.Fatal("origin aliases current state or caller", err)
	}
	if root := os.Getenv("TRADERTIP_FORECAST_ORIGIN_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "origin.json"), origin.Artifact(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestForecastOriginRejectsResealedSubstitutionsAndUnclosedInputs(t *testing.T) {
	s, in := forecastClockFixture(t)
	p := mustAIParameters(t, s)
	origin, err := p.CaptureForecastOrigin(in, in.At.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*forecastOriginDocument){
		"clock":     func(d *forecastOriginDocument) { d.ReceivedAt = d.RequestedAt.Add(-time.Nanosecond) },
		"request":   func(d *forecastOriginDocument) { d.RequestedAt = d.RequestedAt.Add(time.Second) },
		"source":    func(d *forecastOriginDocument) { d.Source.Method = "other" },
		"authority": func(d *forecastOriginDocument) { d.Source.ExecutionAuthorized = true },
		"id":        func(d *forecastOriginDocument) { d.ParametersID = "wrong" },
		"plan": func(d *forecastOriginDocument) {
			if d.Plan == nil {
				d.Plan = &ForecastTradePlan{Signal: "BUY"}
			} else {
				d.Plan.Score += .01
			}
		},
		"future_bar":     func(d *forecastOriginDocument) { d.Input.Bars[0].Bar.Time = d.Input.At },
		"ticker":         func(d *forecastOriginDocument) { d.Input.Ticker = "OTHER" },
		"classification": func(d *forecastOriginDocument) { d.Input.Classification = &d.Input.Bars[0] },
	} {
		t.Run(name, func(t *testing.T) {
			var d forecastOriginDocument
			_ = json.Unmarshal(origin.Artifact(), &d)
			mutate(&d)
			raw, _ := json.Marshal(d)
			if _, err := ParseForecastOrigin(raw); err == nil {
				t.Fatal("altered original calculation accepted")
			}
		})
	}
	for _, raw := range [][]byte{[]byte("null"), append(origin.Artifact(), '\n'), []byte(`{"schema":"x","schema":"y"}`), bytes.Repeat([]byte(" "), ForecastOriginMaxBytes+1)} {
		if _, err := ParseForecastOrigin(raw); err == nil {
			t.Fatal("invalid/budget document accepted")
		}
	}
}

func TestForecastOriginRefusesUnavailableRecommendationAndFutureTraining(t *testing.T) {
	s, in := forecastClockFixture(t)
	in.Recommendation = &Recommendation{Ticker: in.Ticker, Time: in.At.Add(time.Minute)}
	if _, err := mustAIParameters(t, s).CaptureForecastOrigin(in, in.At.Add(time.Second)); err == nil {
		t.Fatal("future recommendation accepted")
	}
	in.Recommendation = nil
	s.shapes["SBER"].selectionThrough = in.At.Add(time.Hour)
	origin, err := mustAIParameters(t, s).CaptureForecastOrigin(in, in.At.Add(time.Second))
	if err != nil || origin.Plan() == nil || origin.Plan().Issue != "forecast_inputs_after_request" || origin.Plan().Signal != "HOLD" {
		t.Fatal("future model became an actionable origin", err)
	}
}

func TestForecastOriginConcurrentIndependentReplay(t *testing.T) {
	s, in := forecastClockFixture(t)
	origin, err := mustAIParameters(t, s).CaptureForecastOrigin(in, in.At.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 3; j++ {
				parsed, err := ParseForecastOrigin(origin.Artifact())
				if err != nil || parsed.ID() != origin.ID() {
					t.Error("concurrent origin replay", err)
				}
			}
		}()
	}
	wg.Wait()
}
