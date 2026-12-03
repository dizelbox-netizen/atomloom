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
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/proactive"
	"tradertip/internal/simarchive"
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
		b := d.tune.Bases()
		return tune.Bases{MinScore: math.Max(b.MinScore, d.tuneBases.MinScore), RVOLMin: math.Max(b.RVOLMin, d.tuneBases.RVOLMin), MinTurnover: math.Max(b.MinTurnover, d.tuneBases.MinTurnover)}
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
	_, _ = w.Write([]byte(d.renderPage(autoTuneHTML)))
}

// tuneStateResp — ответ GET /api/tune/state: всё, что рисует страница.
type tuneStateResp struct {
	ExecutionProfile          *tune.ExecutionProfileInfo `json:"executionProfile,omitempty"`
	BanditEvidence            *tune.BanditEvidence       `json:"banditEvidence,omitempty"`
	BanditEvidenceUnavailable string                     `json:"banditEvidenceUnavailable,omitempty"`
	EntryBlocked              bool                       `json:"entryBlocked"`
	EntryBlockReason          string                     `json:"entryBlockReason,omitempty"`
	Available                 bool                       `json:"available"` // провайдер живого движка подключён
	Mode                      string                     `json:"mode"`
	Version                   int                        `json:"version"`
	Sustain                   *tune.SustainState         `json:"sustain,omitempty"`
	FinancialIntake           *tuneFinancialIntake       `json:"financialIntake,omitempty"`
	Rolling                   tune.Metrics               `json:"rolling"`
	AvgR                      float64                    `json:"avgR"`
	Global                    *tune.CellState            `json:"global,omitempty"`
	Cells                     []tuneStateRow             `json:"cells"`
	Axes                      []tuneStateRow             `json:"axes"`
	Candidate                 *tune.ShadowState          `json:"candidate,omitempty"`
	ShadowDays                int                        `json:"shadowDays"`
	Journal                   []tune.JournalEntry        `json:"journal"`
	Enriched                  *tuneEnrichedInfo          `json:"enriched,omitempty"`
	Sim                       *simHistory                `json:"sim,omitempty"` // сводка годового прогона (--tune-sim-days)
	// StockTune — индивидуальные правила бумаг (data/tune/stock-tune.json,
	// пишет --stock-tune; применяются к осям «тикер X» при старте движка).
	StockTuneError string             `json:"stockTuneError,omitempty"`
	PolicyReview   *tune.PolicyReview `json:"policyReview,omitempty"`
	StockTune      []tune.StockRule   `json:"stockTune,omitempty"`
	// Relax — контур ослабления простоя (IdleRelax, tune/relax.go): nil —
	// контур не активировался (нет ни одного дневного агрегата).
	Relax *tune.RelaxState `json:"relax,omitempty"`
}

type tuneStateRow struct {
	Key    string         `json:"key"`
	Policy tune.CellState `json:"policy"`
}

type tuneEnrichedInfo struct {
	Files  int    `json:"files"`
	Trades int    `json:"trades"`
	SHA256 string `json:"sha256,omitempty"`
	Error  string `json:"error,omitempty"`
}

// apiTuneStateHandler — GET /api/tune/state.
func (d *dashboard) apiTuneStateHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	resp := tuneStateResp{Available: d.tune != nil, ShadowDays: tune.ShadowDays}
	var tbl *tune.LiveTable
	if d.tune != nil {
		tbl = d.tune.SnapshotTable()
	} else {
		var err error
		tbl, err = tune.LoadTable(filepath.Join(d.tuneDataDir, "tune", "tune-live.json"))
		if err != nil {
			http.Error(w, "policy state unavailable: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		if tbl == nil {
			tbl = &tune.LiveTable{}
		}
		marker, err := tune.LoadEntryHold(d.tuneDataDir)
		if err != nil {
			http.Error(w, "entry safety state unavailable: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		if marker != nil {
			tbl.EntryHold = marker
		}
	}
	if d.tune != nil {
		resp.EntryBlockReason = d.tune.EntryBlockReason()
	} else if tbl.EntryHold != nil {
		resp.EntryBlockReason = tbl.EntryHold.Reason
	} else if tbl.Sustain != nil && tbl.Sustain.Degraded {
		resp.EntryBlockReason = tbl.Sustain.Reason
		if resp.EntryBlockReason == "" {
			resp.EntryBlockReason = "policy requires independent revalidation"
		}
	}
	resp.EntryBlocked = resp.EntryBlockReason != ""
	if d.tune != nil {
		resp.BanditEvidence = tbl.BanditEvidence
	} else {
		resp.BanditEvidenceUnavailable = "Провайдер не подключён: происхождение сохранённых счётчиков не проверено."
	}
	resp.Mode = tbl.Mode
	resp.Version = tbl.Version
	if d.tune != nil {
		view, err := d.tune.SnapshotExecution(d.tuneBases)
		if err != nil {
			http.Error(w, "execution profile unavailable: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		info := view.Info()
		resp.ExecutionProfile = &info
		resp.Mode, resp.Version = info.Mode, info.Version
		resp.EntryBlocked, resp.EntryBlockReason = info.EntryBlocked, info.Reason
	}
	resp.Sustain = tbl.Sustain
	resp.Global = tbl.Global
	resp.Cells = rowsOf(tbl.Cells)
	resp.Axes = rowsOf(tbl.Axes)
	resp.Candidate = tbl.Candidate
	resp.Relax = tbl.Relax
	if d.tune != nil {
		financial := d.tune.SnapshotFinancials()
		resp.Rolling, resp.AvgR = financial.Rolling, financial.AvgR
		resp.FinancialIntake = d.tuneFinancialIntake(financial, time.Now())
	} else {
		resp.Rolling = tune.Metrics{}
	}
	resp.Journal = d.tuneJournal(50)
	resp.Enriched = d.tuneEnrichedInfo()
	resp.Sim = loadSimHistory(d.tuneDataDir)
	resp.PolicyReview = tbl.PolicyReview
	var stockErr error
	resp.StockTune, stockErr = tune.ReadStockTune(d.tuneDataDir)
	if stockErr != nil {
		resp.StockTuneError = stockErr.Error()
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// loadSimHistory reads one complete selected report. A broken selection is
// visible as unavailable, never replaced by an older profitable flat file.
func loadSimHistory(dataDir string) *simHistory {
	if dataDir == "" {
		return nil
	}
	snapshot, err := simarchive.Read(dataDir)
	if err != nil {
		return &simHistory{Status: "UNAVAILABLE", Error: err.Error(), PublicationState: "unavailable"}
	}
	var raw []byte
	if snapshot != nil {
		raw = snapshot.Files["summary.json"]
	} else {
		raw, err = os.ReadFile(filepath.Join(dataDir, "tune", "sim-history.json"))
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return &simHistory{Status: "UNAVAILABLE", Error: err.Error(), PublicationState: "legacy_unavailable"}
		}
	}
	var h simHistory
	if err := json.Unmarshal(raw, &h); err != nil {
		return &simHistory{Status: "UNAVAILABLE", Error: "invalid simulation summary: " + err.Error(), PublicationState: "unavailable"}
	}
	if snapshot != nil {
		h.PublicationID = snapshot.Reference.SHA256
		h.PublicationState = "atomic_generation"
	} else {
		h.PublicationState = "legacy_unattested"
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
	archive, err := tune.LoadEnrichedArchive(d.tuneDataDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return &tuneEnrichedInfo{Error: err.Error()}
	}
	return &tuneEnrichedInfo{Files: len(archive.Files), Trades: archive.Records, SHA256: archive.SHA256}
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

// apiTuneRollbackHandler saves a rollback proposal without replacing the
// current policy or consuming its history.
func (d *dashboard) apiTuneRollbackHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	if d.tune == nil {
		http.Error(w, "провайдер не подключён (запустите движок)", http.StatusConflict)
		return
	}
	proposal, err := d.tune.ProposeRollback("rollback requested through dashboard")
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "applied": false, "releaseAllowed": false, "stage": "IMPLEMENTED", "text": "Кандидат отката сохранён: " + proposal.ID + ". Нужны независимая проверка и контролируемый выпуск. Действующие ограничения сохранены."})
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
		path, err := tune.SaveNightDiagnostic(d.tuneDataDir, cand)
		if err != nil {
			return "", fmt.Errorf("diagnostic persistence failed: %w", err)
		}
		var buf bytes.Buffer
		fmt.Fprintf(&buf, "Диагностический артефакт: %s\n", path)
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
		fmt.Fprintf(&buf, "ВЕРДИКТ: диагностическое сравнение окон пройдено; это не VALIDATED_OOS и не разрешение менять параметры.\n")
		if d.tune == nil {
			fmt.Fprintf(&buf, "Провайдер не подключён — поставить кандидата на канарейку нельзя (доступно в живом движке).\n")
			return buf.String(), nil
		}
		if err := d.tune.ProposeCandidate(cand, time.Now()); err != nil {
			fmt.Fprintf(&buf, "Кандидат не поставлен на канарейку: %v\n", err)
			return buf.String(), nil
		}
		proposed = true
		fmt.Fprintf(&buf, "Кандидат поставлен на диагностическое shadow-наблюдение: %d завершённых торговых дней. Даже положительный результат потребует независимой проверки портфеля и контролируемого выпуска; автоприменения нет.\n", tune.ShadowDays)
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
		http.Error(w, "исследовательский отчёт не сохранён; активные настройки не изменены", http.StatusInternalServerError)
		return
	}
	draft, err := proactive.SaveRulesDraftArtifact(d.tuneDataDir, rep)
	if err != nil {
		http.Error(w, "исследовательский черновик не сохранён; активные настройки не изменены", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"text": text + "\nЧерновик исследования сохранён отдельно. Автоматического применения нет.", "draft": draft})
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
	if st.Best != nil {
		st.ApplyBlocked = "Результат поиска можно сохранить как кандидата. Для применения нужны независимая проверка портфеля и контролируемый выпуск."
		st.ApplyFlags = ""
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
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "applied": false, "releaseAllowed": false, "stage": "IMPLEMENTED", "text": msg})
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
		Days       int       `json:"days"`
		Top        int       `json:"top"`
		Strategies *[]string `json:"strategies"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, "неверные параметры запуска оптимизатора", http.StatusBadRequest)
		return
	}
	if body.Top <= 0 && d.optArchive == nil {
		body.Top = 12
	}
	// Режим legacy из конфига → прежний картезианский грид (обратная совместимость).
	cfg, err := readOptCfg(d.optimizerConfigDir())
	if err != nil {
		http.Error(w, "optimizer configuration unavailable: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	if body.Strategies != nil {
		cfg.Strategies = *body.Strategies
		if err := validateOptCfg(cfg); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if cfg.Mode == "legacy" {
		if d.optArchive != nil || d.optArchiveIssue != "" {
			http.Error(w, "архивный подбор доступен в расширенном режиме", http.StatusConflict)
			return
		}
		if err := d.startGrid(body.Days, body.Top, 0, false); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "mode": "legacy"})
		return
	}
	if err := d.startOptConfigured(body.Days, body.Top, cfg); err != nil {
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
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "ожидается GET", http.StatusMethodNotAllowed)
		return
	}
	id := r.URL.Query().Get("runId")
	if id != "" && !validOptimizerRunID(id) {
		http.Error(w, "некорректная версия отчёта", http.StatusBadRequest)
		return
	}
	st, err := d.optimizerView(id)
	if err != nil {
		code := http.StatusServiceUnavailable
		if os.IsNotExist(err) {
			code = http.StatusNotFound
		}
		http.Error(w, "optimizer report unavailable: "+err.Error(), code)
		return
	}
	var technicalStrategies []string
	if id == "" {
		technicalStrategies = optimizerStrategySet(nil).Names()
		if d.optArchive != nil {
			st.StartSource = &d.optArchive.view
		}
		if err := d.requireOptimizerResearch(); err != nil {
			st.StartError = err.Error()
		}
	}
	_ = json.NewEncoder(w).Encode(struct {
		optState
		CapitalComparison   *optCapitalComparison `json:"capitalComparison,omitempty"`
		CandidateReview     optCandidateReview    `json:"candidateReview"`
		TechnicalStrategies []string              `json:"technicalStrategies,omitempty"`
		CanRetry            bool                  `json:"canRetry,omitempty"`
	}{st, optimizerCapitalComparison(st), optimizerCandidateReview(st), technicalStrategies,
		id == "" && st.Interrupted && st.StartError == "" && st.Source != nil && st.StartSource != nil &&
			st.Source.ID == st.StartSource.ID && st.Configuration != nil && st.Configuration.RandomSeed != ""})
}

func (d *dashboard) apiTuneOptRetryHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		RunID string `json:"runId"`
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
	if err != nil || decodeOptimizerRun(raw, &body) != nil || !validOptimizerRunID(body.RunID) {
		http.Error(w, "некорректная версия прерванного расчёта", http.StatusBadRequest)
		return
	}
	if err := d.requireOptimizerResearch(); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	job, ctx, err := d.claimOptimizer(optimizerRunStart{RetryOf: body.RunID})
	if errors.Is(err, errOptimizerReportRecovered) {
		writeJSON(w, struct {
			RunID     string `json:"runId"`
			Recovered bool   `json:"recovered"`
		}{body.RunID, true})
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	start := job.runStore.start
	go job.runConfigured(ctx, d, start.Days, start.Top, start.Configuration)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"runId": start.ID})
}

func (d *dashboard) apiTuneOptRunsHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "ожидается GET", http.StatusMethodNotAllowed)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	before := query.Get("before")
	if err != nil || len(query) != 0 && (len(query) != 1 || len(query["before"]) != 1 || !validOptimizerRunID(before)) {
		http.Error(w, "некорректная версия отчёта", http.StatusBadRequest)
		return
	}
	history, err := readOptimizerRunHistory(r.Context(), d.tuneDataDir, before)
	if err != nil {
		code := http.StatusServiceUnavailable
		if os.IsNotExist(err) {
			code = http.StatusNotFound
		}
		http.Error(w, "история подбора недоступна", code)
		return
	}
	writeJSON(w, history)
}

func (d *dashboard) optimizerView(id string) (optState, error) {
	d.optMu.Lock()
	job := d.optJob
	var st optState
	if job != nil {
		st = job.snapshot()
	}
	d.optMu.Unlock()
	if (id == "" || st.RunID == id) && (st.Running || job != nil && job.runStore == nil && st.Phase != "") {
		return st, nil
	}
	stored, err := readOptimizerRunStatus(d.tuneDataDir, id)
	if err != nil || stored == nil {
		return st, err
	}
	if stored.Interrupted && stored.RunID == st.RunID && st.Error != "" {
		stored.Error = st.Error
	}
	return *stored, nil
}

// apiTuneOptCancelHandler — POST /api/tune/opt/cancel: отмена оптимизатора.
func (d *dashboard) apiTuneOptCancelHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	if !d.optJobP().cancelOpt() {
		http.Error(w, "отмена недоступна: задание завершено или сохраняет отчёт", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// apiTuneOptCfgHandler — GET/POST /api/tune/opt/cfg: конфиг optimizer.json
// (частичный POST поверх дефолтов; сохраняется на диск).
func (d *dashboard) apiTuneOptCfgHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "ожидается GET или POST", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	optimizerConfigMu.Lock()
	defer optimizerConfigMu.Unlock()
	cfg, err := readOptCfg(d.optimizerConfigDir())
	if err != nil {
		http.Error(w, "optimizer configuration unavailable: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodPost {
		raw, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
		if err != nil || len(raw) > 1<<20 {
			http.Error(w, "не удалось прочитать конфигурацию", http.StatusBadRequest)
			return
		}
		if err := overlayOptimizerCfg(raw, &cfg); err != nil {
			http.Error(w, "неверная конфигурация: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := validateOptCfg(cfg); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if d.optArchive != nil && cfg.Mode == "legacy" {
			http.Error(w, "архивный подбор доступен в расширенном режиме", http.StatusBadRequest)
			return
		}
		if err := saveOptimizerCfg(d.optimizerConfigDir(), cfg); err != nil {
			http.Error(w, "конфигурация не сохранена: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	_ = json.NewEncoder(w).Encode(cfg)
}

// startOpt — старт фонового слоёного оптимизатора.
func (d *dashboard) startOpt(days, top int) error {
	cfg, err := readOptCfg(d.optimizerConfigDir())
	if err != nil {
		return fmt.Errorf("optimizer configuration unavailable: %w", err)
	}
	return d.startOptConfigured(days, top, cfg)
}

func (d *dashboard) startOptConfigured(days, top int, cfg optCfg) error {
	if err := d.requireOptimizerResearch(); err != nil {
		return err
	}
	if archive := d.optArchive; archive != nil {
		view := archive.view
		if days == 0 {
			days = view.CalendarDays
		}
		if top == 0 {
			top = len(view.Tickers)
		}
		if days < 1 || days > view.CalendarDays || top < 1 || top > len(view.Tickers) {
			return fmt.Errorf("укажите от 1 до %d календарных дней и от 1 до %d бумаг", view.CalendarDays, len(view.Tickers))
		}
	}
	j, ctx, err := d.claimOptimizerJob(days, top, cfg)
	if err != nil {
		return err
	}
	go j.runConfigured(ctx, d, days, top, *j.snapshot().Configuration)
	return nil
}

// A proposal binds the version the user reviewed. Concurrent starts cannot
// substitute a different report or make an interrupted run look finished.
func (d *dashboard) applyOpt(expectedRun string) (string, error) {
	return d.saveOptProposal(expectedRun, "")
}

func (d *dashboard) saveOptProposal(expectedRun, expectedReport string) (string, error) {
	var archiveID string
	if expectedReport != "" {
		if !validOptimizerRunID(expectedRun) || !decisionValidHash(expectedReport) {
			return "", fmt.Errorf("некорректная версия отчёта")
		}
		archiveID = expectedRun
	}
	d.optMu.Lock()
	defer d.optMu.Unlock()
	var memory optState
	if job := d.optJob; job != nil {
		memory = job.snapshot()
		if memory.Running {
			return "", fmt.Errorf("исследование ещё выполняется")
		}
		if archiveID == "" && job.runStore == nil && (memory.Error != "" || memory.Cancelled) {
			return "", fmt.Errorf("исследование не завершено успешно")
		}
	}
	lock, err := lockOptimizerRuns(d.tuneDataDir, true)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	st, err := readStoredOptimizerRun(d.tuneDataDir, archiveID)
	if err != nil {
		return "", err
	}
	if st == nil {
		return "", fmt.Errorf("нет отчёта оптимизатора — запустите подбор")
	}
	if (st.ReportSHA256 != "" || expectedRun != "") && expectedRun != st.RunID {
		return "", fmt.Errorf("версия отчёта изменилась, обновите данные")
	}
	if expectedReport != "" && st.ReportSHA256 != expectedReport {
		return "", fmt.Errorf("контрольная сумма отчёта не совпала, откройте версию повторно")
	}
	if st.Interrupted && st.RunID == memory.RunID && memory.Error != "" {
		return "", fmt.Errorf("исследование не завершено успешно: %s", memory.Error)
	}
	if st.Error != "" {
		return "", fmt.Errorf("исследование не завершено успешно: %s", st.Error)
	}
	if st.Cancelled || st.Best == nil {
		return "", fmt.Errorf("нет завершённого подбора с результатом")
	}
	if !st.Best.Valid {
		return "", fmt.Errorf("конфигурация невалидна: %s", st.Best.Reason)
	}
	review := optimizerCandidateReview(*st)
	if review.Status != "eligible" && review.Status != "legacy" {
		return "", errors.New(review.Reason)
	}
	if d.tune == nil {
		return "", fmt.Errorf("провайдер самонастройки не подключён (запустите движок)")
	}
	source, label, next := "optimizer-report", "Кандидат сохранён. ID ", "Нужна независимая проверка на новых данных."
	if review.Status == "legacy" {
		source, label, next = "optimizer-archive", "Исследовательская версия сохранена. ID ", "Отчёт доступен в истории запусков."
	}
	proposal, err := d.tune.ProposePolicyChange(source, *st, time.Now())
	if err != nil {
		return "", err
	}
	return label + proposal.ID + ". " + next, nil
}

// apiTuneOptApplyHandler — POST /api/tune/opt/apply.
func (d *dashboard) apiTuneOptApplyHandler(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if r.Method != http.MethodPost {
		http.Error(w, "ожидается POST", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		RunID        string `json:"runId"`
		ReportSHA256 string `json:"reportSha256"`
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1025))
	if err != nil || len(raw) > 1024 || len(bytes.TrimSpace(raw)) > 0 && decodeOptimizerRun(raw, &body) != nil ||
		body.RunID != "" && !validOptimizerRunID(body.RunID) ||
		body.ReportSHA256 != "" && (body.RunID == "" || !decisionValidHash(body.ReportSHA256)) {
		http.Error(w, "некорректная версия отчёта", http.StatusBadRequest)
		return
	}
	var msg string
	if body.ReportSHA256 == "" {
		msg, err = d.applyOpt(body.RunID)
	} else {
		msg, err = d.saveOptProposal(body.RunID, body.ReportSHA256)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "applied": false, "releaseAllowed": false, "stage": "IMPLEMENTED", "text": msg})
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
