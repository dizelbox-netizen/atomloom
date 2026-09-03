package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

//go:embed webui/index.html
var indexHTML string

// dashboard хранит актуальный снимок анализов по всем бумагам и раздаёт его
// через HTTP. Фоновый цикл опрашивает MOEX для всего списка параллельно.
type dashboard struct {
	stocks []Stock
	client *moex.Client
	ind    strategy.Indicator

	refresh  time.Duration
	interval int
	history  int
	buyBuf   float64
	sellBuf  float64
	addr     string

	mu     sync.RWMutex
	quotes []Quote
}

func newDashboard(stocks []Stock, client *moex.Client, ind strategy.Indicator,
	refreshSec, interval, history int, buyBuf, sellBuf float64, addr string) *dashboard {
	return &dashboard{
		stocks:   stocks,
		client:   client,
		ind:      ind,
		refresh:  time.Duration(refreshSec) * time.Second,
		interval: interval,
		history:  history,
		buyBuf:   buyBuf,
		sellBuf:  sellBuf,
		addr:     addr,
	}
}

// refreshLoop периодически пересчитывает все бумаги.
func (d *dashboard) refreshLoop(ctx context.Context) {
	d.refreshOnce(ctx)
	t := time.NewTicker(d.refresh)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			d.refreshOnce(ctx)
		}
	}
}

// refreshOnce опрашивает все бумаги параллельно и обновляет снимок.
func (d *dashboard) refreshOnce(ctx context.Context) {
	quotes := make([]Quote, len(d.stocks))
	var wg sync.WaitGroup
	for i, s := range d.stocks {
		wg.Add(1)
		go func(i int, s Stock) {
			defer wg.Done()
			from := time.Now().AddDate(0, 0, -d.history)
			candles, err := d.client.Candles(ctx, s.Ticker, d.interval, from, time.Now())
			if err != nil {
				quotes[i] = Quote{Ticker: s.Ticker, Name: s.Name, Sector: s.Sector, Error: err.Error()}
				return
			}
			quotes[i] = analyze(d.ind, s, candles, d.buyBuf, d.sellBuf)
		}(i, s)
	}
	wg.Wait()
	d.mu.Lock()
	d.quotes = quotes
	d.mu.Unlock()
}

func (d *dashboard) indexHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(indexHTML))
}

func (d *dashboard) apiHandler(w http.ResponseWriter, r *http.Request) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(d.quotes)
}

// runWeb запускает HTTP-сервер дашборда до завершения ctx.
func runWeb(ctx context.Context, d *dashboard) {
	go d.refreshLoop(ctx)

	fmt.Printf("%sWeb-дашборд запущен%s\n", colorYellow, colorReset)
	fmt.Printf("Откройте в браузере:   http://%s\n", d.addr)
	fmt.Printf("Бумаг в списке: %d | интервал свечи: %d мин | опрос каждые %d с\n",
		len(d.stocks), d.interval, int(d.refresh.Seconds()))

	mux := http.NewServeMux()
	mux.HandleFunc("/", d.indexHandler)
	mux.HandleFunc("/api/quotes", d.apiHandler)

	srv := &http.Server{Addr: d.addr, Handler: mux}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
