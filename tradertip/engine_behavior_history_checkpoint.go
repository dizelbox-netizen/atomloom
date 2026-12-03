package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tradertip/internal/durablefile"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
)

const behaviorHistoryCheckpointMaxBytes = 128 << 10

type behaviorHistoryCheckpoint struct {
	dir    string
	source *sandboxTradingCandles
	warn   sync.Once
}

type behaviorHistoryCheckpointReceipt struct {
	Ticker string              `json:"ticker"`
	Info   behaviorHistoryInfo `json:"history"`
	Bars   []moex.Candle       `json:"bars"`
}

type behaviorHistoryCheckpointFile struct {
	Receipt behaviorHistoryCheckpointReceipt `json:"receipt"`
	SHA256  string                           `json:"sha256"`
}

// Only the native Sandbox pipeline has a stable daily source across process
// restarts: the public MOEX ISS TQBR stock board. Other adapters use the in-memory
// instance cache. Restore before the first cycle, outside engine/order locks.
func (e *Engine) restoreBehaviorHistory(ctx context.Context, src CandleSource, stocks []Stock, at time.Time) {
	mixed, ok := src.(*sandboxTradingCandles)
	if !ok || mixed == nil || e.statePath == "" || executionEnvironment(e.br) != "SANDBOX" {
		return
	}
	if public, ok := mixed.history.(*moex.Client); !ok || public == nil {
		return
	}
	generation, tickers := e.behaviorHistoryWatchlist(stocks, at)
	if len(tickers) == 0 || ctx.Err() != nil {
		return
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(e.statePath))
	if err != nil {
		return
	}
	dir = filepath.Join(dir, "moex-tqbr-behavior-daily-v1")
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		log.Print("[behavior] Хранилище дневной истории недоступно")
		return
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		log.Print("[behavior] Хранилище дневной истории недоступно")
		return
	}
	checkpoint := &behaviorHistoryCheckpoint{dir: dir, source: mixed}
	day, kind := behaviorMidnight(at).Format(time.DateOnly), fmt.Sprintf("%T", mixed)
	records := make(map[string]behaviorHistoryResult, len(tickers))
	wanted := make(map[string]bool, len(tickers))
	for _, ticker := range tickers {
		if ctx.Err() != nil {
			return
		}
		wanted[ticker] = true
		if result, ok := checkpoint.read(ticker, kind, day, at); ok {
			records[ticker] = result
		}
	}
	h := &e.behHistory
	h.mu.Lock()
	if h.source != nil {
		h.mu.Unlock()
		return
	}
	h.source, h.day, h.generation = src, day, generation
	h.revision++
	h.records, h.wanted, h.checkpoint = records, wanted, checkpoint
	h.mu.Unlock()
	log.Printf("[behavior] После запуска восстановлено %d дневных историй из %d", len(records), len(wanted))
}

func (c *behaviorHistoryCheckpoint) read(ticker, kind, day string, at time.Time) (behaviorHistoryResult, bool) {
	var file behaviorHistoryCheckpointFile
	raw, err := researchstore.ReadFile(filepath.Join(c.dir, ticker+".json"), behaviorHistoryCheckpointMaxBytes)
	if err != nil || json.Unmarshal(raw, &file) != nil {
		return behaviorHistoryResult{}, false
	}
	r := file.Receipt
	h := r.Info
	if r.Ticker != ticker || h.Source != kind || h.MarketDay != day || h.Issue != "" || h.CompletenessVerified ||
		h.RequestedAt.IsZero() || h.ObservedAt.Before(h.RequestedAt) || h.ObservedAt.After(at) ||
		behaviorMidnight(h.RequestedAt).Format(time.DateOnly) != day || !h.ValidUntil.After(at) ||
		!h.ValidUntil.Equal(behaviorHistoryExpiry(h.ObservedAt)) || h.Rows != len(r.Bars) {
		return behaviorHistoryResult{}, false
	}
	canonical, encodeErr := json.Marshal(file)
	digest, hashErr := behaviorHash(r)
	if encodeErr != nil || hashErr != nil || !bytes.Equal(raw, canonical) || file.SHA256 != digest {
		return behaviorHistoryResult{}, false
	}
	result := validateBehaviorHistoryBars(kind, r.Bars, h.RequestedAt)
	if result.info.Issue != "" || result.info.InputsID != h.InputsID || result.info.Rows != h.Rows {
		return behaviorHistoryResult{}, false
	}
	result.info = h
	result.retryAt = h.ObservedAt.Add(behaviorHistoryTTL - behaviorHistoryRefreshLead)
	return result, true
}

func (c *behaviorHistoryCheckpoint) beginRefresh(src CandleSource, ticker string) string {
	if c == nil || src != c.source || !behaviorTickerPattern.MatchString(ticker) {
		return ""
	}
	path := filepath.Join(c.dir, ticker+".json")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return path
	}
	if err == nil && info.Mode().IsRegular() && os.Remove(path) == nil && durablefile.SyncDir(c.dir) == nil {
		return path
	}
	c.warnWrite()
	return ""
}

func (c *behaviorHistoryCheckpoint) save(path, ticker string, r behaviorHistoryResult) {
	if path == "" {
		return
	}
	receipt := behaviorHistoryCheckpointReceipt{Ticker: ticker, Info: r.info, Bars: r.bars}
	digest, err := behaviorHash(receipt)
	if err == nil {
		var raw []byte
		raw, err = json.Marshal(behaviorHistoryCheckpointFile{Receipt: receipt, SHA256: digest})
		if err == nil && len(raw) <= behaviorHistoryCheckpointMaxBytes && durablefile.Write(path, raw, 0600) == nil {
			return
		}
	}
	c.warnWrite()
}

func (c *behaviorHistoryCheckpoint) warnWrite() {
	c.warn.Do(func() {
		log.Print("[behavior] Не удалось обновить файл дневной истории для следующего запуска")
	})
}
