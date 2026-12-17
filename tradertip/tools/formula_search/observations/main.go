// Command observations diagnoses intraday entry conditions on the local minute
// archive. No simulated fill, broker receipt, trading permission or session is inferred.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"tradertip/internal/formulamarket"
	"tradertip/internal/labhistory"
	"tradertip/internal/moex"
	"tradertip/internal/rawdata"
	"tradertip/internal/strategyformula"
)

type rule struct {
	Number  int
	Version string
	Modes   map[string]string
	Rules   strategyformula.Rules
}
type selection struct {
	Environment string
	Strategies  []rule
}
type input struct {
	Ticker    string
	Days      []string
	Missing   []string
	SHA256    string
	Rows      int
	LastClose time.Time
	minutes   []moex.Candle
}
type match struct {
	Close        time.Time
	Price, Score float64
}
type result struct {
	Number                          int
	Ticker                          string
	Minutes                         int
	Unsupported                     string `json:",omitempty"`
	CompleteBars, Evaluated, Failed int
	FirstFailure                    string `json:",omitempty"`
	Positive                        []match
}
type report struct {
	From, Through            time.Time
	DailySHA256, SplitSHA256 string
	ExecutionAuthorized      bool
	BrokerConfirmed          bool
	Inputs                   map[string]*input
	Results                  []result
}

func read(ticker string, from, end time.Time) (*input, error) {
	if !rawdata.ValidTicker(ticker) {
		return nil, fmt.Errorf("invalid ticker")
	}
	data := &input{Ticker: ticker}
	first := rawdata.Bucket(from, 1440).AddDate(0, 0, -14)
	digest := sha256.New()
	for d := first; d.Before(end); d = d.AddDate(0, 0, 1) {
		day := d.Format(time.DateOnly)
		raw, err := os.ReadFile(filepath.Join(rawdata.ProjectMinuteArchive("."), d.Format("2006/01/02"), ticker+".txt"))
		if os.IsNotExist(err) {
			data.Missing = append(data.Missing, day)
			continue
		}
		if err != nil {
			return nil, err
		}
		rows, err := rawdata.ReadDay(context.Background(), raw, ticker, d, 1)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", ticker, day, err)
		}
		data.Days = append(data.Days, day)
		for _, r := range rows {
			if r.Begin.Add(time.Minute).After(end) {
				break
			}
			fmt.Fprintf(digest, "%d %g %g %g %g %d\n", r.Begin.Unix(), r.Open, r.High, r.Low, r.Close, r.Volume)
			// ReadDay accepts only declared share-volume schemas.
			r.VolumeUnit = moex.VolumeShares
			data.minutes = append(data.minutes, r)
			data.LastClose = r.Begin.Add(time.Minute)
		}
	}
	data.SHA256 = fmt.Sprintf("%x", digest.Sum(nil))
	data.Rows = len(data.minutes)
	return data, nil
}

func observe(formula *strategyformula.Strategy, n int, data *input, from, end time.Time) (result, error) {
	r := result{Number: n, Ticker: data.Ticker, Minutes: formula.Minutes()}
	if r.Minutes >= 1440 {
		r.Unsupported = "daily"
		return r, nil
	}
	for _, k := range formula.RequiredSources(false) {
		if k != "clock" && k != "bars" {
			r.Unsupported = k
			return r, nil
		}
	}
	bars, err := formulamarket.ClosedFormulaBars(data.minutes, 1, r.Minutes, end)
	if err != nil {
		return r, err
	}
	step := time.Duration(r.Minutes) * time.Minute
	feed := strategyformula.Feed{Instrument: data.Ticker}
	for _, b := range bars {
		at := b.Begin.Add(step)
		row := strategyformula.Observation{FromAt: b.Begin, EventAt: at, KnownAt: at, Evidence: data.SHA256,
			Values: map[string]float64{"open": b.Open, "high": b.High, "low": b.Low, "close": b.Close, "volume": float64(b.Volume)}}
		feed.Rows = append(feed.Rows, row)
		if at.Before(from) {
			continue
		}
		r.CompleteBars++
		feed.AnchorAt = feed.Rows[0].FromAt
		clock := strategyformula.Feed{}
		need := max(1, formula.RowLookback("clock"))
		for _, x := range feed.Rows[max(0, len(feed.Rows)-need):] {
			clock.Rows = append(clock.Rows, formulamarket.ClosedBarClock(x))
		}
		if need == 1 {
			clock.Rows[0].FromAt = at
		}
		clock.AnchorAt = clock.Rows[0].FromAt
		frame := strategyformula.Input{At: at, EventThrough: &at, Ticker: data.Ticker, Days: data.Days,
			Feeds: map[string]strategyformula.Feed{"bars": feed, "clock": clock}}
		d, err := formula.Decide(frame, false)
		if err != nil {
			r.Failed++
			if r.FirstFailure == "" {
				r.FirstFailure = err.Error()
			}
			continue
		}
		r.Evaluated++
		if d.Matched && d.Number > 0 {
			r.Positive = append(r.Positive, match{at, b.Close, d.Number})
		}
	}
	return r, nil
}

func daily(formula *strategyformula.Strategy, n int, ticker string, archive *labhistory.DailyArchive, pin, split string, from, end time.Time) (result, error) {
	r := result{Number: n, Ticker: ticker, Minutes: 1440}
	day := rawdata.Bucket(from, 1440)
	at := day.Add(formulamarket.DailyFormulaDecisionMinute * time.Minute)
	if at.Before(from) || at.After(end) {
		r.Unsupported = "outside_daily_window"
		return r, nil
	}
	rows := archive.History(ticker, day, max(1, formula.RowLookback("bars")), split)
	frame := formulamarket.DailyFormulaFrame(ticker, formulamarket.ExchangeDailyFeed(rows, pin), at)
	if frame == nil {
		r.Unsupported = "daily_unavailable"
		return r, nil
	}
	r.CompleteBars = 1
	d, err := formula.Decide(*frame, false)
	if err != nil {
		r.Failed = 1
		r.FirstFailure = err.Error()
		return r, nil
	}
	r.Evaluated = 1
	if d.Matched && d.Number > 0 {
		r.Positive = []match{{rows[len(rows)-1].Begin.AddDate(0, 0, 1), rows[len(rows)-1].Close, d.Number}}
	}
	return r, nil
}

func run(from, end time.Time, s selection, pin string) (*report, error) {
	if s.Environment != "SANDBOX" || len(s.Strategies) == 0 || !from.Before(end) || !rawdata.Bucket(from, 1440).Equal(rawdata.Bucket(end, 1440)) || end.After(time.Now()) {
		return nil, fmt.Errorf("expected one elapsed Sandbox window")
	}
	out := &report{From: from, Through: end, Inputs: map[string]*input{}}
	var archive *labhistory.DailyArchive
	lastSplit := map[string]string{}
	if pin != "" {
		terms := "data/archive/lab-minute-panel/terms"
		var err error
		archive, err = labhistory.ReadDailyArchive(filepath.Join(terms, "execution"), pin)
		if err != nil {
			return nil, err
		}
		splits, err := labhistory.CurrentSplitArchive(terms)
		if err != nil {
			return nil, err
		}
		review, err := splits.ReviewAt(from)
		if err != nil {
			return nil, err
		}
		for _, event := range review.Splits {
			if event.ReportedTradeDate <= rawdata.Bucket(from, 1440).Format(time.DateOnly) {
				lastSplit[event.Ticker] = max(lastSplit[event.Ticker], event.ReportedTradeDate)
			}
		}
		out.DailySHA256, out.SplitSHA256 = pin, splits.Info().ID
	}
	for _, item := range s.Strategies {
		f, err := strategyformula.Compile(item.Rules)
		if err != nil || f.ID() != item.Version || len(item.Modes) == 0 {
			return nil, fmt.Errorf("strategy %d: invalid formula or revision", item.Number)
		}
		symbols := make([]string, 0, len(item.Modes))
		for symbol := range item.Modes {
			symbols = append(symbols, symbol)
		}
		sort.Strings(symbols)
		for _, symbol := range symbols {
			if !f.Allows(symbol) || item.Modes[symbol] != "long" && item.Modes[symbol] != "long_short" {
				return nil, fmt.Errorf("invalid assignment")
			}
			if f.Minutes() == formulamarket.DailyFormulaMinutes && archive != nil {
				r, err := daily(f, item.Number, symbol, archive, pin, lastSplit[symbol], from, end)
				if err != nil {
					return nil, err
				}
				out.Results = append(out.Results, r)
				continue
			}
			if out.Inputs[symbol] == nil {
				out.Inputs[symbol], err = read(symbol, from, end)
				if err != nil {
					return nil, err
				}
			}
			r, err := observe(f, item.Number, out.Inputs[symbol], from, end)
			if err != nil {
				return nil, err
			}
			out.Results = append(out.Results, r)
		}
	}
	return out, nil
}

func main() {
	pin := flag.String("daily", "", "SHA256 of the closed daily archive")
	flag.Parse()
	if flag.NArg() != 2 {
		panic("usage: observations FROM THROUGH < selection.json")
	}
	from, err := time.Parse(time.RFC3339, flag.Arg(0))
	if err != nil {
		panic(err)
	}
	end, err := time.Parse(time.RFC3339, flag.Arg(1))
	if err != nil {
		panic(err)
	}
	var s selection
	if err := json.NewDecoder(os.Stdin).Decode(&s); err != nil {
		panic(err)
	}
	out, err := run(from, end, s, *pin)
	if err != nil {
		panic(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		panic(err)
	}
}
