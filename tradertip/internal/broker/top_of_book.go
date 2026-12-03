package broker

import (
	"math"
	"time"
)

const TopOfBookBenchmarkMaxAge = 15 * time.Second

// TopOfBook retains the reference and clocks of the single depth-1 read
// that provided a quote. Sizes from GetOrderBook are in lots.
type TopOfBook struct {
	Ticker, FIGI, InstrumentUID string
	LotSize                     int
	Depth                       int32
	BidLevels, AskLevels        int
	BidLots, AskLots            int64
	RequestedAt, ReceivedAt     time.Time
}

// MatchReceipt binds the read to the local stage in which it was used.
func (b TopOfBook) MatchReceipt(ticker string, started, checked time.Time) bool {
	return ticker != "" && ticker == b.Ticker && b.FIGI != "" &&
		!b.RequestedAt.IsZero() && !b.ReceivedAt.IsZero() &&
		!b.RequestedAt.Before(started) && !b.ReceivedAt.Before(b.RequestedAt) &&
		!b.ReceivedAt.After(checked)
}

// TopOfBookIssue rates a quote as a historical benchmark. The 15-second
// requirement matches the Level 1 Sandbox study and is independent of the
// price freshness rule for entry checks.
func (q Quote) TopOfBookIssue(ticker string, at time.Time) string {
	b := q.Book
	switch {
	case b == nil:
		return "order_book_not_captured"
	case !b.MatchReceipt(ticker, time.Time{}, at):
		return "order_book_receipt_outside_boundary"
	case b.Depth != 1 || b.BidLevels != 1 || b.AskLevels != 1:
		return "order_book_depth_invalid"
	case !finite(q.Bid) || !finite(q.Ask) || q.Bid <= 0 || q.Ask <= q.Bid:
		return "order_book_prices_invalid"
	case q.At.IsZero() || q.At.After(b.ReceivedAt):
		return "order_book_exchange_clock_invalid"
	case at.Sub(q.At) > TopOfBookBenchmarkMaxAge:
		return "order_book_stale"
	case b.LotSize <= 0 || b.BidLots <= 0 || b.AskLots <= 0:
		return "order_book_size_unavailable"
	case b.BidLots > math.MaxInt64/int64(b.LotSize) || b.AskLots > math.MaxInt64/int64(b.LotSize):
		return "order_book_size_overflow"
	default:
		return ""
	}
}
