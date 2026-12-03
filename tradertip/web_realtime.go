package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/trades"
)

// ── Реальное время: SSE-поток "/api/stream" и метрики сделок "/metrics" ────────

// sseEvent — одно событие Server-Sent Events: тип (event:) и JSON-данные (data:).
type sseEvent struct {
	Event string
	Data  string
}

// realtimeHub — распределитель SSE-событий по подключённым клиентам. Каждый клиент
// получает канал с буфером; если клиент медленный — события для него отбрасываются
// (не блокируем refresh-цикл).
type realtimeHub struct {
	mu      sync.Mutex
	clients map[chan sseEvent]struct{}
}

func newRealtimeHub() *realtimeHub {
	return &realtimeHub{clients: map[chan sseEvent]struct{}{}}
}

func (h *realtimeHub) add() chan sseEvent {
	c := make(chan sseEvent, 64)
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	return c
}

func (h *realtimeHub) remove(c chan sseEvent) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c)
	}
	h.mu.Unlock()
}

func (h *realtimeHub) hasSubscribers() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients) != 0
}

// publish рассылает событие всем подписчикам (без блокировки на медленных).
func (h *realtimeHub) publish(ev sseEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c <- ev:
		default: // клиент не успевает читать — пропускаем событие для него
		}
	}
}

// jsonEvent сериализует v в события SSE с нужным именем.
func jsonEvent(name string, v interface{}) sseEvent {
	b, err := json.Marshal(v)
	if err != nil {
		return sseEvent{Event: name, Data: "{}"}
	}
	return sseEvent{Event: name, Data: string(b)}
}

// sessionMetrics — накопленный реализованный P/L и счётчик сделок текущей сессии
// (обновляется при каждой закрытой сделке, отдаётся в /metrics и в SSE).
type sessionMetrics struct {
	mu     sync.Mutex
	pnl    float64
	wins   int
	losses int
	n      int
}

func (m *sessionMetrics) account(t trades.Trade) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pnl += t.PnL
	m.n++
	if t.PnL >= 0 {
		m.wins++
	} else {
		m.losses++
	}
}

// snapshot возвращает копию счётчиков сессии.
func (m *sessionMetrics) snapshot() (pnl float64, wins, losses, n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pnl, m.wins, m.losses, m.n
}

// statusEvent — полный снимок состояния для SSE-события "status".
type statusEvent struct {
	Time               time.Time       `json:"time"`
	AccountAvailable   bool            `json:"accountAvailable"`
	AccountError       string          `json:"accountError,omitempty"`
	AccountRetrievedAt *time.Time      `json:"accountRetrievedAt,omitempty"`
	AccountValidUntil  *time.Time      `json:"accountValidUntil,omitempty"`
	Deposit            *float64        `json:"deposit,omitempty"`
	FreeCapital        *float64        `json:"freeCapital,omitempty"`
	OpenPositions      *int            `json:"openPositions,omitempty"`
	SessionPnl         float64         `json:"sessionPnl"` // реализованный P/L сессии
	Wins               int             `json:"wins"`
	Losses             int             `json:"losses"`
	TradeCount         int             `json:"tradeCount"`
	Adaptive           *adaptiveStatus `json:"adaptive,omitempty"` // nil, если адаптация выключена
}

// publishStatus собирает текущий снимок и рассылает его подписчикам (SSE "status").
func (d *dashboard) publishStatus() {
	d.publishStatusContext(context.Background())
}

func (d *dashboard) publishStatusContext(ctx context.Context) {
	if d.hub == nil {
		return
	}
	st := statusEvent{Time: time.Now()}
	if account, err := d.portfolioResponseContext(ctx, true); err == nil {
		count := len(account.Positions)
		st.AccountAvailable = true
		st.Deposit, st.FreeCapital, st.OpenPositions = &account.Deposit, &account.FreeCapital, &count
		st.AccountRetrievedAt, st.AccountValidUntil = &account.RetrievedAt, &account.ValidUntil
	} else {
		st.AccountError = "Актуальное состояние счёта не подтверждено"
	}
	if d.mtr != nil {
		st.SessionPnl, st.Wins, st.Losses, st.TradeCount = d.mtr.snapshot()
	}
	if ad := d.eng.adaptiveSource(); ad != nil {
		ads := ad.status()
		st.Adaptive = &ads
	}
	d.hub.publish(jsonEvent("status", st))
}

// publishQuotes рассылает компактный снимок котировок (SSE "quote") — вызывается из
// refreshOnce после обновления карты рынка.
func (d *dashboard) publishQuotes() {
	if d.hub == nil {
		return
	}
	quotes := d.publishedQuoteSnapshot()
	type q struct {
		Ticker           string                  `json:"ticker"`
		Price            float64                 `json:"price"`
		Signal           string                  `json:"signal,omitempty"`
		Score            float64                 `json:"score,omitempty"`
		Error            string                  `json:"error,omitempty"`
		PriceDataIssue   string                  `json:"priceDataIssue,omitempty"`
		EntryDataIssue   string                  `json:"entryDataIssue,omitempty"`
		EntryMarket      *trades.EntryMarketData `json:"entryMarket,omitempty"`
		PriceValidUntil  string                  `json:"priceValidUntil,omitempty"`
		SignalValidUntil string                  `json:"signalValidUntil,omitempty"`
		LastMapPrice     *marketMapPrice         `json:"lastMapPrice,omitempty"`
	}
	out := make([]q, 0, len(quotes))
	for _, x := range quotes {
		out = append(out, q{Ticker: x.Ticker, Price: x.Price, Signal: string(x.Signal), Score: x.Score,
			Error: x.Error, PriceDataIssue: x.PriceDataIssue, EntryDataIssue: x.EntryDataIssue, EntryMarket: x.EntryMarket,
			PriceValidUntil: x.PriceValidUntil, SignalValidUntil: x.SignalValidUntil, LastMapPrice: x.LastMapPrice})
	}
	d.hub.publish(jsonEvent("quote", out))
}

// publishTrade рассылает событие о закрытой сделке (SSE "trade") и обновляет
// метрики сессии. Назначен колбэком движка (Engine.SetOnClosed).
func (d *dashboard) publishTrade(t trades.Trade) {
	if d.mtr != nil {
		d.mtr.account(t)
	}
	if d.hub != nil {
		d.hub.publish(jsonEvent("trade", t))
	}
	debugf("[реальное время] закрыта сделка %s, P/L %+.0f — событие ушло в SSE-поток и учтено в метриках сессии", t.Ticker, t.PnL)
}

// startRealtime запускает фоновую рассылку статусных событий каждые 5 секунд и
// держит SSE-соединения в тонусе (обычно этого достаточно; при необходимости можно
// уменьшить интервал при --refresh < 5).
func (d *dashboard) startRealtime(ctx context.Context) {
	if d.hub == nil {
		return
	}
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if d.hub.hasSubscribers() {
					d.publishStatusContext(ctx)
				}
			}
		}
	}()
}

// apiStreamHandler — SSE-эндпоинт "/api/stream": подписывает клиента и льёт ему
// события quote/trade/status. Соединение живёт, пока клиент не отключится.
func (d *dashboard) apiStreamHandler(w http.ResponseWriter, r *http.Request) {
	if d.hub == nil {
		http.Error(w, "real-time поток не включён", http.StatusNotFound)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE не поддерживается", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch := d.hub.add()
	defer d.hub.remove(ch)
	debugf("[реальное время] клиент %s подписался на SSE-поток /api/stream (quote/trade/status в реальном времени)", r.RemoteAddr)

	// Сразу отдаём текущий снимок, чтобы клиент не ждал первого тика.
	d.publishStatusContext(r.Context())
	// heartbeat для удержания соединения и обхода таймаутов прокси.
	hb := time.NewTicker(15 * time.Second)
	defer hb.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-hb.C:
			fmt.Fprintf(w, ": ping\n\n")
			fl.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Event, ev.Data)
			fl.Flush()
		}
	}
}

// ── Prometheus-метрики сделок "/metrics" ────────────────────────────────────────
// Формат генерируем вручную (без внешней зависимости), он полностью совместим с
// Prometheus-скрапером.
func (d *dashboard) metricsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	var b strings.Builder

	var pnl float64
	var wins, losses, n int
	var pos float64
	var free float64
	if d.mtr != nil {
		pnl, wins, losses, n = d.mtr.snapshot()
	}
	if d.pf != nil {
		pos = float64(len(d.pf.Snapshot()))
		free = d.freeCapital
	}
	if d.br != nil {
		if ps, err := broker.ReadPositions(r.Context(), d.br); err == nil {
			pos = float64(len(ps))
		}
	}

	wr := 0.0
	if n > 0 {
		wr = float64(wins) / float64(n)
	}

	metric := func(name, help, typ string, value float64, extra string) {
		b.WriteString("# HELP " + name + " " + help + "\n")
		b.WriteString("# TYPE " + name + " " + typ + "\n")
		if extra != "" {
			b.WriteString(name + "{" + extra + "} " + fmt.Sprintf("%v", value) + "\n")
		} else {
			b.WriteString(name + " " + fmt.Sprintf("%v", value) + "\n")
		}
	}

	metric("tradertip_realized_pnl_rur", "Реализованный P/L за сессию (руб.).", "gauge", float64(pnl), "")
	metric("tradertip_trades_total", "Число закрытых сделок за сессию.", "gauge", float64(n), "")
	metric("tradertip_trades_wins", "Число прибыльных закрытых сделок.", "gauge", float64(wins), "")
	metric("tradertip_trades_losses", "Число убыточных закрытых сделок.", "gauge", float64(losses), "")
	metric("tradertip_win_rate", "Доля прибыльных сделок (0..1).", "gauge", wr, "")
	metric("tradertip_open_positions", "Число открытых позиций.", "gauge", pos, "")
	metric("tradertip_free_capital_rur", "Свободный капитал (руб.).", "gauge", free, "")

	// Адаптивная обратная связь (если включена).
	if ad := d.eng.adaptiveSource(); ad != nil {
		ads := ad.status()
		enabled := 0
		if ads.Enabled {
			enabled = 1
		}
		metric("tradertip_adaptive_enabled", "Включена ли адаптивная обратная связь.", "gauge", float64(enabled), "")
		metric("tradertip_adaptive_loss_streak", "Текущая серия убыточных сделок.", "gauge", float64(ads.LossStreak), "")
		metric("tradertip_adaptive_scale", "Текущий множитель размера входа.", "gauge", ads.Scale, "")
		metric("tradertip_adaptive_blocked_tickers", "Число заблокированных тикеров.", "gauge", float64(len(ads.Blocked)), "")
	}

	w.Write([]byte(b.String()))
}
