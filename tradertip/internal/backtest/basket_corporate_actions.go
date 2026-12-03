package backtest

import (
	"time"

	"tradertip/internal/marketmeta"
	"tradertip/internal/risk"
)

// BasketCorporateActions binds an exact retrospective ISS split observation.
// JSON encodes Archive as base64 so whitespace and its digest survive profile
// round-trips. The archive has no authority to adjust prices or positions.
type BasketCorporateActions struct {
	Archive       []byte `json:"archive"`
	ArchiveSHA256 string `json:"archiveSHA256"`
}

type BasketCorporateActionAudit struct {
	ArchiveSHA256, SourceSHA256 string
	ReceivedAt                  time.Time
	ReportedSplits              int
	Intersections               []marketmeta.SplitFields `json:",omitempty"`
	AfterTape                   []marketmeta.SplitFields `json:",omitempty"`
	HistoricalCoverageVerified  bool
	PriceScaleVerified          bool
}

func validateBasketCorporateActions(a *BasketInputAudit, stocks []BasketStock, cfg *BasketCorporateActions) {
	if cfg == nil {
		return
	}
	archive, err := marketmeta.ParseArchive(cfg.Archive)
	if err != nil || archive.Info().ID != cfg.ArchiveSHA256 || archive.Info().Kind != marketmeta.ArchiveSplits {
		a.note("", -1, "corporate_action_archive_unverified", true)
		return
	}
	info := archive.Info()
	review, err := archive.ReviewAt(info.CapturedAt)
	if err != nil {
		a.note("", -1, "corporate_action_archive_unverified", true)
		return
	}
	a.CorporateActions = &BasketCorporateActionAudit{
		ArchiveSHA256: info.ID, SourceSHA256: info.SourceSHA256,
		ReceivedAt: info.CapturedAt, ReportedSplits: len(review.Splits),
	}
	type span struct{ first, last string }
	spans := make(map[string]span, len(stocks))
	for _, s := range stocks {
		if len(s.Candles) == 0 {
			continue
		}
		begin, end := s.Candles[0].Begin, s.Candles[len(s.Candles)-1].Begin
		if s.IntervalMinutes > 0 && s.IntervalMinutes <= 1440 {
			end = end.Add(time.Duration(s.IntervalMinutes)*time.Minute - time.Nanosecond)
		}
		spans[s.Ticker] = span{begin.In(risk.MSK).Format(time.DateOnly), end.In(risk.MSK).Format(time.DateOnly)}
	}
	for _, event := range review.Splits {
		dates, exists := spans[event.Ticker]
		if !exists || event.ReportedTradeDate < dates.first {
			continue
		}
		if event.ReportedTradeDate > dates.last {
			// A later split may already have changed prices in a modern
			// capture of earlier bars. Flag it without inventing a basis.
			a.CorporateActions.AfterTape = append(a.CorporateActions.AfterTape, event)
			a.note(event.Ticker, -1, "corporate_action_after_tape_price_scale_unverified", false)
			continue
		}
		a.CorporateActions.Intersections = append(a.CorporateActions.Intersections, event)
		a.note(event.Ticker, -1, "corporate_action_reported_within_tape", true)
	}
}
