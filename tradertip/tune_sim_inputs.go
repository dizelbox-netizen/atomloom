package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"tradertip/internal/execution"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/strictjson"
)

type tuneSimulationInputs struct {
	Config, Raw, Cache string
	Risk               risk.Config
	Cost               execution.CostModel
	MaxPositions       int
	MinStopPct         float64
	MaxOrderShare      float64
}

// Read the already resolved startup values. No credentials, models or broker
// account discovery are needed, and an absent limit is never invented here.
func captureTuneSimulationInputs(set *flag.FlagSet, dataRoot string) (tuneSimulationInputs, error) {
	var out tuneSimulationInputs
	value := func(name string) (string, error) {
		if set == nil || set.Lookup(name) == nil {
			return "", fmt.Errorf("tune-sim: required startup setting --%s unavailable", name)
		}
		return set.Lookup(name).Value.String(), nil
	}
	for name, target := range map[string]*string{"config": &out.Config, "raw-dir": &out.Raw, "figi-cache": &out.Cache} {
		text, err := value(name)
		if err != nil {
			return out, err
		}
		*target = text
	}
	if out.Config == "" || out.Raw == "" {
		return out, fmt.Errorf("tune-sim: explicit stock configuration and raw directory required")
	}
	if out.Cache == "" {
		explicit := false
		set.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "figi-cache" })
		if !explicit {
			account, err := value("account")
			if err != nil {
				return out, err
			}
			if account != "" {
				if filepath.Base(account) != account || account == "." || account == ".." {
					return out, fmt.Errorf("tune-sim: invalid selected account")
				}
				out.Cache = filepath.Join(dataRoot, account, "figi_cache.json")
			}
		}
	}
	positions, err := value("max-positions")
	if err != nil {
		return out, err
	}
	out.MaxPositions, err = strconv.Atoi(positions)
	if err != nil || out.MaxPositions <= 0 {
		return out, fmt.Errorf("tune-sim: positive configured --max-positions required; no replacement limit chosen")
	}
	for name, target := range map[string]*float64{
		"risk-per-trade": &out.Risk.PerTradeRisk, "risk-max-pos-share": &out.Risk.MaxPosShare,
		"risk-max-daily-loss": &out.Risk.MaxDailyLoss, "risk-max-drawdown": &out.Risk.MaxDrawdown,
		"risk-stop-pct": &out.Risk.StopPct, "risk-take-pct": &out.Risk.TakePct,
		"commission": &out.Cost.CommissionPct, "spread": &out.Cost.SpreadPct, "slippage": &out.Cost.SlippagePct,
		"min-stop-pct": &out.MinStopPct, "max-order-share": &out.MaxOrderShare,
	} {
		text, err := value(name)
		if err != nil {
			return out, err
		}
		number, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 || number >= 1 {
			return out, fmt.Errorf("tune-sim: invalid configured --%s", name)
		}
		*target = number
	}
	if out.Risk.PerTradeRisk <= 0 || out.Risk.MaxPosShare <= 0 || out.Risk.MaxDailyLoss <= 0 || out.MinStopPct <= 0 {
		return out, fmt.Errorf("tune-sim: configured trade/position/daily/stop limits required")
	}
	maxShare, err := value("max-share")
	if err != nil {
		return out, err
	}
	share, err := strconv.ParseFloat(maxShare, 64)
	if err != nil || math.IsNaN(share) || math.IsInf(share, 0) || share < 0 || share >= 1 {
		return out, fmt.Errorf("tune-sim: invalid configured --max-share")
	}
	if share > 0 && share < out.Risk.MaxPosShare {
		out.Risk.MaxPosShare = share
	}
	volatilityStop, err := value("risk-use-vol-stop")
	if err != nil {
		return out, err
	}
	out.Risk.UseVolStop, err = strconv.ParseBool(volatilityStop)
	if err != nil {
		return out, fmt.Errorf("tune-sim: invalid configured --risk-use-vol-stop")
	}
	return out, nil
}

func readTuneSimulationStocks(path string) ([]Stock, error) {
	raw, err := researchstore.ReadFile(path, 4<<20)
	if err != nil || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("tune-sim: stock configuration unavailable or invalid")
	}
	var object struct {
		Stocks json.RawMessage `json:"stocks"`
	}
	if json.Unmarshal(raw, &object) == nil && len(object.Stocks) > 0 {
		raw = object.Stocks
	}
	var stocks []Stock
	if json.Unmarshal(raw, &stocks) != nil {
		var tickers []string
		if json.Unmarshal(raw, &tickers) != nil {
			return nil, fmt.Errorf("tune-sim: stock array required")
		}
		stocks = nil
		for _, ticker := range tickers {
			stocks = append(stocks, Stock{Ticker: ticker})
		}
	}
	if len(stocks) == 0 {
		return nil, fmt.Errorf("tune-sim: configured stock universe is empty")
	}
	seen := make(map[string]bool, len(stocks))
	for index := range stocks {
		stock := &stocks[index]
		stock.Ticker = strings.ToUpper(strings.TrimSpace(stock.Ticker))
		if stock.Ticker == "" || seen[stock.Ticker] || stock.Lot < 0 || len(stock.Ticker) > 32 {
			return nil, fmt.Errorf("tune-sim: duplicate or invalid configured stock")
		}
		for _, character := range stock.Ticker {
			if character != '_' && character != '-' && character != '.' && (character < 'A' || character > 'Z') && (character < '0' || character > '9') {
				return nil, fmt.Errorf("tune-sim: invalid configured ticker")
			}
		}
		seen[stock.Ticker] = true
	}
	return stocks, nil
}

func readTuneSimulationLots(path string) (map[string]int, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := researchstore.ReadFile(path, 4<<20)
	if err != nil || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("tune-sim: selected instrument cache unavailable or invalid")
	}
	var records map[string]struct {
		Lot int `json:"lot"`
	}
	if json.Unmarshal(raw, &records) != nil || records == nil {
		return nil, fmt.Errorf("tune-sim: selected instrument cache invalid")
	}
	lots := make(map[string]int, len(records))
	for ticker, record := range records {
		if record.Lot <= 0 {
			return nil, fmt.Errorf("tune-sim: selected instrument cache has invalid lot")
		}
		lots[ticker] = record.Lot
	}
	return lots, nil
}
