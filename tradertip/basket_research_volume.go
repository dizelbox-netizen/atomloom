package main

import (
	"encoding/json"
	"fmt"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
)

type basketVolumeReceipt struct {
	Ticker    string
	Signal    marketmeta.VolumeNormalization
	Execution *marketmeta.VolumeNormalization `json:",omitempty"`
}

type basketVolumeAudit struct {
	Schema, Scope, Status, Reason string
	Stocks                        []basketVolumeReceipt
	SourceIndependentlyAttested   bool
	EconomicsValidated            bool
	ExecutionAuthorized           bool
	LiveAuthorized                bool
}

func basketTapeHasVolumeTags(bars []moex.Candle) bool {
	for _, bar := range bars {
		if bar.VolumeUnit != moex.VolumeShares {
			return true
		}
	}
	return false
}

func basketHasVolumeTags(stocks []backtest.BasketStock) bool {
	for _, stock := range stocks {
		if basketTapeHasVolumeTags(stock.Candles) || basketTapeHasVolumeTags(stock.ExecutionCandles) {
			return true
		}
	}
	return false
}

// Canonical in-process share inputs keep their existing representation. A tag
// requires explicit conversion of both tapes; no caller-owned slice is changed
// and no partial stock/receipt escapes if any instrument or tape is invalid.
// This does not establish the units of legacy raw files that lost their tags.
func prepareBasketSourcesWithVolumes(d basketResearchDeclaration, stocks []backtest.BasketStock) ([]backtest.BasketStock, []basketVolumeReceipt, error) {
	out, err := attachBasketSourceMetadata(d, stocks)
	if err != nil {
		return nil, nil, err
	}
	var receipts []basketVolumeReceipt
	for i, stock := range out {
		if !basketTapeHasVolumeTags(stock.Candles) && !basketTapeHasVolumeTags(stock.ExecutionCandles) {
			continue
		}
		signal, signalAudit, err := marketmeta.NormalizeVolumes(stock.Ticker, stock.IntervalMinutes, stock.Candles, stock.Metadata)
		if err != nil {
			return nil, nil, fmt.Errorf("%s signal volume: %w", stock.Ticker, err)
		}
		receipt := basketVolumeReceipt{Ticker: stock.Ticker, Signal: signalAudit}
		var execution []moex.Candle
		if len(stock.ExecutionCandles) > 0 {
			if d.Liquidity == nil || d.Liquidity.ExecutionIntervalMinutes <= 0 {
				return nil, nil, fmt.Errorf("%s execution volume requires a declared physical clock", stock.Ticker)
			}
			var executionAudit marketmeta.VolumeNormalization
			execution, executionAudit, err = marketmeta.NormalizeVolumes(stock.Ticker, d.Liquidity.ExecutionIntervalMinutes, stock.ExecutionCandles, stock.Metadata)
			if err != nil {
				return nil, nil, fmt.Errorf("%s execution volume: %w", stock.Ticker, err)
			}
			receipt.Execution = &executionAudit
		}
		out[i].Candles, out[i].ExecutionCandles = signal, execution
		receipts = append(receipts, receipt)
	}
	return out, receipts, nil
}

// The existing content-addressed attempt stores original observations and this
// derived receipt together. Rejected conversions retain a reason, never partial
// output. Capture does not turn declared metadata into source attestation.
func captureBasketVolumeAudit(parts map[string][]byte) ([]byte, error) {
	audit := basketVolumeAudit{Schema: "basket-research-volume-normalization-v1", Scope: "declared_research_conversion_only", Status: "REJECTED"}
	// Derive from the already captured bytes. A strategy definition may call
	// user code that mutates the caller's original observations after capture.
	stocks, _, err := frozenBasketAttempt(parts)
	if err == nil && !basketHasVolumeTags(stocks) {
		return nil, nil
	}
	if err == nil {
		var d basketResearchDeclaration
		d, err = parseBasketResearchDeclaration(parts["declaration"])
		if err == nil {
			_, audit.Stocks, err = prepareBasketSourcesWithVolumes(d, stocks)
		}
	}
	if err != nil {
		audit.Reason = err.Error()
	} else {
		audit.Status = "NORMALIZED"
	}
	return json.Marshal(audit)
}
