package main

// Файл web_proactive.go — страница «Проактивная торговля» (/proactive) и её API:
// текущее состояние проактивного контура (план сессии B1 + ветки уровней B2 +
// мягкий режим + B5 Монте-Карло, internal/proactive) без заглядывания в консоль.
//
// ЖИВАЯ ИНТЕГРАЦИЯ (14.10.2026): контролёр подключён к движку тем же флагом
// --proactive, что и правила «ведения по ветвям» — filter_by_plan на каждом
// кандидате входа в decide(), мягкая подстройка размера, риск-бюджет дня,
// MC-гейт, exit-правила веток (флет-выход, всплеск объёма против позиции),
// реестр веток аккаунта. Страница показывает статус (вкл/выкл) и live-счётчики.
// Дисциплина та же: по A/B-замеру контур — редукция риска, а не отбор
// (контрфактика отклонённых в среднем НЕ хуже одобренных), поэтому дефолт —
// выкл; решение о работе контура — за флагом и paper-фазой. Страница честно
// показывает это состояние и всё накопленное по модулю:
//   - конфигурация контура (data/tune/proactive.json поверх встроенных дефолтов);
//   - последний A/B-отчёт (data/tune/proactive-ab.json): walk-forward окна,
//     метрики A (без контура) против B (с контуром), контрфактика отклонённых,
//     вердикт (гейт шага 4 + часть C), пересчитанный из окон отчёта;
//   - персистентный реестр веток (data/proactive/branches.jsonl): сделки по
//     веткам с P/L.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"

	"tradertip/internal/proactive"
)

//go:embed webui/proactive.html
var proactiveHTML string

// proactivePageHandler — GET /proactive: страница состояния проактивного контура.
func (d *dashboard) proactivePageHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(pageWithSidebar(proactiveHTML)))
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
	Connected bool   `json:"connected"` // Controller подключён к движку (флаг --proactive)
	Note      string `json:"note"`      // объяснение состояния
	// Live-счётчики контролёра с момента старта движка (Connected=true).
	Approved int            `json:"approved,omitempty"`
	Soft     int            `json:"soft,omitempty"` // из них — вне веток (мягкий режим)
	Rejected int            `json:"rejected,omitempty"`
	Reasons  map[string]int `json:"reasons,omitempty"`
	MCRun    int            `json:"mcRun,omitempty"`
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
	Live     proactiveLiveState `json:"live"`
	Cfg      proactive.Cfg      `json:"cfg"`
	CfgFile  bool               `json:"cfgFile"` // есть переопределения в proactive.json
	AB       *proactiveABReport `json:"ab,omitempty"`
	Registry *proactiveRegistry `json:"registry,omitempty"`
	// Branch — отчёт майнинга правил ведения позиции по ветвям
	// (data/tune/branch-manage.json; nil — майнинг ещё не запускался).
	Branch *proactive.BranchMinReport `json:"branch,omitempty"`
}

// apiProactiveStateHandler — GET /api/proactive/state.
func (d *dashboard) apiProactiveStateHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	resp := proactiveStateResp{}
	dir := d.proactiveDataDirOr()
	resp.Cfg, resp.CfgFile = proactiveCfgForPage(dir)
	switch {
	case d.eng != nil && d.eng.cfg.Proactive != nil:
		st := d.eng.cfg.Proactive.Stats()
		resp.Live = proactiveLiveState{
			Connected: true,
			Approved:  st.Approved,
			Soft:      st.ApprovedSoft,
			Rejected:  st.Rejected,
			Reasons:   st.Reasons,
			MCRun:     st.MCRun,
			Note: "Контур «план сессии» ВКЛЮЧЕН (флаг --proactive): filter_by_plan на каждом " +
				fmt.Sprintf("кандидате входа, мягкая подстройка размера (вне веток ×%.2f), ", resp.Cfg.SoftSizeMul) +
				"риск-бюджет дня, exit-правила веток (флет-выход, всплеск объёма против позиции), " +
				"MC-гейт. Счётчики — с момента старта движка; история срабатываний — реестр веток.",
		}
	case d.eng != nil:
		resp.Live = proactiveLiveState{
			Connected: false,
			Note: "Движок работает БЕЗ проактивного контура (флаг --proactive выключен): " +
				"контролёр «план сессии» и правила ведения позиции (S2) молчат. Правило " +
				"S2_scale_out интегрировано в движок (частичная фиксация при «раздаче на пике», " +
				"edge +72 ₽/сделку, 3/3 walk-forward окон) и ждёт paper-фазы. Контур плана дня " +
				"по A/B-замеру — редукция риска, а не отбор; включать или нет — решает флаг --proactive.",
		}
	default:
		resp.Live = proactiveLiveState{
			Connected: false,
			Note: "Движок не запущен (--trade без активного цикла); конфигурация контура — ниже. " +
				"Включение контура и правил — один флаг --proactive при старте движка.",
		}
	}
	resp.AB = loadProactiveABReport(dir)
	resp.Registry = loadProactiveRegistry(filepath.Join(dir, "proactive", "branches.jsonl"))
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
func loadProactiveRegistry(path string) *proactiveRegistry {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var lines []proactiveRegLine
	for _, ln := range jsonLines(b) {
		var l proactiveRegLine
		if json.Unmarshal(ln, &l) == nil && l.Ticker != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return nil
	}
	reg := &proactiveRegistry{Lines: len(lines)}
	agg := map[string]*proactiveBranchAgg{}
	for _, l := range lines {
		reg.Trades++
		reg.PnL += l.PnL
		key := l.Ticker + "|" + l.Kind
		a := agg[key]
		if a == nil {
			a = &proactiveBranchAgg{Ticker: l.Ticker, Kind: l.Kind}
			agg[key] = a
		}
		a.Trades++
		a.PnL += l.PnL
		if l.Date > a.Last {
			a.Last = l.Date
		}
	}
	for _, a := range agg {
		reg.Branches = append(reg.Branches, *a)
	}
	sort.Slice(reg.Branches, func(i, j int) bool {
		if reg.Branches[i].Trades != reg.Branches[j].Trades {
			return reg.Branches[i].Trades > reg.Branches[j].Trades
		}
		return reg.Branches[i].PnL > reg.Branches[j].PnL
	})
	// Последние события — новые сверху, не больше 30.
	const recentMax = 30
	if len(lines) > recentMax {
		lines = lines[len(lines)-recentMax:]
	}
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	reg.Recent = lines
	return reg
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
