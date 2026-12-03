package broker

import (
	"context"
	"fmt"
	"strings"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
)

func referenceFresh(info figiInfo, now time.Time, maxAge time.Duration) bool {
	return info.Figi != "" && info.Lot > 0 && finite(info.MinStep) && info.MinStep > 0 &&
		strings.EqualFold(info.Currency, "rub") && !info.KnownAt.IsZero() && !info.KnownAt.After(now) &&
		maxAge > 0 && now.Sub(info.KnownAt) < maxAge
}

// Each instrument has a separate cancellable lock. A slow background reference
// must not block discovery of a different account holding or submission.
func (t *Tinkoff) referenceLock(key string) *submissionMutex {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.metadataLocks == nil {
		t.metadataLocks = map[string]*submissionMutex{}
	}
	if t.metadataLocks[key] == nil {
		t.metadataLocks[key] = &submissionMutex{}
	}
	return t.metadataLocks[key]
}

func (t *Tinkoff) readReference(ctx context.Context, request *pb.InstrumentRequest, figi, ticker string, priority bool) (figiInfo, string, error) {
	if t == nil || ctx == nil || t.reads.share == nil {
		return figiInfo{}, "", fmt.Errorf("instrument reference service unavailable")
	}
	read := func(ctx context.Context) (*pb.ShareResponse, error) { return t.reads.share(ctx, request) }
	var response *pb.ShareResponse
	var err error
	if priority {
		response, err = brokerRead(t, ctx, read)
	} else {
		response, err = brokerMarketRead(t, ctx, read)
	}
	if err != nil {
		return figiInfo{}, "", err
	}
	if response == nil || response.Instrument == nil {
		return figiInfo{}, "", fmt.Errorf("instrument reference response missing")
	}
	s := response.Instrument
	if s.Figi == "" || s.Ticker == "" || strings.TrimSpace(s.Ticker) != s.Ticker || s.ClassCode != "TQBR" ||
		(figi != "" && s.Figi != figi) || (ticker != "" && s.Ticker != ticker) ||
		!strings.EqualFold(s.Currency, "rub") || s.Lot <= 0 || !healthQuotation(s.MinPriceIncrement) {
		return figiInfo{}, "", fmt.Errorf("instrument reference identity, market, currency, lot or tick invalid")
	}
	return figiInfo{KnownAt: time.Now().UTC(), Figi: s.Figi, Lot: int(s.Lot), MinStep: quotationToFloat(s.MinPriceIncrement), Currency: s.Currency}, s.Ticker, nil
}

func (t *Tinkoff) retainReference(ticker string, info figiInfo) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	old := t.figis[ticker]
	if old.Figi != "" && old.Figi != info.Figi {
		return fmt.Errorf("ticker reference changed instrument identity; reconciliation required")
	}
	if old := t.byFigi[info.Figi]; old != "" && old != ticker {
		return fmt.Errorf("instrument reference conflicts with an existing ticker")
	}
	if t.figis == nil {
		t.figis = map[string]figiInfo{}
	}
	if t.byFigi == nil {
		t.byFigi = map[string]string{}
	}
	if old.PreviousLot > 0 {
		info.PreviousLot = old.PreviousLot
	} else if old.Lot > 0 && old.Lot != info.Lot {
		info.PreviousLot = old.Lot
	}
	t.figis[ticker], t.byFigi[info.Figi] = info, ticker
	return nil
}

// A zero metadataMaxAge only exists on legacy low-level test/read adapters.
// NewTinkoff always installs a positive age, including when config is zero.
// No public configuration value disables native submission reference checks.
func (t *Tinkoff) instrumentInfoContext(parent context.Context, ticker string, force, priority bool) (figiInfo, error) {
	if t == nil || parent == nil {
		return figiInfo{}, fmt.Errorf("instrument reference context required")
	}
	if err := parent.Err(); err != nil {
		return figiInfo{}, err
	}
	if t.metadataMaxAge <= 0 {
		return t.figiFor(ticker)
	}
	ctx, cancel, err := t.operationContext(parent)
	if err != nil {
		return figiInfo{}, err
	}
	defer cancel()
	t.mu.RLock()
	old, known := t.figis[ticker]
	ref, watched := t.pairs[ticker]
	t.mu.RUnlock()
	if !known && !watched {
		return figiInfo{}, fmt.Errorf("unknown instrument reference; no holding or watchlist identity")
	}
	if !force && referenceFresh(old, time.Now(), t.metadataMaxAge) {
		return old, nil
	}
	lock := t.referenceLock("ticker:" + ticker)
	if err := lock.LockContext(ctx); err != nil {
		return figiInfo{}, err
	}
	defer lock.Unlock()
	t.mu.RLock()
	old = t.figis[ticker]
	t.mu.RUnlock()
	if !force && referenceFresh(old, time.Now(), t.metadataMaxAge) {
		return old, nil
	}
	request := &pb.InstrumentRequest{IdType: pb.InstrumentIdType_INSTRUMENT_ID_TYPE_FIGI, Id: old.Figi}
	expectedTicker := ""
	if watched {
		classCode := "TQBR"
		request = &pb.InstrumentRequest{IdType: pb.InstrumentIdType_INSTRUMENT_ID_TYPE_TICKER, ClassCode: &classCode, Id: ref.Tinkoff}
		expectedTicker = ref.Tinkoff
	}
	info, _, err := t.readReference(ctx, request, old.Figi, expectedTicker, priority)
	if err != nil {
		return figiInfo{}, err
	}
	if err := t.retainReference(ticker, info); err != nil {
		return figiInfo{}, err
	}
	return t.figiFor(ticker)
}

type orderInstrumentReference struct {
	ticker string
	info   figiInfo
}

// A valid native acknowledgement or a lookup matching the original recorded
// request establishes units for THIS order. A later lot change cannot rewrite
// the meaning of its requested or cumulatively executed lots.
func (t *Tinkoff) retainOrderReference(id, ticker string, info figiInfo) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if old, ok := t.orderReferences[id]; ok && (old.ticker != ticker || old.info.Figi != info.Figi || old.info.Lot != info.Lot) {
		return fmt.Errorf("order unit reference conflicts with original execution")
	}
	if t.orderReferences == nil {
		t.orderReferences = map[string]orderInstrumentReference{}
	}
	t.orderReferences[id] = orderInstrumentReference{ticker: ticker, info: info}
	return nil
}

// Lookup by the broker's stable FIGI, never by an unverified portfolio ticker.
// Discovering a supported holding does not add it to strategy pairs/watchlist.
func (t *Tinkoff) ensureHoldingReference(ctx context.Context, figi string) error {
	if t == nil || ctx == nil || figi == "" {
		return fmt.Errorf("holding instrument reference unavailable")
	}
	t.mu.RLock()
	ticker := t.byFigi[figi]
	t.mu.RUnlock()
	if ticker != "" {
		if t.metadataMaxAge <= 0 {
			return ctx.Err()
		}
		info, err := t.instrumentInfoContext(ctx, ticker, false, true)
		if err == nil && info.Figi != figi {
			return fmt.Errorf("holding and instrument reference identity differ")
		}
		return err
	}
	lock := t.referenceLock("figi:" + figi)
	if err := lock.LockContext(ctx); err != nil {
		return err
	}
	defer lock.Unlock()
	t.mu.RLock()
	ticker = t.byFigi[figi]
	t.mu.RUnlock()
	if ticker != "" {
		return ctx.Err()
	}
	info, officialTicker, err := t.readReference(ctx, &pb.InstrumentRequest{IdType: pb.InstrumentIdType_INSTRUMENT_ID_TYPE_FIGI, Id: figi}, figi, "", true)
	if err != nil {
		return err
	}
	return t.retainReference(officialTicker, info)
}

func (t *Tinkoff) ensurePortfolioReferences(ctx context.Context, portfolio *pb.PortfolioResponse) error {
	if portfolio == nil {
		return fmt.Errorf("holding portfolio unavailable")
	}
	for _, p := range portfolio.Positions {
		if p == nil || p.Quantity == nil {
			return fmt.Errorf("holding quantity unavailable")
		}
		if p.InstrumentType == "currency" {
			continue
		}
		qty, err := checkedShares(p.Quantity)
		if err != nil {
			return err
		}
		if qty == 0 {
			continue
		}
		if p.InstrumentType != "share" {
			return fmt.Errorf("unsupported non-stock holding; reconciliation required")
		}
		if err := t.ensureHoldingReference(ctx, p.Figi); err != nil {
			return err
		}
	}
	return nil
}
