package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/sourcebundle"
	"tradertip/internal/strictjson"
)

type basketSessionRequest struct {
	Schema         string `json:"schema"`
	Mode           string `json:"mode"`
	Store          string `json:"store"`
	SourceManifest string `json:"sourceManifest"`
	SourceArchive  string `json:"sourceArchive"`
	CodeID         string `json:"codeID"`
}
type basketSessionSettings struct {
	mu            sync.RWMutex
	path, request string
	store         *researchstore.Store
}

var basketResearchSession basketSessionSettings

func init() {
	flag.Var(&basketResearchSession, "basket-research-session", "явная BACKTEST-сессия: изолированный реестр и точный архив Go-исходников; обязательна для новых исследований")
}
func (s *basketSessionSettings) String() string { s.mu.RLock(); defer s.mu.RUnlock(); return s.path }
func (s *basketSessionSettings) Snapshot() *researchstore.Store {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store
}
func (s *basketSessionSettings) Set(name string) error {
	raw, e := researchstore.ReadFile(name, 1<<20)
	if e != nil {
		return fmt.Errorf("research session unavailable")
	}
	if strictjson.Check(raw) != nil {
		return fmt.Errorf("ambiguous research session")
	}
	var req basketSessionRequest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&req) != nil || req.Schema != "basket-research-session-v1" || req.Mode != "BACKTEST" || req.Store == "" || req.SourceManifest == "" || req.SourceArchive == "" || req.CodeID == "" || !validSessionRelativePaths(req) {
		return fmt.Errorf("explicit BACKTEST store and source snapshot required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.request != "" {
		if s.request != string(raw) {
			return fmt.Errorf("research session already captured")
		}
		return nil
	}
	resolve := func(path string) string {
		if filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(filepath.Dir(name), path)
	}
	manifest, e := researchstore.ReadFile(resolve(req.SourceManifest), sourcebundle.ManifestMaxBytes)
	if e != nil {
		return fmt.Errorf("research source manifest unavailable")
	}
	archive, e := researchstore.ReadFile(resolve(req.SourceArchive), sourcebundle.ArchiveMaxBytes)
	if e != nil {
		return fmt.Errorf("research source archive unavailable")
	}
	store, e := researchstore.Open(resolve(req.Store), manifest, archive, req.CodeID)
	if e != nil {
		return e
	}
	s.path, s.request, s.store = name, string(raw), store
	return nil
}

type basketStockCapture struct {
	Ticker                           string
	Lot, WarmupBars, IntervalMinutes int
	Candles                          []moex.Candle
	ExecutionCandles                 []moex.Candle `json:",omitempty"`
	AI                               []float64
	Metadata                         []string
}

func basketAttemptParts(raw []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) (map[string][]byte, error) {
	p = captureBasketCalendar(raw, p)
	data := make([]basketStockCapture, len(stocks))
	for i, s := range stocks {
		data[i] = basketStockCapture{Ticker: s.Ticker, Lot: s.Lot, WarmupBars: s.WarmupBars, IntervalMinutes: s.IntervalMinutes, Candles: s.Candles, ExecutionCandles: s.ExecutionCandles, AI: s.AI}
		for _, m := range s.Metadata {
			artifact := ""
			if m != nil {
				artifact = string(m.Artifact())
			}
			data[i].Metadata = append(data[i].Metadata, artifact)
		}
	}
	cache, e := json.Marshal(p.Signals)
	if e != nil {
		return nil, fmt.Errorf("signal snapshot unavailable")
	}
	p.Signals = nil
	p.ResearchProfile = nil
	parameters, e := json.Marshal(p)
	if e != nil {
		return nil, fmt.Errorf("parameter snapshot unavailable")
	}
	observations, e := json.Marshal(data)
	if e != nil {
		return nil, fmt.Errorf("data snapshot unavailable")
	}
	definition := []byte("null")
	if definer, ok := ind.(interface{ ResearchDefinition() ([]byte, error) }); ok {
		candidate, e := definer.ResearchDefinition()
		if e == nil && len(candidate) <= 1<<20 {
			definition = append([]byte(nil), candidate...)
		}
	}
	parts := map[string][]byte{"declaration": append([]byte(nil), raw...), "parameters": parameters, "observations": observations, "signals": cache, "definition": definition}
	audit, err := captureBasketVolumeAudit(parts)
	if err != nil {
		return nil, fmt.Errorf("volume conversion receipt unavailable: %w", err)
	}
	if len(audit) > 0 {
		parts["volume_normalization"] = audit
	}
	return parts, nil
}

// Simulate the captured bytes, not caller-owned slices that could change after
// capture and before registration. JSON-excluded profile fields are rebuilt by
// the existing declared execution boundary.
func frozenBasketAttempt(parts map[string][]byte) ([]backtest.BasketStock, backtest.BasketParams, error) {
	var data []basketStockCapture
	var p backtest.BasketParams
	if json.Unmarshal(parts["parameters"], &p) != nil || json.Unmarshal(parts["observations"], &data) != nil || json.Unmarshal(parts["signals"], &p.Signals) != nil {
		return nil, p, fmt.Errorf("captured request cannot be reconstructed")
	}
	stocks := make([]backtest.BasketStock, len(data))
	for i, d := range data {
		stocks[i] = backtest.BasketStock{Ticker: d.Ticker, Lot: d.Lot, WarmupBars: d.WarmupBars, IntervalMinutes: d.IntervalMinutes, Candles: d.Candles, ExecutionCandles: d.ExecutionCandles, AI: d.AI}
		for _, raw := range d.Metadata {
			m, e := marketmeta.Parse([]byte(raw))
			if e != nil {
				return nil, p, e
			}
			stocks[i].Metadata = append(stocks[i].Metadata, m)
		}
	}
	return stocks, p, nil
}

func runBasketRecordedExperiment(store *researchstore.Store, raw []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) (result *backtest.BasketResult) {
	reject := func(reason, id, state, terminal string, recorded bool) *backtest.BasketResult {
		r := backtest.RejectBasketResearch(p, reason)
		code := ""
		if store != nil {
			code = store.CodeID()
		}
		r.Attempt = &backtest.BasketAttempt{ID: id, CodeID: code, State: state, TerminalHash: terminal, Recorded: recorded}
		return r
	}
	if store == nil {
		return reject("Go-исследование заблокировано: требуется --basket-research-session", "", "UNRECORDED", "", false)
	}
	attempt, e := store.Begin("BASKET")
	if e != nil {
		return reject("research STARTED persistence failed", "", "UNRECORDED", "", false)
	}
	id := attempt.ID()
	fail := func(reason string) *backtest.BasketResult {
		h, e := attempt.Finish("FAILED", nil, reason)
		return reject(reason, id, "FAILED", h, e == nil)
	}
	defer func() {
		if recover() != nil {
			result = fail("research strategy or snapshot exception; no result admitted")
		}
	}()
	parts, e := basketAttemptParts(raw, ind, stocks, p)
	if e != nil {
		return fail(e.Error())
	}
	if e = attempt.Capture(parts); e != nil {
		return fail("research input persistence failed; no simulation admitted")
	}
	frozenStocks, frozenParams, e := frozenBasketAttempt(parts)
	if e != nil {
		return fail("research captured input reconstruction failed")
	}
	if e = verifyBasketCacheDependency(store, frozenParams.Signals); e != nil {
		result = backtest.RejectBasketResearch(frozenParams, e.Error())
	} else {
		result = runBasketDeclaredExperiment(parts["declaration"], ind, frozenStocks, frozenParams)
	}
	if result == nil {
		return fail("research simulator returned no result")
	}
	if info := result.Full.Research; info != nil {
		var compact bytes.Buffer
		if json.Compact(&compact, parts["definition"]) != nil || researchstore.Hash(compact.Bytes()) != info.StrategyID {
			return fail("strategy differs from the captured research definition")
		}
		info.AttemptID = id
		info.DeclaredCodeID = store.CodeID()
	}
	encoded, e := json.Marshal(result)
	if e != nil {
		return fail("research result serialization failed; no result admitted")
	}
	status, reason := "TESTED", ""
	if result.Full.InputError != "" {
		status = "REJECTED"
		reason = "research input or profile rejected"
	}
	terminal, e := attempt.Finish(status, encoded, reason)
	if e != nil {
		return reject("research terminal persistence failed; result not eligible", id, "INCOMPLETE", "", false)
	}
	result.Attempt = &backtest.BasketAttempt{ID: id, CodeID: store.CodeID(), State: status, TerminalHash: terminal, Recorded: true}
	return result
}

// Portable source names remain verified by sourcebundle. Path fields in this
// session are never taken from strategy/AI output, and may not traverse parents.
func validSessionRelativePaths(req basketSessionRequest) bool {
	for _, name := range []string{req.Store, req.SourceManifest, req.SourceArchive} {
		for _, part := range strings.Split(filepath.ToSlash(name), "/") {
			if part == ".." || strings.HasPrefix(part, ".") || part == "Library" {
				return false
			}
		}
	}
	return true
}
