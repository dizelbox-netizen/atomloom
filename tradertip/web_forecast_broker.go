package main

import (
	"context"
	"slices"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
)

const brokerChartMinutes = 5
const brokerChartCacheLimit = 256

type brokerChartRead struct {
	ready   chan struct{}
	expires time.Time
	bars    []aistrat.BarRecord
}

func (d *dashboard) aiBrokerChartFallback(ctx context.Context, model *aistrat.AIStrategy, day time.Time, ticker string, view aistrat.ForecastView) aistrat.ForecastView {
	if view.Source.Method != "network" {
		return view
	}
	switch view.Source.Issue {
	case aistrat.ForecastNetworkWindowShort, aistrat.ForecastNetworkInputStale, "forecast_no_closed_input":
	default:
		return view
	}
	bars := d.readAISandboxChartBars(ctx, model, day, ticker, view.Source.At)
	if len(bars) == 0 {
		return view
	}
	if fallback, usable := model.ForecastNetworkChartFromBars(day, ticker, view.Source.At, bars); usable {
		fallback.ChartBars = bars
		return fallback
	}
	view.ChartBars = bars
	return view
}

func (d *dashboard) readAISandboxChartBars(ctx context.Context, model *aistrat.AIStrategy, day time.Time, ticker string, at time.Time) []aistrat.BarRecord {
	reader, ok := d.br.(CandleSource)
	if !ok || executionEnvironment(d.br) != "SANDBOX" ||
		model.Config().AnalysisIntervalMin != brokerChartMinutes ||
		!slices.ContainsFunc(d.tradingStocks(), func(s Stock) bool { return s.Ticker == ticker }) {
		return nil
	}
	now := time.Now().In(risk.MSK)
	local := day.In(risk.MSK)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, risk.MSK)
	if !start.Before(now) || !at.IsZero() && (at.Before(start) || at.After(now) || !at.Before(start.AddDate(0, 0, 1))) {
		return nil
	}
	return d.brokerChartBars(ctx, reader, ticker, start, now)
}

// One read covers the chosen Moscow date. Forecast calculations cut this
// series to their requested minute before supplying it to the model.
func (d *dashboard) brokerChartBars(ctx context.Context, reader CandleSource, ticker string, from, now time.Time) []aistrat.BarRecord {
	if ctx.Err() != nil {
		return nil
	}
	key := ticker + "|" + from.Format(time.DateOnly)
	d.histMu.Lock()
	read := d.brokerChartCache[key]
	if read != nil && now.Before(read.expires) {
		d.histMu.Unlock()
		return read.bars
	}
	if read != nil && read.expires.IsZero() {
		d.histMu.Unlock()
		return read.wait(ctx)
	}
	if read == nil && len(d.brokerChartCache) >= brokerChartCacheLimit {
		var oldestKey string
		var oldest time.Time
		for name, cached := range d.brokerChartCache {
			if !cached.expires.IsZero() && (oldest.IsZero() || cached.expires.Before(oldest)) {
				oldestKey, oldest = name, cached.expires
			}
		}
		if oldestKey == "" {
			d.histMu.Unlock()
			return nil
		}
		delete(d.brokerChartCache, oldestKey)
	}
	read = &brokerChartRead{ready: make(chan struct{})}
	if d.brokerChartCache == nil {
		d.brokerChartCache = make(map[string]*brokerChartRead)
	}
	d.brokerChartCache[key] = read
	d.histMu.Unlock()

	// The market view and both AI pages share the query. A tab canceling its
	// request must not cancel the read or populate the common cache with no data.
	lifetime := d.ctx
	if lifetime == nil {
		lifetime = context.Background()
	}
	go d.loadBrokerChartBars(lifetime, read, reader, ticker, from, now)
	return read.wait(ctx)
}

func (r *brokerChartRead) wait(ctx context.Context) []aistrat.BarRecord {
	select {
	case <-ctx.Done():
		return nil
	case <-r.ready:
		return r.bars
	}
}

func (d *dashboard) loadBrokerChartBars(lifetime context.Context, read *brokerChartRead, reader CandleSource, ticker string, from, now time.Time) {
	dayEnd := from.AddDate(0, 0, 1)
	till := now
	if dayEnd.Before(till) {
		till = dayEnd
	}
	call, stop := context.WithTimeout(lifetime, 3*time.Second)
	defer stop()
	readCandles := reader.Candles
	var archivePath string
	if exchange, ok := reader.(interface {
		ExchangeCandles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error)
	}); ok {
		readCandles = exchange.ExchangeCandles
		archivePath = d.brokerChartArchivePath(ticker, from, now)
	}
	candles, err := readCandles(call, ticker, brokerChartMinutes, from, till)
	// After an interrupted read, an earlier exchange observation can still
	// supply closed history for the chart. A rejected response is kept visible
	// as a gap in broker history. The archive is never an execution input.
	restored := false
	if archivePath != "" {
		switch {
		case err == nil && len(candles) != 0:
			saveBrokerChartArchive(archivePath, ticker, from, till, candles)
		case err == nil || transientBrokerReadError(err):
			candles = readBrokerChartArchive(archivePath, ticker, from, till)
			if len(candles) > 0 {
				restored, err = true, nil
			}
		}
	}
	step := brokerChartMinutes * time.Minute
	bars := make([]aistrat.BarRecord, 0, len(candles))
	if err == nil {
		for _, c := range candles {
			if c.Begin.Before(from) || c.Begin.Add(step).After(till) {
				continue
			}
			bars = append(bars, aistrat.BarRecord{Ticker: ticker, Bar: aistrat.Bar{
				Time: c.Begin.In(risk.MSK), DurationMinutes: brokerChartMinutes,
				Open: c.Open, High: c.High, Low: c.Low, Close: c.Close,
				// The forecast uses prices. Lot volume is used only to
				// identify closes with actual trading in the comparison.
				Volume: float64(c.Volume),
			}})
		}
	}
	expires := now.Add(5 * time.Second)
	if len(bars) > 0 && !restored {
		if now.Before(dayEnd) {
			expires = now.Add(15 * time.Second)
			if nextClose := now.Truncate(step).Add(step); nextClose.Before(expires) {
				expires = nextClose
			}
		} else {
			expires = now.Add(time.Hour)
		}
	}
	d.histMu.Lock()
	read.expires, read.bars = expires, bars
	close(read.ready)
	d.histMu.Unlock()
}
