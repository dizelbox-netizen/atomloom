package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

// Файл web_analytics.go — страница «Аналитика»: сделки, equity, сводка, группировка
// и фильтр по акциям (/api/analytics, /api/stocks).

func tradesRange(tr *trades.Store) ([]trades.Trade, error) {
	if tr == nil {
		return nil, nil
	}
	return tr.All()
}

func parseRange(r *http.Request) (from, to time.Time, err error) {
	for _, name := range []string{"from", "to"} {
		values := r.URL.Query()[name]
		if len(values) > 1 {
			return from, to, fmt.Errorf("дата %s указана неоднозначно", name)
		}
		if len(values) == 0 || values[0] == "" {
			continue
		}
		parsed, parseErr := time.ParseInLocation("2006-01-02", values[0], risk.MSK)
		if parseErr != nil {
			return from, to, fmt.Errorf("некорректная дата %s: требуется ГГГГ-ММ-ДД", name)
		}
		if name == "from" {
			from = parsed
		} else {
			to = parsed.AddDate(0, 0, 1) // inclusive date, exclusive timestamp
		}
	}
	if !from.IsZero() && !to.IsZero() && !from.Before(to) {
		return from, to, fmt.Errorf("начало периода позже окончания")
	}
	return from, to, nil
}

type stockDTO struct {
	Ticker string `json:"ticker"`
	Name   string `json:"name"`
	Sector string `json:"sector,omitempty"`
}

func (d *dashboard) apiStocksHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	out := make([]stockDTO, 0, len(d.stocks))
	for _, s := range d.stocks {
		out = append(out, stockDTO{Ticker: s.Ticker, Name: s.Name, Sector: s.Sector})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ticker < out[j].Ticker })
	_ = json.NewEncoder(w).Encode(out)
}

// analyticsResp — ответ страницы «Аналитика»: период, сводка, equity, группы, сделки.
type analyticsResp struct {
	Summary trades.Summary       `json:"summary"`
	Equity  []trades.EquityPoint `json:"equity"`
	Groups  []trades.Group       `json:"groups"`
	Trades  []trades.Trade       `json:"trades"`
	// A current account valuation cannot supply a historical starting balance.
	Deposit          float64 `json:"deposit,omitempty"`
	Basis            string  `json:"basis"`
	CapitalAvailable bool    `json:"capitalAvailable"`
	CapitalIssue     string  `json:"capitalIssue,omitempty"`
}

func (d *dashboard) apiAnalyticsHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if d.tr == nil {
		http.Error(w, "хранилище сделок не подключено (запустите с --trade и --data)", http.StatusNotFound)
		return
	}
	from, to, rangeErr := parseRange(r)
	if rangeErr != nil {
		http.Error(w, rangeErr.Error(), http.StatusBadRequest)
		return
	}
	tr, err := d.tr.Range(from, to)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// Фильтр по тикеру: применяем ко всему набору сделок СРАЗУ, до агрегации, чтобы и сводка,
	// и equity, и «Группировка», и таблица сделок считались только по выбранной акции.
	if tk := r.URL.Query().Get("ticker"); tk != "" {
		filtered := tr[:0]
		for _, t := range tr {
			if t.Ticker == tk {
				filtered = append(filtered, t)
			}
		}
		tr = filtered
	}
	group := r.URL.Query().Get("group")
	if group == "" {
		group = "ticker"
	}
	resp := analyticsResp{
		Summary: trades.SummaryTrades(tr),
		Equity:  trades.Equity(tr, 0),
		Groups:  trades.GroupTrades(tr, group),
		Trades:  tr,
		Basis:   "closed_trades_realized_pnl", CapitalAvailable: false,
		CapitalIssue: "historical_equity_unavailable",
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func (d *dashboard) apiAnalyticsTradesHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if d.tr == nil {
		http.Error(w, "хранилище сделок не подключено", http.StatusNotFound)
		return
	}
	from, to, rangeErr := parseRange(r)
	if rangeErr != nil {
		http.Error(w, rangeErr.Error(), http.StatusBadRequest)
		return
	}
	tr, err := d.tr.Range(from, to)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if tk := r.URL.Query().Get("ticker"); tk != "" {
		filtered := tr[:0]
		for _, t := range tr {
			if t.Ticker == tk {
				filtered = append(filtered, t)
			}
		}
		tr = filtered
	}
	_ = json.NewEncoder(w).Encode(tr)
}
