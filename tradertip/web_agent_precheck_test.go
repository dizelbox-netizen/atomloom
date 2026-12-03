package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

type agentPrecheckBroker struct {
	fakeBroker
	lot        int
	balanceErr error
}

func (b *agentPrecheckBroker) Lot(string) int            { return b.lot }
func (b *agentPrecheckBroker) Balance() (float64, error) { return b.balance, b.balanceErr }

type agentBookPrecheckBroker struct {
	agentPrecheckBroker
	quoteCase string
	bookReads int
}

func (b *agentBookPrecheckBroker) Live() bool { return false }

func (b *agentBookPrecheckBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	return broker.AccountSnapshot{}, errors.New("unexpected full account read")
}

func (b *agentBookPrecheckBroker) QuoteContext(ctx context.Context, ticker string) (broker.Quote, error) {
	b.bookReads++
	if _, timed := ctx.Deadline(); !timed {
		return broker.Quote{}, errors.New("missing book deadline")
	}
	quote := broker.Quote{At: time.Now(), Bid: 100, Ask: 101, Book: &broker.TopOfBook{Ticker: ticker}}
	switch b.quoteCase {
	case "expired":
		quote.At = quote.At.Add(-broker.EntryQuoteTTL - time.Second)
	case "spread":
		quote.Ask = 104
	case "wrong_instrument":
		quote.Book.Ticker = "OTHER"
	case "expires_during_check":
		quote.At = quote.At.Add(-broker.EntryQuoteTTL + 250*time.Millisecond)
	}
	return quote, nil
}

func (b *agentBookPrecheckBroker) Balance() (float64, error) {
	if b.quoteCase == "expires_during_check" {
		time.Sleep(300 * time.Millisecond)
	}
	return b.agentPrecheckBroker.Balance()
}

func TestAgentPrecheckBetweenClosedCandlesUsesOnlyFreshSandboxBook(t *testing.T) {
	for _, tc := range []struct {
		name, source, admission string
		reads, shares           int
		ok                      bool
	}{
		{"fresh", "sandbox_order_book", "no_known_veto", 1, 40, true},
		{"research_only", "sandbox_order_book", "independent_release", 1, 40, false},
		{"cached", "dashboard_quote", "no_known_veto", 0, 50, true},
		{"expired", "", "not_checked", 1, 0, false},
		{"spread", "", "not_checked", 1, 0, false},
		{"wrong_instrument", "", "not_checked", 1, 0, false},
		{"unlisted", "", "not_checked", 0, 0, false},
		{"expires_during_check", "", "no_known_veto", 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &agentBookPrecheckBroker{agentPrecheckBroker: agentPrecheckBroker{
				fakeBroker: fakeBroker{balance: 100000}, lot: 10}, quoteCase: tc.name}
			cfg := risk.DefaultConfig()
			cfg.TradeOnGap = true
			rk := risk.New(cfg)
			rk.Update(100000, time.Now())
			e := NewEngine(EngineConfig{MinPositionValue: 1000}, b, nil, rk, execution.CostModel{}, false)
			d := &dashboard{br: b, eng: e, stocks: []Stock{{Ticker: "BSPB"}}}
			ticker := "BSPB"
			switch tc.name {
			case "research_only":
				e.modelConfigured = true
			case "cached":
				d.quotes = []Quote{{Ticker: ticker, Price: 100}}
			case "unlisted":
				ticker = "OTHER"
			}
			before := rk.State()
			out, err := d.agentPrecheckBody(context.Background(), []byte(`{"ticker":"`+ticker+`","side":"buy","budget":5000}`))
			if err != nil {
				t.Fatal(err)
			}
			result := out.(map[string]any)
			if result["ok"] != tc.ok || result["priceSource"] != tc.source || result["suggestedQty"] != tc.shares ||
				result["entryAdmissionDecision"] != tc.admission || b.bookReads != tc.reads {
				t.Fatalf("unexpected precheck: %+v, book reads %d", result, b.bookReads)
			}
			if (result["priceObservedAt"] != nil) != (tc.source == "sandbox_order_book") {
				t.Fatalf("wrong quote timestamp: %+v", result)
			}
			if result["readOnly"] != true || result["executionAuthorized"] != false ||
				rk.State() != before || b.buys != 0 || b.sells != 0 || b.cancels != 0 || len(e.pending) != 0 {
				t.Fatalf("precheck is no longer advisory: %+v", result)
			}
		})
	}
}

func TestAgentPrecheckKnownRefusalsAndUnavailableInputs(t *testing.T) {
	for _, kind := range []string{"allowed_qty", "allowed_budget", "risk_halt", "balance_error", "balance_nan", "balance_inf", "balance_negative", "unknown_lot", "no_engine", "no_broker", "invalid_side", "short_disabled", "canceled"} {
		t.Run(kind, func(t *testing.T) {
			b := &agentPrecheckBroker{fakeBroker: fakeBroker{balance: 1000}, lot: 10}
			cfg := risk.DefaultConfig()
			cfg.TradeOnGap = true // Synthetic fixture independent of wall-clock session.
			rk := risk.New(cfg)
			rk.Update(100000, time.Now())
			d := &dashboard{br: b, eng: NewEngine(EngineConfig{}, b, nil, rk, execution.CostModel{}, false), quotes: []Quote{{Ticker: "SBER", Price: 100}}}
			body := `{"ticker":"SBER","side":"buy","qty":10}`
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch kind {
			case "allowed_budget", "balance_error", "balance_nan", "balance_inf", "balance_negative":
				body = `{"ticker":"SBER","side":"buy","budget":2500}`
				if kind == "balance_error" {
					b.balanceErr = errors.New("synthetic unavailable account")
				} else if kind == "balance_nan" {
					b.balance = math.NaN()
				} else if kind == "balance_inf" {
					b.balance = math.Inf(1)
				} else if kind == "balance_negative" {
					b.balance = -1
				}
			case "risk_halt":
				rk.Update(94000, time.Now())
			case "unknown_lot":
				b.lot = 0
			case "no_engine":
				d.eng = nil
			case "no_broker":
				d.br = nil
			case "invalid_side":
				body = `{"ticker":"SBER","side":"reverse","qty":10}`
			case "short_disabled":
				body = `{"ticker":"SBER","side":"short","qty":10}`
			case "canceled":
				cancel()
			}
			before := rk.State()
			defer func() {
				if b.buys != 0 || b.sells != 0 || b.cancels != 0 || rk.State() != before {
					t.Error("advisory precheck changed orders or risk state")
				}
				if recovered := recover(); recovered != nil {
					t.Errorf("unavailable precheck panicked: %v", recovered)
				}
			}()
			value, err := d.agentPrecheckBody(ctx, []byte(body))
			if kind == "canceled" {
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("canceled precheck did not return cancellation: %v %v", value, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			out := value.(map[string]any)
			allowed := kind == "allowed_qty" || kind == "allowed_budget"
			if out["ok"] != allowed {
				t.Fatalf("precheck contradicts known eligibility: %+v", out)
			}
			if allowed && out["suggestedQty"] != 10 {
				t.Fatal("hand-calculated one-lot quantity differs", out)
			}
			if !allowed && len(out["reasons"].([]string)) == 0 {
				t.Fatal("refusal has no explanation", out)
			}
		})
	}
}

func TestAgentPrecheckHTTPDoesNotContradictRiskRefusal(t *testing.T) {
	b := &agentPrecheckBroker{fakeBroker: fakeBroker{balance: 1000}, lot: 10}
	cfg := risk.DefaultConfig()
	cfg.TradeOnGap = true
	rk := risk.New(cfg)
	rk.Update(100000, time.Now())
	rk.Update(94000, time.Now())
	d := &dashboard{br: b, eng: NewEngine(EngineConfig{}, b, nil, rk, execution.CostModel{}, false), quotes: []Quote{{Ticker: "SBER", Price: 100}}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/agent/precheck", strings.NewReader(`{"ticker":"SBER","side":"buy","qty":10}`))
	r.Header.Set("Content-Type", "application/json")
	wrapBodyPost(d.agentPrecheckBody)(w, r)
	var result map[string]any
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result["ok"] != false {
		t.Fatalf("actual HTTP precheck allowed risk-denied input: %d %s", w.Code, w.Body.String())
	}
	if b.buys != 0 || b.sells != 0 || b.cancels != 0 {
		t.Fatal("HTTP precheck submitted an order")
	}
}

func TestAgentPrecheckUsesEffectivePolicyThresholds(t *testing.T) {
	for _, tc := range []struct {
		name, reason          string
		score, rvol, turnover float64
	}{
		{"qualified", "", .95, 1.5, 200000},
		{"score", "оценка сигнала", .8, 1.5, 200000},
		{"relative volume", "относительный объём", .95, .7, 200000},
		{"turnover", "оборот", .95, 1.5, 50000},
		{"missing market context", "нет свежих данных для действующей политики", .95, 1.5, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &agentPrecheckBroker{fakeBroker: fakeBroker{balance: 100000}, lot: 10}
			cfg := risk.DefaultConfig()
			cfg.TradeOnGap = true
			rk := risk.New(cfg)
			now := time.Now()
			rk.Update(100000, now)
			e := NewEngine(EngineConfig{MinEntryScore: .6, RVOLMin: 1, MinTurnover: 100000}, b, nil, rk, execution.CostModel{}, false)
			e.SetParamProvider(profileProvider(t, true, false))
			q := Quote{Ticker: "SBER", Price: 100, Regime: "тренд", Volatility: 1, Score: tc.score, RVOL: tc.rvol, TurnoverPM: tc.turnover}
			e.rememberPolicyContexts([]Quote{q}, now)
			d := &dashboard{br: b, eng: e, quotes: []Quote{q}}
			before := rk.State()
			value, err := d.agentPrecheckBody(context.Background(), []byte(`{"ticker":"SBER","side":"buy","qty":10}`))
			if err != nil {
				t.Fatal(err)
			}
			got := value.(map[string]any)
			if got["ok"] != (tc.reason == "") || got["executionAuthorized"] != false || got["readOnly"] != true {
				t.Fatalf("precheck contradicts effective policy: %+v", got)
			}
			if tc.reason != "" && (got["entryAdmissionDecision"] != "execution_policy" ||
				!strings.Contains(strings.Join(got["reasons"].([]string), " "), tc.reason)) {
				t.Fatalf("wrong policy refusal: %+v", got)
			}
			if rk.State() != before || len(e.pending) != 0 || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("precheck changed risk or broker state")
			}
		})
	}
}
