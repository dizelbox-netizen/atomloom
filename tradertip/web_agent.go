package main

// web_agent.go — API для внешнего ИИ-агента (16.10.2026). Агент сам анализирует
// рынок и принимает решения: скрининг (/universe, /market), глубокий анализ
// (/stock, /candles — мульти-оконный ТФ-анализ 5м/1ч/1д), предпроверка (/precheck),
// исполнение (/order), защита позиции (/protect), мониторинг (/positions, /orders,
// /state) и обучение на своих результатах (/my-stats, /history).
//
// owner=agent сохраняет атрибуцию, но не отключает независимые защиты движка.
// Условия агента дополняют общий контур выходов.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

// agentDoc — самодокументация (GET /api/agent/doc).
const agentDoc = `{
 "цикл_агента": [
  "1. GET /api/agent/state — торговля/шорты/рынок/риски/свободный капитал",
  "2. GET /api/agent/market — сводка рынка: breadth, средний RVOL, режим",
  "3. GET /api/agent/universe — скрининг всех бумаг (сигналы, страты, запреты)",
  "4. GET /api/agent/stock?ticker=X — карточка: индикаторы/страты/поведение 10 лет/тюнинг",
  "5. GET /api/agent/candles?ticker=X&tf=5|60|1440&limit=N — бары (свой TA, мульти-окна)",
  "6. POST /api/agent/precheck — что скажут гейты/лимиты (без заявки)",
  "6a. Перед сокращением GET /api/portfolio — взять positionReferences[ticker].reference и передать как positionRef; устаревший ответ не продлевается",
  "7. POST /api/agent/order — исполнить решение (атрибуция «ИИ-агент» автоматически)",
  "8. POST /api/agent/protect — дополнительный стоп/тейк на свою позицию; независимые защиты сохраняются",
  "9. GET /api/agent/positions | /orders | /my-stats | /history — мониторинг и обучение"
 ],
 "методы": {
  "GET /api/agent/universe": {"выход": "count, universe[]: ticker, name, price, score, signal, strategy, strats{}, rvol, volatility, regime, turnover, trendOK, htfOK, position, avgPrice, unrealPnL, buyLimit/sellLimit/stopLoss/takeProfit, tradeBlocked+blockWhy (запрет самонастройки)"},
  "GET /api/agent/market": {"выход": "marketOpen, leverage, total, buy/sell/hold (по сигналам), breadth (доля выше тренда), avgRvol, dayPnL, dayTrades"},
  "GET /api/agent/positions": {"выход": "positions[]: ticker, qty, avgPrice, price, unrealPnL, owner (engine|agent), entryTime, strategy, held, riskExempt=false, agentProtection (условия, не биржевой стоп); orders[]: рабочие заявки"},
  "GET /api/agent/stock?ticker=SBER": {"выход": "quote (все поля), behavior (паспорт 10 лет: характер, моментум, гэпы, серии, просадки), tune (пороги/запрет оси тикера), trades (закрытые сделки)"},
  "GET /api/agent/candles?ticker=X&tf=5|60|1440&limit=200": {"выход": "tf, candles[]: {t, o, h, l, c, v} — для самостоятельного TA и мульти-оконного анализа"},
  "GET /api/agent/orders": {"выход": "orders[]: ticker, isBuy, qty, price, status, reason, created"},
  "GET /api/agent/history?ticker=SBER&limit=50": {"выход": "trades[]: закрытые сделки (PnL, стратегия, причина выхода)"},
  "GET /api/agent/my-stats": {"выход": "статистика ТОЛЬКО сделок ИИ-агента: total, wins, winrate, pnl, avgPnl, profitFactor, открытые"},
  "GET /api/agent/state": {"выход": "trading, shorts, marketOpen, leverage, risks{maxSharePct, maxPositions, ...}, free"},
  "GET /api/agent/doc": {"выход": "этот документ"},
  "POST /api/agent/precheck": {"вход": "{ticker, side: buy|sell|short, qty?, budget?}. Расчёт по лоту и подтверждённой позиции.", "выход": "reasons[], suggestedQty, priceSource. Между закрытыми свечами Sandbox может использовать свежий стакан. При отправке заявки движок повторяет все проверки."},
  "POST /api/agent/order": {"вход": "{ticker, side: buy|sell|short, qty?, price?, reason, positionRef?} — sell без qty = вся СВОЯ позиция (owner=agent); продажа движковой позиции отклоняется; positionRef из свежего /api/portfolio обязателен для продажи и покрытия шорта; price без = актуальная котировка для лимитной заявки; reason ОБЯЗАТЕЛЕН (фиксируется в журнале и сделке)", "выход": "ok, ticker, side, qty, price, source: ИИ-агент"},
  "POST /api/agent/protect": {"вход": "{ticker, stop?, take?} — дополнительные условия позиции агента, сохраняемые до подтверждения API; срабатывание идёт через общий рыночный выход, остаток отслеживается после частичного исполнения; независимые защиты сохраняются; stop/take 0 = снять условие", "выход": "ok, ticker, stop, take"}
 ],
 "правила": [
  "агент торгует только при --trade; бумаги с tradeBlocked не торгуются",
  "owner=agent — атрибуция; независимые стопы, выходы по времени и закрытие дня действуют для всех позиций; движок не наращивает позицию агента",
  "агент НЕ продаёт позиции движка (owner=engine) — их ведёт движок; продажа движковой позиции отклоняется (владение проверяется до размещения)",
  "пока по бумаге активна заявка того же направления (в работе/частично исполнена), новая не ставится — дождитесь исхода или отмените (идемпотентность)",
  "рисковые лимиты движка применяются полностью (макс-доля, дневной стоп, cooldown, частота покупок)"
 ]
}`

// ---------- данные ----------

type agentUniverseItem struct {
	Ticker         string             `json:"ticker"`
	Name           string             `json:"name"`
	Price          float64            `json:"price"`
	Score          float64            `json:"score"`
	Signal         string             `json:"signal"`
	Strategy       string             `json:"strategy"`
	RVOL           float64            `json:"rvol,omitempty"`
	Volatility     float64            `json:"volatility,omitempty"`
	Regime         string             `json:"regime,omitempty"`
	Turnover       float64            `json:"turnover,omitempty"`
	TrendOK        bool               `json:"trendOK,omitempty"`
	HTFOK          bool               `json:"htfOK,omitempty"`
	Strats         map[string]float64 `json:"strats,omitempty"`
	Position       int                `json:"position"`
	AvgPrice       float64            `json:"avgPrice,omitempty"`
	UnrealPnL      float64            `json:"unrealPnL,omitempty"`
	UnrealPnLKnown bool               `json:"unrealPnLKnown"`
	BuyLimit       float64            `json:"buyLimit,omitempty"`
	SellLimit      float64            `json:"sellLimit,omitempty"`
	StopLoss       float64            `json:"stopLoss,omitempty"`
	TakeProfit     float64            `json:"takeProfit,omitempty"`
	TradeBlocked   bool               `json:"tradeBlocked,omitempty"`
	BlockWhy       string             `json:"blockWhy,omitempty"`
	Error          string             `json:"error,omitempty"`
}

// atoiDefault — int из строки или дефолт.
func atoiDefault(s string, def int) int {
	v := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return def
		}
		v = v*10 + int(c-'0')
	}
	if v == 0 {
		return def
	}
	return v
}

// writeJSON — утилита ответа.
func writeJSON(w http.ResponseWriter, v any) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

// snapshotQuotes deep-copies and checks eligibility under the cache read lock.
// The lock is released before JSON serialization or writes to a slow client.
func (d *dashboard) snapshotQuotes() []Quote {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return publishedQuotes(d.quotes, time.Now())
}

// positionOfFrom — позиция из движка либо бумажного портфеля.
func (d *dashboard) positionOfFrom(tk string) (int, float64) {
	if d.eng != nil {
		if qty, avg := d.eng.PositionOf(tk); qty != 0 {
			return qty, avg
		}
	}
	if d.pf != nil {
		for _, p := range d.pf.Snapshot() {
			if p.Ticker == tk && p.Qty > 0 {
				return p.Qty, p.AvgPrice
			}
		}
	}
	return 0, 0
}

// agentHistory — закрытые сделки (опционально по тикеру), свежие первыми.
func (d *dashboard) agentHistory(tk string, limit int) []trades.Trade {
	if d.tr == nil || !d.tr.Enabled() {
		return []trades.Trade{}
	}
	all, err := d.tr.All()
	if err != nil || len(all) == 0 {
		return []trades.Trade{}
	}
	out := make([]trades.Trade, 0, limit)
	// Store.All() отдаёт сделки НОВЫМИ ПЕРВЫМИ (sort по exitTime desc) — берём с головы.
	for i := 0; i < len(all) && len(out) < limit; i++ {
		if tk == "" || all[i].Ticker == tk {
			out = append(out, all[i])
		}
	}
	return out
}

// ---------- GET-методы ----------

func (d *dashboard) agentUniverseHandler(w http.ResponseWriter, r *http.Request) {
	quotes := d.snapshotQuotes()
	blocked := map[string]string{}
	if d.eng != nil {
		blocked = d.eng.BlockedTickers()
	}
	out := make([]agentUniverseItem, 0, len(quotes))
	for _, q := range quotes {
		it := agentUniverseItem{
			Ticker: q.Ticker, Name: q.Name, Price: q.Price, Score: q.Score,
			Signal: string(q.Signal), Strategy: q.Strategy, RVOL: q.RVOL, Volatility: q.Volatility,
			Regime: q.Regime, Turnover: q.TurnoverPM, TrendOK: q.TrendOK, HTFOK: q.HTFOK,
			Strats: q.StratsMap, BuyLimit: q.BuyLimit, SellLimit: q.SellLimit,
			StopLoss: q.StopLoss, TakeProfit: q.TakeProfit, Error: q.Error,
		}
		it.Position, it.AvgPrice = d.positionOfFrom(q.Ticker)
		if sourceQuotePriceIssue(q, time.Now(), d.liveBroker()) == "" {
			if it.Position != 0 && it.AvgPrice > 0 {
				it.UnrealPnL = (q.Price - it.AvgPrice) * float64(it.Position)
				it.UnrealPnLKnown = true
			}
		}
		if why, ok := blocked[q.Ticker]; ok {
			it.TradeBlocked, it.BlockWhy = true, why
		}
		out = append(out, it)
	}
	writeJSON(w, map[string]any{"time": time.Now().Format(time.RFC3339), "count": len(out), "universe": out})
}

func (d *dashboard) agentMarketHandler(w http.ResponseWriter, r *http.Request) {
	quotes := d.snapshotQuotes()
	buy, sell, hold, aboveTrend, valid := 0, 0, 0, 0, 0
	rvolSum, n := 0.0, 0
	for _, q := range quotes {
		if signalCalculationIssue(q) != "" {
			continue
		}
		valid++
		switch q.Signal {
		case strategy.Buy:
			buy++
		case strategy.Sell:
			sell++
		default:
			hold++
		}
		if q.TrendOK {
			aboveTrend++
		}
		if q.RVOL > 0 {
			rvolSum += q.RVOL
			n++
		}
	}
	m := map[string]any{
		"time": time.Now().Format(time.RFC3339), "total": len(quotes),
		"valid": valid, "unavailable": len(quotes) - valid,
		"buy": buy, "sell": sell, "hold": hold, "marketOpen": d.marketOpen(),
	}
	if valid > 0 {
		m["breadth"] = float64(aboveTrend) / float64(valid)
	}
	if n > 0 {
		m["avgRvol"] = rvolSum / float64(n)
	}
	writeJSON(w, m)
}

func (d *dashboard) agentPositionsHandler(w http.ResponseWriter, r *http.Request) {
	pos := []map[string]any{}
	if d.eng != nil {
		pos = d.eng.AgentPositions()
	}
	orders := []map[string]any{}
	if d.eng != nil {
		orders = d.eng.AgentOrders()
	}
	writeJSON(w, map[string]any{"time": time.Now().Format(time.RFC3339), "positions": pos, "orders": orders})
}

func (d *dashboard) agentOrdersHandler(w http.ResponseWriter, r *http.Request) {
	orders := []map[string]any{}
	if d.eng != nil {
		orders = d.eng.AgentOrders()
	}
	writeJSON(w, map[string]any{"orders": orders})
}

func (d *dashboard) agentStockHandler(w http.ResponseWriter, r *http.Request) {
	tk := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("ticker")))
	if tk == "" {
		http.Error(w, "укажите ?ticker=", http.StatusBadRequest)
		return
	}
	var q *Quote
	quotes := d.snapshotQuotes()
	for i := range quotes {
		if quotes[i].Ticker == tk {
			q = &quotes[i]
			break
		}
	}
	if q == nil {
		http.Error(w, "бумага "+tk+" не в рабочем списке", http.StatusNotFound)
		return
	}
	b, _ := json.Marshal(q)
	var card map[string]any
	_ = json.Unmarshal(b, &card)
	resp := map[string]any{"ticker": tk, "time": time.Now().Format(time.RFC3339), "quote": card}
	{
		if bf := d.behaviorStartupFile(); bf != nil {
			if sb := bf.Tickers[tk]; sb != nil {
				resp["behavior"] = map[string]any{
					"character": sb.Character, "momentum": sb.Momentum, "days": sb.Days,
					"rangeMed": sb.RangeMed, "adr": sb.ADR, "gaps": sb.Gaps,
					"streaksUp": sb.StreakUp, "streaksDown": sb.StreakDn, "drawdowns": sb.Drawdowns,
				}
			}
		}
	}
	resp["trades"] = d.agentHistory(tk, 30)
	writeJSON(w, resp)
}

func (d *dashboard) agentCandlesHandler(w http.ResponseWriter, r *http.Request) {
	tk := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("ticker")))
	tf := atoiDefault(r.URL.Query().Get("tf"), 5)
	limit := atoiDefault(r.URL.Query().Get("limit"), 200)
	if tk == "" {
		http.Error(w, "укажите ?ticker=", http.StatusBadRequest)
		return
	}
	if tf != 5 && tf != 60 && tf != 1440 {
		http.Error(w, "tf должен быть 5, 60 или 1440", http.StatusBadRequest)
		return
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	if d.client == nil {
		http.Error(w, "источник данных недоступен", http.StatusServiceUnavailable)
		return
	}
	from := time.Now().Add(-time.Duration(limit) * time.Duration(tf) * time.Minute)
	candles, err := d.client.Candles(r.Context(), tk, tf, from, time.Now())
	if err != nil {
		http.Error(w, "ошибка загрузки свечей "+tk+": "+err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]any{"ticker": tk, "tf": tf, "count": len(candles), "candles": candles})
}

func (d *dashboard) agentHistoryHandler(w http.ResponseWriter, r *http.Request) {
	tk := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("ticker")))
	limit := atoiDefault(r.URL.Query().Get("limit"), 50)
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	writeJSON(w, map[string]any{"ticker": tk, "trades": d.agentHistory(tk, limit)})
}

// agentMyStatsHandler — статистика сделок именно ИИ-агента (атрибуция по Strategy).
func (d *dashboard) agentMyStatsHandler(w http.ResponseWriter, r *http.Request) {
	tr := d.agentHistory("", 500)
	total, wins := 0, 0
	var pnlSum, grossPos, grossNeg float64
	for _, t := range tr {
		if t.Strategy != "ИИ-агент" {
			continue
		}
		total++
		pnlSum += t.PnL
		if t.PnL >= 0 {
			wins++
			grossPos += t.PnL
		} else {
			grossNeg -= t.PnL
		}
	}
	st := map[string]any{"total": total, "wins": wins, "pnl": pnlSum}
	if total > 0 {
		st["winrate"] = float64(wins) / float64(total)
		st["avgPnl"] = pnlSum / float64(total)
	}
	if grossNeg > 0 {
		st["profitFactor"] = grossPos / grossNeg
	}
	writeJSON(w, st)
}

func (d *dashboard) agentStateHandler(w http.ResponseWriter, r *http.Request) {
	st := map[string]any{
		"time": time.Now().Format(time.RFC3339), "trading": d.eng != nil,
		"shorts": d.eng != nil && d.eng.ShortEnabled(), "marketOpen": d.marketOpen(),
	}
	if d.eng != nil {
		st["risks"] = d.eng.AgentRiskSummary()
		if bal, err := broker.ReadBalance(r.Context(), d.br); err == nil {
			st["free"] = bal
		}
	}
	writeJSON(w, st)
}

func (d *dashboard) agentDocHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"api": agentDoc})
}

// ---------- POST-методы ----------

func (d *dashboard) agentPrecheckBody(ctx context.Context, body []byte) (any, error) {
	if ctx == nil {
		return nil, fmt.Errorf("контекст предпроверки недоступен")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var in struct {
		Ticker string  `json:"ticker"`
		Side   string  `json:"side"`
		Qty    int     `json:"qty"`
		Budget float64 `json:"budget"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, fmt.Errorf("неверный JSON: %w", err)
	}
	tk := strings.ToUpper(strings.TrimSpace(in.Ticker))
	side := strings.ToLower(strings.TrimSpace(in.Side))
	reasons := []string{}
	if side != "buy" && side != "sell" && side != "short" {
		reasons = append(reasons, "side должен быть buy | sell | short")
	}
	if d.eng == nil {
		reasons = append(reasons, "автоторговля не включена (--trade)")
	}
	if side == "short" && d.eng != nil && !d.eng.ShortEnabled() {
		reasons = append(reasons, "шорты выключены (--short)")
	}
	if d.br == nil {
		reasons = append(reasons, "брокер не подключён")
	}
	price := d.quotePrice(tk)
	priceSource := ""
	var bookQuote *broker.Quote
	if price > 0 {
		priceSource = "dashboard_quote"
	} else if len(reasons) == 0 {
		bookQuote = d.agentSandboxPrecheckQuote(ctx, tk)
		if bookQuote != nil {
			priceSource = "sandbox_order_book"
			price = bookQuote.Bid
			if side == "buy" {
				price = bookQuote.Ask
			}
		}
	}
	if price <= 0 {
		reasons = append(reasons, "актуальная цена недоступна")
	}
	suggested := 0
	reduction := false
	if len(reasons) == 0 {
		var err error
		suggested, reduction, err = d.agentPrecheckQuantity(ctx, tk, side, in.Qty, in.Budget, price, d.br.Lot(tk))
		if err != nil {
			reasons = append(reasons, err.Error())
		}
	}
	action := Action{Ticker: tk, IsBuy: side == "buy", Shares: suggested, Price: price}
	var entryMinimumValueRUB *float64
	if d.eng != nil {
		var err error
		entryMinimumValueRUB, err = d.eng.agentEntryMinimumPreview(action, !reduction && suggested > 0)
		if err != nil {
			if entryMinimumValueRUB == nil {
				reasons = append(reasons, "минимальная стоимость входа не подтверждена: проверьте конфигурацию")
			} else {
				reasons = append(reasons, fmt.Sprintf("объём ниже минимальной стоимости позиции: %.2f ₽", *entryMinimumValueRUB))
			}
		}
	}
	accountingDecision := "not_checked"
	if d.eng != nil && suggested > 0 {
		var reason string
		accountingDecision, reason = d.eng.agentAccountingPreview(action)
		if reason != "" {
			reasons = append(reasons, reason)
		}
	}
	entryAdmissionDecision := "not_checked"
	if d.eng != nil && suggested > 0 {
		var reason string
		entryAdmissionDecision, reason = d.eng.agentEntryAdmissionPreview(action, reduction, time.Now())
		if entryAdmissionDecision == "no_known_veto" {
			if reason = d.eng.agentAdaptiveEntryPreview(ctx, action); reason != "" {
				entryAdmissionDecision = "adaptive_entry"
			}
		}
		if reason != "" {
			reasons = append(reasons, reason)
		}
	}
	if d.eng != nil {
		if why, ok := d.eng.BlockedTickers()[tk]; ok {
			reasons = append(reasons, "запрет самонастройки: "+why)
		}
		if !reduction {
			now := time.Now()
			if res := d.eng.RiskCanEnter(now); res != "" {
				reasons = append(reasons, res)
			} else if err := d.eng.checkEntryTimeWithClock(tk, price > 0, func() time.Time { return now }); err != nil {
				reasons = append(reasons, err.Error())
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if bookQuote != nil && !broker.ValidEntryQuote(*bookQuote, time.Now()) {
		bookQuote, price, priceSource, suggested = nil, 0, "", 0
		reasons = append(reasons, "котировка Sandbox устарела во время предпроверки")
	}
	result := map[string]any{"ok": len(reasons) == 0, "ticker": tk, "side": in.Side,
		"readOnly": true, "executionAuthorized": false, "accountingDecision": accountingDecision,
		"entryAdmissionDecision": entryAdmissionDecision,
		"entryMinimumValueRUB":   entryMinimumValueRUB,
		"suggestedQty":           suggested, "price": price, "priceSource": priceSource, "reasons": reasons}
	if bookQuote != nil {
		result["priceObservedAt"] = bookQuote.At
		result["priceValidUntil"] = bookQuote.At.Add(broker.EntryQuoteTTL)
	}
	return result, nil
}

// agentDupWindow — окно дедупликации агентских ордеров API: тот же тикер+сторона
// в пределах окна отклоняется как дубль (инцидент 19.10.2026 dup-probe: 5 входов
// исполнены дважды через /api/agent/order, −3314 ₽).
const agentDupWindow = 120 * time.Second

// agentOrderDup — свежий дубль? (тикер+сторона за agentDupWindow).
func (d *dashboard) agentOrderDup(tk, side string) (time.Duration, bool) {
	d.agentOrdMu.Lock()
	defer d.agentOrdMu.Unlock()
	if d.agentOrdRecent == nil {
		d.agentOrdRecent = map[string]time.Time{}
	}
	key := tk + "|" + side
	if t0, ok := d.agentOrdRecent[key]; ok {
		if age := time.Since(t0); age < agentDupWindow {
			return age, true
		}
	}
	return 0, false
}

// agentOrderRemember — зафиксировать размещённый агентский ордер в окне дедупликации.
func (d *dashboard) agentOrderRemember(tk, side string) {
	d.agentOrdMu.Lock()
	defer d.agentOrdMu.Unlock()
	if d.agentOrdRecent == nil {
		d.agentOrdRecent = map[string]time.Time{}
	}
	d.agentOrdRecent[tk+"|"+side] = time.Now()
}

func (d *dashboard) agentOrderBody(ctx context.Context, body []byte) (any, error) {
	var in struct {
		PositionRef string  `json:"positionRef"`
		Ticker      string  `json:"ticker"`
		Side        string  `json:"side"` // buy | sell | short
		Qty         int     `json:"qty"`
		Price       float64 `json:"price"`
		Reason      string  `json:"reason"`
	}
	if err := decodePositionBody(body, &in); err != nil {
		return nil, fmt.Errorf("неверный JSON: %w", err)
	}
	if d.eng == nil {
		return nil, fmt.Errorf("автоторговля не включена (--trade) — агент не может торговать")
	}
	tk := strings.ToUpper(strings.TrimSpace(in.Ticker))
	if tk == "" {
		return nil, fmt.Errorf("укажите ticker")
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, fmt.Errorf("укажите reason — обоснование агента (фиксируется в журнале и сделке)")
	}
	if why, ok := d.eng.BlockedTickers()[tk]; ok {
		return nil, fmt.Errorf("бумага %s запрещена самонастройкой (%s) — агент не торгует", tk, why)
	}
	side := strings.ToLower(strings.TrimSpace(in.Side))
	if side != "buy" && side != "sell" && side != "short" {
		return nil, fmt.Errorf("side должен быть buy | sell | short")
	}
	if side == "short" && !d.eng.ShortEnabled() {
		return nil, fmt.Errorf("шорты выключены (--short) — агент не может открывать короткие позиции")
	}
	price := in.Price
	if price <= 0 {
		price = d.quotePrice(tk)
	}
	if price <= 0 {
		return nil, fmt.Errorf("нет актуальной цены по %s (укажите price)", tk)
	}
	reason := "ИИ-агент: " + strings.TrimSpace(in.Reason)
	qty := in.Qty
	if side == "sell" {
		pos, _ := d.positionOfFrom(tk)
		// Владение позиций (инцидент 16.10.2026 VSEH): агент не продаёт позиции,
		// купленные движком — их ведёт сам движок (стопы/тейки/вечерний рез), а
		// продажа агентом путала атрибуцию и учёт P/L. Выкуп агентского шорта
		// идёт side=buy и не затрагивается; вход «sell без позиции» (шорт)
		// проходит и штампует позицию как агентскую.
		if pos > 0 && !d.eng.IsAgentOwned(tk) {
			return nil, fmt.Errorf("позиция %s куплена движком (owner=engine) — агенту её продавать нельзя", tk)
		}
		if qty <= 0 {
			if pos <= 0 {
				return nil, fmt.Errorf("позиции %s нет — продавать нечего", tk)
			}
			qty = pos
		}
		if in.PositionRef == "" {
			return nil, positionReferenceError()
		}
	}
	if qty <= 0 {
		return nil, fmt.Errorf("укажите qty (шт)")
	}
	qty = roundToLot(d.br.Lot(tk), qty)
	// Дедупликация (инцидент 19.10.2026 dup-probe): тот же тикер+сторона в окне
	// 120 с — дубль, отклоняем до брокера. Окно проверяется до размещения и
	// заполняется только после успешного размещения.
	if age, dup := d.agentOrderDup(tk, side); dup {
		return nil, fmt.Errorf("дубликат: %s %s уже размещался %.0f с назад (дедуп окно 120 с) — повтор отклонён", tk, side, age.Seconds())
	}
	if err := d.placeManual(ctx, side == "buy", tk, qty, price, reason, in.PositionRef); err != nil {
		return nil, friendlyOrderErr(tk, err)
	}
	d.agentOrderRemember(tk, side)
	return map[string]any{"ok": true, "ticker": tk, "side": side, "qty": qty,
		"price": price, "source": "ИИ-агент", "reason": reason}, nil
}

func (d *dashboard) agentProtectBody(_ context.Context, body []byte) (any, error) {
	var in struct {
		Ticker string  `json:"ticker"`
		Stop   float64 `json:"stop"`
		Take   float64 `json:"take"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, fmt.Errorf("неверный JSON: %w", err)
	}
	if d.eng == nil {
		return nil, fmt.Errorf("автоторговля не включена (--trade)")
	}
	tk := strings.ToUpper(strings.TrimSpace(in.Ticker))
	pos, _ := d.positionOfFrom(tk)
	if pos == 0 {
		return nil, fmt.Errorf("позиции %s нет", tk)
	}
	if !d.eng.IsAgentOwned(tk) {
		return nil, fmt.Errorf("позиция %s не принадлежит агенту (owner=engine) — защитные уровни ставит движок", tk)
	}
	if err := d.eng.SetAgentProtect(tk, in.Stop, in.Take); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "ticker": tk, "stop": in.Stop, "take": in.Take}, nil
}

// wrapBodyPost — адаптер «тело → обработчик» для маршрутов /api/agent/*.
func wrapBodyPost(fn func(ctx context.Context, body []byte) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
			return
		}
		defer r.Body.Close()
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "не удалось прочитать тело запроса", http.StatusBadRequest)
			return
		}
		out, err := fn(r.Context(), body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(w, out)
	}
}
