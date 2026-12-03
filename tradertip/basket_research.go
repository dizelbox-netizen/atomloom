package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/strictjson"
)

const basketResearchRequestSchema = "basket-research-request-v1"
const basketResearchRequestMax = 4 << 20

type basketResearchDeclaration struct {
	Calendar    json.RawMessage              `json:"calendar,omitempty"`
	Schema      string                       `json:"schema"`
	Mode        string                       `json:"mode"`
	Liquidity   *backtest.BasketLiquidity    `json:"liquidity"`
	MaxDrawdown float64                      `json:"maxDrawdown"`
	Metadata    map[string][]json.RawMessage `json:"metadata"`
}

func parseBasketResearchDeclaration(raw []byte) (basketResearchDeclaration, error) {
	var d basketResearchDeclaration
	if len(raw) == 0 || len(raw) > basketResearchRequestMax || strictjson.Check(raw) != nil {
		return d, fmt.Errorf("invalid research declaration")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || d.Schema != basketResearchRequestSchema || d.Mode != "BACKTEST" || d.Liquidity == nil || d.MaxDrawdown <= 0 || d.MaxDrawdown >= 1 {
		return d, fmt.Errorf("explicit BACKTEST execution and drawdown declaration required")
	}
	c := d.Liquidity
	if len(d.Calendar) > 0 {
		if _, e := sessioncalendar.Parse(d.Calendar); e != nil {
			return d, e
		}
	}
	if c.Participation <= 0 || c.Participation > 1 || c.Availability <= 0 || c.Availability > 1 || c.EntryPriceBoundPct < 0 || c.EntryPriceBoundPct >= 1 || c.ExtraSignalDelayBars < 0 || c.ExtraSignalDelayBars > 1440 {
		return d, fmt.Errorf("invalid research liquidity assumptions")
	}
	if c.ParticipationWindowMinutes < 0 || c.ParticipationWindowMinutes > 1440 || c.ParticipationWindowMinutes > 0 && 1440%c.ParticipationWindowMinutes != 0 {
		return d, fmt.Errorf("invalid declared participation period")
	}
	if c.CompactParticipationAudit && c.ParticipationWindowMinutes <= 0 {
		return d, fmt.Errorf("compact participation audit requires an explicit period")
	}
	if c.ExecutionIntervalMinutes != 0 || c.EntryTTLMinutes != 0 {
		if c.ExecutionIntervalMinutes <= 0 || c.ExecutionIntervalMinutes > 1440 || 1440%c.ExecutionIntervalMinutes != 0 || c.EntryTTLMinutes < c.ExecutionIntervalMinutes || c.EntryTTLMinutes > 1440 || c.EntryTTLMinutes%c.ExecutionIntervalMinutes != 0 || c.ParticipationWindowMinutes <= 0 || c.ParticipationWindowMinutes%c.ExecutionIntervalMinutes != 0 {
			return d, fmt.Errorf("explicit compatible execution clock, TTL and participation period required")
		}
	}
	for ticker, records := range d.Metadata {
		if len(records) == 0 {
			return d, fmt.Errorf("empty research metadata declaration")
		}
		for _, raw := range records {
			m, err := marketmeta.Parse(raw)
			if err != nil || m.Info().Ticker != ticker {
				return d, fmt.Errorf("invalid declared instrument metadata")
			}
		}
	}
	return d, nil
}

// Frozen at explicit flag parsing/capture; never reloaded between candidates.
type basketResearchSettings struct {
	mu        sync.RWMutex
	path, raw string
}

var basketResearchConfig basketResearchSettings

func init() {
	flag.Var(&basketResearchConfig, "basket-research-profile", "явный JSON-профиль исторического исполнения/метаданных; без него новые Go-исследования заблокированы")
}
func (s *basketResearchSettings) String() string { s.mu.RLock(); defer s.mu.RUnlock(); return s.path }
func (s *basketResearchSettings) Snapshot() []byte {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return []byte(s.raw)
}

func (s *basketResearchSettings) Set(name string) error {
	path, err := filepath.Abs(name)
	if err != nil || filepath.Ext(path) != ".json" {
		return fmt.Errorf("research profile must be an explicit JSON file")
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		if strings.HasPrefix(part, ".") || part == "Library" {
			return fmt.Errorf("restricted research profile path")
		}
	}
	for p := path; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("research profile path unavailable or linked")
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("research profile unavailable")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > basketResearchRequestMax {
		return fmt.Errorf("research profile must be a bounded regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, basketResearchRequestMax+1))
	if err != nil {
		return err
	}
	if _, err = parseBasketResearchDeclaration(raw); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.raw != "" && s.raw != string(raw) {
		return fmt.Errorf("research declaration already captured; start a separate research invocation")
	}
	s.path, s.raw = path, string(raw)
	return nil
}

func requireBasketResearchDeclaration() error {
	if len(basketResearchConfig.Snapshot()) == 0 {
		return fmt.Errorf("Go-исследование заблокировано: требуется явный --basket-research-profile с моделью исполнения, лимитом просадки и историческими метаданными")
	}
	if basketResearchSession.Snapshot() == nil {
		return fmt.Errorf("Go-исследование заблокировано: требуется --basket-research-session с реестром и архивом исходников")
	}
	return nil
}

func bindBasketLiquidity(d basketResearchDeclaration, p backtest.BasketParams) (backtest.BasketParams, error) {
	if p.Liquidity != nil {
		a, _ := json.Marshal(p.Liquidity)
		b, _ := json.Marshal(d.Liquidity)
		if !bytes.Equal(a, b) {
			return p, fmt.Errorf("conflicting research execution declarations")
		}
	}
	liquidity := *d.Liquidity
	p.Liquidity = &liquidity
	return p, nil
}

func prepareBasketExperiment(raw []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) ([]backtest.BasketStock, backtest.BasketParams, error) {
	d, err := parseBasketResearchDeclaration(raw)
	if err != nil {
		return nil, p, err
	}
	p, err = bindBasketCalendar(d, p)
	if err != nil {
		return nil, p, err
	}
	if p.Risk.MaxDrawdown > 0 && d.MaxDrawdown > p.Risk.MaxDrawdown {
		return nil, p, fmt.Errorf("research declaration would weaken the configured drawdown limit")
	}
	p, err = bindBasketLiquidity(d, p)
	if err != nil {
		return nil, p, err
	}
	p.Risk.MaxDrawdown = d.MaxDrawdown // explicit research input; never an Engine limit
	p.RequireMetadataCoverage = true
	p.EntryJournal = true
	p.RequireResearchProfile = true
	copyStocks, err := prepareBasketSources(d, stocks)
	if err != nil {
		return nil, p, err
	}
	profile, err := backtest.RegisterBasketResearch(ind, copyStocks, p)
	if err != nil {
		return nil, p, err
	}
	p.ResearchProfile = profile
	return copyStocks, p, nil
}

// Sole application-level Go Basket research boundary; no broker or publisher.
func runBasketExperiment(ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
	if err := requireBasketResearchDeclaration(); err != nil {
		return backtest.RejectBasketResearch(p, err.Error())
	}
	return runBasketRegisteredSession(basketResearchSession.Snapshot(), basketResearchConfig.Snapshot(), ind, stocks, p)
}

// Interactive callers and isolated native tasks share the same durable
// execution boundary. Neither path can invoke an unrecorded simulator.
func runBasketRegisteredSession(store *researchstore.Store, raw []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
	return runBasketRecordedExperiment(store, raw, ind, stocks, p)
}

func runBasketDeclaredExperiment(raw []byte, ind interface{}, stocks []backtest.BasketStock, p backtest.BasketParams) *backtest.BasketResult {
	prepared, params, err := prepareBasketExperiment(raw, ind, stocks, p)
	if err != nil {
		return backtest.RejectBasketResearch(p, err.Error())
	}
	return backtest.RunBasket(ind, prepared, params)
}

func basketResearchReportUsable(r backtest.Report) bool {
	return r.InputError == "" && r.Research != nil && r.Research.BindingsConsistent && len(r.ResearchArtifact) > 0
}

func betterBasketResearchReport(a, b backtest.Report) bool {
	if !basketResearchReportUsable(a) {
		return false
	}
	if !basketResearchReportUsable(b) {
		return true
	}
	if a.Calmar != b.Calmar {
		return a.Calmar > b.Calmar
	}
	return a.TotalRetPct > b.TotalRetPct
}
