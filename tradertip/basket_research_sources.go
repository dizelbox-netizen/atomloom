package main

import (
	"fmt"
	"sort"
	"strings"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
)

// One attachment rule for execution, preprocessing and diagnostics. No lot,
// tick or historical coverage is inferred, and caller-owned slices stay intact.
func prepareBasketSources(d basketResearchDeclaration, stocks []backtest.BasketStock) ([]backtest.BasketStock, error) {
	prepared, _, err := prepareBasketSourcesWithVolumes(d, stocks)
	return prepared, err
}

// Attachment alone preserves raw unit-tagged tapes for the durable capture.
// Conversion happens only inside the shared signal/portfolio preparation.
func attachBasketSourceMetadata(d basketResearchDeclaration, stocks []backtest.BasketStock) ([]backtest.BasketStock, error) {
	if len(stocks) == 0 {
		return nil, fmt.Errorf("research source history required")
	}
	out := append([]backtest.BasketStock(nil), stocks...)
	for i, s := range out {
		if len(s.Candles) == 0 {
			return nil, fmt.Errorf("research candle history missing for %s", s.Ticker)
		}
		if records, ok := d.Metadata[s.Ticker]; ok {
			var captured []*marketmeta.Snapshot
			var expected []string
			for _, raw := range records {
				m, e := marketmeta.Parse(raw)
				if e != nil {
					return nil, e
				}
				captured = append(captured, m)
				expected = append(expected, m.Info().ID)
			}
			if len(s.Metadata) > 0 {
				var existing []string
				for _, m := range s.Metadata {
					if m == nil {
						return nil, fmt.Errorf("invalid research source metadata")
					}
					existing = append(existing, m.Info().ID)
				}
				sort.Strings(existing)
				sort.Strings(expected)
				if strings.Join(existing, ",") != strings.Join(expected, ",") {
					return nil, fmt.Errorf("conflicting research source metadata")
				}
			}
			out[i].Metadata = append([]*marketmeta.Snapshot(nil), captured...)
		} else {
			if len(s.Metadata) == 0 {
				return nil, fmt.Errorf("declared historical metadata missing for %s", s.Ticker)
			}
			for _, m := range s.Metadata {
				if m == nil {
					return nil, fmt.Errorf("invalid research source metadata")
				}
			}
			out[i].Metadata = append([]*marketmeta.Snapshot(nil), s.Metadata...)
		}
	}
	return out, nil
}
