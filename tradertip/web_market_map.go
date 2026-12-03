package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"sync"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
)

const marketMapRequestTimeout = 5 * time.Second
const marketMapCacheSchema = "market-map-quotes-v1"

type marketMapSnapshot struct {
	AsOf          time.Time                  `json:"asOf"`
	Quotes        map[string]moex.BoardQuote `json:"quotes"`
	CloseAsOf     *time.Time                 `json:"closeAsOf,omitempty"`
	Closes        map[string]marketMapPrice  `json:"closes,omitempty"`
	RefreshFailed bool                       `json:"refreshFailed"`
	Restored      bool                       `json:"restored,omitempty"`
}

type marketMapCache struct {
	Schema string                     `json:"schema"`
	Quotes map[string]moex.BoardQuote `json:"quotes"`
}

type marketMapFeed struct {
	mu          sync.Mutex
	client      *moex.Client
	nextAttempt time.Time
	snapshot    marketMapSnapshot
	refreshing  chan struct{}
	cachePath   string
	cacheBytes  []byte
}

// Called before serving requests. Restore only display quotes for the active
// watchlist and derive the snapshot time from the restored observations.
func (feed *marketMapFeed) restore(path string, stocks []Stock, now time.Time) error {
	feed.cachePath = path
	raw, err := researchstore.ReadFile(path, 4<<20)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var cache marketMapCache
	if err := decisionStrictJSON(raw, &cache); err != nil {
		return err
	}
	if cache.Schema != marketMapCacheSchema {
		return fmt.Errorf("unsupported market map cache schema")
	}
	view := marketMapSnapshot{Quotes: make(map[string]moex.BoardQuote, len(stocks)), Restored: true}
	for _, stock := range stocks {
		quote, ok := cache.Quotes[stock.Ticker]
		if !ok || quote.Price <= 0 || quote.TradedAt.IsZero() || quote.UpdatedAt.IsZero() ||
			quote.TradedAt.After(quote.UpdatedAt) || quote.UpdatedAt.After(now.Add(time.Second)) {
			continue
		}
		day := quote.TradedAt.In(risk.MSK).Format(time.DateOnly)
		if quote.UpdatedAt.In(risk.MSK).Format(time.DateOnly) != day {
			continue
		}
		_, dateErr := time.Parse(time.DateOnly, quote.PreviousDate)
		if change := (quote.Price/quote.PreviousClose - 1) * 100; quote.PreviousClose > 0 && !math.IsInf(change, 0) &&
			dateErr == nil && quote.PreviousDate < day {
			quote.ChangePct = &change
		} else {
			quote.PreviousClose, quote.PreviousDate, quote.ChangePct = 0, "", nil
		}
		view.Quotes[stock.Ticker] = quote
		if quote.UpdatedAt.After(view.AsOf) {
			view.AsOf = quote.UpdatedAt
		}
	}
	if !view.AsOf.IsZero() {
		feed.snapshot = view
		feed.cacheBytes = raw
	}
	return nil
}

func (feed *marketMapFeed) view(request, lifetime context.Context, stocks []Stock, waitForInitialBoard bool) marketMapSnapshot {
	feed.mu.Lock()
	if feed.refreshing == nil && !time.Now().Before(feed.nextAttempt) {
		feed.refreshing = make(chan struct{})
		go feed.refresh(lifetime, stocks)
	}
	snapshot, pending := feed.snapshot, feed.refreshing
	feed.mu.Unlock()
	if waitForInitialBoard && snapshot.AsOf.IsZero() && pending != nil {
		select {
		case <-request.Done():
		case <-pending:
			feed.mu.Lock()
			snapshot = feed.snapshot
			feed.mu.Unlock()
		}
	}
	return snapshot
}

func (d *dashboard) marketMapCloses(stocks []Stock, now time.Time) (map[string]marketMapPrice, *time.Time) {
	if d.sandboxCycleQuotes == nil {
		return nil, nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	closes := make(map[string]marketMapPrice, len(stocks))
	var latest time.Time
	for _, stock := range stocks {
		if price, ok := d.mapPrices[stock.Ticker]; ok && price.validAt(now, true) {
			closes[stock.Ticker] = price
			if price.ClosedAt.After(latest) {
				latest = *price.ClosedAt
			}
		}
	}
	if latest.IsZero() {
		return nil, nil
	}
	return closes, &latest
}

func (feed *marketMapFeed) refresh(lifetime context.Context, stocks []Stock) {
	var save map[string]moex.BoardQuote
	defer func() {
		// Keep the refresh serialized through the write. Requests can read the
		// published view while the durable file is being updated.
		if save != nil && feed.cachePath != "" {
			build := func(bool) interface{} { return marketMapCache{Schema: marketMapCacheSchema, Quotes: save} }
			if _, err := writeJSONIfChanged(feed.cachePath, build, &feed.cacheBytes); err != nil {
				log.Printf("[market-map] сохранение среза MOEX: %v", err)
			}
		}
		feed.mu.Lock()
		close(feed.refreshing)
		feed.refreshing = nil
		feed.mu.Unlock()
	}()
	startedAt := time.Now()
	ctx, cancel := context.WithTimeout(lifetime, marketMapRequestTimeout)
	defer cancel()
	board, err := feed.client.BoardQuotes(ctx)
	feed.mu.Lock()
	defer feed.mu.Unlock()
	if err == nil {
		next := marketMapSnapshot{Quotes: make(map[string]moex.BoardQuote, len(stocks))}
		accepted := false
		for _, stock := range stocks {
			old, cached := feed.snapshot.Quotes[stock.Ticker]
			quote, observed := board[stock.Ticker]
			// ISS can omit a ticker or return an older row within a successful response.
			if observed && (!cached || (!quote.UpdatedAt.Before(old.UpdatedAt) && !quote.TradedAt.Before(old.TradedAt))) {
				accepted = true
			} else if cached {
				quote = old
			} else {
				continue
			}
			next.Quotes[stock.Ticker] = quote
			if quote.UpdatedAt.After(next.AsOf) {
				next.AsOf = quote.UpdatedAt
			}
		}
		if accepted {
			feed.snapshot = next
			feed.nextAttempt = startedAt.Add(15 * time.Second)
			save = next.Quotes
			return
		}
	}
	if !feed.snapshot.RefreshFailed {
		if err != nil {
			log.Printf("[market-map] обновление MOEX: %v", err)
		} else {
			log.Print("[market-map] срез MOEX пуст для рабочего списка или старше предыдущего")
		}
	}
	feed.snapshot.RefreshFailed = true
	feed.nextAttempt = time.Now().Add(4 * time.Second)
}

func (d *dashboard) apiMarketMapHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Используйте GET.", http.StatusMethodNotAllowed)
		return
	}
	lifetime := d.ctx
	if lifetime == nil {
		lifetime = context.Background()
	}
	stocks := d.tradingStocks()
	closes, closeAsOf := d.marketMapCloses(stocks, time.Now())
	snapshot := marketMapSnapshot{RefreshFailed: true}
	if d.marketMap.client != nil {
		snapshot = d.marketMap.view(r.Context(), lifetime, stocks, closeAsOf == nil)
		if closeAsOf == nil {
			closes, closeAsOf = d.marketMapCloses(stocks, time.Now())
		}
	}
	if snapshot.AsOf.IsZero() && closeAsOf == nil {
		http.Error(w, "Цены для карты недоступны.", http.StatusServiceUnavailable)
		return
	}
	snapshot.Closes, snapshot.CloseAsOf = closes, closeAsOf
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(snapshot)
}
