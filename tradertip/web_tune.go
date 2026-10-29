package main

// Файл web_tune.go — страница «Автонастройка» (/auto-tune) и её API: управление
// контуром самонастройки параметров (этапы 1–7 ТЗ) из интерфейса, без ручного
// запуска консольных флагов.
//
// Возможности страницы:
//   - статус контура: режим (off/observe/apply) с горячим переключением,
//     версия профиля, состояние самоокупаемости, канарейка, роллинг-метрики;
//   - таблица активных политик (глобальная линия + ячейки/оси) с подсветкой
//     ужесточений и статистикой бандита;
//   - кнопки офлайн-инструментов: «Обогатить историю» (--tune-enrich),
//     «Атрибуция» (--tune-report), «Реплей адаптера» (--tune-replay),
//     «Подобрать сейчас» (--tune-night), «Сводка недели» (--tune-meta);
//   - журнал изменений (param_journal.jsonl, последние записи);
//   - кнопка «Откатить пакет» (rollback, с подтверждением).
//
// Офлайн-инструменты работают и без провайдера движка (страница тогда создаёт
// их над файлами данных): enriched-архив, таблица tune-live.json.

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"context"
	"strings"
	"tradertip/internal/aistrat"
	"tradertip/internal/proactive"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
	"tradertip/internal/tunehist"
)

//go:embed webui/auto_tune.html
var autoTuneHTML string

// SetTune подключает провайдер самонастройки движка, каталог данных и флаговые
// дефолты (база для офлайн-инструментов). nil-провайдер допустим (страница
// работает в офлайн-режиме: инструменты над файлами, режим из tune-live.json,
// горячее переключение недоступно).
func (d *dashboard) SetTune(tp *tune.LiveProvider, dataDir string, bases tune.Bases) {
	d.tune = tp
	d.tuneDataDir = dataDir
	d.tuneBases = bases
}

// providerBases — фактическая база провайдера (флаги + закреплённое гридом
// ужесточение, переживаемое рестарт); d.tuneBases — только флаговые дефолты.
func (d *dashboard) providerBases() tune.Bases {
	if d.tune != nil {
		if b := d.tune.Bases(); b.MinScore > 0 || b.RVOLMin > 0 {
			return b
		}
	}
	return d.tuneBases
}

// tuneProviderOrLoad — провайдер страницы: живой из движка, иначе таблица с
// диска (для показа режима/политик без возможности горячего переключения).
func (d *dashboard) tuneProviderOrLoad() *tune.LiveTable {
	if d.tune != nil {
		return d.tune.SnapshotTable()
	}
	tbl, err := tune.LoadTable(filepath.Join(d.tuneDataDir, "tune", "tune-live.json"))
	if err != nil || tbl == nil {
		return &tune.LiveTable{Cells: map[string]*tune.CellState{}, Axes: map[string]*tune.CellState{}}
	}
	return tbl
}

// autoTunePageHandler — GET /auto-tune: страница управления самонастройкой.
func (d *dashboard) autoTunePageHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(pageWithSidebar(autoTuneHTML)))
}

// tuneStateResp — ответ GET /api/tune/state: всё, что рисует страница.
type tuneStateResp struct {
	Available bool                `json:"available"` // провайдер живого движка подключён
	Mode      string              `json:"mode"`
	Version   int                 `json:"version"`
	Sustain   *tune.SustainState  `json:"sustain,omitempty"`
	Rolling   tune.Metrics        `json:"rolling"`
	AvgR      float64             `json:"avgR"`
	Global    *tune.CellState     `json:"global,omitempty"`
	Cells     []tuneStateRow      `json:"cells"`
	Axes      []tuneStateRow      `json:"axes"`
	Candidate *tune.ShadowState   `json:"candidate,omitempty"`
	Journal   []tune.JournalEntry `json:"journal"`
	Enriched  *tuneEnrichedInfo   `json:"enriched,omitempty"`
	Sim       *simHistory         `json:"sim,omitempty"` // сводка годового прогона (--tune-sim-days)
	// StockTune — индивидуальные правила бумаг (data/tune/stock-tune.json,
	// пишет --stock-tune; применяются к осям «тикер X» при старте движка).
	StockTune []tune.StockRule `json:"stockTune,omitempty"`
	// Relax — контур ослабления простоя (IdleRelax, tune/relax.go): nil —
	// контур не активировался (нет ни одного дневного агрегата).
	Relax *tune.RelaxState `json:"relax,omitempty"`
}

type tuneStateRow struct {
	Key    string         `json:"key"`
	Policy tune.CellState `json:"policy"`
}

type tuneEnrichedInfo struct {
	Files  int `json:"files"`
	Trades int `json:"trades"`
}

// apiTuneStateHandler — GET /api/tune/state.
func (d *dashboard) apiTuneStateHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	resp := tuneStateResp{Available: d.tune != nil}
	tbl := d.tuneProviderOrLoad()
	resp.Mode = tbl.Mode
	resp.Version = tbl.Version
	resp.Sustain = tbl.Sustain
	resp.Global = tbl.Global
	resp.Cells = rowsOf(tbl.Cells)
	resp.Axes = rowsOf(tbl.Axes)
	resp.Candidate = tbl.Candidate
	resp.Relax = tbl.Relax
	if d.tune != nil {
		resp.Rolling, resp.AvgR = d.tune.Rolling()
	} else {
		resp.Rolling = tune.Metrics{}
	}
	resp.Journal = d.tuneJournal(50)
	resp.Enriched = d.tuneEnrichedInfo()
	resp.Sim = loadSimHistory(d.tuneDataDir)
	resp.StockTune = tune.LoadStockTune(d.tuneDataDir)
	_ = json.NewEncoder(w).Encode(resp)
}

// loadSimHistory — сводка годового прогона симулятора (data/tune/sim-history.json,
// пишет --tune-sim-days). Файл маленький (~10 КБ), читается на каждый запрос state;
// отсутствует — карточка «По истории (симуляция)» просто не показывается.
func loadSimHistory(dataDir string) *simHistory {
	if dataDir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "tune", "sim-history.json"))
	if err != nil {
		return nil
	}
	var h simHistory
	if json.Unmarshal(b, &h) != nil {
		return nil
	}
	return &h
}

func rowsOf(m map[string]*tune.CellState) []tuneStateRow {
	out := make([]tuneStateRow, 0, len(m))
	for k, v := range m {
		if v == nil {
			continue
		}
		out = append(out, tuneStateRow{Key: k, Policy: *v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// tuneEnrichedInfo — быстрая сводка обогащённого архива (число файлов дней и
// сделок; парсинг лёгкий — файлы маленькие, вызывается только из state).
func (d *dashboard) tuneEnrichedInfo() *tuneEnrichedInfo {
	root := filepath.Join(d.tuneDataDir, "tune", "enriched")
	info := &tuneEnrichedInfo{}
	_ = filepath.Walk(root, func(path string, de os.FileInfo, err error) error {
		if err != nil || de == nil || de.IsDir() {
			return nil //nolint:nilerr // отсутствующий каталог — просто нет архива
		}
		if filepath.Ext(path) != ".json" {
			return nil
		}
		info.Files++
		if day, err := readTradesFile(path); err == nil {
			info.Trades += len(day)
		}
		return nil
	})
	if info.Files == 0 {
		return nil
	}
	return info
}

// readTradesFile — чтение дневного файла сделок (как в tunehist, локально).
func readTradesFile(path string) ([]trades.Trade, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var day []trades.Trade
	if err := json.Unmarshal(data, &day); err != nil {
		return nil, err
	}
	return day, nil
}

// tuneJournal — последние limit записей журнала (новые сверху).
func (d *dashboard) tuneJournal(limit int) []tune.JournalEntry {
	path := filepath.Join(d.tuneDataDir, "tune", "param_journal.jsonl")
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var all []tune.JournalEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var e tune.JournalEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			all = append(all, e)
		}
	}
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	// Новые сверху.
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all
}

// apiTuneModeHandler — POST /api/tune/mode {"mode":"off|observe|apply"}:
// горячее переключение режима контура (без рестарта движка).
func (d *dashboard) apiTuneModeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	if d.tune == nil {
		http.Error(w, "провайдер не подключён (запустите движок)", http.StatusConflict)
		return
	}
	var body struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "неверное тело: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := d.tune.SetMode(body.Mode); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true,"mode":"` + body.Mode + `"}`))
}

// apiTuneRollbackHandler — POST /api/tune/rollback: откат последнего
// применённого пакета корректировок (кнопка Rollback, с подтверждением в UI).
func (d *dashboard) apiTuneRollbackHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	if d.tune == nil {
		http.Error(w, "провайдер не подключён (запустите движок)", http.StatusConflict)
		return
	}
	if !d.tune.RollbackLast("откат кнопкой Rollback из интерфейса (/auto-tune)") {
		http.Error(w, "откатывать нечего: цепочка версий пуста", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// tuneTextAction — общая обёртка офлайн-инструментов: POST → текстовый отчёт
// в {"text": "..."}; тяжёлые шаги выполняются синхронно (секунды).
func (d *dashboard) tuneTextAction(w http.ResponseWriter, r *http.Request, name string, fn func(all []trades.Trade, bases tune.Bases) (string, error)) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	all, err := tune.LoadEnriched(d.tuneDataDir)
	if err != nil {
		http.Error(w, fmt.Sprintf("%s: %v (сначала нажмите «Обогатить историю»)", name, err), http.StatusConflict)
		return
	}
	bases := d.tuneBases
	text, err := fn(all, bases)
	if err != nil {
		http.Error(w, fmt.Sprintf("%s: %v", name, err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]string{"text": text})
}

// apiTuneEnrichHandler — POST /api/tune/enrich: обогащение истории снимками
// контекста (аналог --tune-enrich; исходные файлы сделок не меняются).
func (d *dashboard) apiTuneEnrichHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	st, err := tunehist.Enrich(d.tuneDataDir, "ai_strategy_data/raw", log.Printf)
	if err != nil {
		http.Error(w, "обогащение не удалось: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok": true,
		"text": fmt.Sprintf("Обогащение завершено: файлов %d, сделок %d; со снимком %d, восстановлено %d, без контекста %d.",
			st.Files, st.Trades, st.Snapshotted, st.Restored, st.NoContext),
		"stats": st,
	})
}

// apiTuneReportHandler — POST /api/tune/report: атрибуция сделок (этап 2).
func (d *dashboard) apiTuneReportHandler(w http.ResponseWriter, r *http.Request) {
	d.tuneTextAction(w, r, "атрибуция", func(all []trades.Trade, bases tune.Bases) (string, error) {
		var buf bytes.Buffer
		tune.Report(all, &buf)
		return buf.String(), nil
	})
}

// apiTuneReplayHandler — POST /api/tune/replay: реплей адаптера день-за-днём
// с walk-forward (этап 3) + запись начальной таблицы (bootstrap-proposed).
func (d *dashboard) apiTuneReplayHandler(w http.ResponseWriter, r *http.Request) {
	d.tuneTextAction(w, r, "реплей", func(all []trades.Trade, bases tune.Bases) (string, error) {
		res := tune.Replay(all, 4, tune.DefaultBootstrap)
		var buf bytes.Buffer
		tune.PrintReplay(res, &buf)
		tbl := tune.BuildTable(all, tune.DefaultBootstrap)
		tblPath := filepath.Join(d.tuneDataDir, "tune", "tune-config.json")
		if err := tbl.SaveJSON(tblPath); err != nil {
			fmt.Fprintf(&buf, "\n[!] таблица не сохранена: %v\n", err)
		} else {
			fmt.Fprintf(&buf, "\nНачальная таблица записана: %s (ячеек %d, осей %d, статус %s)\n",
				tblPath, len(tbl.Cells), len(tbl.Axes), tbl.Status)
		}
		return buf.String(), nil
	})
}

// apiTuneNightHandler — POST /api/tune/night: ночной автоподбор сейчас (этап 5):
// координатный спуск + walk-forward гейт; прошедший гейт кандидат ставится на
// канарейку (если провайдер подключён и свободен).
func (d *dashboard) apiTuneNightHandler(w http.ResponseWriter, r *http.Request) {
	var proposed bool
	d.tuneTextAction(w, r, "ночной подбор", func(all []trades.Trade, bases tune.Bases) (string, error) {
		cand := tune.NightSweep(all, bases, tune.DefaultSweepGrid, 3)
		var buf bytes.Buffer
		fmt.Fprintf(&buf, "НОЧНОЙ АВТОПОДБОР: сделок %d, окон walk-forward %d\n\n", len(all), len(cand.Folds))
		for i, f := range cand.Folds {
			fmt.Fprintf(&buf, "OOS-окно %d %s…%s: base P/L %+.0f₽ PF %.2f | кандидат P/L %+.0f₽ PF %.2f | Δ %+.0f₽\n",
				i+1, f.TestFrom, f.TestTo, f.Base.PnL, f.Base.PF, f.Adapt.PnL, f.Adapt.PF, f.Adapt.PnL-f.Base.PnL)
		}
		fmt.Fprintf(&buf, "\nКандидат: %s\n", cand.String(bases))
		if !cand.WFOk {
			fmt.Fprintf(&buf, "ВЕРДИКТ: конфиг НЕ применяется — худшее OOS-окно отрицательное (программное условие)\n")
			return buf.String(), nil
		}
		fmt.Fprintf(&buf, "ВЕРДИКТ: walk-forward пройден.\n")
		if d.tune == nil {
			fmt.Fprintf(&buf, "Провайдер не подключён — поставить кандидата на канарейку нельзя (доступно в живом движке).\n")
			return buf.String(), nil
		}
		if err := d.tune.ProposeCandidate(cand, time.Now()); err != nil {
			fmt.Fprintf(&buf, "Кандидат не поставлен на канарейку: %v\n", err)
			return buf.String(), nil
		}
		proposed = true
		fmt.Fprintf(&buf, "Кандидат поставлен на %d-дневную shadow-канарейку (статус — в карточке «Канарейка»). Применение — только если будет лучше живого профиля.\n", tune.ShadowDays)
		return buf.String(), nil
	})
	_ = proposed // статус канарейки страница видит через state
}

// apiTuneMetaHandler — POST /api/tune/meta: сводка метанаблюдателя (этап 7).
func (d *dashboard) apiTuneMetaHandler(w http.ResponseWriter, r *http.Request) {
	d.tuneTextAction(w, r, "метанаблюдатель", func(all []trades.Trade, bases tune.Bases) (string, error) {
		tbl := d.tuneProviderOrLoad()
		rep := tune.MetaObserve(all, bases, tbl, filepath.Join(d.tuneDataDir, "tune", "param_journal.jsonl"), time.Now())
		var buf bytes.Buffer
		tune.PrintMeta(rep, &buf)
		return buf.String(), nil
	})
}

// apiTuneBranchMineHandler — POST /api/tune/branchmine: майнинг правил ведения
// позиции по ветвям (ведение по ветвям, 13.10.2026). Синхронный инструмент:
// минутки уже на диске, секунды. Отчёт — в data/tune/branch-manage.json
// (страница /proactive читает его при запросе) и в toolOutput.
func (d *dashboard) apiTuneBranchMineHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	all, err := tune.LoadEnriched(d.tuneDataDir)
	if err != nil {
		http.Error(w, fmt.Sprintf("ведение по ветвям: %v (сначала «Обогатить историю»)", err), http.StatusConflict)
		return
	}
	tickers := make([]string, 0, 32)
	seen := map[string]bool{}
	for _, t := range all {
		if !seen[t.Ticker] {
			seen[t.Ticker] = true
			tickers = append(tickers, t.Ticker)
		}
	}
	sort.Strings(tickers)
	bars := map[string][]aistrat.Bar{}
	for _, tk := range tickers {
		bars[tk] = parseRawMinutes(tk, 32)
	}
	rep, text := proactive.MineBranches(30, all, bars)
	if err := saveBranchManage(d.tuneDataDir, rep); err != nil {
		log.Printf("[branch-mine] отчёт не сохранён: %v", err)
	}
	if err := proactive.SaveRulesDraft(d.tuneDataDir, rep); err != nil {
		log.Printf("[branch-mine] черновик правил не сохранён: %v", err)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]string{"text": text})
}

// apiTuneJournalHandler — GET /api/tune/journal?limit=N: записи журнала.
func (d *dashboard) apiTuneJournalHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	limit := 50
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 1000 {
		limit = v
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"journal": d.tuneJournal(limit)})
}

// ── Фоновый грид-перебор «Подобрать сейчас» (tune_grid_web.go) ──

// apiTuneGridStartHandler — POST /api/tune/grid {"days":30,"top":20,"workers":6}:
// запуск фонового перебора комбинаций параметров на raw-данных live-торгов
// с реплеем нейросети, портфель симуляции 10 000 000 ₽.
func (d *dashboard) apiTuneGridStartHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Days    int    `json:"days"`
		Top     int    `json:"top"`
		Workers int    `json:"workers"`
		Mode    string `json:"mode"` // "fast" (ядро 864) | "full" (ядро 62 208)
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if err := d.startGrid(body.Days, body.Top, body.Workers, body.Mode == "full"); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

// apiTuneGridStateHandler — GET /api/tune/grid/state: прогресс (всего/готово/ETA),
// фаза, лучший результат и топ комбинаций; после рестарта — последний отчёт с диска.
func (d *dashboard) apiTuneGridStateHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	st := d.gridJobP().snapshot()
	if st.Best == nil && !st.Running {
		if last := loadGridLiveReport(d.tuneDataDir); last != nil {
			last.Running = false
			st = *last
		}
	}
	// Текущая база (флаги + закреплённая база самонастройки + глобальная линия
	// контура) — для таблицы «Параметр | найдено | сейчас» на странице: видно,
	// чем найденная комбинация отличается от применённой, без второй прогона.
	if st.Best != nil {
		if base, _ := d.currentTuneCombo(); base.MinScore > 0 {
			st.Base = &base
		}
	}
	// «Закреплять нечего»: лучший конфиг не сильнее базы и применимых ячеек нет
	// (инвариант «провайдер только ужесточает») — кнопка «Закрепить» скрывается
	// с объяснением, а не отвечает no-op по нажатию. Уже закреплённый отчёт
	// показывается статусом «закреплена», а не блокировкой.
	if st.Best != nil && !st.Running {
		if app := loadGridAppliedInfo(d.tuneDataDir); app.BuiltAt != "" && app.BuiltAt == st.BuiltAt {
			st.AppliedFor = app.At
		} else {
			bases := d.providerBases()
			stronger := st.Best.Cfg.MinScore > bases.MinScore+1e-9 || st.Best.Cfg.RVOLMin > bases.RVOLMin+1e-9
			cells := 0
			for _, c := range st.Cells {
				if c.Apply {
					cells++
				}
			}
			if !stronger && cells == 0 {
				st.ApplyBlocked = fmt.Sprintf("Закреплять нечего: лучшая конфигурация (min-score %.2f, rvol %.2f) не сильнее текущей базы (%.2f/%.2f), применимых ячеек нет — провайдер самонастройки только ужесточает. Применить её можно флагами запуска (рестарт)",
					st.Best.Cfg.MinScore, st.Best.Cfg.RVOLMin, bases.MinScore, bases.RVOLMin)
				st.ApplyFlags = gridFlagArgs(st.Best.Cfg, d.tuneBases)
			}
		}
	}
	_ = json.NewEncoder(w).Encode(st)
}

// apiTuneGridCancelHandler — POST /api/tune/grid/cancel: отмена фонового перебора.
func (d *dashboard) apiTuneGridCancelHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	if !d.gridJobP().cancelGrid() {
		http.Error(w, "активного перебора нет", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// apiTuneGridApplyHandler — POST /api/tune/grid/apply: «Закрепить как
// автонастроенную» — база провайдера + пер-тикерные/пер-ячеечные пороги.
func (d *dashboard) apiTuneGridApplyHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	msg, err := d.applyGrid()
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "text": msg})
}

// ─── Слоёный оптимизатор (06.10.2026) ────────────────────────────────────────

// apiTuneOptStartHandler — POST /api/tune/opt {"days":60,"top":12}: запуск
// слоёного оптимизатора (диагностика → слои TPE/ГА → walk-forward → профили).
func (d *dashboard) apiTuneOptStartHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Days int `json:"days"`
		Top  int `json:"top"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Top <= 0 {
		body.Top = 12
	}
	// Режим legacy из конфига → прежний картезианский грид (обратная совместимость).
	if loadOptCfg().Mode == "legacy" {
		if err := d.startGrid(body.Days, body.Top, 0, false); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "mode": "legacy"})
		return
	}
	if err := d.startOpt(body.Days, body.Top); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

// apiTuneOptStateHandler — GET /api/tune/opt/state: прогресс, слои, вердикт;
// после рестарта — последний отчёт с диска.
func (d *dashboard) apiTuneOptStateHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	st := d.optJobP().snapshot()
	if st.Best == nil && !st.Running && st.Phase == "" {
		if last := optLoadReport(); last != nil {
			st = *last
		}
	}
	_ = json.NewEncoder(w).Encode(st)
}

// apiTuneOptCancelHandler — POST /api/tune/opt/cancel: отмена оптимизатора.
func (d *dashboard) apiTuneOptCancelHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	if !d.optJobP().cancelOpt() {
		http.Error(w, "активного запуска нет", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// apiTuneOptCfgHandler — GET/POST /api/tune/opt/cfg: конфиг optimizer.json
// (частичный POST поверх дефолтов; сохраняется на диск).
func (d *dashboard) apiTuneOptCfgHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method == http.MethodPost {
		var raw map[string]any
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			http.Error(w, "битый JSON: "+err.Error(), http.StatusBadRequest)
			return
		}
		cfg := loadOptCfg()
		if b, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(b, &cfg)
		}
		saveOptCfg(cfg)
	}
	_ = json.NewEncoder(w).Encode(loadOptCfg())
}

// startOpt — старт фонового слоёного оптимизатора.
func (d *dashboard) startOpt(days, top int) error {
	j := d.optJobP()
	j.mu.Lock()
	if j.st.Running {
		j.mu.Unlock()
		return fmt.Errorf("оптимизатор уже запущен")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	j.st = optState{Running: true, Phase: "загрузка данных", Days: days}
	j.mu.Unlock() // без defer: двойной Unlock ронял процесс (fatal: unlock of unlocked mutex)
	go j.run(ctx, d, days, top)
	return nil
}

// applyOpt — «Закрепить» слоёного оптимизатора: база провайдера (min-score/rvol
// НЕ слабее флагов) + рекомендации флагов. Пер-тикерные пороги профилей —
// текстом (ячейки применяются гридом «Подобрать сейчас»).
func (d *dashboard) applyOpt() (string, error) {
	st := d.optJobP().snapshot()
	if st.Best == nil {
		if last := optLoadReport(); last != nil {
			st = *last
		}
	}
	if st.Best == nil {
		return "", fmt.Errorf("нет отчёта оптимизатора — запустите подбор")
	}
	if !st.Best.Valid {
		return "", fmt.Errorf("конфигурация невалидна: %s", st.Best.Reason)
	}
	if d.tune == nil {
		return "", fmt.Errorf("провайдер самонастройки не подключён (запустите движок)")
	}
	best := *st.Best
	var applied []string
	newBases := d.providerBases()
	if v := best.Cfg.MinScore; v > newBases.MinScore+1e-9 {
		applied = append(applied, fmt.Sprintf("min-score %.2f → %.2f", newBases.MinScore, v))
		newBases.MinScore = v
	}
	if v := best.Cfg.RVOLMin; v > newBases.RVOLMin+1e-9 {
		applied = append(applied, fmt.Sprintf("rvol %.2f → %.2f", newBases.RVOLMin, v))
		newBases.RVOLMin = v
	}
	if len(applied) > 0 {
		// PinBases (а не SetBases): закрепление persists в tune-bases.json
		// и переживает рестарт, пока флаги запуска не изменились.
		d.tune.PinBases(newBases)
	}
	// Пер-тикерные пороги min-score профилей (ТЗ пп.5-6): ось «тикер X» контура 1.
	profRules := optProfileRules(st.Profiles, d.tuneBases.MinScore)
	cellApplied := 0
	if len(profRules) > 0 {
		cellApplied = d.tune.ApplyGridCells(profRules, d.tuneBases, time.Now())
	}
	recs := gridFlagRecommendations(best.Cfg)
	msg := "Закреплено: " + strings.Join(applied, "; ")
	if len(applied) == 0 {
		msg = fmt.Sprintf("База не менялась: лучший конфиг оптимизатора (min-score %.2f, rvol %.2f) не сильнее текущей базы (%.2f/%.2f) — закрепляется только ужесточение",
			best.Cfg.MinScore, best.Cfg.RVOLMin, d.tuneBases.MinScore, d.tuneBases.RVOLMin)
	}
	if cellApplied > 0 {
		msg += fmt.Sprintf("; пер-тикерных порогов профилей: %d", cellApplied)
	}
	if len(recs) > 0 {
		msg += ". Рекомендации к флагам запуска: " + strings.Join(recs, "; ")
	}
	log.Printf("[tune-opt] применение: %s", msg)
	return msg, nil
}

// apiTuneOptApplyHandler — POST /api/tune/opt/apply.
func (d *dashboard) apiTuneOptApplyHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	msg, err := d.applyOpt()
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "text": msg})
}

// ─── Проверка текущей конфигурации (tune_checkcfg.go) ───────────────────────

// apiTuneCheckStartHandler — POST /api/tune/check {"days":30,"top":20}:
// прогон ТЕКУЩЕЙ применённой конфигурации (флаги + самонастройка) на эмуляции.
func (d *dashboard) apiTuneCheckStartHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Days int `json:"days"`
		Top  int `json:"top"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Days <= 0 {
		body.Days = 30
	}
	if body.Top <= 0 {
		body.Top = 20
	}
	if err := d.startCheck(body.Days, body.Top); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

// apiTuneCheckStateHandler — GET /api/tune/check/state: прогресс и последний
// отчёт (после рестарта отчёт читается с диска).
func (d *dashboard) apiTuneCheckStateHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	st := d.checkJobP().snapshot()
	if st.Report == nil && !st.Running && st.Phase == "" {
		if last := loadCheckCfgReport(d.tuneDataDir); last != nil {
			st.Report = last
		}
	}
	_ = json.NewEncoder(w).Encode(st)
}

// apiTuneCheckCancelHandler — POST /api/tune/check/cancel.
func (d *dashboard) apiTuneCheckCancelHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	j := d.checkJobP()
	j.mu.Lock()
	cancel := j.cancel
	running := j.st.Running
	j.mu.Unlock()
	if !running || cancel == nil {
		http.Error(w, "активной проверки нет", http.StatusConflict)
		return
	}
	cancel()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}
