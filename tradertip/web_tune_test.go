package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

// tuneTestDashboard — дашборд с провайдером самонастройки в temp-каталоге.
func tuneTestDashboard(t *testing.T) (*dashboard, *tune.LiveProvider) {
	t.Helper()
	dir := t.TempDir()
	tp, err := tune.NewLiveProvider(dir, tune.ModeObserve, false)
	if err != nil {
		t.Fatal(err)
	}
	tp.SetBases(tune.Bases{MinScore: 0.75, RVOLMin: 0.9, MinTurnover: 20000})
	t.Cleanup(tp.Close)
	eng := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	eng.SetParamProvider(tp)
	d := newDashboard(defaultStocks, nil, nil, nil, nil, nil, eng, "test", 5, 60, 5, 20, 240, 0.01, false, false, 0, 0, "127.0.0.1:0")
	d.SetTune(tp, dir, tune.Bases{MinScore: 0.75, RVOLMin: 0.9, MinTurnover: 20000})
	return d, tp
}

// TestAutoTunePageAndState — страница /auto-tune отдаётся, /api/tune/state
// несёт режим, версию, политики и журнал; без enriched-архива enriched=null.

func TestAutoTunePageAndState(t *testing.T) {
	d, _ := tuneTestDashboard(t)
	srv := httptest.NewServer(d.handler())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/auto-tune")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body := new(bytes.Buffer)
	if _, err := body.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Автонастройка", "btnEnrich", "btnRollback", "policyBody", "journalBody"} {
		if !strings.Contains(body.String(), want) {
			t.Fatalf("на странице нет %q", want)
		}
	}

	resp2, err := http.Get(srv.URL + "/api/tune/state")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	var st tuneStateResp
	if err := json.NewDecoder(resp2.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	if !st.Available || st.Mode != tune.ModeObserve {
		t.Fatalf("состояние неверное: available=%v mode=%q", st.Available, st.Mode)
	}
}

// TestAutoTuneModeSwitchAndRollback — горячее переключение режима из UI и откат
// пакета через API: применённое ужесточение снимается, в журнале — записи.

func TestAutoTuneModeSwitchAndRollback(t *testing.T) {
	d, tp := tuneTestDashboard(t)
	srv := httptest.NewServer(d.handler())
	defer srv.Close()

	// Переключаемся в apply (как из UI) и ужесточаем ячейку бандитом;
	// затем Rollback через API должен снять правило.
	if err := tp.SetMode(tune.ModeApply); err != nil {
		t.Fatal(err)
	}
	bench := tune.EntryCtx{Hour: 16, Regime: "тренд", Turnover: 900000, Vol: 1.0}
	ctx := tune.EntryCtx{Hour: 13, Regime: "боковик", Turnover: 25000, Vol: 0.8}
	for i := 0; i < 20; i++ {
		tp.Observe(bench, tune.Outcome{TradeID: "g", PnL: 100, Win: true}, time.Now())
		tp.Observe(ctx, tune.Outcome{TradeID: "b", PnL: -100, Win: false}, time.Now())
	}
	tbl := tp.SnapshotTable()
	tightened := false
	for _, st := range tbl.Cells {
		if st.MinScoreSteps > 0 || st.Forbidden {
			tightened = true
		}
	}
	if !tightened {
		t.Fatal("бандит должен был ужесточить ячейку в apply-режиме")
	}

	// Откат через API.
	resp, err := http.Post(srv.URL+"/api/tune/rollback", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rollback: %s", resp.Status)
	}
	tbl = tp.SnapshotTable()
	for k, st := range tbl.Cells {
		if st.MinScoreSteps > 0 || st.Forbidden {
			t.Fatalf("после отката правило ячейки %q должно быть снято: %+v", k, st)
		}
	}

	// Переключение режима в observe через API.
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/tune/mode",
		strings.NewReader(`{"mode":"observe"}`))
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if tp.Mode() != tune.ModeObserve {
		t.Fatalf("режим после переключения: %q", tp.Mode())
	}

	// Журнал содержит и применение, и откат, и переключение.
	resp3, err := http.Get(srv.URL + "/api/tune/journal?limit=50")
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	var j struct {
		Journal []tune.JournalEntry `json:"journal"`
	}
	if err := json.NewDecoder(resp3.Body).Decode(&j); err != nil {
		t.Fatal(err)
	}
	var hasApplied, hasRollback, hasUI bool
	for _, e := range j.Journal {
		if e.Status == "applied" && e.Source == "бандит" {
			hasApplied = true
		}
		if e.Status == "rolled-back" {
			hasRollback = true
		}
		if e.Source == "ui" {
			hasUI = true
		}
	}
	if !hasApplied || !hasRollback || !hasUI {
		t.Fatalf("в журнале нет ожидаемых записей: applied=%v rollback=%v ui=%v", hasApplied, hasRollback, hasUI)
	}
}

// TestAutoTuneOfflineTools — офлайн-инструменты через API: отчёты возвращаются
// текстом; без enriched-архива — внятная ошибка с подсказкой.

func TestAutoTuneOfflineTools(t *testing.T) {
	d, _ := tuneTestDashboard(t)
	srv := httptest.NewServer(d.handler())
	defer srv.Close()

	// Без архива — 409 с подсказкой.
	resp, err := http.Post(srv.URL+"/api/tune/report", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "Обогатить") {
		t.Fatalf("без архива ожидали 409 с подсказкой, got %d: %s", resp.StatusCode, body)
	}

	// Готовим обогащённый архив: сырые сделки снимками (snapshot — как из движка).
	dir := d.tuneDataDir
	day := time.Date(2026, 10, 2, 12, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	list := make([]trades.Trade, 0, 25)
	for i := 0; i < 12; i++ {
		list = append(list, trades.Trade{
			ID: "t", Ticker: "SBER", EntryPrice: 100, PnL: -100,
			EntryTime:     day.Add(time.Duration(i) * 10 * time.Minute).Format(time.RFC3339),
			ExitTime:      day.Add(time.Duration(i) * 10 * time.Minute).Add(time.Hour).Format(time.RFC3339),
			ContextSource: "snapshot", Regime: "боковик", EntryTurnover: 500000, Vol: 1.0, Score: 0.8,
		})
	}
	list = append(list, trades.Trade{
		ID: "w", Ticker: "SBER", EntryPrice: 100, PnL: 200,
		EntryTime:     day.Add(6 * time.Hour).Format(time.RFC3339),
		ExitTime:      day.Add(7 * time.Hour).Format(time.RFC3339),
		ContextSource: "snapshot", Regime: "тренд", EntryTurnover: 500000, Vol: 1.0, Score: 0.9,
	})
	out := filepath.Join(dir, "tune", "enriched", "acc", "2026", "10", "02.json")
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(list)
	if err := os.WriteFile(out, data, 0o644); err != nil {
		t.Fatal(err)
	}

	// Атрибуция и метанаблюдатель возвращают текст.
	for _, ep := range []string{"/api/tune/report", "/api/tune/meta", "/api/tune/replay"} {
		r2, err := http.Post(srv.URL+ep, "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		var j struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r2.Body).Decode(&j); err != nil {
			t.Fatalf("%s: %v", ep, err)
		}
		r2.Body.Close()
		if j.Text == "" {
			t.Fatalf("%s вернул пустой текст", ep)
		}
	}
}
