package main

import (
	"context"
	"log"
	"path/filepath"
	"sync"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/behavior"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/tune"
)

type componentActivity struct {
	State     string     `json:"state"`
	Ready     int        `json:"ready,omitempty"`
	Total     int        `json:"total,omitempty"`
	Triggered int        `json:"triggered,omitempty"`
	At        *time.Time `json:"at,omitempty"`
}

// These observers own no broker, trading parameters or execution queue.
// Only the dashboard reads their output. One worker consumes market batches.
type sandboxDashboardObservers struct {
	input chan sandboxObserverBatch
	mu    sync.RWMutex
	view  map[string]componentActivity
}

type sandboxObserverBatch struct {
	at      time.Time
	quotes  []Quote
	candles map[string][]moex.Candle
}

func (d *dashboard) startSandboxDashboardObservers(ctx context.Context, src CandleSource, reviewedHours bool) {
	o := &sandboxDashboardObservers{input: make(chan sandboxObserverBatch, 1), view: map[string]componentActivity{
		"forecastBuffer": {State: "waiting"}, "proactive": {State: "waiting"}, "behavior": {State: "waiting"},
	}}
	settings, planErr := proactive.LoadSettings(filepath.Join(d.tuneDataDir, "tune", "proactive.json"), false)
	var planner *proactive.Controller
	if planErr == nil {
		planner = proactive.NewIsolated(settings.SessionConfig(reviewedHours))
	} else {
		o.view["proactive"] = componentActivity{State: "source_unavailable"}
	}
	passports, _, behaviorErr := behavior.ReadSource(filepath.Dir(d.behaviorPaths().rulesPath()), time.Now())
	if behaviorErr != nil || passports == nil {
		o.view["behavior"] = componentActivity{State: "source_unavailable"}
		passports = nil
	}
	if d.ai == nil {
		o.view["forecastBuffer"] = componentActivity{State: "source_unavailable"}
	}
	d.sandboxObservers = o
	go o.run(ctx, src, d.ai, planner, passports, d.interval)
	previous := d.eng.onSandboxRangeCandles
	d.eng.onSandboxRangeCandles = func(quotes []Quote, candles map[string][]moex.Candle) {
		if previous != nil {
			previous(quotes, candles)
		}
		if len(quotes) == 0 || len(candles) == 0 {
			return
		}
		batch := sandboxObserverBatch{at: time.Now(), quotes: append([]Quote(nil), quotes...), candles: make(map[string][]moex.Candle, len(candles))}
		for ticker, bars := range candles {
			batch.candles[ticker] = bars // cycle candle rows are immutable
		}
		select {
		case <-o.input:
		default:
		}
		select {
		case o.input <- batch:
		default:
		}
	}
}

func (o *sandboxDashboardObservers) run(ctx context.Context, src CandleSource, ai *aistrat.AIStrategy, planner *proactive.Controller, passports *behavior.File, interval int) {
	fedBars := make(map[string]time.Time)
	var planDay time.Time
	var history behaviorHistoryLoader
	forecasts := newForecastBuffer()
	var forecastAt time.Time
	process := func(batch sandboxObserverBatch) {
		component := "proactive"
		defer func() {
			if recover() != nil {
				log.Printf("[sandbox-observers] расчёт %s прерван, следующая порция свечей будет обработана", component)
				o.set(component, componentActivity{State: "calculation_failed"})
				if component == "forecastBuffer" {
					forecastAt = time.Time{}
				}
			}
		}()
		at := batch.at.UTC()
		day := behaviorMidnight(at)
		closes := sandboxMapCloses(batch.quotes, batch.candles, at)
		quotes := make([]Quote, 0, len(batch.quotes))
		for _, q := range batch.quotes {
			if last, ok := closes[q.Ticker]; ok && !last.BarBegin.Before(day) {
				q.Price = last.Price
				if q.DayTurnover <= 0 {
					for _, bar := range batch.candles[q.Ticker] {
						if !bar.Begin.Before(day) && !bar.Begin.After(last.BarBegin) {
							q.DayTurnover += bar.Close * float64(bar.Volume)
						}
					}
				}
				quotes = append(quotes, q)
			}
		}
		if len(quotes) == 0 {
			return
		}
		if planner != nil {
			feedProactivePlans(planner, fedBars, day != planDay, quotes, batch.candles, interval, at)
			planDay = day
			o.set("proactive", componentActivity{State: "plans", Ready: len(planner.DebugPlans()), Total: len(batch.quotes), At: &at})
		}
		if passports != nil {
			component = "behavior"
			tickers := make([]string, 0, len(quotes))
			for _, q := range quotes {
				if sb := passports.Tickers[q.Ticker]; sb != nil && sb.ValidateAt(q.Ticker, at) == nil {
					tickers = append(tickers, q.Ticker)
				}
			}
			daily := history.snapshot(ctx, src, 1, tickers, at)
			ready, triggered := 0, 0
			for _, ticker := range tickers {
				sb := passports.Tickers[ticker]
				inputs, days, _, _, issue := behaviorContextWithHistory(daily.records[ticker], batch.candles[ticker], at, interval)
				if issue == "" && days >= sb.RequiredContextDays() {
					ready++
					prior := sb.Prior(inputs)
					if prior.VetoLong || prior.VetoShort || prior.MinScoreAdd != 0 {
						triggered++
					}
				}
			}
			o.set("behavior", componentActivity{State: "rules", Ready: ready, Total: len(tickers), Triggered: triggered, At: &at})
		}
		if ai != nil && at.Sub(forecastAt) >= bufRefresh {
			component = "forecastBuffer"
			forecastAt = at
			for _, q := range quotes {
				if ctx.Err() != nil {
					return
				}
				plan := ai.ForecastTradePlanAt(day, q.Ticker, at)
				forecasts.feedPlanSrcReceived(q.Ticker, plan, at, time.Now(), "ai")
			}
			active := 0
			for _, item := range forecasts.snapshot(time.Now()) {
				if item.Deferred || item.Observing {
					active++
				}
			}
			o.set("forecastBuffer", componentActivity{State: "deferred", Ready: active, Total: len(quotes), At: &at})
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case batch := <-o.input:
			process(batch)
		}
	}
}

func (o *sandboxDashboardObservers) set(name string, state componentActivity) {
	o.mu.Lock()
	o.view[name] = state
	o.mu.Unlock()
}

func (o *sandboxDashboardObservers) activity(name string) *componentActivity {
	if o == nil {
		return nil
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	state, ok := o.view[name]
	if !ok {
		return nil
	}
	return &state
}

func (d *dashboard) componentActivities() map[string]componentActivity {
	states := make(map[string]componentActivity)
	if d.sandboxObservers != nil {
		o := d.sandboxObservers
		o.mu.RLock()
		for name, state := range o.view {
			states[name] = state
		}
		o.mu.RUnlock()
	}
	if d.modelAn != nil {
		states["experienceModel"] = componentActivity{State: "experience"}
	}
	if d.ai != nil {
		states["ai"] = componentActivity{State: "forecast"}
	}
	if d.ai2 != nil {
		states["ai2"] = componentActivity{State: "forecast"}
	}
	if d.tune != nil {
		switch d.tune.Mode() {
		case tune.ModeObserve:
			states["tuning"] = componentActivity{State: "observing"}
		case tune.ModeApply:
			states["tuning"] = componentActivity{State: "applying"}
		default:
			states["tuning"] = componentActivity{State: "off"}
		}
	}
	return states
}
