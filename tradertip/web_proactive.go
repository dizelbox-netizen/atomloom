package main

// Read-only proactive diagnostics: actual controller configuration, separately
// observed settings file, historical research reports, and unverified outcomes.
// A research draft is not consumed as executable configuration. Missing,
// invalid and unapplied settings are distinct; none grants trading authority.

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

//go:embed webui/proactive.html
var proactiveHTML string

// proactivePageHandler — GET /proactive: страница состояния проактивного контура.
func (d *dashboard) proactivePageHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(d.renderPage(proactiveHTML)))
}

// proactiveDataDirOr — каталог данных страницы: каталог самонастройки
// (d.tuneDataDir из SetTune), иначе «data».
func (d *dashboard) proactiveDataDirOr() string {
	if d.tuneDataDir != "" {
		return d.tuneDataDir
	}
	return "data"
}

// proactiveLiveState — состояние контура в живой торговле.
type proactiveLiveState struct {
	Budget       *proactive.BudgetState `json:"budget,omitempty"`
	BudgetReason string                 `json:"budgetReason,omitempty"`
	Connected    bool                   `json:"connected"` // Controller подключён к движку (флаг --proactive)
	Note         string                 `json:"note"`      // объяснение состояния
	// Live-счётчики контролёра с момента старта движка (Connected=true).
	Approved int            `json:"approved,omitempty"`
	Soft     int            `json:"soft,omitempty"` // из них — вне веток (мягкий режим)
	Rejected int            `json:"rejected,omitempty"`
	Reasons  map[string]int `json:"reasons,omitempty"`
	MCRun    int            `json:"mcRun,omitempty"`
}

// Read the current budget without rolling the controller's accounting forward.
func proactiveBudgetForDisplay(eng *Engine, now time.Time) (*proactive.BudgetState, string) {
	if eng == nil || eng.cfg.Proactive == nil {
		return nil, ""
	}
	budget, reason := eng.cfg.Proactive.BudgetStatus()
	today := now.In(risk.MSK).Format(time.DateOnly)
	switch {
	case budget.Date > today:
		return nil, "дата учёта опережает текущую сессию"
	case budget.Date < today:
		return nil, "дневной бюджет за текущую дату ожидает сверки"
	case budget.Validate() != nil:
		return nil, "текущая сессия бюджета ещё не подтверждена"
	}
	return &budget, reason
}

// proactiveVerdict — вердикт последнего A/B (зеркало verdictAB из
// tune_proactive_ab.go, пересчитывается из окон отчёта: CLI вердикт в файл не пишет).
type proactiveVerdict struct {
	Windows     int   `json:"windows"`            // окон в отчёте
	Better      int   `json:"better"`             // окон, где B лучше A по ожиданию ₽/сделку
	GatePassed  bool  `json:"gatePassed"`         // гейт шага 4: better ≥ 2
	SoftMode    bool  `json:"softMode"`           // контур работал в мягком режиме
	RejWindows  int   `json:"rejWindows"`         // окон с отклонёнными кандидатами
	RejWorse    *bool `json:"rejWorse,omitempty"` // жёсткий режим: контрфактика отклонённых хуже одобренных
	DiscChecked int   `json:"discChecked"`        // окон с выборкой Full/Soft ≥ 5 сделок
	DiscOK      *bool `json:"discOk,omitempty"`   // мягкий режим: полноразмерные не хуже урезанных
	NoFull      bool  `json:"noFull"`             // полноразмерных входов нет — контур работает троттлингом
}

// proactiveABReport — последний A/B-отчёт (data/tune/proactive-ab.json) +
// вердикт из его окон (abWin/abRun — общий тип с A/B-раннером tune_proactive_ab.go).
type proactiveABReport struct {
	Windows []abWin          `json:"windows"`
	Cfg     proactive.Cfg    `json:"config"`
	Verdict proactiveVerdict `json:"verdict"`
	BuiltAt string           `json:"builtAt"` // mtime файла отчёта
}

// proactiveBranchAgg — агрегат реестра по ветке (тикер × тип ветки).
type proactiveBranchAgg struct {
	Dir    int     `json:"dir"`
	Ticker string  `json:"ticker"`
	Kind   string  `json:"kind"`
	Trades int     `json:"trades"`
	PnL    float64 `json:"pnl"`
	Last   string  `json:"lastDate"`
}

// proactiveRegistry — сводка персистентного реестра веток (branches.jsonl).
type proactiveRegistry struct {
	Lines    int                  `json:"lines"`  // записей в реестре
	Trades   int                  `json:"trades"` // сделок, проведённых через ветки
	PnL      float64              `json:"pnl"`    // суммарный P/L этих сделок
	Branches []proactiveBranchAgg `json:"branches"`
	Recent   []proactiveRegLine   `json:"recent"` // последние события (новые сверху)
}

// proactiveRegLine — строка реестра (зеркало unexported proactive.regLine).
type proactiveRegLine struct {
	Date   string  `json:"date"`
	Ticker string  `json:"ticker"`
	Branch string  `json:"branch"`
	Kind   string  `json:"kind"`
	Dir    int     `json:"dir"`
	PnL    float64 `json:"pnl"`
}

// proactiveStateResp — ответ GET /api/proactive/state: всё, что рисует страница.
type proactiveStateResp struct {
	Observation      *componentActivity         `json:"observation,omitempty"`
	LastCycle        *proactiveCycleState       `json:"lastCycle,omitempty"`
	RegistryEvidence proactive.RegistryHistory  `json:"registryEvidence"`
	RegistrySource   string                     `json:"registrySource"`
	CfgSource        string                     `json:"cfgSource"` // runtime_controller, file or defaults
	CfgEvidence      proactive.SettingsEvidence `json:"cfgEvidence"`
	CfgAvailable     bool                       `json:"cfgAvailable"`
	CfgRuntimeSHA256 *string                    `json:"cfgRuntimeSHA256"`
	Live             proactiveLiveState         `json:"live"`
	Cfg              *proactive.Cfg             `json:"cfg"`
	CfgFile          bool                       `json:"cfgFile"` // есть переопределения в proactive.json
	AB               *proactiveABReport         `json:"ab,omitempty"`
	Registry         *proactiveRegistry         `json:"registry,omitempty"`
	// Branch — отчёт майнинга правил ведения позиции по ветвям
	// (data/tune/branch-manage.json; nil — майнинг ещё не запускался).
	Branch *proactive.BranchMinReport `json:"branch,omitempty"`
}

type proactiveCycleState struct {
	CompletedAt time.Time             `json:"completedAt"`
	Restored    bool                  `json:"restored,omitempty"`
	PlanChecks  *[]cyclePlanCheck     `json:"planChecks,omitempty"`
	Observation *cycleObservation     `json:"observation,omitempty"`
	Symbols     []cycleSymbolDecision `json:"symbols"`
}

func proactiveCycleForDisplay(report *cycleDecisionReport) *proactiveCycleState {
	view := &proactiveCycleState{
		CompletedAt: report.CompletedAt, Restored: report.Restored, PlanChecks: report.PlanChecks,
		Observation: report.Observation, Symbols: []cycleSymbolDecision{},
	}
	checked := make(map[string]bool)
	if report.PlanChecks != nil {
		for _, check := range *report.PlanChecks {
			checked[check.Ticker] = true
		}
	}
	for _, row := range report.Symbols {
		countedBuy := row.AdjustedSignal == strategy.Buy && row.InputsIssue == ""
		if row.CountedBuy != nil {
			countedBuy = *row.CountedBuy
		}
		if !countedBuy && !checked[row.Ticker] {
			continue
		}
		row.MarketBars, row.FreshM5ExpiredAt, row.AIComponents = nil, nil, nil
		view.Symbols = append(view.Symbols, row)
	}
	return view
}

// apiProactiveStateHandler — GET /api/proactive/state.
func (d *dashboard) apiProactiveStateHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET required", 405)
		return
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "proactive state accepts no parameters", 400)
		return
	}
	resp := proactiveStateResp{Observation: d.sandboxObservers.activity("proactive")}
	if _, last := d.eng.cycleStatusSnapshot(); last != nil {
		resp.LastCycle = proactiveCycleForDisplay(last)
	}
	dir := d.proactiveDataDirOr()
	settings, settingsErr := proactive.LoadSettings(filepath.Join(dir, "tune", "proactive.json"), false)
	resp.CfgEvidence = settings.Evidence
	resp.CfgAvailable = settingsErr == nil
	if settingsErr == nil {
		cfg := settings.Config
		resp.Cfg = &cfg
	}
	resp.CfgFile = settings.Evidence.Status == "LOADED"
	resp.CfgSource = "unavailable"
	if settingsErr == nil {
		resp.CfgSource = "defaults"
	}
	if resp.CfgFile {
		resp.CfgSource = "file"
	}
	switch {
	case d.proactiveStartupIssue != "":
		resp.Cfg, resp.CfgAvailable, resp.CfgSource = nil, false, "unavailable"
		resp.Live = proactiveLiveState{Connected: false, Note: "Проактивный модуль не подключён: настройки при запуске требуют проверки (" + d.proactiveStartupIssue + "). Новые входы заблокированы независимым контуром; проверенные сокращения позиций доступны. Изменение файла не снимает блокировку текущего процесса."}
	case d.eng != nil && d.eng.cfg.Proactive != nil:
		currentCfg := d.eng.cfg.Proactive.Config()
		resp.Cfg = &currentCfg
		resp.CfgSource = "runtime_controller"
		encoded, err := proactive.RuntimeNativeConfigArtifact(currentCfg)
		resp.CfgAvailable = err == nil
		if err == nil {
			sum := sha256.Sum256(encoded)
			id := hex.EncodeToString(sum[:])
			resp.CfgRuntimeSHA256 = &id
		} else {
			resp.Cfg = nil
			resp.CfgSource = "unavailable"
		}
		st := d.eng.cfg.Proactive.Stats()
		budget, budgetReason := proactiveBudgetForDisplay(d.eng, time.Now())
		resp.Live = proactiveLiveState{
			Budget:       budget,
			BudgetReason: budgetReason,
			Connected:    true,
			Approved:     st.Approved,
			Soft:         st.ApprovedSoft,
			Rejected:     st.Rejected,
			Reasons:      st.Reasons,
			MCRun:        st.MCRun,
			Note: "Контур «план сессии» ВКЛЮЧЕН (флаг --proactive): filter_by_plan на каждом " +
				fmt.Sprintf("кандидате входа, мягкая подстройка размера (вне веток ×%.2f), ", currentCfg.SoftSizeMul) +
				"риск-бюджет дня, exit-правила веток (флет-выход, всплеск объёма против позиции), " +
				"MC-гейт. Счётчики — с момента старта движка; история срабатываний — реестр веток.",
		}
	case d.eng != nil:
		resp.Live = proactiveLiveState{
			Connected: false,
			Note: "Движок работает БЕЗ проактивного контура (флаг --proactive выключен): " +
				"контролёр «план сессии» и правила ведения позиции (S2) не подключены. " +
				"Исторические отчёты ниже описывают отдельные исследования и не подтверждают " +
				"прибыльность текущей сборки. Подключение модуля не выдаёт торговый допуск.",
		}
	default:
		resp.Live = proactiveLiveState{
			Connected: false,
			Note: "Движок не запущен (--trade без активного цикла); конфигурация контура — ниже. " +
				"Включение контура и правил — один флаг --proactive при старте движка.",
		}
	}
	resp.AB = loadProactiveABReport(dir)
	resp.RegistryEvidence, resp.RegistrySource = d.proactiveRegistryHistory()
	resp.Registry = registryForPage(resp.RegistryEvidence)
	resp.Branch = loadBranchManage(dir)
	_ = json.NewEncoder(w).Encode(resp)
}

// proactiveCfgForPage — конфиг контура для страницы: встроенные дефолты,
// поверх которых применяются только ключи, реально присутствующие в
// data/tune/proactive.json (частичный файл не затирает дефолты нулями).
func proactiveCfgForPage(dataDir string) (proactive.Cfg, bool) {
	return proactive.LoadCfgOverlay(filepath.Join(dataDir, "tune", "proactive.json"))
}

// loadProactiveABReport — последний A/B-отчёт с диска (nil — прогонов не было).
func loadProactiveABReport(dataDir string) *proactiveABReport {
	path := filepath.Join(dataDir, "tune", "proactive-ab.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var rep proactiveABReport
	if json.Unmarshal(b, &rep) != nil {
		return nil
	}
	rep.Verdict = proactiveVerdictOf(rep.Windows, rep.Cfg.SoftMode)
	if st, err := os.Stat(path); err == nil {
		rep.BuiltAt = st.ModTime().Format("02.01.2006 15:04")
	}
	return &rep
}

// proactiveVerdictOf — пересчёт вердикта из окон (зеркало verdictAB):
// гейт шага 4 — B лучше A по ожиданию минимум на 2 окнах; часть C —
// контрфактика отклонённых (жёсткий режим) и дискриминация размера (мягкий).
func proactiveVerdictOf(rows []abWin, soft bool) proactiveVerdict {
	v := proactiveVerdict{Windows: len(rows), SoftMode: soft}
	for _, w := range rows {
		if w.B.Expect > w.A.Expect {
			v.Better++
		}
	}
	v.GatePassed = v.Better >= 2
	// Жёсткий режим: «контрфактические сделки, которые контур отклонил, в сумме
	// дали бы хуже, чем одобренные» (ТЗ Часть C).
	rejWorse := true
	for _, w := range rows {
		if w.B.Rejected == 0 {
			continue
		}
		v.RejWindows++
		if w.B.RejExpect >= w.B.Expect {
			rejWorse = false
		}
	}
	if v.RejWindows > 0 {
		v.RejWorse = &rejWorse
	}
	// Мягкий режим: контур урезает размер именно худшим сделкам — ожидание
	// полноразмерных входов не ниже ожидания урезанных (выборки ≥ 5 сделок).
	discOK := true
	for _, w := range rows {
		if w.B.FullN >= 5 && w.B.SoftN >= 5 {
			v.DiscChecked++
			if w.B.FullPL/float64(w.B.FullN) < w.B.SoftPL/float64(w.B.SoftN) {
				discOK = false
			}
		}
	}
	if v.DiscChecked > 0 {
		v.DiscOK = &discOK
	}
	v.NoFull = soft && v.DiscChecked == 0
	return v
}

// loadProactiveRegistry — сводка персистентного реестра веток (nil — реестра нет):
// агрегат сделок по веткам + последние события.
func registryForPage(history proactive.RegistryHistory) *proactiveRegistry {
	if !history.Available || history.Rows == nil || history.PnL == nil {
		return nil
	}
	reg := &proactiveRegistry{Lines: *history.Rows, Trades: *history.Rows, PnL: *history.PnL,
		Branches: []proactiveBranchAgg{}, Recent: []proactiveRegLine{}}
	for _, g := range history.Groups {
		reg.Branches = append(reg.Branches, proactiveBranchAgg{Ticker: g.Ticker, Kind: g.Kind,
			Dir: g.Dir, Trades: g.Rows, PnL: g.PnL, Last: g.LastDate})
	}
	for _, row := range history.Recent {
		reg.Recent = append(reg.Recent, proactiveRegLine(row))
	}
	return reg
}

func loadProactiveRegistry(path string) *proactiveRegistry {
	history, _ := proactive.ReadRegistryHistory(path, time.Now())
	return registryForPage(history)
}

// Only a connected controller or the explicitly selected account can own this
// observation. Shared data/proactive and file-config registry_path are not fallbacks.
func (d *dashboard) proactiveRegistryHistory() (proactive.RegistryHistory, string) {
	if d.eng != nil && d.eng.cfg.Proactive != nil {
		history, _ := d.eng.cfg.Proactive.RegistryHistory()
		return history, "runtime_controller"
	}
	if d.account != "" {
		root := filepath.Join(d.proactiveDataDirOr(), sanitizeAccount(d.account))
		if d.tr != nil {
			if filepath.Base(d.tr.Dir()) != sanitizeAccount(d.account) {
				history, _ := proactive.ReadRegistryHistory("", time.Now())
				history.Status, history.Reason = "ACCOUNT_UNAVAILABLE", "STORE_ACCOUNT_MISMATCH"
				return history, "unavailable"
			}
			root = d.tr.Dir()
		}
		history, _ := proactive.ReadRegistryHistory(filepath.Join(root, "proactive/branches.jsonl"), time.Now())
		return history, "selected_account"
	}
	history, _ := proactive.ReadRegistryHistory("", time.Now())
	history.Status, history.Reason = "ACCOUNT_UNAVAILABLE", "NO_SELECTED_ACCOUNT"
	return history, "unavailable"
}

// jsonLines — строки JSONL без хвостовых переводов (файл реестра маленький).
func jsonLines(b []byte) [][]byte {
	var out [][]byte
	for _, ln := range splitByteLines(b) {
		// обрезаем пробелы по краям строки
		for len(ln) > 0 && (ln[0] == ' ' || ln[0] == '\t' || ln[0] == '\r') {
			ln = ln[1:]
		}
		for len(ln) > 0 && (ln[len(ln)-1] == ' ' || ln[len(ln)-1] == '\t' || ln[len(ln)-1] == '\r') {
			ln = ln[:len(ln)-1]
		}
		if len(ln) > 0 {
			out = append(out, ln)
		}
	}
	return out
}

// splitByteLines — разрез по '\n' (аналог strings.Split без аллокаций строки).
func splitByteLines(b []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' {
			out = append(out, b[start:i])
			start = i + 1
		}
	}
	if start < len(b) {
		out = append(out, b[start:])
	}
	return out
}
