package backtest

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
)

func TestBasketObservedTurnoverChangesLiquidityFloor(t *testing.T) {
	stocks, p := admissionFixture()
	for i := range stocks[0].Candles {
		c := &stocks[0].Candles[i]
		c.Low, c.TradedValue = 50, 50*float64(c.Volume)
	}
	p.MinTurnover = 7_500_000
	ind := &clockControl{Buy: map[int]bool{30: true}}
	legacy := RunBasket(ind, stocks, p)
	p.ObservedTurnoverCurrency = "RUB"
	observed := RunBasket(ind, stocks, p)
	// Median of the last 12 closed minutes: 10M with close times volume, 5M using VALUE.
	if legacy.Full.InputError != "" || legacy.Admission.Scheduled != 1 ||
		observed.Full.InputError != "" || observed.Admission.Rejected["min_turnover"] != 1 ||
		observed.Cash != p.Initial || observed.EntryExecution.Filled != 0 {
		t.Fatalf("liquidity floor did not use 5M observed versus 10M proxy: legacy=%+v observed=%+v",
			legacy.Admission, observed.Admission)
	}
}

func TestBasketObservedTurnoverUsesOnlyClosedBarsAtSubmission(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{
		{Begin: at, Open: 50, Close: 100, High: 100, Low: 50, Volume: 20, TradedValue: 1_000},
		{Begin: at.Add(time.Minute), Open: 100, Close: 100, High: 100, Low: 100, Volume: 20, TradedValue: 2_000},
	}
	stocks := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}
	p := entryCausalParams()
	p.EntryJournal, p.MaxOrderShare = true, .75
	legacy := RunBasket(entryOnceCausal{}, stocks, p)
	p.ObservedTurnoverCurrency = "RUB"
	first := RunBasket(entryOnceCausal{}, stocks, p)
	cs[1].Volume, cs[1].TradedValue = 20_000, 2_000_000
	changed := RunBasket(entryOnceCausal{}, stocks, p)
	// The 1,000 RUB order passes the proxy limit of 1,500 RUB and exceeds the actual 750 RUB limit.
	if legacy.Full.InputError != "" || legacy.EntryExecution.Filled != 1 ||
		first.Full.InputError != "" || first.Admission.Scheduled != 1 || first.EntryExecution.Rejected["order_turnover_share"] != 1 ||
		first.EntryExecution.Filled != 0 || !reflect.DeepEqual(first.EntryExecution, changed.EntryExecution) {
		t.Fatalf("turnover cap ignored observed cash or read an unclosed bar: legacy=%+v first=%+v changed=%+v",
			legacy.EntryExecution, first.EntryExecution, changed.EntryExecution)
	}
}

func TestBasketOrderTurnoverUsesFinalSizedOrder(t *testing.T) {
	for _, mode := range []string{"open", "ioc", "ttl"} {
		t.Run(mode, func(t *testing.T) {
			for _, tc := range []struct {
				name          string
				scale, limit  float64
				wantShares    int
				liquidityOnly bool
			}{
				{name: "full order exceeds turnover", limit: .01},
				{name: "two percent fits", scale: .02, limit: .01, wantShares: 4},
				{name: "limit price exceeds turnover", scale: .02, limit: .00804, liquidityOnly: true},
			} {
				if tc.liquidityOnly && mode == "open" {
					continue
				}
				t.Run(tc.name, func(t *testing.T) {
					fine := clockTape(15)
					stock := clockStock("A", fine)
					p := clockParams()
					p.Initial, p.FixedEntryScale, p.MaxOrderShare = 205_000, tc.scale, tc.limit
					switch mode {
					case "open":
						stock.ExecutionCandles, p.Liquidity = nil, nil
					case "ioc":
						stock.ExecutionCandles = nil
						p.Liquidity.ExecutionIntervalMinutes, p.Liquidity.EntryTTLMinutes = 0, 0
					}
					r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{stock}, p)
					if r.Full.InputError != "" || r.Admission.Scheduled != 1 || len(r.EntryEvents) != 1 {
						t.Fatalf("expected a scheduled signal and one execution decision: %s %+v %+v", r.Full.InputError, r.Admission, r.EntryEvents)
					}
					event := r.EntryEvents[0]
					if tc.wantShares == 0 {
						if event.Reason != "order_turnover_share" || event.Shares != 0 || r.LiquidityExecution.RequestedOrders != 0 {
							t.Fatalf("oversize order reached execution: %+v", event)
						}
					} else if event.Reason != "filled" || event.Shares != tc.wantShares {
						t.Fatalf("reduced order sized incorrectly: %+v", event)
					}
				})
			}
		})
	}
}

func TestBasketShortOrderTurnoverUsesFinalSizedOrder(t *testing.T) {
	for _, ioc := range []bool{false, true} {
		stock := clockStock("A", clockTape(15))
		stock.ExecutionCandles = nil
		p := clockParams()
		p.Short, p.Risk.MaxShortShare = true, p.Risk.MaxPosShare
		p.Initial, p.FixedEntryScale, p.MaxOrderShare = 205_000, .02, .01
		if ioc {
			p.Liquidity.ExecutionIntervalMinutes, p.Liquidity.EntryTTLMinutes = 0, 0
		} else {
			p.Liquidity = nil
		}
		ind := &clockControl{Sell: map[int]bool{1: true}}
		result := RunBasket(ind, []BasketStock{stock}, p)
		if result.Full.InputError != "" || len(result.EntryEvents) != 1 || result.EntryEvents[0].Shares != 4 || result.EntryEvents[0].Reason != "filled" {
			t.Fatalf("reduced short did not fit turnover (IOC %v): %s %+v", ioc, result.Full.InputError, result.EntryEvents)
		}
		p.FixedEntryScale = 0
		result = RunBasket(ind, []BasketStock{stock}, p)
		if result.Full.InputError != "" || result.EntryExecution.Rejected["order_turnover_share"] != 1 || result.LiquidityExecution.RequestedOrders != 0 {
			t.Fatalf("oversize short reached execution (IOC %v): %s %+v", ioc, result.Full.InputError, result.EntryExecution)
		}
	}
}

func TestBasketObservedTurnoverZeroDayClosesShareGateAtMoscowMidnight(t *testing.T) {
	at := time.Date(2026, 1, 12, 23, 59, 0, 0, msk)
	cs := make([]moex.Candle, 3)
	for i := range cs {
		cs[i] = entryCausalCandle(at.Add(time.Duration(i)*time.Minute), 100, 100)
		cs[i].TradedValue = 100 * float64(cs[i].Volume)
	}
	cs[1].Volume, cs[1].TradedValue = 0, 0
	p := entryCausalParams()
	p.ObservedTurnoverCurrency, p.MaxOrderShare = "RUB", .5
	for _, signal := range []int{1, 2} {
		ind := &clockControl{Buy: map[int]bool{signal: true}}
		r := RunBasket(ind, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
		if r.Full.InputError != "" || r.EntryExecution.Rejected["order_turnover_share"] != 1 ||
			r.EntryExecution.Filled != 0 || r.Cash != p.Initial {
			t.Fatal("zero cash turnover after Moscow midnight admitted an order", signal, r.Full.InputError, r.EntryExecution)
		}
	}
}

func TestBasketObservedTurnoverRequiresConsistentData(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	for _, trial := range []struct {
		name, reason string
		volume       int
		value        float64
	}{
		{"missing", "observed_turnover_missing", 100, 0},
		{"negative", "observed_turnover_invalid", 100, -1},
		{"nan", "observed_turnover_invalid", 100, math.NaN()},
		{"wrong_scale", "observed_turnover_outside_ohlc", 100, 1_000_000},
		{"cash_without_shares", "observed_turnover_without_volume", 0, 100},
	} {
		t.Run(trial.name, func(t *testing.T) {
			c := entryCausalCandle(at, 100, 100)
			c.Volume, c.TradedValue = trial.volume, trial.value
			p := entryCausalParams()
			p.ObservedTurnoverCurrency = "RUB"
			s := BasketStock{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{c}}
			r := RunBasket(entryOnceCausal{}, []BasketStock{s}, p)
			if r.InputAudit.FailureCodes[trial.reason] != 1 || r.Dates != 0 || r.Cash != p.Initial {
				t.Fatal("malformed trade value reached simulation", r.Full.InputError, r.InputAudit)
			}
		})
	}
}

func TestBasketObservedTurnoverRequiresRubleAndSourceClock(t *testing.T) {
	s := dataContractStocks()
	s[0].IntervalMinutes = 0
	p := entryCausalParams()
	p.ObservedTurnoverCurrency = "USD"
	if a := ValidateBasketInputs(s, p); a.FailureCodes["observed_turnover_requires_rub"] != 1 {
		t.Fatal("foreign currency was treated as RUB", a)
	}
	p.ObservedTurnoverCurrency = "RUB"
	if a := ValidateBasketInputs(s, p); a.FailureCodes["observed_turnover_requires_source_clock"] != 1 {
		t.Fatal("source clock was inferred for ₽/min", a)
	}
}

func TestBasketObservedTurnoverCoarseAndFineAgree(t *testing.T) {
	fine := clockTape(10)
	for i := range fine {
		fine[i].High, fine[i].Low = 101, 99
	}
	s := clockStock("A", fine)
	tape := []BasketStock{s}
	legacyID := signalCacheDataID(tape)
	for i := range fine {
		fine[i].TradedValue = 10_000
	}
	for i := range s.Candles {
		s.Candles[i].TradedValue = 50_000
	}
	p := clockParams()
	p.ObservedTurnoverCurrency, p.MinTurnover = "RUB", 10_100
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, tape, p)
	if r.Full.InputError != "" || r.Admission.Rejected["min_turnover"] != 1 {
		t.Fatal("known five-minute interval did not enforce a floor on the first close", r.Admission, r.Full.InputError)
	}
	p.MinTurnover = 9_900
	r = clockRun(t, &clockControl{Buy: map[int]bool{1: true}}, tape, p)
	if r.Admission.Scheduled != 1 || r.InputAudit.ObservedTurnoverCurrency != "RUB" {
		t.Fatal("matching closed tapes did not use the declared signal interval", r.Admission, r.InputAudit)
	}
	bound := signalCacheDataID(tape)
	if bound == legacyID {
		t.Fatal("data identity lost the observed values")
	}
	fine[0].TradedValue++
	if signalCacheDataID(tape) == bound {
		t.Fatal("execution tape turnover is missing from data identity")
	}
	fine[0].TradedValue--
	s.Candles[0].TradedValue += 50
	if signalCacheDataID(tape) == bound {
		t.Fatal("signal tape turnover is missing from data identity")
	}
	r = RunBasket(&clockControl{Buy: map[int]bool{1: true}}, tape, p)
	if r.InputAudit.FailureCodes["execution_turnover_differs_from_signal"] != 1 || r.Dates != 0 {
		t.Fatal("different, individually plausible cash totals reached execution", r.InputAudit)
	}
}

type turnoverReplayTransport func(*http.Request) (*http.Response, error)

func (f turnoverReplayTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBasketObservedTurnoverPublishedMinutes(t *testing.T) {
	if os.Getenv("TRADERTIP_TEST_PUBLISHED_SPLITS") != "1" {
		t.Skip("optional retained public ISS evidence")
	}
	for _, trial := range []struct {
		ticker, tag, date string
		firstValue        float64
		wantMismatch      int
	}{
		{"GMKN", "before", "2024-04-01", 9_010_902, 20},
		{"GMKN", "after", "2024-04-08", 97_849_608.00000012, 0},
		{"VTBR", "before", "2024-07-08", 11_886_729.05000001, 20},
		{"VTBR", "after", "2024-07-15", 32_681_070.59999996, 0},
	} {
		t.Run(trial.ticker+"_"+trial.tag, func(t *testing.T) {
			path := filepath.Join("../../research/moex-split-scale-2026-11-18/minutes", trial.ticker+"-"+trial.tag+"-1.json")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			transport := turnoverReplayTransport(func(r *http.Request) (*http.Response, error) {
				payload := raw
				switch r.URL.Query().Get("start") {
				case "0":
				case "20":
					payload = []byte(`{"candles":{"columns":["open","high","low","close","volume","begin"],"data":[]}}`)
				default:
					return nil, fmt.Errorf("unexpected archive replay offset")
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(payload))}, nil
			})
			client, err := moex.NewUsingHTTPClient(&http.Client{Transport: transport, Timeout: time.Second},
				datacenter.RetryOpts{Attempts: 1}, 0)
			if err != nil {
				t.Fatal(err)
			}
			from, err := time.ParseInLocation(time.DateOnly, trial.date, msk)
			if err != nil {
				t.Fatal(err)
			}
			rows, err := client.Candles(context.Background(), trial.ticker, 1, from, from.Add(11*time.Hour))
			if err != nil || len(rows) != 20 || rows[0].TradedValue != trial.firstValue {
				t.Fatal("archived VALUE changed on ingress", len(rows), err)
			}
			p := entryCausalParams()
			p.ObservedTurnoverCurrency = "RUB"
			s := BasketStock{Ticker: trial.ticker, Lot: 1, IntervalMinutes: 1, Candles: rows}
			got := ValidateBasketInputs([]BasketStock{s}, p)
			if got.FailureCodes["observed_turnover_outside_ohlc"] != trial.wantMismatch ||
				got.FatalCount != trial.wantMismatch || got.EconomicsValidated {
				t.Fatal("wrong scale decision on archived rows", got)
			}
		})
	}
}
