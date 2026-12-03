package main

import (
	"bytes"
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/marketmeta"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

type basketRequestControl struct{ calls *int }

func (c basketRequestControl) Signal(p []float64) (strategy.Signal, string) {
	if c.calls != nil {
		*c.calls++
	}
	if len(p) == 1 {
		return strategy.Buy, "control"
	}
	if len(p) == 2 {
		return strategy.Sell, "control"
	}
	return strategy.Hold, ""
}
func (basketRequestControl) ResearchDefinition() ([]byte, error) {
	return []byte(`{"schema":"root-causal-control-v1","buyAt":1,"sellAt":2}`), nil
}

func basketRequestFixture(t *testing.T) ([]byte, []backtest.BasketStock, backtest.BasketParams) {
	t.Helper()
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	var cs []moex.Candle
	for i := 0; i < 3; i++ {
		cs = append(cs, moex.Candle{Begin: at.Add(time.Duration(i) * time.Minute), Open: 100, High: 100, Low: 100, Close: 100, Volume: 200000})
	}
	d := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 1, Tick: "0.01", KnownAt: at.Add(-time.Hour), EffectiveFrom: at, EffectiveUntil: at.Add(time.Hour)}
	raw, _ := json.Marshal(d)
	m, err := marketmeta.Declared(raw, at.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	decl := basketResearchDeclaration{Schema: basketResearchRequestSchema, Mode: "BACKTEST", MaxDrawdown: .1, Liquidity: &backtest.BasketLiquidity{Participation: .001, Availability: .5, EntryPriceBoundPct: .002}, Metadata: map[string][]json.RawMessage{"A": {m.Artifact()}}}
	request, err := json.Marshal(decl)
	if err != nil {
		t.Fatal(err)
	}
	p := backtest.BasketParams{Initial: 10000, MinStopPct: .1, MaxPositions: 3, Risk: risk.Config{PerTradeRisk: .01, MaxPosShare: .1, MaxDailyLoss: .02}}
	return request, []backtest.BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p
}

func TestBasketResearchAllApplicationCallsUseCheckedBoundary(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	direct := 0
	for _, name := range files {
		if strings.HasPrefix(name, ".") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		aliases := map[string]bool{}
		for _, im := range file.Imports {
			path, err := strconv.Unquote(im.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if path == "tradertip/internal/backtest" {
				alias := "backtest"
				if im.Name != nil {
					alias = im.Name.Name
				}
				if alias == "." {
					t.Fatal("dot-import bypasses research boundary")
				}
				aliases[alias] = true
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "RunBasket" && sel.Sel.Name != "Run" && sel.Sel.Name != "RunCrossSectional" && sel.Sel.Name != "CrossOnRange") {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || !aliases[id.Name] {
				return true
			}
			direct++
			if name != "basket_research.go" {
				t.Errorf("unchecked research kernel reference in %s", name)
			}
			return true
		})
	}
	if direct != 1 {
		t.Fatalf("expected one checked kernel boundary, got %d", direct)
	}
}

func TestBasketResearchMissingDeclarationDoesNotEvaluateOrTouchDashboard(t *testing.T) {
	_, stocks, p := basketRequestFixture(t)
	calls := 0
	r := runBasketExperiment(basketRequestControl{&calls}, stocks, p)
	if r.Full.InputError == "" || calls != 0 || r.Dates != 0 {
		t.Fatal("missing declaration evaluated a strategy")
	}
	grid := &gridJob{}
	grid.run(context.Background(), nil, 1, 1, 1, false)
	opt := &optJob{}
	opt.run(context.Background(), nil, 1, 1)
	check := &checkCfgJob{}
	check.run(context.Background(), nil, 1, 1)
	for _, reason := range []string{grid.snapshot().Error, opt.snapshot().Error, check.snapshot().Error} {
		if !strings.Contains(reason, "--basket-research-profile") {
			t.Fatalf("preflight did not return actionable research failure: %s", reason)
		}
	}
}

func TestBasketResearchDeclaredPositivePathBindsWithoutMutatingInputs(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	calls := 0
	r := runBasketDeclaredExperiment(raw, basketRequestControl{&calls}, stocks, p)
	if r.Full.InputError != "" || calls == 0 || r.Full.Research == nil || !r.Full.Research.BindingsConsistent || len(r.Full.ResearchArtifact) == 0 || r.LiquidityExecution.Model != "basket-closed-window-capacity-v1" {
		t.Fatalf("declared execution rejected: %+v", r.InputAudit)
	}
	if p.Risk.MaxDrawdown != 0 || p.Liquidity != nil || len(stocks[0].Metadata) != 0 {
		t.Fatal("research modified caller state")
	}
	if r.Full.Research.ExecutionAuthorized || r.Full.Research.LiveAuthorized || r.Full.Research.EconomicsValidated {
		t.Fatal("research bound inputs granted approval")
	}
}

func TestBasketResearchCannotWeakenConfiguredLimits(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	p.Risk.MaxDrawdown = .05
	r := runBasketDeclaredExperiment(raw, basketRequestControl{}, stocks, p)
	if !strings.Contains(r.Full.InputError, "weaken") || r.Dates != 0 || p.Risk.MaxDrawdown != .05 {
		t.Fatal("declaration weakened configured drawdown")
	}
}

func TestBasketResearchStrictDeclarationRejectsUnknownAliasesAndModes(t *testing.T) {
	raw, _, _ := basketRequestFixture(t)
	for _, changed := range [][]byte{
		bytes.Replace(raw, []byte(`"mode":"BACKTEST"`), []byte(`"mode":"LIVE"`), 1),
		bytes.Replace(raw, []byte(`"maxDrawdown":0.1`), []byte(`"maxDrawdown":0`), 1),
		append(append([]byte(nil), raw[:len(raw)-1]...), []byte(`,"LiveAuthorized":true}`)...),
		append(append([]byte(nil), raw[:len(raw)-1]...), []byte(`,"Schema":"override"}`)...),
		append(append([]byte(nil), raw...), []byte(` {}`)...),
	} {
		if _, err := parseBasketResearchDeclaration(changed); err == nil {
			t.Fatal("ambiguous/authoritative research declaration accepted")
		}
	}
}

func TestBasketResearchCaptureIsImmutableAndCannotReloadBetweenCandidates(t *testing.T) {
	raw, _, _ := basketRequestFixture(t)
	base, err := os.MkdirTemp("/private/tmp", "basket-profile-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	path := filepath.Join(base, "profile.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var s basketResearchSettings
	if err := s.Set(path); err != nil {
		t.Fatal(err)
	}
	copy := s.Snapshot()
	copy[0] = 'x'
	if !bytes.Equal(s.Snapshot(), raw) {
		t.Fatal("snapshot aliases caller bytes")
	}
	changed := bytes.Replace(raw, []byte(`"maxDrawdown":0.1`), []byte(`"maxDrawdown":0.2`), 1)
	if err := os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(s.Snapshot(), raw) || s.Set(path) == nil {
		t.Fatal("changed file silently replaced captured research declaration")
	}
}

func TestBasketResearchRejectsLinksHiddenPathsAndOversizedFiles(t *testing.T) {
	raw, _, _ := basketRequestFixture(t)
	base, err := os.MkdirTemp("/private/tmp", "basket-paths-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	valid := filepath.Join(base, "profile.json")
	if err := os.WriteFile(valid, raw, 0600); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(base, "linked.json")
	if err := os.Symlink(valid, linked); err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(base, "directory.json")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	large := filepath.Join(base, "large.json")
	f, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(basketResearchRequestMax + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	for _, path := range []string{linked, directory, large, filepath.Join(base, ".hidden", "profile.json")} {
		var s basketResearchSettings
		if s.Set(path) == nil {
			t.Fatalf("unsafe profile path accepted: %s", path)
		}
	}
}

func TestBasketResearchSupportsAdjacentHistoricalMetadataPeriods(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	var d basketResearchDeclaration
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	at := stocks[0].Candles[0].Begin
	var records []json.RawMessage
	for i := 0; i < 2; i++ {
		from, until := at, at.Add(2*time.Minute)
		tick := "0.01"
		if i == 1 {
			from, until = until, at.Add(time.Hour)
			tick = "0.1"
		}
		decl := marketmeta.Declaration{Schema: marketmeta.DeclaredSchema, Ticker: "A", Board: "TQBR", Lot: 1, Tick: tick, KnownAt: at.Add(-time.Hour), EffectiveFrom: from, EffectiveUntil: until}
		b, _ := json.Marshal(decl)
		m, err := marketmeta.Declared(b, at.AddDate(0, 0, 1))
		if err != nil {
			t.Fatal(err)
		}
		records = append(records, m.Artifact())
	}
	d.Metadata["A"] = records
	raw, _ = json.Marshal(d)
	r := runBasketDeclaredExperiment(raw, basketRequestControl{}, stocks, p)
	if r.Full.InputError != "" || r.Full.Research == nil {
		t.Fatalf("adjacent declared periods rejected: %s", r.Full.InputError)
	}
}

func TestBasketResearchMissingHistoricalMetadataIsExplicitFailure(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	var d basketResearchDeclaration
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	d.Metadata = nil
	raw, _ = json.Marshal(d)
	r := runBasketDeclaredExperiment(raw, basketRequestControl{}, stocks, p)
	if r.Full.InputError == "" || r.Dates != 0 || r.InputAudit.ResearchIssue == "" {
		t.Fatal("missing historical metadata became successful cash result")
	}
}

func TestBasketResearchRejectedOrUnboundReportCannotWinSelection(t *testing.T) {
	raw, stocks, p := basketRequestFixture(t)
	valid := runBasketDeclaredExperiment(raw, basketRequestControl{}, stocks, p).Full
	if !basketResearchReportUsable(valid) {
		t.Fatal("positive registered fixture is not usable")
	}
	for _, invalid := range []backtest.Report{{Calmar: 1e9, TotalRetPct: 999}, {InputError: "rejected", Calmar: 1e9, TotalRetPct: 999}} {
		if betterBasketResearchReport(invalid, valid) || !betterBasketResearchReport(valid, invalid) {
			t.Fatal("unbound/rejected report defeated bound result")
		}
	}
}
