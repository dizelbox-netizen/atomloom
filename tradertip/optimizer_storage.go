package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

var optimizerConfigMu sync.Mutex
var optimizerRegistryMu sync.Mutex

// The optional default is retained for legacy local helper callers. Production
// paths pass the actual --data directory, including CLI and background jobs.
func optimizerDataRoot(roots []string) string {
	if len(roots) == 0 {
		return "data"
	}
	return roots[0]
}
func optimizerPath(root, name string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("optimizer data directory not configured")
	}
	return filepath.Join(root, "tune", name), nil
}
func readOptimizerFile(root, name string) ([]byte, error) {
	path, err := optimizerPath(root, name)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readOptimizerArtifact(f, name)
}

func readOptimizerArtifact(f *os.File, name string) ([]byte, error) {
	var reader io.Reader = f
	limit := 0
	switch {
	case name == "optimizer.json", name == optimizerRunHead, filepath.Base(name) == "start.json", filepath.Base(name) == "commit.json":
		limit = 1 << 20
	case strings.HasPrefix(name, "opt-runs"+string(filepath.Separator)):
		limit = researchstore.ObjectMaxBytes
	}
	if limit > 0 {
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > int64(limit) {
			return nil, fmt.Errorf("invalid or oversized optimizer artifact")
		}
		reader = io.LimitReader(f, int64(limit)+1)
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(raw) > limit {
		return nil, fmt.Errorf("optimizer artifact exceeds storage limit")
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("optimizer artifact is empty")
	}
	return raw, nil
}
func overlayOptimizerCfg(raw []byte, cfg *optCfg) error {
	if strictjson.Check(raw) != nil {
		return fmt.Errorf("invalid or ambiguous optimizer configuration")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return fmt.Errorf("optimizer configuration object required")
	}
	// Earlier writers emitted null for these optional ranges. Their established
	// meaning is to use the existing axis values, just like an empty range.
	for _, name := range []string{"atr_stop_ks", "atr_take_ks", "atr_trail_ks"} {
		if bytes.Equal(bytes.TrimSpace(fields[name]), []byte("null")) {
			fields[name] = json.RawMessage("[]")
		}
	}
	normalized, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return strictjson.Overlay(normalized, cfg)
}
func validateOptCfg(cfg optCfg) error {
	if math.IsNaN(cfg.InitialCapital) || math.IsInf(cfg.InitialCapital, 0) || cfg.InitialCapital < 0 {
		return fmt.Errorf("invalid optimizer initial capital")
	}
	if cfg.RandomSeed != "" {
		if _, err := optimizerSeed(cfg.RandomSeed); err != nil {
			return err
		}
	}
	if cfg.ProfileRuns <= 0 {
		return fmt.Errorf("positive profile_runs required")
	}
	if cfg.Mode != "layered" && cfg.Mode != "legacy" || cfg.Engine != "tpe" && cfg.Engine != "ga" {
		return fmt.Errorf("unknown optimizer mode or engine")
	}
	switch cfg.SearchObjective {
	case "", optSearchGrossEdge, optSearchNetCapital: // Stored older runs omit the objective.
	default:
		return fmt.Errorf("неизвестная цель поиска оптимизатора")
	}
	if cfg.TPESampler != "" && cfg.TPESampler != optBudgetedTPE {
		return fmt.Errorf("неизвестная версия алгоритма TPE")
	}
	if cfg.ValidationShortlist != "" && cfg.ValidationShortlist != optDistinctTradePaths {
		return fmt.Errorf("неизвестное правило отбора проверочных кандидатов")
	}
	if len(cfg.Strategies) > 0 {
		if cfg.Mode == "legacy" {
			return fmt.Errorf("выбор стратегий требует расширенного подбора")
		}
		if _, err := strategy.TechnicalNames(cfg.Strategies); err != nil {
			return err
		}
	}
	if cfg.OptDays <= 0 || cfg.ValDays <= 0 || cfg.ShiftDays <= 0 || cfg.Folds <= 0 || cfg.MinDays <= 0 || cfg.MaxRuns <= 0 || cfg.MaxRuns > math.MaxInt32 || cfg.MaxMinutes <= 0 || int64(cfg.MaxMinutes) > math.MaxInt64/int64(time.Minute) {
		return fmt.Errorf("positive representable optimizer windows and budgets required")
	}
	if cfg.ChunkSize < 2 || cfg.ChunkSize > 8 || cfg.TopK <= 0 || cfg.PopSize < 2 || cfg.Elitism < 0 || cfg.Elitism >= cfg.PopSize || cfg.Generations <= 0 || cfg.SeedRandom < 0 || cfg.SeedTop < 0 {
		return fmt.Errorf("invalid optimizer search dimensions")
	}
	if cfg.Finalize != "vote" && cfg.Finalize != "best" || cfg.MinTestFrac < 0 || cfg.MinTestFrac > 1 || cfg.WFMinTrades <= 0 {
		return fmt.Errorf("invalid optimizer validation settings")
	}
	remaining := int(^uint(0)>>1) - cfg.OptDays
	if cfg.ValDays > remaining || remaining-cfg.ValDays < 3 {
		return fmt.Errorf("optimizer window arithmetic overflow")
	}
	remaining -= cfg.ValDays + 3
	if cfg.Folds-1 > remaining/cfg.ShiftDays || cfg.SeedRandom > int(^uint(0)>>1)-cfg.SeedTop {
		return fmt.Errorf("optimizer search arithmetic overflow")
	}
	return nil
}
func readOptCfg(root string) (optCfg, error) {
	cfg := defaultOptCfg()
	raw, err := readOptimizerFile(root, "optimizer.json")
	if err != nil {
		return cfg, err
	}
	if raw != nil {
		if err := overlayOptimizerCfg(raw, &cfg); err != nil {
			return cfg, fmt.Errorf("invalid optimizer configuration: %w", err)
		}
	}
	return cfg, validateOptCfg(cfg)
}
func saveOptimizerCfg(root string, cfg optCfg) error {
	if err := validateOptCfg(cfg); err != nil {
		return err
	}
	path, err := optimizerPath(root, "optimizer.json")
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return durablefile.Write(path, raw, 0600)
}
func readLegacyOptReport(root string) (*optState, error) {
	raw, err := readOptimizerFile(root, "opt-live-report.json")
	if err != nil || raw == nil {
		return nil, err
	}
	var state *optState
	if strictjson.Check(raw) != nil || json.Unmarshal(raw, &state) != nil || state == nil {
		return nil, fmt.Errorf("invalid optimizer report")
	}
	if state.Running {
		return nil, fmt.Errorf("saved optimizer run has no attached running job; review required")
	}
	return state, nil
}
