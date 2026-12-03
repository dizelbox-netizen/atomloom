package main

// Тесты страницы «Проактивная торговля» (/proactive) и её API: состояние контура
// (выключен в live), конфиг (дефолты/файл переопределений), A/B-отчёт с
// пересчитанным вердиктом (зеркало verdictAB) и сводка реестра веток.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

// TestProactivePageRenders — GET /proactive: 200, сайдбар подставлен, раздел есть.
func TestProactivePageRenders(t *testing.T) {
	d := &dashboard{}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/proactive", nil)
	d.proactivePageHandler(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /proactive: статус %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "Проактивная торговля") {
		t.Fatal("на странице нет заголовка раздела")
	}
	if strings.Contains(body, "<!--SIDEBAR-->") {
		t.Fatal("маркер сайдбара не подставлен")
	}
	if !strings.Contains(body, `href="/proactive"`) {
		t.Fatal("в навигации страницы нет ссылки на сам раздел")
	}
}

func TestProactiveStateUsesCompletedPlanChecks(t *testing.T) {
	for _, mode := range []string{"soft", "budget", "before-plan", "after-plan", "no-candidate"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			br := &cycleCheckpointBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, account: "fixture"}
			cfg := proactive.DefaultCfg()
			cfg.SoftMode, cfg.SoftSizeMul = true, .75
			cfg.Forbidden = nil
			if mode == "budget" {
				cfg.MaxTradesPerDay = 1
			}
			open := func() *Engine {
				config := EngineConfig{MaxShare: .1, Proactive: proactive.NewIsolated(cfg), ProactiveCfg: &cfg}
				if mode == "after-plan" {
					config.BypassStackMax = 1
				}
				if mode == "before-plan" {
					config.MinEntryScore = 1
				}
				e := newExecutionTestEngine(config, br, broker.NewJournal(""), nil, execution.CostModel{}, false)
				e.SetStatePath(filepath.Join(dir, "engine.json"))
				e.SetManual(true)
				return e
			}
			e := open()
			if mode == "budget" {
				e.cfg.Proactive.BeginSession(behaviorMidnight(time.Now()).Format(time.DateOnly))
				e.cfg.Proactive.OnEntry("IRAO", nil)
			}
			signal := strategy.Buy
			if mode == "no-candidate" {
				signal = strategy.Hold
			}
			e.Cycle(context.Background(), mcExecutionSource{}, mandatoryChoiceIndicator{signal}, []Stock{{Ticker: "FESH"}}, 1, 2, 0, 0)
			state, report := e.cycleStatusSnapshot()
			if state.State != "completed" || report == nil || report.PlanChecks == nil || br.requests != 0 {
				t.Fatalf("missing plan checks from completed cycle: %+v %+v", state, report)
			}
			checks := *report.PlanChecks
			if mode == "no-candidate" || mode == "before-plan" {
				if len(checks) != 0 {
					t.Fatalf("no signal reached the plan: %+v", checks)
				}
			} else {
				if len(checks) != 1 || checks[0].Ticker != "FESH" || checks[0].Direction != 1 {
					t.Fatalf("wrong check identity: %+v", checks)
				}
				if check := checks[0]; mode == "soft" || mode == "after-plan" {
					if !check.Allowed || check.Multiplier != .75 || check.Branch != "" || check.Reason != "" {
						t.Fatalf("soft decision did not reach the report: %+v", check)
					}
				} else if check.Allowed || check.Multiplier != 0 || check.Reason != "лимит сделок дня" {
					t.Fatalf("refusal did not reach the report: %+v", check)
				}
			}
			reopened := open()
			reopened.RestoreState()
			d := &dashboard{eng: reopened, br: br, tuneDataDir: dir}
			w := httptest.NewRecorder()
			d.apiProactiveStateHandler(w, httptest.NewRequest(http.MethodGet, "/api/proactive/state", nil))
			var response proactiveStateResp
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.LastCycle == nil ||
				!response.LastCycle.Restored || !response.LastCycle.CompletedAt.Equal(report.CompletedAt) {
				t.Fatalf("API lost the restored report: %s (%v)", w.Body.String(), err)
			}
			got, err := json.Marshal(response.LastCycle.PlanChecks)
			want, _ := json.Marshal(report.PlanChecks)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("restored plan checks = %s, want %s (%v)", got, want, err)
			}
			if response.LastCycle.Observation == nil ||
				response.LastCycle.Observation.BuySignals != report.Observation.BuySignals {
				t.Fatalf("missing same-cycle signal totals: %+v", response.LastCycle)
			}
			if output := os.Getenv("TRADERTIP_PROACTIVE_CYCLE_FIXTURES"); output != "" {
				if err := os.WriteFile(filepath.Join(output, mode+".json"), w.Body.Bytes(), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "no-candidate" {
				if len(response.LastCycle.Symbols) != 0 {
					t.Fatal("hold-only paper was included in plan outcomes")
				}
				return
			}
			rows := response.LastCycle.Symbols
			if len(rows) != 1 || rows[0].Ticker != "FESH" || rows[0].CountedBuy == nil || !*rows[0].CountedBuy {
				t.Fatalf("missing same-cycle decision for FESH: %+v", rows)
			}
			if mode == "soft" && (len(rows[0].Execution) != 1 || rows[0].Execution[0].Outcome != "proposal_published") {
				t.Fatalf("test expected a proposal after the plan: %+v", rows[0])
			}
			if got := rows[0].Rejections; mode == "after-plan" &&
				(len(got) != 1 || got[0].Gate != "стек-обходов" || len(rows[0].Execution) != 0) {
				t.Fatalf("test expected a veto after plan approval: %+v", rows[0])
			}
			if got := rows[0].Rejections; mode == "before-plan" &&
				(len(got) != 1 || got[0].Gate != "min-score" || len(rows[0].Execution) != 0) {
				t.Fatalf("test expected a veto before plan was reached: %+v", rows[0])
			}
		})
	}
}

// TestAPIProactiveStateEmpty — без файлов данных: контур выключен, конфиг — дефолты,
// A/B-отчёта и реестра нет (карточки честно сообщают об этом).
func TestAPIProactiveStateEmpty(t *testing.T) {
	d := &dashboard{tuneDataDir: t.TempDir()}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/proactive/state", nil)
	d.apiProactiveStateHandler(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("статус %d: %s", w.Code, w.Body.String())
	}
	var resp proactiveStateResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Live.Connected {
		t.Fatal("контур не подключён к движку — connected должно быть false")
	}
	if resp.Live.Note == "" {
		t.Fatal("пусто объяснение состояния контура")
	}
	if resp.CfgFile {
		t.Fatal("файла proactive.json нет — cfgFile должно быть false")
	}
	if resp.Cfg.BranchCap != proactive.DefaultCfg().BranchCap {
		t.Fatalf("конфиг не дефолтный: branch_cap %d", resp.Cfg.BranchCap)
	}
	if resp.AB != nil || resp.Registry != nil {
		t.Fatal("без файлов данных AB/Registry должны быть nil")
	}
}

// TestAPIProactiveStateFull — с A/B-отчётом и реестром веток на диске: вердикт
// пересчитывается из окон, реестр агрегируется по веткам.
func TestAPIProactiveStateFull(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tune"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "proactive"), 0o755); err != nil {
		t.Fatal(err)
	}
	rep := proactiveABReport{Windows: []abWin{
		{Start: "2026-09-20", End: "2026-10-07",
			A: abRun{Trades: 100, PnL: -1000, Expect: -10, PF: 0.5},
			B: abRun{Trades: 90, PnL: -810, Expect: -9, PF: 0.6,
				Rejected: 50, RejPL: -600, RejExpect: -12, FullN: 5, FullPL: 100, SoftN: 85, SoftPL: -1000}},
		{Start: "2026-09-15", End: "2026-10-02",
			A: abRun{Trades: 100, PnL: -2000, Expect: -20, PF: 0.4},
			B: abRun{Trades: 90, PnL: -900, Expect: -10, PF: 0.5,
				Rejected: 60, RejPL: -1200, RejExpect: -20, FullN: 5, FullPL: 100, SoftN: 85, SoftPL: -1000}},
		{Start: "2026-09-08", End: "2026-09-27",
			A: abRun{Trades: 100, PnL: -3000, Expect: -30, PF: 0.3},
			B: abRun{Trades: 90, PnL: -900, Expect: -10, PF: 0.6,
				Rejected: 70, RejPL: -2100, RejExpect: -30, FullN: 5, FullPL: 100, SoftN: 85, SoftPL: -1000}},
	}, Cfg: proactive.DefaultCfg()}
	b, _ := json.Marshal(rep)
	if err := os.WriteFile(filepath.Join(dir, "tune", "proactive-ab.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	reg := strings.Join([]string{
		`{"date":"2026-09-21","ticker":"VTBR","branch":"VTBR|vwapBounce","kind":"vwapBounce","dir":1,"pnl":-1749.3}`,
		`{"date":"2026-09-24","ticker":"VTBR","branch":"VTBR|vwapBounce","kind":"vwapBounce","dir":1,"pnl":250.5}`,
		`{"date":"2026-09-29","ticker":"T","branch":"T|breakoutHigh","kind":"breakoutHigh","dir":1,"pnl":-1934.3}`,
		"",
	}, "\n")
	if err := os.MkdirAll(filepath.Join(dir, "fixture-account", "proactive"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fixture-account", "proactive", "branches.jsonl"), []byte(reg), 0o644); err != nil {
		t.Fatal(err)
	}

	d := &dashboard{tuneDataDir: dir, account: "fixture-account"}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/proactive/state", nil)
	d.apiProactiveStateHandler(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("статус %d: %s", w.Code, w.Body.String())
	}
	var resp proactiveStateResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.AB == nil || len(resp.AB.Windows) != 3 {
		t.Fatalf("AB-отчёт не прочитан: %+v", resp.AB)
	}
	v := resp.AB.Verdict
	if v.Windows != 3 || v.Better != 3 || !v.GatePassed {
		t.Fatalf("вердикт неверен: %+v", v)
	}
	// Контрфактика отклонённых хуже одобренных (−12/−20/−30 против −9/−10/−10)
	// — «отклонённые хуже разрешённых» = да (жёсткий режим поддержан данными).
	if v.RejWindows != 3 || v.RejWorse == nil || !*v.RejWorse {
		t.Fatalf("часть C (жёсткий режим) неверна: %+v", v)
	}
	// Мягкий режим дефолтного конфига: FullN/SoftN = 5/85 ≥ 5 — дискриминация
	// проверяется; полноразмерные (+100/5=+20) лучше урезанных (−1000/85) → ок.
	if v.DiscChecked != 3 || v.DiscOK == nil || !*v.DiscOK || v.NoFull {
		t.Fatalf("дискриминация размера неверна: %+v", v)
	}
	if resp.Registry == nil || resp.Registry.Lines != 3 || resp.Registry.Trades != 3 {
		t.Fatalf("реестр не прочитан: %+v", resp.Registry)
	}
	if len(resp.Registry.Branches) != 2 {
		t.Fatalf("агрегация по веткам неверна: %+v", resp.Registry.Branches)
	}
	// P/L агрегата ветки: −1749.3 + 250.5 = −1498.8.
	found := false
	for _, br := range resp.Registry.Branches {
		if br.Ticker == "VTBR" && br.Kind == "vwapBounce" {
			found = true
			if br.Trades != 2 || (br.PnL > -1498.8 || br.PnL > -1498.79) {
				t.Fatalf("агрегат VTBR|vwapBounce неверен: %+v", br)
			}
		}
	}
	if !found {
		t.Fatal("ветка VTBR|vwapBounce не найдена в агрегате")
	}
	// Последние события — новые сверху.
	if resp.Registry.Recent[0].Ticker != "T" {
		t.Fatalf("порядок последних событий неверен: %+v", resp.Registry.Recent)
	}
}

// TestProactiveVerdictGateFails — гейт шага 4 не пройден, если B лучше A
// меньше чем на 2 окнах; контрфактика отклонённых лучше одобренных — отказ.
func TestProactiveVerdictGateFails(t *testing.T) {
	rows := []abWin{
		{A: abRun{Expect: -10}, B: abRun{Expect: -5, Rejected: 10, RejPL: 100, RejExpect: 10}},
		{A: abRun{Expect: -10}, B: abRun{Expect: -20}},
	}
	v := proactiveVerdictOf(rows, false)
	if v.Better != 1 || v.GatePassed {
		t.Fatalf("гейт должен быть НЕ пройден: %+v", v)
	}
	if v.RejWindows != 1 || v.RejWorse == nil || *v.RejWorse {
		t.Fatalf("жёсткий режим: отклонённые лучше разрешённых — rejWorse должно быть false: %+v", v)
	}
	if v.SoftMode || v.NoFull {
		t.Fatalf("мягкий режим не включён — NoFull не должно выставляться: %+v", v)
	}
	// Мягкий режим без полноразмерных входов: NoFull.
	v2 := proactiveVerdictOf([]abWin{{A: abRun{Expect: -1}, B: abRun{Expect: -2, FullN: 0, SoftN: 9}}}, true)
	if !v2.NoFull || v2.DiscChecked != 0 || v2.DiscOK != nil {
		t.Fatalf("мягкий режим без полноразмерных входов: %+v", v2)
	}
}

// TestProactiveCfgForPageOverride — файл-переопределение накладывается на
// дефолты; битый JSON откатывается к дефолтам.
func TestProactiveCfgForPage(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "tune"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tune", "proactive.json")
	if err := os.WriteFile(path, []byte(`{"branch_cap":9,"registry_path":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, ok := proactiveCfgForPage(dir)
	if !ok || cfg.BranchCap != 9 || cfg.RegistryPath != "x" {
		t.Fatalf("переопределение не применено: ok=%v cfg=%+v", ok, cfg)
	}
	// Некорректный файл — дефолты.
	if err := os.WriteFile(path, []byte("{oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg2, ok2 := proactiveCfgForPage(dir)
	if ok2 || cfg2.BranchCap != proactive.DefaultCfg().BranchCap {
		t.Fatalf("битый файл должен давать дефолты: ok=%v cfg=%+v", ok2, cfg2)
	}
}

// TestProactiveBranchMineFlow — майнинг правил ведения через веб: POST
// /api/tune/branchmine пишет отчёт, GET /api/proactive/state отдаёт блок
// branch, страница содержит разметку блока.
func TestProactiveBranchMineFlow(t *testing.T) {
	d, _ := tuneTestDashboard(t)
	srv := httptest.NewServer(d.handler())
	defer srv.Close()

	// Минимальный обогащённый архив (одна сделка без минуток — все пропущены).
	enr := filepath.Join(d.tuneDataDir, "tune", "enriched", "test")
	if err := os.MkdirAll(enr, 0o755); err != nil {
		t.Fatal(err)
	}
	day := `[{"id":"t1","ticker":"TEST","qty":1,"entryPrice":100,"exitPrice":100.5,"entryTime":"2026-10-13T10:00:00+03:00","exitTime":"2026-10-13T10:10:00+03:00"}]`
	if err := os.WriteFile(filepath.Join(enr, "2026-10-13.json"), []byte(day), 0o644); err != nil {
		t.Fatal(err)
	}

	resp, err := http.Post(srv.URL+"/api/tune/branchmine", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}
	if !strings.Contains(out.Text, "Ведение по ветвям") {
		t.Fatalf("в тексте нет заголовка отчёта: %q", out.Text[:min(120, len(out.Text))])
	}
	if _, err := os.Stat(filepath.Join(d.tuneDataDir, "tune", "branch-manage.json")); err != nil {
		t.Fatalf("отчёт не сохранён: %v", err)
	}

	resp2, err := http.Get(srv.URL + "/api/proactive/state")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	var st struct {
		Branch *proactive.BranchMinReport `json:"branch"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	if st.Branch == nil {
		t.Fatal("в состоянии /api/proactive/state нет блока branch")
	}

	resp3, err := http.Get(srv.URL + "/proactive")
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	body := new(bytes.Buffer)
	if _, err := body.ReadFrom(resp3.Body); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sec-branch", "branchBody", "branchBuckets"} {
		if !strings.Contains(body.String(), want) {
			t.Fatalf("на странице нет %q", want)
		}
	}
}
