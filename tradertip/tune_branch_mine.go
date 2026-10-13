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
