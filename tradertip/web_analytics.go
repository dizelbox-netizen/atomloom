package main

import (
	"encoding/json"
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

func parseRange(r *http.Request) (from, to time.Time) {
	if v := r.URL.Query().Get("from"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02", v, risk.MSK); err == nil {
			from = t
		}
	}
	if v := r.URL.Query().Get("to"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02", v, risk.MSK); err == nil {
			// «to» — эксклюзивная верхняя граница: берём следующий день.
			to = t.AddDate(0, 0, 1)
		}
	}
	return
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
	Deposit float64              `json:"deposit"`
}

func (d *dashboard) apiAnalyticsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if d.tr == nil {
		http.Error(w, "хранилище сделок не подключено (запустите с --trade и --data)", http.StatusNotFound)
		return
	}
	from, to := parseRange(r)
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
		Equity:  trades.Equity(tr, d.analyticsDeposit()),
		Groups:  trades.GroupTrades(tr, group),
		Trades:  tr,
		Deposit: d.analyticsDeposit(),
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// analyticsDeposit — базовый депозит для кривой equity: из движка, иначе из портфеля.
func (d *dashboard) analyticsDeposit() float64 {
	if d.pf != nil {
		return d.pf.GetDeposit()
	}
	return 0
}

func (d *dashboard) apiAnalyticsTradesHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if d.tr == nil {
		http.Error(w, "хранилище сделок не подключено", http.StatusNotFound)
		return
	}
	from, to := parseRange(r)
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
