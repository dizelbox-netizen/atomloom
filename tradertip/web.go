package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

// historyRanges — набор горизонтов для всплывающего графика и рекомендации
// по сроку покупки. Каждый задаёт интервал свечи (минуты) и глубину истории (дней).
var historyRanges = []struct {
	Name     string
	Interval int
	Days     int
}{
	{"1ч", 1, 1},    // минутные свечи за день
	{"1д", 60, 2},   // часовые за ~2 дня
	{"1н", 24, 90},  // дневные за ~90 дней
	{"1г", 24, 400}, // дневные за ~1.3 года
}

type histPoint struct {
	T     int64   `json:"t"`
	Close float64 `json:"close"`
}

type histSeries struct {
	Points []histPoint        `json:"points"`
	Score  float64            `json:"score"`
	Signal strategy.Signal    `json:"signal"`
	Comps  map[string]float64 `json:"comps,omitempty"`
}

type histResp struct {
	Ticker string                `json:"ticker"`
	Ranges map[string]histSeries `json:"ranges"`
	Best   string                `json:"best"`
}

type histEntry struct {
	at   time.Time
	resp histResp
}

//go:embed webui/index.html
var indexHTML string

// dashboard хранит актуальный снимок анализов по всем бумагам и портфель,
// раздаёт их через HTTP. Фоновый цикл опрашивает MOEX для всего списка параллельно.
type dashboard struct {
	stocks []Stock
	client *moex.Client
	ind    strategy.Indicator
	pf     *Portfolio

	refresh  time.Duration
	interval int
	history  int
	buyBuf   float64
	sellBuf  float64
	addr     string
	ctx      context.Context

	mu          sync.RWMutex
	quotes      []Quote
	freeCapital float64

	histMu    sync.Mutex
	histCache map[string]histEntry
}

func newDashboard(stocks []Stock, client *moex.Client, ind strategy.Indicator, pf *Portfolio,
	refreshSec, interval, history int, buyBuf, sellBuf float64, addr string) *dashboard {
	return &dashboard{
		stocks:    stocks,
		client:    client,
		ind:       ind,
		pf:        pf,
		refresh:   time.Duration(refreshSec) * time.Second,
		interval:  interval,
		history:   history,
		buyBuf:    buyBuf,
		sellBuf:   sellBuf,
		addr:      addr,
		histCache: make(map[string]histEntry),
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
			quotes[i] = baseQuote(d.ind, s, candles, d.buyBuf, d.sellBuf)
		}(i, s)
	}
	wg.Wait()

	quotes, freeCapital := finalize(quotes, d.pf)
	d.mu.Lock()
	d.quotes = quotes
	d.freeCapital = freeCapital
	d.mu.Unlock()
}

func (d *dashboard) indexHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(indexHTML))
}

func (d *dashboard) apiQuotesHandler(w http.ResponseWriter, r *http.Request) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(d.quotes)
}

type portfolioResp struct {
	Deposit     float64    `json:"deposit"`
	FreeCapital float64    `json:"freeCapital"`
	Positions   []Position `json:"positions"`
}

func (d *dashboard) apiPortfolioHandler(w http.ResponseWriter, r *http.Request) {
	d.mu.RLock()
	fc := d.freeCapital
	d.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(portfolioResp{
		Deposit:     d.pf.GetDeposit(),
		FreeCapital: fc,
		Positions:   d.pf.Snapshot(),
	})
}

// buildHistory загружает свечи по всем горизонтам параллельно и считает для
// каждого сигнал, балл и компоненты индикаторов.
func (d *dashboard) buildHistory(ctx context.Context, ticker string) histResp {
	resp := histResp{Ticker: ticker, Ranges: map[string]histSeries{}}
	type res struct {
		name string
		s    histSeries
	}
	ch := make(chan res, len(historyRanges))
	var wg sync.WaitGroup
	for _, rg := range historyRanges {
		wg.Add(1)
		go func(rg struct {
			Name     string
			Interval int
			Days     int
		}) {
			defer wg.Done()
			from := time.Now().AddDate(0, 0, -rg.Days)
			candles, err := d.client.Candles(ctx, ticker, rg.Interval, from, time.Now())
			s := histSeries{}
			if err == nil {
				prices := make([]float64, 0, len(candles))
				for _, c := range candles {
					prices = append(prices, c.Close)
				}
				s.Signal, _ = d.ind.Signal(prices)
				if sc, ok := d.ind.(strategy.Scored); ok {
					s.Score = sc.Score(prices)
				}
				if com, ok := d.ind.(*strategy.Composite); ok {
					s.Comps = com.Components(prices)
				}
				for _, c := range candles {
					s.Points = append(s.Points, histPoint{T: c.Begin.Unix(), Close: c.Close})
				}
			}
			ch <- res{rg.Name, s}
		}(rg)
	}
	wg.Wait()
	close(ch)
	for r := range ch {
		resp.Ranges[r.name] = r.s
	}
	// Лучший горизонт для покупки — максимальный (бычий) балл.
	best, bestScore := "", -2.0
	for name, s := range resp.Ranges {
		if s.Score > bestScore {
			bestScore, best = s.Score, name
		}
	}
	resp.Best = best
	return resp
}

func (d *dashboard) apiHistoryHandler(w http.ResponseWriter, r *http.Request) {
	ticker := strings.ToUpper(r.URL.Query().Get("ticker"))
	if ticker == "" {
		http.Error(w, "нужен параметр ?ticker=", http.StatusBadRequest)
		return
	}
	d.histMu.Lock()
	var e histEntry
	if ent, ok := d.histCache[ticker]; ok && time.Since(ent.at) < time.Minute {
		e = ent
	} else {
		e.at = time.Now()
		e.resp = d.buildHistory(r.Context(), ticker)
		d.histCache[ticker] = e
	}
	d.histMu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(e.resp)
}

// apiPostHandler — общий обработчик мутирующих POST-эндпоинтов: разбирает тело,
// вызывает fn, при ошибке отвечает 400, при успехе — принудительно обновляет снимок.
func (d *dashboard) apiPostHandler(fn func(body []byte) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "ошибка чтения тела", http.StatusBadRequest)
			return
		}
		if err := fn(body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		d.refreshOnce(d.ctx)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}
}

func (d *dashboard) handleDeposit(body []byte) error {
	var in struct {
		Amount float64 `json:"amount"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	return d.pf.SetDeposit(in.Amount)
}

func (d *dashboard) handleBuy(body []byte) error {
	var in struct {
		Ticker string  `json:"ticker"`
		Qty    int     `json:"qty"`
		Price  float64 `json:"price"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	return d.pf.Buy(in.Ticker, in.Qty, in.Price)
}

func (d *dashboard) handleSell(body []byte) error {
	var in struct {
		Ticker string `json:"ticker"`
		Qty    int    `json:"qty"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return fmt.Errorf("неверный JSON: %w", err)
	}
	return d.pf.Sell(in.Ticker, in.Qty)
}

// runWeb запускает HTTP-сервер дашборда до завершения ctx.
func runWeb(ctx context.Context, d *dashboard) {
	d.ctx = ctx
	go d.refreshLoop(ctx)

	fmt.Printf("%sWeb-дашборд запущен%s\n", colorYellow, colorReset)
	fmt.Printf("Откройте в браузере:   http://%s\n", d.addr)
	fmt.Printf("Бумаг в списке: %d | интервал свечи: %d мин | опрос каждые %d с\n",
		len(d.stocks), d.interval, int(d.refresh.Seconds()))
	fmt.Printf("Портфель: %s\n", d.pf.path)

	mux := http.NewServeMux()
	mux.HandleFunc("/", d.indexHandler)
	mux.HandleFunc("/api/quotes", d.apiQuotesHandler)
	mux.HandleFunc("/api/portfolio", d.apiPortfolioHandler)
	mux.HandleFunc("/api/history", d.apiHistoryHandler)
	mux.HandleFunc("/api/deposit", d.apiPostHandler(d.handleDeposit))
	mux.HandleFunc("/api/buy", d.apiPostHandler(d.handleBuy))
	mux.HandleFunc("/api/sell", d.apiPostHandler(d.handleSell))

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
