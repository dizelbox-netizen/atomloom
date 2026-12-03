package backtest

import (
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/marketmeta"
)

const basketDeclaredPriceModel = "declared_tick_adverse_decimal_v1"
const basketLegacyPriceModel = "unverified_float_adverse_v1"

// This evidence describes a synthetic price, not observed liquidity, a limit
// fill or independent verification of historical reference rules.
type BasketPriceEvidence struct {
	Model                       string
	ReferencePrice              *float64
	Price                       float64
	Buy                         bool
	MetadataID                  string
	Tick                        string
	FailureCode                 string `json:",omitempty"`
	SourceIndependentlyAttested bool
}

type BasketPriceAudit struct {
	Scope                    string
	FilledOrders             int
	DeclaredTickFilledOrders int
	LegacyUnverifiedOrders   int
	FailedPrices             map[string]int
	EconomicsValidated       bool
	RecordedTurnover         float64 `json:"-"`
	PriceAdjustment          float64 `json:"-"`
}

func (a *BasketPriceAudit) record(p *BasketPriceEvidence, shares int) {
	a.FilledOrders++
	if p != nil && p.Model == basketDeclaredPriceModel {
		a.DeclaredTickFilledOrders++
	} else {
		a.LegacyUnverifiedOrders++
	}
	if p == nil || p.ReferencePrice == nil || shares <= 0 {
		return
	}
	difference := p.Price - *p.ReferencePrice
	if !p.Buy {
		difference = -difference
	}
	a.RecordedTurnover += p.Price * float64(shares)
	a.PriceAdjustment += difference * float64(shares)
}

type basketPriceInstrument struct {
	minutes  int
	metadata []*marketmeta.Snapshot
}

type basketPrices struct {
	byTicker          map[string]basketPriceInstrument
	cost              execution.CostModel
	buyBias, sellBias float64
}

func newBasketPrices(stocks []BasketStock, p BasketParams) basketPrices {
	model := basketPrices{byTicker: map[string]basketPriceInstrument{}, cost: p.Cost, buyBias: p.BuyBias, sellBias: p.SellBias}
	for _, stock := range stocks {
		model.byTicker[stock.Ticker] = basketPriceInstrument{minutes: stock.IntervalMinutes, metadata: append([]*marketmeta.Snapshot(nil), stock.Metadata...)}
	}
	return model
}

func (m basketPrices) at(ticker string, at time.Time, reference float64, buy bool) (*BasketPriceEvidence, string) {
	p := &BasketPriceEvidence{Model: basketLegacyPriceModel, Buy: buy}
	fail := func(code string) (*BasketPriceEvidence, string) {
		p.Price, p.FailureCode = 0, code
		return p, code
	}
	if !finiteBasketValue(reference) || reference <= 0 {
		return fail("invalid_execution_price")
	}
	p.ReferencePrice = &reference
	instrument, ok := m.byTicker[ticker]
	if !ok {
		return fail("execution_instrument_missing")
	}
	bias := m.sellBias
	if buy {
		bias = m.buyBias
	}
	if len(instrument.metadata) == 0 {
		factor := 1 - bias
		if buy {
			factor = 1 + bias
		}
		p.Price = m.cost.FillPrice(reference*factor, buy)
		if !finiteBasketValue(p.Price) || p.Price <= 0 {
			return fail("invalid_execution_price")
		}
		return p, "" // explicitly unverified legacy arithmetic, no guessed tick
	}
	p.Model = basketDeclaredPriceModel
	selected, failure := instrument.metadataAt(ticker, at)
	if failure != "" {
		return fail(failure)
	}
	i := selected.Info()
	p.MetadataID, p.Tick = i.ID, i.Tick
	price, reason := selected.SyntheticAdversePrice(reference, bias, m.cost.SpreadPct, m.cost.SlippagePct, buy)
	if reason != "" {
		return fail(reason)
	}
	p.Price = price
	return p, ""
}

func (instrument basketPriceInstrument) metadataAt(ticker string, at time.Time) (*marketmeta.Snapshot, string) {
	if at.IsZero() || instrument.minutes <= 0 || instrument.minutes > 1440 {
		return nil, "execution_metadata_interval_unknown"
	}
	through := at.Add(time.Duration(instrument.minutes) * time.Minute)
	var selected *marketmeta.Snapshot
	for _, candidate := range instrument.metadata {
		if _, reason := candidate.Coverage(ticker, at, through); reason == "" {
			if selected != nil {
				return nil, "execution_metadata_ambiguous"
			}
			selected = candidate
		}
	}
	if selected == nil {
		return nil, "execution_metadata_uncovered"
	}
	return selected, ""
}

func (m basketPrices) entryLimit(ticker string, at time.Time, reference, tolerance float64, buy bool) (float64, string) {
	instrument, exists := m.byTicker[ticker]
	if !exists {
		return 0, "execution_instrument_missing"
	}
	if len(instrument.metadata) == 0 {
		if buy {
			return reference * (1 + tolerance), ""
		}
		return reference * (1 - tolerance), ""
	}
	selected, reason := instrument.metadataAt(ticker, at)
	if reason != "" {
		return 0, reason
	}
	return selected.SyntheticPriceLimit(reference, tolerance, buy)
}

func (m basketPrices) workingLimitIssue(ticker string, at time.Time, limit float64) string {
	instrument, exists := m.byTicker[ticker]
	if !exists {
		return "execution_instrument_missing"
	}
	if len(instrument.metadata) == 0 {
		return ""
	}
	selected, reason := instrument.metadataAt(ticker, at)
	if reason != "" {
		return reason
	}
	if !selected.OnPriceGrid(limit) {
		return "entry_limit_off_current_tick_grid"
	}
	return ""
}
