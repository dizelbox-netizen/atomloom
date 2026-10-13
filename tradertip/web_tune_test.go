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

	// Табличная переработка (13.10.2026): инструменты — таблица со статус-ячейками,
	// грид/чек — таблицы параметров «найдено vs применено».
	for _, want := range []string{"toolStEnrich", "toolStMine", "toolStRollback", "gridBestParams", "checkParams", "gridApplyStatus"} {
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
	// Ровно MinCellN убыточных сделок одним штампом времени: ужесточение получает
	// ТОЛЬКО точная ячейка (на усиленном темпе следующие сделки ушли бы по
	// иерархии в оси, а тест проверяет откат одного пакета). Мораторий фазы 5
	// временно снижен: тест проверяет механику отката, не порог доказательств.
	oldEvidence := tune.EvidenceMinTrades
	tune.EvidenceMinTrades = tune.MinCellN
	t.Cleanup(func() { tune.EvidenceMinTrades = oldEvidence })
	for i := 0; i < tune.MinCellN; i++ {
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

// TestAutoTuneSimCard — сводка годового прогона (sim-history.json) попадает в
// /api/tune/state и показывается на странице как «По истории (симуляция)».
func TestAutoTuneSimCard(t *testing.T) {
	dataDir := t.TempDir()
	tuneDir := filepath.Join(dataDir, "tune")
	if err := os.MkdirAll(tuneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sum := `{"builtAt":"2026-10-03T12:00:00Z","from":"2025-10-06","to":"2026-09-30","days":240,
		"trades":5200,"pnl":-142000,"pf":0.91,"win":41.2,"maxDD":96000,
		"windowsN":221,"okPct":38,"median":-640,"worstPnl":-31200,"worstPF":0.31}`
	if err := os.WriteFile(filepath.Join(tuneDir, "sim-history.json"), []byte(sum), 0o644); err != nil {
		t.Fatal(err)
	}
	h := loadSimHistory(dataDir)
	if h == nil || h.Trades != 5200 || h.WindowsN != 221 {
		t.Fatalf("сводка не прочитана: %+v", h)
	}

	rr := httptest.NewRecorder()
	d := newDashboard(nil, nil, nil, nil, nil, nil, nil, "test", 5, 60, 30, 20, 5, 0.01, false, true, 0, 0, "127.0.0.1:0")
	d.SetTune(nil, dataDir, tune.Bases{})
	req := httptest.NewRequest("GET", "/api/tune/state", nil)
	d.apiTuneStateHandler(rr, req)
	var resp tuneStateResp
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Sim == nil || resp.Sim.Trades != 5200 || resp.Sim.OkPct != 38 {
		t.Fatalf("sim в state: %+v", resp.Sim)
	}
}

// TestGridFlagArgs — строка флагов для применения ослабляющей конфигурации:
// база (min-score/rvol) относительно текущих флагов + отличия остальных осей.
func TestGridFlagArgs(t *testing.T) {
	c := gridBaseCombo()
	c.MinScore, c.RVOLMin, c.CompGate, c.TrendBars, c.Trailing = 0.5, 0.5, 0, 60, false
	args := gridFlagArgs(c, tune.Bases{MinScore: 0.65, RVOLMin: 0.7, MinTurnover: 20000})
	for _, want := range []string{"--min-score=0.50", "--rvol=0.50", "--composite-gate=0.00", "--trend-filter=60", "--trailing=false"} {
		if !strings.Contains(args, want) {
			t.Fatalf("нет %s в %q", want, args)
		}
	}
	if strings.Contains(args, "--takeprofit") || strings.Contains(args, "--momentum-gate") {
		t.Fatalf("лишние флаги для неизменившихся осей: %q", args)
	}
}

// TestAutoTuneJSReadsLowercaseAPI — ассет auto_tune.js читает поля ответов
// /api/tune/state и /api/tune/journal в том регистре, в котором их отдаёт
// сервер (tuneStateRow/JournalEntry — lowercase-теги). Раньше JS читал
// PascalCase (r.Key/e.Ts/p.N) — блоки «Активные политики» и «Журнал
// изменений» рендерились пустыми, хотя данные приходили.
func TestAutoTuneJSReadsLowercaseAPI(t *testing.T) {
	body, err := assetsFS.ReadFile("webui/assets/auto_tune.js")
	if err != nil {
		t.Fatalf("ассет auto_tune.js: %v", err)
	}
	js := string(body)
	for _, want := range []string{"r.key, r.policy", "p.minScoreSteps", "p.forbidden", "p.lastChange", "e.ts", "e.status", "e.cell"} {
		if !strings.Contains(js, want) {
			t.Fatalf("в auto_tune.js нет чтения поля %q — блоки политик/журнала будут пустыми", want)
		}
	}
	for _, stale := range []string{"r.Key", "r.Policy", "e.Ts", "e.Status", "e.Param", "e.Cell"} {
		if strings.Contains(js, stale) {
			t.Fatalf("в auto_tune.js осталось чтение несуществующего поля %q (API отдаёт lowercase)", stale)
		}
	}
}
