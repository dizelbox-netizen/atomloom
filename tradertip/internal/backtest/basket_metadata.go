package backtest

import (
	"sort"
	"time"

	"tradertip/internal/marketmeta"
)

// Coverage is a declared data contract, never independent source attestation
// or permission to trade. Tick-aware order fills remain separately unverified.
type BasketMetadataAudit struct {
	Required                    bool
	Records                     int
	CoveredBars                 int
	UncoveredBars               int
	RecordIDs                   []string
	DeclaredCoverageOnly        bool
	SourceIndependentlyAttested bool
}

type basketMetadataPeriod struct {
	from, until time.Time
	snapshot    *marketmeta.Snapshot
}

// After instrument validation, disjoint declared periods allow one coverage
// check per candle. Mixed or overlapping records use the original scan.
func basketMetadataLookup(ticker string, snapshots []*marketmeta.Snapshot) func(time.Time, time.Time) (*marketmeta.Snapshot, string) {
	scan := func(from, through time.Time) (*marketmeta.Snapshot, string) {
		var selected *marketmeta.Snapshot
		reason := "metadata_period_uncovered"
		for _, snapshot := range snapshots {
			_, failure := snapshot.Coverage(ticker, from, through)
			switch failure {
			case "":
				if selected != nil {
					return nil, "metadata_ambiguous_period"
				}
				selected = snapshot
			case "metadata_not_known_at_bar", "metadata_current_has_no_period":
				reason = failure
			}
		}
		if selected != nil {
			return selected, ""
		}
		return nil, reason
	}
	if len(snapshots) < 2 {
		return scan
	}
	periods := make([]basketMetadataPeriod, len(snapshots))
	latestKnownAt := snapshots[0].Info().KnownAt
	for j, snapshot := range snapshots {
		info := snapshot.Info()
		if !info.DeclaredPeriod {
			return scan
		}
		periods[j] = basketMetadataPeriod{from: info.EffectiveFrom, until: info.EffectiveUntil, snapshot: snapshot}
		if info.KnownAt.After(latestKnownAt) {
			latestKnownAt = info.KnownAt
		}
	}
	sort.Slice(periods, func(i, j int) bool { return periods[i].from.Before(periods[j].from) })
	for j := 1; j < len(periods); j++ {
		if periods[j].from.Before(periods[j-1].until) {
			return scan
		}
	}
	return func(from, through time.Time) (*marketmeta.Snapshot, string) {
		if from.IsZero() || !through.After(from) {
			return nil, "metadata_period_uncovered"
		}
		j := sort.Search(len(periods), func(j int) bool { return periods[j].until.After(from) })
		if j < len(periods) {
			snapshot := periods[j].snapshot
			if _, failure := snapshot.Coverage(ticker, from, through); failure == "" {
				return snapshot, ""
			}
		}
		if latestKnownAt.After(from) {
			return nil, "metadata_not_known_at_bar"
		}
		return nil, "metadata_period_uncovered"
	}
}

func validateBasketMetadata(a *BasketInputAudit, stocks []BasketStock, required bool) {
	used := required
	for _, stock := range stocks {
		used = used || len(stock.Metadata) > 0
	}
	if !used {
		return
	}
	meta := &BasketMetadataAudit{Required: required, DeclaredCoverageOnly: true}
	a.Metadata = meta
	if required && a.Rows == 0 {
		a.note("", -1, "metadata_history_empty", true)
	}
	for _, s := range stocks {
		if len(s.Metadata) == 0 {
			if required {
				a.note(s.Ticker, -1, "historical_metadata_missing", true)
			}
			meta.UncoveredBars += len(s.Candles)
			continue
		}
		seen := map[string]bool{}
		validRecords := true
		for _, snapshot := range s.Metadata {
			i := snapshot.Info()
			if snapshot == nil || i.ID == "" || i.Ticker != s.Ticker || i.Board != "TQBR" {
				a.note(s.Ticker, -1, "metadata_instrument_mismatch", true)
				validRecords = false
				continue
			}
			if seen[i.ID] {
				a.note(s.Ticker, -1, "metadata_duplicate_record", true)
				validRecords = false
			}
			seen[i.ID] = true
			meta.Records++
			meta.RecordIDs = append(meta.RecordIDs, i.ID)
		}
		if !validRecords {
			meta.UncoveredBars += len(s.Candles)
			continue
		}
		if s.IntervalMinutes <= 0 || s.IntervalMinutes > 1440 {
			a.note(s.Ticker, -1, "metadata_interval_unknown", true)
			meta.UncoveredBars += len(s.Candles)
			continue
		}
		lookup := basketMetadataLookup(s.Ticker, s.Metadata)
		interval := time.Duration(s.IntervalMinutes) * time.Minute
		// Candles often repeat prices. Cache exact decisions within one snapshot.
		var gridSnapshot *marketmeta.Snapshot
		const gridCacheSize = 512
		gridResults := make(map[float64]bool)
		onPriceGrid := func(price float64) bool {
			if !finiteBasketValue(price) || price <= 0 {
				return false
			}
			onGrid, seen := gridResults[price]
			if !seen {
				onGrid = gridSnapshot.OnPriceGrid(price)
				if len(gridResults) == gridCacheSize {
					clear(gridResults)
				}
				gridResults[price] = onGrid
			}
			return onGrid
		}
		for row, candle := range s.Candles {
			selected, reason := lookup(candle.Begin, candle.Begin.Add(interval))
			if reason != "" {
				a.note(s.Ticker, row, reason, true)
				meta.UncoveredBars++
				continue
			}
			if selected.Info().Lot != s.Lot {
				a.note(s.Ticker, row, "metadata_lot_mismatch", true)
				meta.UncoveredBars++
				continue
			}
			if gridSnapshot != selected {
				gridSnapshot = selected
				clear(gridResults)
			}
			onGrid := onPriceGrid(candle.High) && onPriceGrid(candle.Low) && onPriceGrid(candle.Close)
			if candle.Open > 0 {
				onGrid = onGrid && onPriceGrid(candle.Open)
			}
			if !onGrid {
				a.note(s.Ticker, row, "metadata_price_off_tick_grid", true)
				meta.UncoveredBars++
				continue
			}
			meta.CoveredBars++
		}
	}
	sort.Strings(meta.RecordIDs)
}
