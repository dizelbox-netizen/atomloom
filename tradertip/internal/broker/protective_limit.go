package broker

import (
	"context"
	"errors"
	"fmt"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

// ProtectiveLimitPreparer is an observation, not execution authority. Only an
// automatic protective sell may request a higher minimum inside exchange bands.
// The engine persists the resulting actual limit before creating a submission.
type ProtectiveLimitPreparer interface {
	ProtectiveSellLimitContext(context.Context, string, float64) (float64, error)
}

func protectiveSellLimit(info figiInfo, minimum float64, book *pb.GetOrderBookResponse, now time.Time) (float64, error) {
	if book == nil || info.Figi == "" || book.Figi != info.Figi || book.Depth != 1 || book.OrderbookTs == nil || book.OrderbookTs.CheckValid() != nil ||
		!healthQuotation(book.LimitDown) || !healthQuotation(book.LimitUp) {
		return 0, fmt.Errorf("protective price bands unavailable or invalid")
	}
	at := book.OrderbookTs.AsTime()
	if at.IsZero() || at.After(now.Add(time.Second)) || now.Sub(at) > EntryQuoteTTL {
		return 0, fmt.Errorf("protective price bands expired")
	}
	lower := quotationToFloat(book.LimitDown)
	if compareProtectiveQuotation(book.LimitDown, book.LimitUp) > 0 {
		return 0, fmt.Errorf("protective price bands inverted")
	}
	requested, err := limitQuotation(minimum, info.MinStep, false)
	if err != nil {
		return 0, err
	}
	candidate := requested
	if compareProtectiveQuotation(candidate, book.LimitDown) < 0 {
		rounded, err := limitQuotation(lower, info.MinStep, false)
		if err != nil {
			return 0, err
		}
		candidate = rounded
	}
	price := quotationToFloat(candidate)
	roundtrip, err := limitQuotation(price, info.MinStep, false)
	if err != nil || compareProtectiveQuotation(roundtrip, candidate) != 0 || compareProtectiveQuotation(candidate, requested) < 0 ||
		compareProtectiveQuotation(candidate, book.LimitDown) < 0 || compareProtectiveQuotation(candidate, book.LimitUp) > 0 || price < minimum || !finite(price) {
		return 0, fmt.Errorf("no protective sell tick preserves the requested minimum inside exchange bands")
	}
	return price, nil
}

// Canonical nonnegative quotations compare exactly without unit*nano overflow.
func compareProtectiveQuotation(a, b *pb.Quotation) int {
	if a.Units < b.Units {
		return -1
	}
	if a.Units > b.Units {
		return 1
	}
	if a.Nano < b.Nano {
		return -1
	}
	if a.Nano > b.Nano {
		return 1
	}
	return 0
}

func (t *Tinkoff) ProtectiveSellLimitContext(ctx context.Context, ticker string, minimum float64) (float64, error) {
	if t == nil || ctx == nil {
		return 0, fmt.Errorf("protective broker context required")
	}
	info, err := t.instrumentInfoContext(ctx, ticker, false, true)
	if err != nil {
		return 0, err
	}
	if t.reads.book == nil {
		return 0, fmt.Errorf("protective price band service unavailable")
	}
	// Priority read: this is part of preparing an execution, not historical or
	// display traffic. Submission still repeats its own status/risk checks.
	book, err := brokerRead(t, ctx, func(ctx context.Context) (*pb.GetOrderBookResponse, error) {
		return t.reads.book(ctx, &pb.GetOrderBookRequest{InstrumentId: &info.Figi, Depth: 1})
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return 0, err
		}
		return 0, fmt.Errorf("protective price band read unavailable")
	}
	return protectiveSellLimit(info, minimum, book, time.Now())
}
