package backtest

import "time"

// BasketEntryAudit describes only entry scheduling. It does not attest the
// remaining legacy exits, candle finality, feed latency, or order-book fills.
type BasketEntryAudit struct {
	Scope                  string
	Candidates             int
	Filled                 int
	Rejected               map[string]int
	UnknownIntervalTickers []string
}

// BasketEntryEvent preserves observed bar beginnings, not invented signal
// receipt timestamps. Journaling is optional because grids can be large.
type BasketEntryEvent struct {
	Ticker                 string
	SignalBar              int
	SignalBarBegin         time.Time
	ExecutionBar           int
	ExecutionBarBegin      time.Time
	RequestedShares        int
	Shares                 int
	Price                  float64
	PriceEvidence          *BasketPriceEvidence `json:",omitempty"`
	RequestAt, AvailableAt time.Time
	Reason                 string
	RequestID              int     `json:",omitempty"`
	SignalScale            float64 `json:",omitempty"`
	ExecutionScale         float64 `json:",omitempty"`
}

// BasketPosition makes final mark-to-market reconciliation inspectable without
// fabricating liquidation of positions still open at the end of the dataset.
type BasketPosition struct {
	Ticker     string
	Shares     int
	EntryPrice float64
	Mark       float64
	EntryBar   int
	SignalBar  int
}

func newBasketEntryAudit() BasketEntryAudit {
	return BasketEntryAudit{Scope: "next_observed_open_entries_only_diagnostic", Rejected: map[string]int{}}
}
