package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func providerNoticeCandles() []moex.Candle {
	end := time.Now().UTC().Truncate(5 * time.Minute)
	rows := make([]moex.Candle, 80)
	for i := range rows {
		rows[i] = moex.Candle{Begin: end.Add(time.Duration(i-80) * 5 * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 1000}
	}
	return rows
}

func TestProviderNoticeQuoteConsumesOneProviderObservation(t *testing.T) {
	for _, mtf := range []bool{false, true} {
		for _, name := range []string{strategy.AIStrategyName, strategy.AIProgName, strategy.AI2StrategyName, strategy.AI2ProgName} {
			t.Run(name+map[bool]string{false: "/single", true: "/mtf"}[mtf], func(t *testing.T) {
				set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{name: true}})
				calls := 0
				callback := func(string) strategy.Result {
					calls++
					if calls == 1 {
						return strategy.Result{Name: name, Signal: strategy.Buy, Score: .6, Fired: true, TP: 102, SL: 98}
					}
					return strategy.Result{Name: name, Signal: strategy.Hold}
				}
				switch name {
				case strategy.AIStrategyName:
					set.SetAISignal(callback)
				case strategy.AIProgName:
					set.SetAIProgSignal(callback)
				case strategy.AI2StrategyName:
					set.SetAI2Signal(callback)
				case strategy.AI2ProgName:
					set.SetAI2ProgSignal(callback)
				}
				bias := strategy.MTFCandles{}
				if mtf {
					bias.M5 = []strategy.Candle{{High: 101, Low: 99, Close: 100, Volume: 1000}}
				}
				q := baseQuote(set, Stock{Ticker: "SBER"}, providerNoticeCandles(), 0, 0, 0, 0, nil, 0, nil, 0, bias)
				if calls != 1 || q.Raw != strategy.Buy || q.Score != .6 || q.StratsMap[name] != .6 || q.Strategy != name || q.TakeProfit != 102 || q.StopLoss != 98 {
					t.Fatalf("one-shot offer lost or inconsistent quote: calls=%d raw=%s score=%v strategy=%s TP=%v SL=%v", calls, q.Raw, q.Score, q.Strategy, q.TakeProfit, q.StopLoss)
				}
			})
		}
	}
}

func providerNoticeQuote(t *testing.T) Quote {
	t.Helper()
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AIStrategyName: true}})
	set.SetAISignal(func(string) strategy.Result { panic("private-provider-notice-marker") })
	q := baseQuote(set, Stock{Ticker: "SBER", Name: "Synthetic SBER"}, providerNoticeCandles(), 0, 0, 0, 0, nil, 0, nil, .01, strategy.MTFCandles{})
	q.Signal = q.Raw
	at := time.Now().UTC()
	q.EntryMarket = &trades.EntryMarketData{BarBegin: at.Add(-5 * time.Minute), ObservedAt: at, IntervalMinutes: 5}
	return q
}

func TestProviderNoticeMarketResponseHasSafeReasonAndStatus(t *testing.T) {
	q := providerNoticeQuote(t)
	d := &dashboard{quotes: []Quote{q}, br: validSnapshotBroker()}
	w := httptest.NewRecorder()
	d.apiMarketHandler(w, httptest.NewRequest(http.MethodGet, "/api/market", nil))
	var result struct {
		Prep []struct {
			Ready, EnterOK bool
			Stage, Reason  string
			ProviderIssues []struct{ Source, Code, Detail string }
		}
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Prep) != 1 {
		t.Fatal("invalid synthetic market response", w.Code, w.Body.String())
	}
	row := result.Prep[0]
	if row.Ready || row.EnterOK || row.Stage != "источник сигнала недоступен" || !strings.Contains(row.Reason, "NO_TRADE") || len(row.ProviderIssues) != 1 || row.ProviderIssues[0].Source != strategy.AIStrategyName || row.ProviderIssues[0].Code != "provider_failure" || row.ProviderIssues[0].Detail == "" || strings.Contains(w.Body.String(), "private-provider-notice-marker") {
		t.Fatal("provider failure disappeared between quote and API", w.Body.String())
	}
	if root := os.Getenv("TRADERTIP_PROVIDER_NOTICE_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "market.json"), w.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProviderNoticeAccountOutageDoesNotClearSourceStatus(t *testing.T) {
	q := providerNoticeQuote(t)
	b := validSnapshotBroker()
	b.snapshotErr = errors.New("synthetic account unavailable")
	d := &dashboard{quotes: []Quote{q}, br: b}
	w := httptest.NewRecorder()
	d.apiMarketHandler(w, httptest.NewRequest(http.MethodGet, "/api/market", nil))
	var result struct {
		AccountAvailable bool
		Prep             []struct {
			Ready, EnterOK bool
			Stage          string
			ProviderIssues []json.RawMessage
		}
	}
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.AccountAvailable || len(result.Prep) != 1 || result.Prep[0].Stage != "счёт не подтверждён" || result.Prep[0].Ready || result.Prep[0].EnterOK || len(result.Prep[0].ProviderIssues) != 1 {
		t.Fatal("account priority or source status lost", w.Body.String())
	}
}

func TestProviderNoticePublishedQuoteOwnsDiagnostics(t *testing.T) {
	q := providerNoticeQuote(t)
	d := &dashboard{quotes: []Quote{q}}
	rows := d.snapshotQuotes()
	field := reflect.ValueOf(&rows[0]).Elem().FieldByName("ProviderIssues")
	if !field.IsValid() || field.Len() != 1 {
		t.Fatal("provider diagnostics not published")
	}
	field.Index(0).FieldByName("Detail").SetString("edited-public-copy")
	raw, err := json.Marshal(d.snapshotQuotes())
	if err != nil || strings.Contains(string(raw), "edited-public-copy") {
		t.Fatal("published diagnostics alias the cached quote", err)
	}
}
