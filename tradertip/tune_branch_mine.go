// Файл tune_branch_mine.go — CLI и веб-обвязка майнинга правил ведения позиции
// по ветвям (internal/proactive/branchmin.go, 13.10.2026): прогон по истории
// сделок и минуткам, отчёт data/tune/branch-manage.json. Запускается флагом
// --branch-mine=N (N — глубина в торговых днях) или кнопкой на /auto-tune
// (POST /api/tune/branchmine) — выполняется синхронно (секунды: минуты и так
// на диске, сеть не нужна).
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"

	"tradertip/internal/trades"

	"tradertip/internal/aistrat"
	"tradertip/internal/proactive"
	"tradertip/internal/tune"
)

// branchBarsForTickers — минутки по списку тикеров за N дней (raw уже на диске).
func branchBarsForTickers(tickers []string, days int) map[string][]aistrat.Bar {
	out := map[string][]aistrat.Bar{}
	for _, tk := range tickers {
		out[tk] = parseRawMinutes(tk, days+2)
	}
	return out
}

// saveBranchManage — отчёт в data/tune/branch-manage.json (атомарно).
func saveBranchManage(dir string, rep *proactive.BranchMinReport) error {
	if err := os.MkdirAll(filepath.Join(dir, "tune"), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(rep, "", " ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "tune", ".branch-manage.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "tune", "branch-manage.json"))
}

// loadBranchManage — последний отчёт (для страницы /proactive).
func loadBranchManage(dir string) *proactive.BranchMinReport {
	b, err := os.ReadFile(filepath.Join(dir, "tune", "branch-manage.json"))
	if err != nil {
		return nil
	}
	var rep proactive.BranchMinReport
	if json.Unmarshal(b, &rep) != nil {
		return nil
	}
	return &rep
}

// loadProactiveRules — правила для движка: файл читается и валидируется;
// on — один флаг --proactive (модуль либо включён целиком, либо молчит).
// Ошибки не роняют запуск: правила выключены, торговля идёт как раньше.
func loadProactiveRules(path string, on bool) *proactive.Rules {
	if !on {
		return nil
	}
	r, err := proactive.LoadRules(path, true)
	if err != nil {
		log.Printf("[proactive] правила не загружены (%v) — модуль выключен", err)
		return nil
	}
	log.Printf("[proactive] модуль включён, правила из %s: %d шт", path, len(r.Rules))
	return r
}

func activeNames(r *proactive.Rules) []string {
	var out []string
	for _, rule := range r.Rules {
		if r.Enabled(rule.Name) {
			out = append(out, rule.Name)
		}
	}
	return out
}

// runBranchMineCLI — прогон из консоли: --branch-mine=N.
func runBranchMineCLI(dataDir string, days int) {
	all, err := tune.LoadEnriched(dataDir)
	if err != nil {
		log.Fatalf("[branch-mine] %v (сначала --tune-enrich)", err)
	}
	tickers := branchTickers(all)
	rep, text := proactive.MineBranches(days, all, branchBarsForTickers(tickers, days))
	if err := saveBranchManage(dataDir, rep); err != nil {
		log.Printf("[branch-mine] отчёт не сохранён: %v", err)
	}
	if err := proactive.SaveRulesDraft(dataDir, rep); err != nil {
		log.Printf("[branch-mine] черновик правил не сохранён: %v", err)
	}
	fmt.Print(text)
}

// runFilterAuditCLI — аудит фильтров: --filter-audit=N.
func runFilterAuditCLI(dataDir string, days int) {
	cands, err := proactive.LoadCandidates(dataDir, days)
	if err != nil {
		log.Fatalf("[filter-audit] %v", err)
	}
	tickers := map[string]bool{}
	for _, c := range cands {
		tickers[c.Ticker] = true
	}
	bars := map[string][]aistrat.Bar{}
	for tk := range tickers {
		bars[tk] = parseRawMinutes(tk, days+2)
	}
	rep, text := proactive.AuditFilters(days, cands, bars)
	// Цифры 2б из имеющихся данных (точки входа сделок) — до накопления журнала
	// кандидатов (требование к приёмке этапа 2: числа, а не формулировки).
	if all, err := tune.LoadEnriched(dataDir); err == nil {
		tk := map[string]bool{}
		for _, tr := range all {
			tk[tr.Ticker] = true
		}
		tb := map[string][]aistrat.Bar{}
		for t := range tk {
			tb[t] = parseRawMinutes(t, days+2)
		}
		rep.TradeDelay = proactive.AuditEntryDelayOnTrades(days, all, tb)
	}
	if b, err := json.MarshalIndent(rep, "", " "); err == nil {
		p := filepath.Join(dataDir, "tune", "filter-audit.json")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			log.Printf("[filter-audit] отчёт не сохранён: %v", err)
		}
	}
	fmt.Print(text)
}

// branchTickers — уникальные тикеры сделок, отсортированные (стабильный порядок).
func branchTickers(all []trades.Trade) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range all {
		if !seen[t.Ticker] {
			seen[t.Ticker] = true
			out = append(out, t.Ticker)
		}
	}
	sort.Strings(out)
	return out
}
