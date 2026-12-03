package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/executionprofile"
	"tradertip/internal/intraday"
	"tradertip/internal/model"
	"tradertip/internal/moex"
	"tradertip/internal/portfoliorelease"
	"tradertip/internal/proactive"
	"tradertip/internal/reconciliation"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func portfolioFixtureBook(at time.Time, bidUnits, bidNano, askUnits, askNano int) broker.EvidenceDocument {
	return broker.EvidenceDocument{
		Kind: "/tinkoff.public.invest.api.contract.v1.MarketDataService/GetOrderBook", RequestedAt: at.Add(-100 * time.Millisecond), ReceivedAt: at,
		Request: json.RawMessage(`{"instrumentId":"SBER","depth":1}`),
		Response: json.RawMessage(fmt.Sprintf(`{"figi":"SBER","depth":1,"orderbookTs":%q,"bids":[{"price":{"units":%q,"nano":%d},"quantity":"20"}],"asks":[{"price":{"units":%q,"nano":%d},"quantity":"20"}]}`,
			at.UTC().Format(time.RFC3339Nano), fmt.Sprint(bidUnits), bidNano, fmt.Sprint(askUnits), askNano)),
	}
}

func portfolioFixtureEntryOrder(account, id, instrument string, created, captured time.Time, requested, executed int) broker.EvidenceDocument {
	status := "EXECUTION_REPORT_STATUS_FILL"
	if requested > executed {
		status = "EXECUTION_REPORT_STATUS_CANCELLED"
	}
	return broker.EvidenceDocument{
		Kind: "/tinkoff.public.invest.api.contract.v1.SandboxService/GetSandboxOrderState", RequestedAt: captured, ReceivedAt: captured,
		Request: json.RawMessage(fmt.Sprintf(`{"accountId":%q,"orderId":%q}`, account, id)),
		Response: json.RawMessage(fmt.Sprintf(`{"orderId":%q,"figi":%q,"orderDate":%q,"direction":"ORDER_DIRECTION_BUY","executionReportStatus":%q,"lotsRequested":"%d","lotsExecuted":"%d"}`,
			id, instrument, created.UTC().Format(time.RFC3339Nano), status, requested, executed)),
	}
}

func signedProfileFixture(t *testing.T, store portfolioReleaseStore, signer ed25519.PrivateKey, proposal string, now time.Time, definition *executionprofile.Definition, preset string, edit func(*portfoliorelease.PortfolioReview)) []byte {
	dataID := strings.Repeat("a", 64)
	return signedProfileFixtureWithSources(t, store, signer, proposal, now, definition, preset, dataID, []string{dataID}, edit)
}

func signedProfileFixtureWithSources(t *testing.T, store portfolioReleaseStore, signer ed25519.PrivateKey, proposal string, now time.Time,
	definition *executionprofile.Definition, preset, dataID string, sourceIDs []string, edit func(*portfoliorelease.PortfolioReview)) []byte {
	t.Helper()
	review := portfoliorelease.PortfolioReview{
		Schema: portfoliorelease.PortfolioReviewSchema, ProposalID: proposal, BinarySHA256: store.binary, AccountSHA256: portfoliorelease.PortfolioAccountID(store.account),
		PresetSHA256: researchstore.Hash([]byte(preset)), DefinitionSHA256: definition.Info().ID,
		DataSHA256: dataID, DevelopmentEnd: now.Add(-96 * time.Hour), EvaluationStart: now.Add(-72 * time.Hour), EvaluationEnd: now.Add(-24 * time.Hour),
		NotBefore: now.Add(-12 * time.Hour), ExpiresAt: now.Add(24 * time.Hour), InitialEquity: 10000, FinalEquity: 10042, Costs: 10.5, MaxDrawdown: 0.01,
	}
	from, until := review.EvaluationStart, review.EvaluationEnd
	buy := from.Add(time.Hour)
	sell := buy.Add(2 * broker.TopOfBookBenchmarkMaxAge)
	buyRef := buy.Add(-time.Second)
	dip := buyRef.Add(broker.TopOfBookBenchmarkMaxAge)
	sellRef := dip.Add(broker.TopOfBookBenchmarkMaxAge)
	tape, err := json.Marshal(portfoliorelease.PortfolioMarketTape{Schema: portfoliorelease.PortfolioMarketTapeSchema, OrderBook: []broker.EvidenceDocument{
		portfolioFixtureBook(buyRef, 99, 500000000, 99, 750000000),
		portfolioFixtureBook(dip, 90, 100000000, 90, 200000000),
		portfolioFixtureBook(sellRef, 104, 750000000, 105, 0),
	}})
	if err != nil {
		t.Fatal(err)
	}
	review.MarketTapeSHA256 = researchstore.Hash(tape)
	evaluation, err := json.Marshal(portfoliorelease.PortfolioEvaluation{
		Schema: portfoliorelease.PortfolioEvaluationSchema, DefinitionSHA256: review.DefinitionSHA256, DataSHA256: review.DataSHA256, MarketTape: string(tape),
		EntryOrders: []broker.EvidenceDocument{
			portfolioFixtureEntryOrder(store.account, "a", "SBER", buyRef, until.Add(time.Minute), 10, 10),
		},
		Ledger: reconciliation.Export{Version: 1, Account: store.account, Currency: "RUB", FeeConvention: "SEPARATE", CoverageComplete: true, FeesFinal: true,
			SourceSHA256: sourceIDs,
			Opening:      reconciliation.Snapshot{At: from, Cash: "10000", Positions: map[string]int64{}},
			Closing:      reconciliation.Snapshot{At: until, Cash: "10042", Positions: map[string]int64{}},
			Operations: []reconciliation.Operation{
				{ID: "buy", At: buy, Kind: "BUY", OrderID: "a", Instrument: "SBER", Quantity: 10, Price: "100", CashDelta: "-1000"},
				{ID: "fee-a", At: buy, Kind: "FEE", OrderID: "a", CashDelta: "-1"},
				{ID: "sell", At: sell, Kind: "SELL", OrderID: "b", Instrument: "SBER", Quantity: 10, Price: "104.5", CashDelta: "1045"},
				{ID: "fee-b", At: sell, Kind: "FEE", OrderID: "b", CashDelta: "-2"},
			}, LocalOrders: []reconciliation.LocalOrder{
				{OrderID: "a", Instrument: "SBER", Side: "BUY", Quantity: 10, Notional: "1000", Fee: "1"},
				{OrderID: "b", Instrument: "SBER", Side: "SELL", Quantity: 10, Notional: "1045", Fee: "2"},
			}},
		Equity: []portfoliorelease.PortfolioEquityMark{
			{At: from, Equity: 10000},
			{At: buy, Equity: 9994, Prices: map[string]reconciliation.InstrumentMark{"SBER": {At: buyRef, Price: "99.5"}}},
			{At: dip, Equity: 9900, Prices: map[string]reconciliation.InstrumentMark{"SBER": {At: dip, Price: "90.1"}}},
			{At: sellRef, Equity: 10046.5, Prices: map[string]reconciliation.InstrumentMark{"SBER": {At: sellRef, Price: "104.75"}}},
			{At: sell, Equity: 10042}, {At: until, Equity: 10042},
		},
		FillReferences: map[string]portfoliorelease.FillReference{
			"buy":  {At: buyRef, Instrument: "SBER", Bid: 99.5, Ask: 99.75},
			"sell": {At: sellRef, Instrument: "SBER", Bid: 104.75, Ask: 105},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	review.EvaluationSHA256 = researchstore.Hash(evaluation)
	if edit != nil {
		edit(&review)
	}
	return signPortfolioFixture(t, signer, review, portfoliorelease.PortfolioPackage{Preset: preset, Definition: string(definition.Artifact()), Evaluation: string(evaluation)})
}

func signPortfolioFixture(t *testing.T, signer ed25519.PrivateKey, review portfoliorelease.PortfolioReview, pack portfoliorelease.PortfolioPackage) []byte {
	t.Helper()
	body, err := json.Marshal(review)
	if err != nil {
		t.Fatal(err)
	}
	pack.Review, pack.Signature = string(body), base64.StdEncoding.EncodeToString(ed25519.Sign(signer, body))
	raw, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func portfolioProposalFixture(t *testing.T) (*dashboard, string) {
	return portfolioProposalFixtureWithData(t, nil, nil)
}

func portfolioProposalFixtureWithData(t *testing.T, source *optimizerArchiveView, attach func(*optRes), engines ...*Engine) (*dashboard, string) {
	t.Helper()
	return portfolioProposalFixtureConfigured(t, defaultOptCfg(), source, attach, engines...)
}

func portfolioProposalFixtureConfigured(t *testing.T, cfg optCfg, source *optimizerArchiveView, attach func(*optRes), engines ...*Engine) (*dashboard, string) {
	t.Helper()
	d, _ := tuneTestDashboard(t)
	if len(engines) == 1 {
		d.eng = engines[0]
	}
	d.tuneDataDir, _ = filepath.EvalSymlinks(d.tuneDataDir)
	if source != nil {
		d.optArchive = &optimizerArchive{view: *source}
	}
	job, ctx, err := d.claimOptimizerJob(20, 2, cfg)
	if err != nil {
		t.Fatal(err)
	}
	end := time.Now().In(risk.MSK).AddDate(0, 0, -6)
	job.st.Folds = []wfFold{{OptStart: end.AddDate(0, 0, -10).Format(time.DateOnly), OptEnd: end.AddDate(0, 0, -3).Format(time.DateOnly),
		ValStart: end.AddDate(0, 0, -2).Format(time.DateOnly), ValEnd: end.Format(time.DateOnly)}}
	job.st.Best = &optRes{Valid: true, Stable: true, Desc: "synthetic reviewed run", CapitalPnL: 24, TestPnL: 10, FoldsOK: 1,
		ValidationScope: "independent_flat_fold_sum_not_portfolio_return", Validation: []optFoldResult{
			{Window: job.st.Folds[0], Status: "TESTED", Metrics: &optFoldMetrics{Initial: 1e6, Capital: 1000010, EquityPnL: 10, Trades: 20}},
		}}
	if attach != nil {
		attach(job.st.Best)
	}
	if err := job.publishTerminal(ctx, d.tuneDataDir); err != nil {
		t.Fatal(err)
	}
	if _, err := d.applyOpt(job.snapshot().RunID); err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join(d.tuneDataDir, "tune", "policy-proposals", "*.json"))
	if err != nil || len(paths) != 1 {
		t.Fatal("expected an explicit linked optimizer proposal", paths, err)
	}
	return d, strings.TrimSuffix(filepath.Base(paths[0]), ".json")
}

func TestPortfolioReleaseBindsOptimizerStrategySelection(t *testing.T) {
	cfg := defaultOptCfg()
	cfg.Strategies = []string{"моментум"}
	d, proposal := portfolioProposalFixtureConfigured(t, cfg, nil, nil)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store := portfolioReleaseStore{root: d.tuneDataDir, binary: strings.Repeat("b", 64), account: "fixture", trust: pub}
	var output bytes.Buffer
	if err := describePortfolioCandidate(store.root, proposal, &output); err != nil {
		t.Fatal(err)
	}
	var candidate struct{ PresetDraft profileSpec }
	if err := json.Unmarshal(output.Bytes(), &candidate); err != nil || candidate.PresetDraft.Flags["strategy"] != "моментум" {
		t.Fatalf("candidate lost its strategy selection: %+v %v", candidate, err)
	}
	engine := recoveryEngine(t, "", &fakeBroker{}, nil)
	pipeline := portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0)
	for _, tc := range []struct{ name, selected, preset, reason string }{
		{"matches", "моментум", "моментум", ""},
		{"different candidate", "канал", "канал", "набор стратегий кандидата"},
		{"missing preset", "моментум", "", "должен содержать --strategy"},
		{"preset differs from definition", "канал", "моментум", "набор --strategy отличается"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			definition := portfolioFixtureDefinition(t, engine, optimizerStrategySet([]string{tc.selected}), pipeline)
			preset := `{"name":"strategy-review","flags":{}}`
			if tc.preset != "" {
				preset = `{"name":"strategy-review","flags":{"strategy":` + strconv.Quote(tc.preset) + `}}`
			}
			now := time.Now().UTC()
			raw := signedProfileFixture(t, store, signer, proposal, now, definition, preset, nil)
			_, err := store.verifyApproval(raw, now)
			if tc.reason != "" {
				if err == nil || !strings.Contains(err.Error(), tc.reason) {
					t.Fatalf("mismatched strategy passed: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.switchProfile("none", raw, false, now); err != nil {
				t.Fatal(err)
			}
			selected, err := store.loadSelected(now)
			if err != nil {
				t.Fatal(err)
			}
			old := flag.CommandLine
			flags := flag.NewFlagSet(t.Name(), flag.ContinueOnError)
			flag.CommandLine = flags
			t.Cleanup(func() { flag.CommandLine = old })
			include := flags.String("strategy", "", "")
			if err := applyPortfolioPreset(selected.Preset(), nil); err != nil || *include != cfg.Strategies[0] {
				t.Fatalf("startup lost the selected strategy: %q %v", *include, err)
			}
		})
	}
}

func TestPortfolioReleaseMatchesRecordedSandboxLimits(t *testing.T) {
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	newEngine := func(scale float64, quota int) *Engine {
		e := recoveryEngine(t, "", &admissionIdentityBroker{account: "fixture"}, nil)
		e.cfg.MinEntryScore, e.cfg.ContradictThr, e.cfg.MinEntryPrice, e.cfg.Trailing = .63, .35, 10, true
		e.cfg.MaxShare, e.cfg.MinPositionValue, e.cfg.MaxOrderShare = .005, 1000, .08
		e.cfg.MaxPositions, e.cfg.MaxEntriesDay, e.cfg.MaxDailyLosers = 3, 9, 8
		e.cfg.Cooldown, e.cfg.AfterLossCooldown = 10*time.Minute, 30*time.Minute
		e.cfg.PanicStopPct, e.cfg.LossRecoverPct = .023, .01
		e.SetIntraday(intraday.New(intraday.DefaultConfig()))
		e.cfg.AdvTrialScore, e.cfg.AdvTrialSize = .9, .25
		e.cfg.Proactive = proactive.NewIsolated(proactive.Cfg{Enabled: true, MaxTradesPerDay: quota})
		e.rk = risk.New(risk.Config{MaxPosShare: .05, PerTradeRisk: .008, MaxDailyLoss: .02, MaxDrawdown: .1, UseVolStop: true})
		e.cost = execution.CostModel{CommissionPct: .0005, SpreadPct: .0006, SlippagePct: .0007}
		e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: scale, BlockWR: .3, MinTrades: 7}))
		return e
	}
	development := newEngine(.02, 8)
	development.cfg.MaxPositions = 0
	limits, err := sandboxOptimizerLimits(development)
	if err != nil || limits == nil || limits.EntriesPerDay != 8 || limits.SimulationVersion == 0 {
		t.Fatalf("missing effective development limits: %+v %v", limits, err)
	}
	cfg := defaultOptCfg()
	cfg.InitialCapital = 10000
	d, proposal := portfolioProposalFixtureConfigured(t, cfg, nil, func(best *optRes) {
		best.Cfg = limits.combo(gridCombo{MinScore: .63, ContradictThr: .35, MinEntryPrice: 10, Trailing: true,
			MaxPositions: 3, Intraday: true, Cooldown: 2, LossCooldown: 6, PanicStopPct: .023})
	}, development)
	var output bytes.Buffer
	if err := describePortfolioCandidate(d.tuneDataDir, proposal, &output); err != nil {
		t.Fatal(err)
	}
	var exported struct {
		InitialCapital float64
		SandboxLimits  *optimizerSandboxLimits
		PresetDraft    profileSpec
	}
	if err := json.Unmarshal(output.Bytes(), &exported); err != nil || exported.InitialCapital != cfg.InitialCapital ||
		exported.SandboxLimits == nil || *exported.SandboxLimits != *limits {
		t.Fatalf("candidate export lost recorded controls or starting capital: %+v %v", exported, err)
	}
	for name, expected := range map[string]string{
		"max-positions": "3", "interval": "5", "intraday": "true", "cooldown": "10m0s",
		"after-loss-cooldown": "30m0s", "panic-stop": "0.023", "loss-recover-pct": "0.01",
	} {
		if exported.PresetDraft.Flags[name] != expected {
			t.Fatalf("exported --%s = %q, want %q", name, exported.PresetDraft.Flags[name], expected)
		}
	}
	if names, err := strategy.TechnicalNames(strings.Split(exported.PresetDraft.Flags["strategy"], ",")); err != nil ||
		!slices.Equal(names, strategy.NewSet(strategy.SetConfig{}).Names()) {
		t.Fatalf("exported default technical strategies: %v %v", names, err)
	}
	store := portfolioReleaseStore{root: d.tuneDataDir, binary: strings.Repeat("b", 64), account: "fixture", trust: pub}
	binary := os.Getenv("TRADERTIP_PORTFOLIO_TEST_BINARY")
	if binary != "" {
		raw, err := os.ReadFile(binary)
		if err != nil {
			t.Fatal(err)
		}
		store.binary = researchstore.Hash(raw)
	}
	now := time.Now().UTC()
	for _, tc := range []struct {
		name, reason string
		scale        float64
		quota        int
		change       func(*Engine)
		interval     int
		strategies   []string
	}{
		{name: "same limits", scale: .02, quota: 8},
		{name: "commission drift", scale: .02, quota: 8, reason: "издержки", change: func(e *Engine) { e.cost.CommissionPct = .001 }},
		{name: "spread drift", scale: .02, quota: 8, reason: "издержки", change: func(e *Engine) { e.cost.SpreadPct = .001 }},
		{name: "slippage drift", scale: .02, quota: 8, reason: "издержки", change: func(e *Engine) { e.cost.SlippagePct = .001 }},
		{name: "order budget drift", scale: .02, quota: 8, reason: "лимиты", change: func(e *Engine) { e.cfg.MaxShare = .006 }},
		{name: "unlimited differs from candidate", scale: .02, quota: 8, reason: "--max-positions", change: func(e *Engine) { e.cfg.MaxPositions = 0 }},
		{name: "panic stop drift", scale: .02, quota: 8, reason: "--panic-stop", change: func(e *Engine) { e.cfg.PanicStopPct = .03 }},
		{name: "entry cooldown drift", scale: .02, quota: 8, reason: "--cooldown", change: func(e *Engine) { e.cfg.Cooldown = 15 * time.Minute }},
		{name: "loss cooldown drift", scale: .02, quota: 8, reason: "--after-loss-cooldown", change: func(e *Engine) { e.cfg.AfterLossCooldown = 40 * time.Minute }},
		{name: "loss recovery drift", scale: .02, quota: 8, reason: "--loss-recover-pct", change: func(e *Engine) { e.cfg.LossRecoverPct = 0 }},
		{name: "overnight drift", scale: .02, quota: 8, reason: "--intraday", change: func(e *Engine) { e.SetIntraday(nil) }},
		{name: "wrong decision interval", scale: .02, quota: 8, reason: "--interval", interval: 15},
		{name: "wrong default strategy set", scale: .02, quota: 8, reason: "--strategy", strategies: []string{"моментум"}},
		{name: "daily losing close limit drift", scale: .02, quota: 8, reason: "лимиты", change: func(e *Engine) { e.cfg.MaxDailyLosers++ }},
		{name: "effective proactive quota drift", scale: .02, quota: 7, reason: "лимиты"},
		{name: "adaptive scale drift", scale: .03, quota: 8, reason: "лимиты"},
		{name: "entry threshold drift", scale: .02, quota: 8, reason: "--min-score", change: func(e *Engine) { e.cfg.MinEntryScore = .73 }},
		{name: "conflict threshold drift", scale: .02, quota: 8, reason: "--conflict-thr", change: func(e *Engine) { e.cfg.ContradictThr = .45 }},
		{name: "minimum price drift", scale: .02, quota: 8, reason: "--min-price", change: func(e *Engine) { e.cfg.MinEntryPrice = 5 }},
		{name: "trailing exit drift", scale: .02, quota: 8, reason: "--trail", change: func(e *Engine) { e.cfg.Trailing = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEngine(tc.scale, tc.quota)
			if tc.change != nil {
				tc.change(e)
			}
			interval := tc.interval
			if interval == 0 {
				interval = optimizerCandleMinutes
			}
			definition := portfolioFixtureDefinition(t, e, optimizerStrategySet(tc.strategies), portfolioPipeline([]Stock{{Ticker: "SBER"}}, interval, 30, 0, 0))
			raw := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"reviewed","flags":{}}`, nil)
			if binary != "" {
				packagePath := filepath.Join(t.TempDir(), "package.json")
				if err := os.WriteFile(packagePath, raw, 0600); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(binary, "--portfolio-release", "--action", "verify-package", "--data", store.root,
					"--package", packagePath, "--account", store.account, "--trusted-public-key", hex.EncodeToString(pub))
				cmd.Dir = store.root
				cmd.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=/private/tmp"}
				output, err := cmd.CombinedOutput()
				if tc.reason != "" {
					var refusal *exec.ExitError
					if !errors.As(err, &refusal) || refusal.ExitCode() != 2 || !bytes.Contains(output, []byte(tc.reason)) {
						t.Fatalf("native check of mismatched controls: %v %s", err, output)
					}
				} else {
					var verified struct {
						ReadOnly    bool
						SelectionID string
						Performance portfoliorelease.PortfolioPerformance
					}
					if err != nil || json.Unmarshal(output, &verified) != nil || !verified.ReadOnly || verified.SelectionID != "none" ||
						verified.Performance.NetPnL != 42 || verified.Performance.TradingCosts != 10.5 {
						t.Fatalf("native verification of matching controls: %v %s", err, output)
					}
				}
				if head, err := readPortfolioSelection(store.root); err != nil || head.id() != "none" {
					t.Fatalf("native verification changed the selection: %+v %v", head, err)
				}
			}
			grant, err := store.verifyApproval(raw, now)
			if tc.reason != "" {
				if err == nil || grant != nil || !strings.Contains(err.Error(), tc.reason) {
					t.Fatalf("candidate and reviewed profile have different controls: granted=%t, err=%v", grant != nil, err)
				}
				if head, err := store.switchProfile("none", raw, false, now); err == nil || head.id() != "none" {
					t.Fatalf("activation altered the selection with mismatched controls: %+v %v", head, err)
				}
				return
			}
			if err != nil || grant == nil || grant.Performance().NetPnL != 42 {
				observed, projectionErr := reviewedOptimizerSandboxLimits(definition.PresetInputs())
				t.Fatalf("matching settings lost the independently reviewed result: %v (%v)\nrecorded: %+v\nreviewed: %+v", err, projectionErr, *limits, observed)
			}
		})
	}
	t.Run("independent ledger uses the entire registered capital", func(t *testing.T) {
		other := cfg
		other.InitialCapital = 20000
		d, proposal := portfolioProposalFixtureConfigured(t, other, nil, func(best *optRes) {
			best.Cfg = limits.combo(gridCombo{MinScore: .63, ContradictThr: .35, MinEntryPrice: 10, Trailing: true,
				MaxPositions: 3, Intraday: true, Cooldown: 2, LossCooldown: 6, PanicStopPct: .023})
		}, development)
		different := store
		different.root = d.tuneDataDir
		definition := portfolioFixtureDefinition(t, newEngine(.02, 8), optimizerStrategySet(nil),
			portfolioPipeline([]Stock{{Ticker: "SBER"}}, optimizerCandleMinutes, 30, 0, 0))
		raw := signedProfileFixture(t, different, signer, proposal, now, definition, `{"name":"reviewed","flags":{}}`, nil)
		if head, err := different.switchProfile("none", raw, false, now); err == nil ||
			!strings.Contains(err.Error(), "начальный капитал") || head.id() != "none" {
			t.Fatalf("accepted independent result on different capital: %v", err)
		}
	})
	t.Run("reviewed export becomes the selected preset", func(t *testing.T) {
		definition := portfolioFixtureDefinition(t, newEngine(.02, 8), optimizerStrategySet(nil),
			portfolioPipeline([]Stock{{Ticker: "SBER"}}, optimizerCandleMinutes, 30, 0, 0))
		preset, err := json.Marshal(exported.PresetDraft)
		if err != nil {
			t.Fatal(err)
		}
		raw := signedProfileFixture(t, store, signer, proposal, now, definition, string(preset), nil)
		head, err := store.switchProfile("none", raw, false, now)
		if err != nil || head.Active != researchstore.Hash(raw) {
			t.Fatalf("matching candidate could not be selected: %+v %v", head, err)
		}
		selected, err := store.loadSelected(now)
		if err != nil || !bytes.Equal(selected.Preset(), preset) {
			t.Fatalf("selected package changed the reviewed preset: %v", err)
		}
	})
}

func TestSandboxOptimizerCandidateKeepsResearchParametersOutOfStartup(t *testing.T) {
	cfg := defaultOptCfg()
	input := gridCombo{MaxPositions: 5, Cooldown: 2, LossCooldown: 6}
	report := optState{Configuration: &cfg, SandboxLimits: &optimizerSandboxLimits{SimulationVersion: sandboxOptimizerSimulationVersion}, Best: &optRes{Cfg: input}}
	for _, tc := range []struct {
		name string
		edit func(*optState)
		want string
	}{
		{"ATR stop", func(s *optState) { s.Best.Cfg.ATRStopK = 2 }, "только в симуляторе"},
		{"ATR take", func(s *optState) { s.Best.Cfg.ATRTakeK = 2 }, "только в симуляторе"},
		{"ATR trail", func(s *optState) { s.Best.Cfg.ATRTrailK = 2 }, "только в симуляторе"},
		{"market filter", func(s *optState) { s.Best.Cfg.MarketRegimeGate = 1 }, "только в симуляторе"},
		{"legacy clock", func(s *optState) { s.SandboxLimits.SimulationVersion = 0 }, "измерялись свечами"},
		{"registered hard cap", func(s *optState) { s.SandboxLimits.MaxPositions = 3 }, "зарегистрированного ограничения"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.Best.Cfg = input
			*report.SandboxLimits = optimizerSandboxLimits{SimulationVersion: sandboxOptimizerSimulationVersion}
			tc.edit(&report)
			if draft, err := sandboxOptimizerCandidatePreset(&report); err == nil || !strings.Contains(err.Error(), tc.want) || draft.Flags != nil {
				t.Fatalf("exported a candidate with unsupported conditions: %+v %v", draft, err)
			}
		})
	}
}

func TestPortfolioReleaseRejectsEvaluationUsingOptimizerArchive(t *testing.T) {
	development, validation, archive := strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	now := time.Now().UTC()
	used := func(daysAgo int) *optimizerArchiveView {
		through := now.In(risk.MSK).AddDate(0, 0, -daysAgo)
		return &optimizerArchiveView{ID: archive, From: through.AddDate(0, 0, -19).Format(time.DateOnly), Through: through.Format(time.DateOnly),
			CalendarDays: 20, Tickers: []string{"SBER"}}
	}
	annotate := func(best *optRes) {
		best.Research = &backtest.BasketResearchInfo{DataID: development}
		best.Validation[0].Research = &backtest.BasketResearchInfo{DataID: validation}
	}
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store := portfolioReleaseStore{binary: strings.Repeat("e", 64), account: "fixture", trust: pub}
	engine := recoveryEngine(t, "", &fakeBroker{}, nil)
	def := portfolioFixtureDefinition(t, engine, strategy.NewSet(strategy.SetConfig{}), portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0))
	const preset = `{"name":"test","flags":{}}`
	fresh := strings.Repeat("a", 64)
	for _, test := range []struct {
		name, data, ledgerSource string
		bookMatches              bool
	}{
		{"development dataset", development, fresh, false},
		{"validation dataset", validation, fresh, false},
		{"registered archive", archive, fresh, false},
		{"validation source inside ledger", fresh, strings.ToUpper(validation), false},
		{"validation source matches order book", fresh, fresh, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			attach := annotate
			if test.bookMatches {
				var bookID string
				signedProfileFixture(t, store, signer, fresh, now, def, preset, func(review *portfoliorelease.PortfolioReview) {
					bookID = review.MarketTapeSHA256
				})
				attach = func(best *optRes) {
					annotate(best)
					best.Validation[0].Research.DataID = bookID
				}
			}
			d, proposal := portfolioProposalFixtureWithData(t, used(5), attach)
			localStore := store
			localStore.root = d.tuneDataDir
			raw := signedProfileFixtureWithSources(t, localStore, signer, proposal, now, def, preset, test.data, []string{test.ledgerSource}, nil)
			if _, err := localStore.switchProfile("none", raw, false, now); err == nil || !strings.Contains(err.Error(), "совпадает с источником") {
				t.Errorf("an evaluation reused optimizer data: %v", err)
			}
			if head, err := readPortfolioSelection(localStore.root); err != nil || head.id() != "none" {
				t.Errorf("an overlapping evaluation changed the selected profile: %+v %v", head, err)
			}
		})
	}
	t.Run("separate data", func(t *testing.T) {
		d, proposal := portfolioProposalFixtureWithData(t, used(5), annotate)
		store.root = d.tuneDataDir
		raw := signedProfileFixture(t, store, signer, proposal, now, def, preset, nil)
		if _, err := store.switchProfile("none", raw, false, now); err != nil {
			t.Errorf("separate evaluation rejected: %v", err)
		}
	})

	late, lateProposal := portfolioProposalFixtureWithData(t, used(3), annotate)
	store.root = late.tuneDataDir
	overlap := signedProfileFixture(t, store, signer, lateProposal, now, def, preset, nil)
	if _, err := store.switchProfile("none", overlap, false, now); err == nil || !strings.Contains(err.Error(), "пересекается") {
		t.Errorf("evaluation overlapped the end of the registered archive: %v", err)
	}
	var export struct {
		MinDevelopmentEnd    time.Time `json:"minDevelopmentEnd"`
		DevelopmentDataID    string    `json:"developmentDataID"`
		DevelopmentSourceIDs []string  `json:"developmentSourceIDs"`
	}
	var payload bytes.Buffer
	if err := describePortfolioCandidate(store.root, lateProposal, &payload); err != nil {
		t.Fatal(err)
	}
	archiveDay, err := time.ParseInLocation(time.DateOnly, used(3).Through, risk.MSK)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload.Bytes(), &export); err != nil ||
		!export.MinDevelopmentEnd.Equal(archiveDay.AddDate(0, 0, 1)) ||
		export.DevelopmentDataID != development ||
		!slices.Equal(export.DevelopmentSourceIDs, []string{development, validation, archive}) {
		t.Errorf("export omitted the archive boundary or sources: %+v %v", export, err)
	}
}

func TestPortfolioReleaseCandidateExport(t *testing.T) {
	var limits *optimizerSandboxLimits
	input := gridCombo{Intraday: true, IntradayCutoffMin: 15, IntradayProfitMin: 40, IntradayExitMin: 10,
		MinScore: .612345678901234, MinEntryPrice: 14.75, ContradictThr: .345678901234, Trailing: true, AdvStreak: 2, AdvScale: .02, AdvMinTrades: 7}
	d, id := portfolioProposalFixtureWithData(t, nil, func(best *optRes) { best.Cfg = limits.combo(input) })
	var output bytes.Buffer
	args := []string{"--action", "candidate", "--data", d.tuneDataDir, "--proposal", id}
	if err := runPortfolioRelease(args, &output, io.Discard); err != nil {
		t.Fatal(err)
	}
	var view struct {
		ProposalID          string            `json:"proposalID"`
		RunID               string            `json:"runID"`
		ReportSHA256        string            `json:"reportSHA256"`
		MinDevelopmentEnd   time.Time         `json:"minDevelopmentEnd"`
		Folds               []wfFold          `json:"folds"`
		Candidate           gridCombo         `json:"candidate"`
		IntradayPresetFlags map[string]string `json:"intradayPresetFlags"`
		PresetDraft         profileSpec       `json:"presetDraft"`
		Status              string            `json:"status"`
	}
	if err := json.Unmarshal(output.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	report, err := readStoredOptimizerRun(d.tuneDataDir, view.RunID)
	if err != nil || report == nil || len(view.Folds) != 1 {
		t.Fatalf("missing saved report or folds: %+v %v", view, err)
	}
	lastDay, err := time.ParseInLocation(time.DateOnly, view.Folds[0].ValEnd, risk.MSK)
	if err != nil || view.ProposalID != id || view.ReportSHA256 != report.ReportSHA256 || view.Folds[0] != report.Folds[0] ||
		view.Candidate != report.Best.Cfg || !view.MinDevelopmentEnd.Equal(lastDay.AddDate(0, 0, 1)) || view.Status != "independent_evaluation_required" {
		t.Fatalf("export differs from saved candidate: %+v %v", view, err)
	}
	if head, err := readPortfolioSelection(d.tuneDataDir); err != nil || head.id() != "none" {
		t.Fatalf("candidate export changed selection: %+v %v", head, err)
	}
	params := limits.params(input, 1e6)
	schedule, err := readIntradayMargins(view.IntradayPresetFlags, nil)
	if len(view.IntradayPresetFlags) != 3 || err != nil || schedule.EntryCutoff != 40*time.Minute ||
		schedule.EntryCutoff != time.Duration(params.IntradayEntryCutoffMin)*time.Minute ||
		schedule.ProfitExitBefore != time.Duration(params.IntradayProfitExitMin)*time.Minute ||
		schedule.ExitBefore != time.Duration(params.IntradayExitMin)*time.Minute {
		t.Fatalf("export does not carry effective backtest margins: %+v, %v", view.IntradayPresetFlags, err)
	}
	draft, err := json.Marshal(view.PresetDraft)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := decodePortfolioPreset(draft)
	if err != nil || spec.Flags["min-score"] != "0.612345678901234" || spec.Flags["trail"] != "true" ||
		spec.Flags["min-price"] != "14.75" || spec.Flags["conflict-thr"] != "0.345678901234" ||
		spec.Flags["adv-scale"] != "0.02" || spec.Flags[intradayEntryCutoffFlag] != "40" ||
		spec.Flags["risk-per-trade"] != "" || spec.Flags["account"] != "" {
		t.Fatalf("candidate draft did not preserve the exact startup values: %+v %v", spec, err)
	}
	for _, bad := range []string{"../invalid", strings.Repeat("f", 64)} {
		args[5] = bad
		if err := runPortfolioRelease(args, io.Discard, io.Discard); err == nil {
			t.Fatalf("accepted unknown candidate %q", bad)
		}
	}
}

func TestPortfolioReleaseVerifiesPackageWithoutChangingSelection(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key := hex.EncodeToString(pub)
	store, err := newPortfolioReleaseStore(d.tuneDataDir, "synthetic-account", key)
	if err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	def := portfolioFixtureDefinition(t, e, strategy.NewSet(strategy.SetConfig{}), portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0))
	now := time.Now().UTC()
	name := filepath.Join(d.tuneDataDir, "reviewed.json")
	args := []string{"--data", d.tuneDataDir, "--action", "verify-package", "--account", store.account, "--trusted-public-key", key, "--package", name}
	for _, tc := range []struct {
		name, proposal string
		wantErr        bool
	}{
		{name: "verified", proposal: proposal},
		{name: "unknown proposal", proposal: strings.Repeat("f", 64), wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := signedProfileFixture(t, store, signer, tc.proposal, now, def, `{"name":"reviewed","flags":{}}`, nil)
			if err := os.WriteFile(name, raw, 0600); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			err := runPortfolioRelease(args, &output, io.Discard)
			if (err != nil) != tc.wantErr {
				t.Fatalf("unexpected preflight result: %v", err)
			}
			if !tc.wantErr {
				var result struct {
					ProfileID, ProposalID, SelectionID string
					ReadOnly                           bool
					Performance                        portfoliorelease.PortfolioPerformance
				}
				if err := json.Unmarshal(output.Bytes(), &result); err != nil || result.ProfileID != researchstore.Hash(raw) ||
					result.ProposalID != proposal || result.SelectionID != "none" || !result.ReadOnly || result.Performance.NetPnL != 42 {
					t.Fatalf("incorrect verified performance: %+v %v", result, err)
				}
			}
			if head, err := readPortfolioSelection(d.tuneDataDir); err != nil || head.id() != "none" {
				t.Fatalf("preflight changed selected profile: %+v %v", head, err)
			}
			packagePath, err := store.packagePath(researchstore.Hash(raw))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(packagePath); !os.IsNotExist(err) {
				t.Fatalf("preflight published a profile: %v", err)
			}
		})
	}
}

func TestPortfolioReleaseRejectsPresetDifferentFromReviewedDefinition(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := newPortfolioReleaseStore(d.tuneDataDir, "synthetic-account", hex.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	engine := recoveryEngine(t, "", &fakeBroker{}, nil)
	engine.cfg.MinEntryScore = 0.75
	engine.SetAdaptive(NewAdaptive(adaptiveConfig{Scale: 0.02}))
	engine.SetIntraday(intraday.New(intraday.DefaultConfig()))
	definition := portfolioFixtureDefinition(t, engine, strategy.NewSet(strategy.SetConfig{}), portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0))
	now := time.Now().UTC()
	minutes := int(intraday.DefaultEntryCutoff / time.Minute)
	validPreset := fmt.Sprintf(`{"name":"match","flags":{"min-score":".7500","adv-scale":"2e-2","intraday-entry-cutoff-min":"%d"}}`, minutes)
	valid := signedProfileFixture(t, store, signer, proposal, now, definition, validPreset, nil)
	selected, err := store.switchProfile("none", valid, false, now)
	if err != nil {
		t.Fatal("equivalent numeric values were refused", err)
	}
	for _, tc := range []struct{ flag, value string }{
		{"min-score", "0.60"},
		{"adv-scale", "0.20"},
		{"intraday-entry-cutoff-min", strconv.Itoa(minutes + 1)},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			preset := fmt.Sprintf(`{"name":"mismatch","flags":{%q:%q}}`, tc.flag, tc.value)
			raw := signedProfileFixture(t, store, signer, proposal, now, definition, preset, nil)
			if _, err := store.switchProfile(selected.id(), raw, false, now); err == nil || !strings.Contains(err.Error(), tc.flag) {
				t.Fatalf("selection accepted a setting different from the reviewed value: %v", err)
			}
			if head, err := readPortfolioSelection(store.root); err != nil || head.id() != selected.id() {
				t.Fatalf("mismatched preset changed persisted selection: %+v %v", head, err)
			}
		})
	}
}

func TestPortfolioDevelopmentEndUsesLatestCompleteFold(t *testing.T) {
	folds := []wfFold{
		{OptStart: "2026-10-12", OptEnd: "2026-10-12", ValStart: "2026-10-13", ValEnd: "2026-10-20"},
		{OptStart: "2026-10-01", OptEnd: "2026-10-04", ValStart: "2026-10-05", ValEnd: "2026-10-10"},
	}
	end, err := portfolioDevelopmentEnd(folds)
	if want := time.Date(2026, 10, 21, 0, 0, 0, 0, risk.MSK); err != nil || !end.Equal(want) {
		t.Fatalf("development boundary: %v, %v", end, err)
	}
	folds[1].OptEnd = "2026-10-05"
	if _, err := portfolioDevelopmentEnd(folds); err == nil {
		t.Fatal("accepted overlapping optimization and validation")
	}
}

func portfolioFixtureDefinition(t *testing.T, e *Engine, ind *strategy.Set, pipeline executionprofile.Pipeline) *executionprofile.Definition {
	t.Helper()
	snapshot := mustCandidate(t, e)
	parameters, err := ind.SnapshotDefinition()
	if err != nil {
		t.Fatal(err)
	}
	definition, err := executionprofile.CaptureDefinition(snapshot, parameters, pipeline)
	if err != nil {
		t.Fatal(err)
	}
	return definition
}

func readDashboardPortfolioStatus(t *testing.T, d *dashboard, wantCode int) candidateProfileResponse {
	t.Helper()
	w := httptest.NewRecorder()
	d.apiCandidateProfileHandler(w, httptest.NewRequest(http.MethodGet, "/api/execution/profile", nil))
	var status candidateProfileResponse
	if err := json.Unmarshal(w.Body.Bytes(), &status); w.Code != wantCode || err != nil {
		t.Fatalf("unexpected portfolio status %d: %s", w.Code, w.Body.String())
	}
	return status
}

type researchPortfolioBroker struct {
	*snapshotBroker
	account string
	live    bool
}

func (b *researchPortfolioBroker) Live() bool                { return b.live }
func (b *researchPortfolioBroker) SelectedAccountID() string { return b.account }

func TestPortfolioReleaseRespectsReviewedEquityLimits(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := newPortfolioReleaseStore(d.tuneDataDir, "synthetic-account", hex.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(24 * time.Hour).Add(9 * time.Hour)
	ind := strategy.NewSet(strategy.SetConfig{})
	pipeline := portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0)
	for _, tc := range []struct {
		name, refusal  string
		daily, overall float64
	}{
		{name: "disabled limits"},
		{name: "within both limits", daily: .02, overall: .02},
		{name: "daily stop despite recovery by close", daily: .01, overall: .02, refusal: "дневной лимит просадки"},
		{name: "lifetime stop despite positive result", daily: .02, overall: .01, refusal: "лимит общей просадки"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := recoveryEngine(t, "", &admissionIdentityBroker{account: store.account}, nil)
			e.cfg.MinEntryScore = 0.60
			e.rk = risk.New(risk.Config{MaxDailyLoss: tc.daily, MaxDrawdown: tc.overall})
			definition := portfolioFixtureDefinition(t, e, ind, pipeline)
			raw := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"reviewed","flags":{"min-score":"0.6"}}`, nil)
			var pack portfoliorelease.PortfolioPackage
			var review portfoliorelease.PortfolioReview
			var report portfoliorelease.PortfolioEvaluation
			if json.Unmarshal(raw, &pack) != nil || json.Unmarshal([]byte(pack.Review), &review) != nil || json.Unmarshal([]byte(pack.Evaluation), &report) != nil {
				t.Fatal("invalid fixture package")
			}
			var compressed bytes.Buffer
			writer := gzip.NewWriter(&compressed)
			if _, err := writer.Write([]byte(report.MarketTape)); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			report.MarketTape = "gzip-base64:" + base64.StdEncoding.EncodeToString(compressed.Bytes())
			report.Equity, report.RecomputeEquity = nil, true
			evaluation, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			pack.Evaluation, review.EvaluationSHA256 = string(evaluation), researchstore.Hash(evaluation)
			review.MarketTapeSHA256 = researchstore.Hash([]byte(report.MarketTape))
			for name, candidate := range map[string][]byte{"explicit": raw, "recomputed": signPortfolioFixture(t, signer, review, pack)} {
				t.Run(name, func(t *testing.T) {
					grant, err := store.verify(candidate, now, false)
					if tc.refusal != "" {
						if err == nil || !strings.Contains(err.Error(), tc.refusal) || grant != nil {
							t.Fatalf("expected refusal for %q, got grant %v, error %v", tc.refusal, grant != nil, err)
						}
						if head, err := store.switchProfile("none", candidate, false, now); err == nil || !strings.Contains(err.Error(), tc.refusal) || head.id() != "none" {
							t.Fatalf("activation accepted a package that reached the risk limit: %+v, %v", head, err)
						}
						if head, err := readPortfolioSelection(store.root); err != nil || head.id() != "none" {
							t.Fatalf("rejected activation changed the stored selection: %+v, %v", head, err)
						}
						return
					}
					if err != nil || grant == nil || grant.Performance().NetPnL != 42 {
						t.Fatal("ordinary profitable package must remain usable", err)
					}
				})
			}
		})
	}
}

func TestPortfolioReleaseRespectsReviewedPositionLimit(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := newPortfolioReleaseStore(d.tuneDataDir, "synthetic-account", hex.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(24 * time.Hour).Add(9 * time.Hour)
	pipeline := portfolioPipeline([]Stock{{Ticker: "SBER"}, {Ticker: "FIXTURE"}}, 5, 30, 0, 0)
	ind := strategy.NewSet(strategy.SetConfig{})
	for _, cap := range []int{0, 1, 2} {
		t.Run(strconv.Itoa(cap), func(t *testing.T) {
			e := recoveryEngine(t, "", &admissionIdentityBroker{account: store.account}, nil)
			e.cfg.MaxPositions = cap
			definition := portfolioFixtureDefinition(t, e, ind, pipeline)
			preset := fmt.Sprintf(`{"name":"reviewed","flags":{"max-positions":"%d"}}`, cap)
			raw := signedProfileFixture(t, store, signer, proposal, now, definition, preset, nil)
			var pack portfoliorelease.PortfolioPackage
			var review portfoliorelease.PortfolioReview
			var report portfoliorelease.PortfolioEvaluation
			var market portfoliorelease.PortfolioMarketTape
			if json.Unmarshal(raw, &pack) != nil || json.Unmarshal([]byte(pack.Review), &review) != nil ||
				json.Unmarshal([]byte(pack.Evaluation), &report) != nil || json.Unmarshal([]byte(report.MarketTape), &market) != nil {
				t.Fatal("invalid fixture package")
			}
			var books []broker.EvidenceDocument
			for _, book := range market.OrderBook {
				second := book
				second.Request = bytes.ReplaceAll(book.Request, []byte("SBER"), []byte("FIXTURE"))
				second.Response = bytes.ReplaceAll(book.Response, []byte("SBER"), []byte("FIXTURE"))
				books = append(books, book, second)
			}
			market.OrderBook = books
			ledger := report.Ledger
			ledger.Closing.Cash = "10084"
			for _, op := range report.Ledger.Operations {
				op.ID, op.OrderID = op.ID+"-2", op.OrderID+"-2"
				if op.Instrument != "" {
					op.Instrument = "FIXTURE"
				}
				ledger.Operations = append(ledger.Operations, op)
			}
			for _, order := range report.Ledger.LocalOrders {
				order.OrderID += "-2"
				order.Instrument = "FIXTURE"
				ledger.LocalOrders = append(ledger.LocalOrders, order)
			}
			ledgerJSON, _ := json.Marshal(ledger)
			bookJSON, _ := json.Marshal(market)
			evaluation, err := portfoliorelease.BuildPortfolioEvaluation(ledgerJSON, bookJSON, review.DefinitionSHA256, review.DataSHA256)
			if err != nil {
				t.Fatal(err)
			}
			evaluationJSON, err := portfoliorelease.MarshalPortfolioEvaluation(evaluation)
			if err != nil {
				t.Fatal(err)
			}
			performance, err := portfoliorelease.MeasurePortfolioEvaluation(evaluationJSON)
			if err != nil || performance.NetPnL != 84 {
				t.Fatalf("unexpected profitable fixture: %+v, %v", performance, err)
			}
			pack.Evaluation = string(evaluationJSON)
			review.EvaluationSHA256, review.MarketTapeSHA256 = researchstore.Hash(evaluationJSON), researchstore.Hash([]byte(evaluation.MarketTape))
			review.FinalEquity, review.Costs, review.MaxDrawdown = performance.FinalEquity, performance.TradingCosts, performance.MaxDrawdown
			raw = signPortfolioFixture(t, signer, review, pack)
			grant, err := store.verify(raw, now, false)
			if cap == 1 {
				if grant != nil || err == nil || !strings.Contains(err.Error(), "лимит числа позиций") {
					t.Fatalf("signed package exceeded position limit: grant %v, error %v", grant != nil, err)
				}
				if head, err := store.switchProfile("none", raw, false, now); err == nil || head.id() != "none" {
					t.Fatalf("position limit violation changed profile selection: %+v, %v", head, err)
				}
				return
			}
			if err != nil || grant == nil || grant.Performance().Fills != 4 {
				t.Fatalf("position limit at or below the allowed count was rejected: %v", err)
			}
		})
	}
}

func TestPortfolioReleaseChecksAcceptedEntryQuota(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := newPortfolioReleaseStore(d.tuneDataDir, "synthetic-account", hex.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(24 * time.Hour).Add(9 * time.Hour)
	pipeline := portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0)
	ind := strategy.NewSet(strategy.SetConfig{})
	for _, tc := range []struct {
		name, refuse string
		engine, plan int
		extraDay     int
		extra, omit  bool
	}{
		{name: "partial fills consume one slot", engine: 1},
		{name: "missing admissions", engine: 1, omit: true, refuse: "нужен архив"},
		{name: "no quota keeps existing report usable", omit: true},
		{name: "cancelled order consumes a slot", engine: 1, extra: true, refuse: "лимит 1, принято 2"},
		{name: "proactive limit is stricter", engine: 2, plan: 1, extra: true, refuse: "лимит 1, принято 2"},
		{name: "proactive limit applies without engine limit", plan: 1, extra: true, refuse: "лимит 1, принято 2"},
		{name: "exact quota", engine: 2, extra: true},
		{name: "new Moscow day starts a new quota", engine: 1, extra: true, extraDay: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := recoveryEngine(t, "", &admissionIdentityBroker{account: store.account}, nil)
			e.cfg.MaxEntriesDay = tc.engine
			if tc.plan > 0 {
				e.cfg.Proactive = proactive.NewIsolated(proactive.Cfg{Enabled: true, MaxTradesPerDay: tc.plan})
			}
			definition := portfolioFixtureDefinition(t, e, ind, pipeline)
			raw := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"reviewed","flags":{}}`, nil)
			var pack portfoliorelease.PortfolioPackage
			var review portfoliorelease.PortfolioReview
			var report portfoliorelease.PortfolioEvaluation
			if json.Unmarshal(raw, &pack) != nil || json.Unmarshal([]byte(pack.Review), &review) != nil ||
				json.Unmarshal([]byte(pack.Evaluation), &report) != nil {
				t.Fatal("invalid fixture package")
			}
			first := &report.Ledger.Operations[0]
			remaining := *first
			remaining.ID, remaining.Quantity, remaining.CashDelta = "buy-remaining", 6, "-600"
			first.Quantity, first.CashDelta = 4, "-400"
			report.Ledger.Operations = slices.Insert(report.Ledger.Operations, 1, remaining)
			report.FillReferences[remaining.ID] = report.FillReferences["buy"]
			if tc.extra {
				order := portfolioFixtureEntryOrder(store.account, "cancelled-buy", "SBER", remaining.At.AddDate(0, 0, tc.extraDay),
					report.Ledger.Closing.At.Add(time.Minute), 1, 0)
				report.EntryOrders = append(report.EntryOrders, order)
			}
			if tc.omit {
				report.EntryOrders = nil
			}
			data, err := portfoliorelease.MarshalPortfolioEvaluation(report)
			if err != nil {
				t.Fatal(err)
			}
			pack.Evaluation, review.EvaluationSHA256 = string(data), researchstore.Hash(data)
			raw = signPortfolioFixture(t, signer, review, pack)
			grant, err := store.verify(raw, now, false)
			if tc.refuse != "" {
				if grant != nil || err == nil || !strings.Contains(err.Error(), tc.refuse) {
					t.Fatalf("expected %q, got grant %v, error %v", tc.refuse, grant != nil, err)
				}
				return
			}
			if err != nil || grant == nil || grant.Performance().Fills != 3 || grant.Performance().NetPnL != 42 {
				t.Fatalf("valid signed package was refused: %v", err)
			}
			counts := grant.Performance().AcceptedEntriesByDay
			if tc.omit {
				if len(counts) != 0 {
					t.Fatalf("report without order states produced counts: %+v", counts)
				}
				return
			}
			day := remaining.At.In(risk.MSK).Format(time.DateOnly)
			want := 1
			if tc.extra && tc.extraDay == 0 {
				want++
			}
			if counts[day] != want ||
				(tc.extraDay > 0 && counts[remaining.At.In(risk.MSK).AddDate(0, 0, 1).Format(time.DateOnly)] != 1) {
				t.Fatalf("unexpected accepted entries: %+v", counts)
			}
		})
	}
}

func TestPortfolioReleaseMatchesConsumedBehavior(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := newPortfolioReleaseStore(d.tuneDataDir, "synthetic-account", hex.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(risk.MSK)
	at := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, risk.MSK)
	e, behavior := behaviorReadyEngine(t, at)
	e.cfg.MinEntryScore = 0.60
	br := &researchPortfolioBroker{snapshotBroker: validSnapshotBroker(), account: store.account}
	br.snapshot.AccountID = store.account
	e.br = br
	ind := strategy.NewSet(strategy.SetConfig{})
	pipeline := portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0)
	definition := portfolioFixtureDefinition(t, e, ind, pipeline)
	entry := freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100}, at)
	decision := *entry.EntryDecision
	decision.Behavior = behavior
	entry.EntryDecision, err = trades.SealEntryDecision(decision)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.checkSubmissionRisk(entry, nil, at); !errors.Is(err, errResearchBehaviorRelease) {
		t.Fatal("behavior without a release must remain blocked", err)
	}
	raw := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"behavior","flags":{"min-score":"0.6"}}`, nil)
	selected, err := store.switchProfile("none", raw, false, now)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := store.loadSelected(now)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.bindPortfolioProfile(store.root, grant, ind, pipeline); err != nil {
		t.Fatal(err)
	}
	if err := e.checkSubmissionRisk(entry, nil, at); err != nil {
		t.Fatal("matching signed profile and consumed behavior rejected", err)
	}
	if err := e.checkSubmissionRisk(entry, &PendingOrder{Status: statusProposed, PortfolioSelectionID: selected.id()}, at); err != nil {
		t.Fatal("confirmation rejected the same version and evidence", err)
	}
	if err := e.checkSubmissionRisk(entry, &PendingOrder{Status: statusProposed, PortfolioSelectionID: "old"}, at); err == nil || err.Error() != stalePortfolioProposal {
		t.Fatal("confirmation accepted another selection generation", err)
	}
	e.rememberEntryMarkets([]Quote{{Ticker: entry.Ticker, Price: entry.Price, EntryMarket: entry.EntryDecision.Market}})
	if status, reason := e.agentEntryAdmissionPreview(entry, false, at); status != "no_known_veto" || reason != "" {
		t.Fatal("precheck disagreed with the same signed release", status, reason)
	}
	q := clientFreshnessQuote(at)
	q.Ticker, q.BehaviorStateID = entry.Ticker, behavior.StateID
	preparation := prepList([]Quote{q}, 10000, e, at)
	if len(preparation) != 1 {
		t.Fatal("expected preparation for one ticker", preparation)
	}
	for _, gate := range preparation[0].Gates {
		if gate.Name == "independent_release" || gate.Name == "portfolio_profile" || gate.Name == "behavior_context" {
			t.Fatal("preparation disagreed with the signed release", gate)
		}
	}
	forecast := entry
	forecast.Strategy = strategy.AIProgName
	if err := e.checkEntryRelease(at, forecast); !errors.Is(err, errResearchForecastRelease) {
		t.Fatal("behavior release authorized an unverified forecast", err)
	}
	if err := e.checkEntryRelease(grant.Review().ExpiresAt, entry); err == nil || !strings.Contains(err.Error(), "срок допуска") {
		t.Fatal("expired release still admitted entries", err)
	}
	if err := e.checkEntryRelease(behavior.ValidUntil, entry); err == nil || !strings.Contains(err.Error(), "контекст поведения") {
		t.Fatal("fresh release renewed expired behavior evidence", err)
	}
	br.live = true
	if err := e.checkEntryRelease(at, entry); err == nil || !strings.Contains(err.Error(), "счёт") {
		t.Fatal("Sandbox release authorized LIVE", err)
	}
	br.live, br.account = false, "another-account"
	if err := e.checkEntryRelease(at, entry); err == nil || !strings.Contains(err.Error(), "счёт") {
		t.Fatal("Sandbox release authorized another account", err)
	}
	br.account = store.account
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 99)}, at.Add(time.Second), 5)
	if err := e.checkEntryRelease(at.Add(time.Second), entry); err == nil || !strings.Contains(err.Error(), "behavior_context_changed") {
		t.Fatal("matching definition let an outdated behavior observation through", err)
	}
	e.SetBehavior(nil)
	if err := e.checkEntryRelease(at, entry); err == nil || !strings.Contains(err.Error(), "отличаются от проверенного профиля") {
		t.Fatal("signed definition accepted a detached behavior component", err)
	}
	e.ledger[entry.Ticker] = &ledgerPos{qty: 1, avg: 100}
	if err := e.checkSubmissionRisk(Action{Ticker: entry.Ticker, Shares: 1, Price: 100}, nil, at); err != nil {
		t.Fatal("mismatched profile prevented a position reduction", err)
	}
}

func TestPortfolioReleaseMatchesConsumedExperience(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := newPortfolioReleaseStore(d.tuneDataDir, "synthetic-account", hex.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	br := &researchPortfolioBroker{snapshotBroker: validSnapshotBroker(), account: store.account}
	br.snapshot.AccountID = store.account
	e := recoveryEngine(t, "", br, nil)
	now := time.Now()
	trainingTrades := func(win bool) []trades.Trade {
		history := experienceIsolationTrades(t, win)
		for i := range history {
			history[i].EntryTime = now.Add(-9 * 24 * time.Hour).Format(time.RFC3339)
			history[i].ExitTime = now.Add(-9*24*time.Hour + time.Hour).Format(time.RFC3339)
			history[i] = syntheticRecordedTradeDecision(t, history[i])
		}
		return history
	}
	an, err := model.NewAnalyzer("")
	if err != nil {
		t.Fatal(err)
	}
	an.Rebuild(trainingTrades(true))
	e.SetModel(an)
	e.cfg.MinEntryScore = 0.60
	ind := strategy.NewSet(strategy.SetConfig{})
	pipeline := portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0)
	definition := portfolioFixtureDefinition(t, e, ind, pipeline)
	raw := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"experience","flags":{"min-score":"0.6"}}`, nil)
	selected, err := store.switchProfile("none", raw, false, now)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := store.loadSelected(now)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.bindPortfolioProfile(store.root, grant, ind, pipeline); err != nil {
		t.Fatal(err)
	}
	quotes := []Quote{experienceIsolationQuote()}
	quotes[0].EntryMarket = clientFreshnessQuote(now).EntryMarket
	e.applyModelToQuotes(quotes, now)
	if quotes[0].ExperienceModelID == "" {
		t.Fatal("the signed experience model did not run on its Sandbox account")
	}
	acts := []Action{{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100}}
	e.recordCycleEntryDecisions(acts, nil, e.entryDecisionInputs(quotes, now, nil), quotes)
	entry := acts[0]
	if err := e.proposeContext(context.Background(), entry); err != nil {
		t.Fatal("matching signed inference did not produce a proposal", err)
	}
	pending := e.PendingOrders()
	if len(pending) != 1 || pending[0].PortfolioSelectionID != selected.id() {
		t.Fatal("proposal lost the selected model generation", pending)
	}
	if err := e.checkSubmissionRisk(entry, pending[0], now); err != nil {
		t.Fatal("confirmation did not accept the original inference", err)
	}
	if state := e.modelState(); !state.ExecutionEligible || state.EntriesBlocked || state.LiveAuthorized {
		t.Fatal("matching model was not reported as eligible for Sandbox", state)
	}
	unobserved := entry
	modified := *entry.EntryDecision
	modified.Score += .01
	unobserved.EntryDecision, err = trades.SealEntryDecision(modified)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.checkEntryRelease(now, unobserved); !errors.Is(err, errResearchExperienceRelease) {
		t.Fatal("copying the signed model ID granted authority to a different decision", err)
	}
	if err := e.checkEntryRelease(now.Add(trades.EntrySignalTTL+time.Nanosecond), entry); !errors.Is(err, errResearchExperienceRelease) {
		t.Fatal("the verified model renewed expired entry evidence", err)
	}
	e.RestoreState()
	if err := e.checkEntryRelease(now, entry); !errors.Is(err, errResearchExperienceRelease) {
		t.Fatal("restoring the engine recovered expired in-memory authority", err)
	}
	an.Rebuild(trainingTrades(false))
	if e.inferenceModelAt(now).Info().ID != entry.EntryDecision.ExperienceModelID {
		t.Fatal("a research rebuild changed the verified model")
	}
	e.SetModel(an)
	if e.inferenceModelAt(now) != nil || e.checkEntryRelease(now, entry) == nil {
		t.Fatal("replacement model inherited the previous Sandbox grant")
	}
}

func TestPortfolioReleaseActivateRestartRollback(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	unstarted := &dashboard{tuneDataDir: d.tuneDataDir}
	if status := readDashboardPortfolioStatus(t, unstarted, http.StatusServiceUnavailable); status.Selection != (portfolioSelectionStatus{State: "unselected", SelectionID: "none"}) || status.Portfolio != nil {
		t.Fatal("dashboard did not distinguish an absent selection from an unavailable engine", status.Selection)
	}
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := newPortfolioReleaseStore(d.tuneDataDir, "synthetic-account", hex.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	b := &admissionIdentityBroker{account: store.account}
	statePath := filepath.Join(t.TempDir(), "engine-state.json")
	e := recoveryEngine(t, statePath, b, nil)
	ind := strategy.NewSet(strategy.SetConfig{})
	pipeline := portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0)
	now := time.Now().UTC()
	e.cfg.MinEntryScore = 0.6
	original := portfolioFixtureDefinition(t, e, ind, pipeline)
	e.cfg.MinEntryScore = 0.75
	next := portfolioFixtureDefinition(t, e, ind, pipeline)
	packages := [][]byte{
		signedProfileFixture(t, store, signer, proposal, now, original, `{"name":"first","flags":{"min-score":"0.6"}}`, nil),
		signedProfileFixture(t, store, signer, proposal, now, next, `{"name":"next","flags":{"min-score":"0.75"}}`, nil),
	}
	for i, raw := range packages {
		name := filepath.Join(d.tuneDataDir, "profile-package-"+string(rune('a'+i))+".json")
		if err := os.WriteFile(name, raw, 0600); err != nil {
			t.Fatal(err)
		}
		head, err := readPortfolioSelection(d.tuneDataDir)
		if err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		if err := runPortfolioRelease([]string{"--data", d.tuneDataDir, "--action", "activate", "--expected", head.id(), "--account", store.account,
			"--trusted-public-key", hex.EncodeToString(pub), "--package", name}, &output, &output); err != nil {
			t.Fatal(err, output.String())
		}
	}
	selected, err := readPortfolioSelection(d.tuneDataDir)
	if err != nil || selected.Active != researchstore.Hash(packages[1]) || selected.Previous != researchstore.Hash(packages[0]) {
		t.Fatal("selection did not retain both exact packages", selected, err)
	}
	wantSelection := portfolioSelectionStatus{State: "startup_required", SelectionID: selected.id(), Generation: selected.Generation, Selected: selected.Active, Previous: selected.Previous}
	if status := readDashboardPortfolioStatus(t, unstarted, http.StatusServiceUnavailable); status.Selection != wantSelection || status.Portfolio != nil {
		t.Fatal("dashboard did not report selection awaiting startup", status.Selection)
	}
	p, err := store.loadSelected(now)
	if err != nil || p.Review().DefinitionSHA256 != next.Info().ID {
		t.Fatal("startup did not select full latest release", p, err)
	}
	if err := e.bindPortfolioProfile(store.root, p, ind, pipeline); err != nil {
		t.Fatal("startup refused the exact released profile", err)
	}
	entry := Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100}
	if err := e.checkSubmissionRisk(entry, nil, now); err != nil {
		t.Fatal("reviewed profile not accepted by engine", err)
	}
	if err := e.proposeContext(context.Background(), entry); err != nil {
		t.Fatal("reviewed profile could not issue proposal", err)
	}
	draft := e.PendingOrders()
	if len(draft) != 1 || draft[0].PortfolioSelectionID != selected.id() {
		t.Fatal("proposal lacks the exact selection generation", draft)
	}
	e.saveState()
	d.eng, d.ind, d.stocks, d.interval, d.history = e, ind, []Stock{{Ticker: "SBER"}}, 5, 30
	readDashboard := func() candidateProfileResponse {
		status := readDashboardPortfolioStatus(t, d, http.StatusOK)
		if status.Portfolio == nil {
			t.Fatal("dashboard did not report loaded release", status.Selection)
		}
		return status
	}
	wantSelection.State = "active"
	if status := readDashboard(); status.Selection != wantSelection || !status.Portfolio.Matches || status.Portfolio.ID != selected.Active || status.Portfolio.Performance.NetPnL != 42 || status.Portfolio.Performance.TradingCosts != 10.5 {
		t.Fatal("dashboard did not match the approved definition", status.Selection, status.Portfolio)
	}
	d.mu.Lock()
	busy := readDashboardPortfolioStatus(t, d, http.StatusServiceUnavailable)
	d.mu.Unlock()
	wantSelection.State = "verification_failed"
	if busy.Selection != wantSelection || busy.Portfolio == nil || busy.Portfolio.Matches || busy.DefinitionIssue != "dashboard_inputs_busy" {
		t.Fatal("busy capture lost persisted selection or claimed an active verification", busy.Selection, busy.Portfolio)
	}
	wantSelection.State = "active"

	command, interruptedID := startOptimizerCrashProcess(t, d.tuneDataDir, true)
	if err := command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := command.Wait(); err == nil {
		t.Fatal("optimizer fixture was expected to terminate before publication")
	}
	afterCrash := &dashboard{tuneDataDir: d.tuneDataDir, tune: d.tune}
	status := readOptimizerAPI(t, afterCrash, "")
	if status.RunID != interruptedID || !status.Interrupted || status.Best != nil {
		t.Fatal("interrupted optimizer was presented as a finished run", status)
	}
	k, err := readPortfolioSelection(d.tuneDataDir)
	if err != nil || k != selected {
		t.Fatal("interrupted optimizer changed the selected profile", k, err)
	}
	if status := readDashboard(); status.Selection != wantSelection || !status.Portfolio.Matches {
		t.Fatal("optimizer crash changed the profile status", status.Selection, status.Portfolio)
	}
	afterCrashProfile, err := store.loadSelected(now)
	if err != nil || afterCrashProfile.Review().DefinitionSHA256 != next.Info().ID {
		t.Fatal("startup could not recover the selected profile after optimizer failure", afterCrashProfile, err)
	}

	e.cfg.MinEntryScore = 0.6
	if err := e.bindPortfolioProfile(store.root, p, ind, pipeline); err == nil {
		t.Fatal("startup accepted partly overridden parameters")
	}
	if err := e.checkSubmissionRisk(entry, nil, now); err == nil || !strings.Contains(err.Error(), "отличаются") {
		t.Fatal("mixed execution profile accepted", err)
	}
	if status := readDashboard(); status.Selection.State != "verification_failed" || status.Portfolio.Matches || status.Portfolio.Issue == "" {
		t.Fatal("dashboard reported a mixed profile as valid", status.Portfolio)
	}
	e.ledger["SBER"] = &ledgerPos{qty: 1, avg: 100}
	if err := e.checkSubmissionRisk(Action{Ticker: "SBER", Shares: 1, Price: 100}, nil, now); err != nil {
		t.Fatal("profile mismatch blocked a position reduction", err)
	}
	path, err := store.packagePath(selected.Active)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.loadSelected(now); err == nil {
		t.Fatal("damaged selected profile became active at startup")
	}

	rolled, err := store.switchProfile(selected.id(), nil, true, now)
	if err != nil || rolled.Active != selected.Previous || rolled.Previous != selected.Active || rolled.Generation != 3 || rolled.id() == selected.id() {
		t.Fatal("rollback failed to restore exact previous package", rolled, err)
	}
	if _, err := store.switchProfile(selected.id(), packages[1], false, now); err == nil {
		t.Fatal("stale writer was accepted after rollback")
	}
	p, err = store.loadSelected(now)
	if err != nil {
		t.Fatal(err)
	}
	restored := recoveryEngine(t, statePath, b, nil)
	restored.RestoreState()
	restored.cfg.MinEntryScore = .6
	if err := restored.bindPortfolioProfile(store.root, p, ind, pipeline); err != nil {
		t.Fatal("startup did not bind the restored profile", err)
	}
	d.eng = restored
	wantRollback := portfolioSelectionStatus{State: "active", SelectionID: rolled.id(), Generation: rolled.Generation, Selected: rolled.Active, Previous: rolled.Previous}
	if status := readDashboard(); status.Selection != wantRollback || status.Portfolio.ID != rolled.Active || !status.Portfolio.Matches {
		t.Fatal("dashboard did not report the restored profile after restart", status.Selection, status.Portfolio)
	}
	if err := restored.checkSubmissionRisk(entry, nil, now); err != nil {
		t.Fatal("restart did not resume the restored definition", err)
	}
	draft = restored.Orders()
	if len(draft) != 1 || draft[0].PortfolioSelectionID != selected.id() || draft[0].Status != statusCanceled || draft[0].Revision != "" {
		t.Fatal("checkpoint lost proposal release identity", draft)
	}
	if err := restored.checkSubmissionRisk(entry, restored.pending[0], now); err == nil || !strings.Contains(err.Error(), "новое решение") {
		t.Fatal("queued proposal from rolled back generation was accepted", err)
	}
	prior := draft[0].ID
	if err := restored.proposeContext(context.Background(), entry); err != nil {
		t.Fatal("new proposal could not use the rollback generation", err)
	}
	draft = restored.PendingOrders()
	if len(draft) != 1 || draft[0].ID == prior || draft[0].PortfolioSelectionID != rolled.id() {
		t.Fatal("new recommendation reused the superseded proposal", draft)
	}
	b.account = "other-account"
	if err := restored.checkPortfolioProfile(now); err == nil || !strings.Contains(err.Error(), "счёт") {
		t.Fatal("release had authority on another account", err)
	}
}

type portfolioDispatchBroker struct {
	admissionIdentityBroker
	beforePost func()
}

func (b *portfolioDispatchBroker) SubmitOrder(broker.OrderRequest) (*broker.Order, error) {
	return nil, errors.New("expected context-aware submission")
}

func (b *portfolioDispatchBroker) SubmitOrderContext(ctx context.Context, r broker.OrderRequest) (*broker.Order, error) {
	if err := broker.CheckSubmissionGuard(ctx, r); err != nil {
		return nil, err
	}
	if b.beforePost != nil {
		b.beforePost()
	}
	var order *broker.Order
	var err error
	if r.IsBuy {
		order, err = b.Buy(r.Ticker, r.Shares, r.Limit)
	} else {
		order, err = b.Sell(r.Ticker, r.Shares, r.Limit)
	}
	if order != nil {
		order.ID = "exchange-" + r.RequestID
	}
	return order, err
}

func TestPortfolioReleaseRunningEngineRejectsSupersededSelection(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store := portfolioReleaseStore{root: d.tuneDataDir, account: "test-account", binary: strings.Repeat("b", 64), trust: pub}
	b := &portfolioDispatchBroker{admissionIdentityBroker: admissionIdentityBroker{account: store.account}}
	var fee float64
	b.reportedCommission = &fee
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	ind := strategy.NewSet(strategy.SetConfig{})
	pipeline := portfolioPipeline([]Stock{{Ticker: "SBER"}, {Ticker: "GAZP"}}, 5, 30, 0, 0)
	now := time.Now().UTC()
	definition := portfolioFixtureDefinition(t, e, ind, pipeline)
	first := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"first","flags":{}}`, nil)
	next := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"next","flags":{}}`, nil)
	h1, err := store.switchProfile("none", first, false, now)
	if err != nil {
		t.Fatal(err)
	}
	p, err := store.loadSelected(now)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.bindPortfolioProfile(store.root, p, ind, pipeline); err != nil {
		t.Fatal(err)
	}
	if got := orderEntryProfileState(e, now); got != "loaded" {
		t.Fatalf("order status did not show the loaded grant: %s", got)
	}
	if got := orderEntryProfileState(e, p.Review().ExpiresAt); got != "outside_approval_window" {
		t.Fatalf("order status represented an expired grant as current: %s", got)
	}
	ctx := context.Background()
	entry := Action{Ticker: "GAZP", IsBuy: true, Shares: 2, Price: 100}
	lock, err := lockPortfolioSelection(store.root)
	if err != nil {
		t.Fatal(err)
	}
	err = e.place(ctx, entry, nil)
	lock.Close()
	if !errors.Is(err, errPortfolioSelectionBusy) || b.buys != 0 {
		t.Fatalf("entry reached broker while publication owned the boundary: buys=%d err=%v", b.buys, err)
	}
	if events := readSubmissionEvents(t, e.statePath); len(events) != 2 || !events[1].Done || events[1].BrokerOrderID != "" {
		t.Fatal("locally refused intent did not finish as unsent", events)
	}
	b.beforePost = func() {
		// Run after the adapter's final check and before its order effect.
		selection, err := store.switchProfile(h1.id(), next, false, now)
		if !errors.Is(err, errPortfolioSelectionBusy) || selection != h1 {
			t.Fatal("activation crossed an in-flight entry", selection, err)
		}
	}
	if err := e.place(ctx, Action{Ticker: "SBER", IsBuy: true, Shares: 4, Price: 100}, nil); err != nil || b.buys != 1 {
		t.Fatalf("selected profile could not submit a baseline order: buys=%d err=%v", b.buys, err)
	}
	b.beforePost = nil
	if err := e.proposeContext(ctx, entry); err != nil {
		t.Fatal(err)
	}
	drafts := e.PendingOrders()
	if len(drafts) != 1 {
		t.Fatal("baseline proposal did not reach the confirmation list", drafts)
	}
	draft := drafts[0]
	h2, err := store.switchProfile(h1.id(), next, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.place(ctx, entry, nil); !errors.Is(err, errPortfolioSelectionChanged) || b.buys != 1 {
		t.Fatalf("superseded running profile submitted an automatic entry: buys=%d err=%v", b.buys, err)
	}
	if err := e.Confirm(ctx, draft.ID, draft.Revision); !errors.Is(err, errPortfolioSelectionChanged) || b.buys != 1 {
		t.Fatalf("superseded proposal submitted after confirmation: buys=%d err=%v", b.buys, err)
	}
	d.eng, d.ind, d.stocks, d.interval, d.history = e, ind, []Stock{{Ticker: "SBER"}, {Ticker: "GAZP"}}, 5, 30
	status := readDashboardPortfolioStatus(t, d, http.StatusOK)
	wantSelection := portfolioSelectionStatus{State: "restart_required", SelectionID: h2.id(), Generation: h2.Generation, Selected: h2.Active, Previous: h2.Previous}
	if got := orderEntryProfileState(e, now); got != "restart_required" {
		t.Fatalf("order status hid a changed selection: %s", got)
	}
	if status.Selection != wantSelection || status.Portfolio == nil || status.Portfolio.ID != h1.Active ||
		status.Portfolio.Matches || status.Portfolio.Issue != errPortfolioSelectionChanged.Error() {
		t.Fatal("runtime API reported a superseded grant as current", status.Selection, status.Portfolio)
	}
	if drafts := e.PendingOrders(); len(drafts) != 0 {
		t.Fatal("superseded proposal remained actionable", drafts)
	}
	rolled, err := store.switchProfile(h2.id(), nil, true, now)
	if err != nil || rolled.Active != h1.Active || rolled.id() == h1.id() {
		t.Fatal("failed to restore identical package under a new generation", rolled, err)
	}
	if err := e.place(ctx, entry, nil); !errors.Is(err, errPortfolioSelectionChanged) || b.buys != 1 {
		t.Fatalf("rollback revived the original engine's grant: buys=%d err=%v", b.buys, err)
	}
	status = readDashboardPortfolioStatus(t, d, http.StatusOK)
	wantSelection = portfolioSelectionStatus{State: "restart_required", SelectionID: rolled.id(), Generation: rolled.Generation, Selected: rolled.Active, Previous: rolled.Previous}
	if status.Selection != wantSelection || status.Portfolio == nil || status.Portfolio.ID != rolled.Active || status.Portfolio.Matches {
		t.Fatal("runtime API missed a new generation with the original package", status.Selection, status.Portfolio)
	}
	protect := Action{Ticker: "SBER", Protect: true, Shares: 1, Price: 110}
	if err := e.place(ctx, protect, nil); err != nil || b.sells != 1 {
		t.Fatalf("stale profile blocked reduction: sells=%d err=%v", b.sells, err)
	}

	head, err := optimizerPath(store.root, portfolioHeadFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(head, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	status = readDashboardPortfolioStatus(t, d, http.StatusOK)
	if status.Selection != (portfolioSelectionStatus{State: "unavailable"}) || status.Portfolio == nil || status.Portfolio.Matches {
		t.Fatal("runtime API reused an earlier selection after a malformed read", status.Selection, status.Portfolio)
	}
	if got := orderEntryProfileState(e, now); got != "unavailable" {
		t.Fatalf("order status hid the failed selection read: %s", got)
	}
	if err := e.place(ctx, entry, nil); err == nil || !strings.Contains(err.Error(), "повреждена") || b.buys != 1 {
		t.Fatal("malformed selection did not block entry", err, b.buys)
	}
	if err := e.place(ctx, protect, nil); err != nil || b.sells != 2 {
		t.Fatal("malformed selection blocked reduction", err, b.sells)
	}
	if err := os.Remove(head); err != nil {
		t.Fatal(err)
	}
	if err := e.place(ctx, entry, nil); err == nil || !strings.Contains(err.Error(), "отсутствует") || b.buys != 1 {
		t.Fatal("missing selection did not block entry", err, b.buys)
	}
	if err := e.place(ctx, protect, nil); err != nil || b.sells != 3 {
		t.Fatal("missing selection blocked reduction", err, b.sells)
	}
}

func TestPortfolioReleaseFirstSelectionStopsUnboundSandbox(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store := portfolioReleaseStore{root: d.tuneDataDir, account: "test-account", binary: strings.Repeat("b", 64), trust: pub}
	b := &portfolioDispatchBroker{admissionIdentityBroker: admissionIdentityBroker{account: store.account}}
	var fee float64
	b.reportedCommission = &fee
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	ind := strategy.NewSet(strategy.SetConfig{})
	stocks := []Stock{{Ticker: "SBER"}, {Ticker: "GAZP"}}
	pipeline := portfolioPipeline(stocks, 5, 30, 0, 0)
	if err := e.bindPortfolioProfile(store.root, nil, ind, pipeline); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if got := orderEntryProfileState(e, now); got != "unselected" {
		t.Fatalf("order status confused the account with its profile: %s", got)
	}
	definition := portfolioFixtureDefinition(t, e, ind, pipeline)
	profile := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"first","flags":{}}`, nil)
	ctx := context.Background()
	entry := Action{Ticker: "GAZP", IsBuy: true, Shares: 2, Price: 100}
	if err := e.proposeContext(ctx, entry); err != nil {
		t.Fatal(err)
	}
	drafts := e.PendingOrders()
	if len(drafts) != 1 {
		t.Fatal("normal proposals unavailable before selection", drafts)
	}
	b.beforePost = func() {
		selection, err := store.switchProfile("none", profile, false, now)
		if !errors.Is(err, errPortfolioSelectionBusy) || selection.Active != "" {
			t.Fatal("first activation crossed an in-flight sandbox entry", selection, err)
		}
	}
	if err := e.place(ctx, Action{Ticker: "SBER", IsBuy: true, Shares: 4, Price: 100}, nil); err != nil || b.buys != 1 {
		t.Fatal("sandbox entry before first activation", err, b.buys)
	}
	b.beforePost = nil
	head, err := store.switchProfile("none", profile, false, now)
	if err != nil || head.Active == "" {
		t.Fatal("first selection failed", head, err)
	}
	if err := e.place(ctx, entry, nil); !errors.Is(err, errPortfolioProfileNotLoaded) || b.buys != 1 {
		t.Fatal("unloaded profile allowed a new automatic entry", err, b.buys)
	}
	draft := drafts[0]
	if err := e.Confirm(ctx, draft.ID, draft.Revision); !errors.Is(err, errPortfolioProfileNotLoaded) || b.buys != 1 || len(e.PendingOrders()) != 0 {
		t.Fatal("pre-activation confirmation remained usable", err, b.buys)
	}
	if err := e.place(ctx, Action{Ticker: "SBER", Protect: true, Shares: 1, Price: 110}, nil); err != nil || b.sells != 1 {
		t.Fatal("first selection blocked a protective reduction", err, b.sells)
	}
	d.eng, d.br, d.ind, d.stocks, d.interval, d.history = e, b, ind, stocks, 5, 30
	status := readDashboardPortfolioStatus(t, d, http.StatusOK)
	if status.Selection.State != "startup_required" || status.Selection.SelectionID != head.id() || status.Portfolio != nil {
		t.Fatal("dashboard did not identify the selected but unloaded profile", status.Selection)
	}
	if got := orderEntryProfileState(e, now); got != "restart_required" {
		t.Fatalf("order status hid the missing load: %s", got)
	}
	if !slices.Contains(d.executionStatus().Restrictions, localExecutionRestriction{"*", "PORTFOLIO_PROFILE_BLOCKED"}) {
		t.Fatal("execution status omitted the pending profile load")
	}
}

type portfolioRestingBroker struct {
	lifetimeEngineBroker
	account string
}

func (*portfolioRestingBroker) Live() bool                  { return false }
func (b *portfolioRestingBroker) SelectedAccountID() string { return b.account }

func (b *portfolioRestingBroker) Buy(ticker string, shares int, price float64) (*broker.Order, error) {
	b.buys++
	return &broker.Order{ID: "resting-entry", Ticker: ticker, IsBuy: true, Shares: shares, Price: price, Status: broker.StatusWorking}, nil
}

func (b *portfolioRestingBroker) OrderStateContext(ctx context.Context, id string) (*broker.OrderState, error) {
	if id != "resting-entry" {
		return &broker.OrderState{Status: statusWorking}, ctx.Err()
	}
	return b.lifetimeEngineBroker.OrderStateContext(ctx, id)
}

type portfolioRestingSource struct{ check func() }

func (s portfolioRestingSource) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	s.check()
	return nil, nil
}

func TestPortfolioReleaseRestingEntriesFollowSelection(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		restartWithNewProfile    bool
		reviewExpiresInThisCycle bool
		restartAfterExpiry       bool
	}{
		{name: "first selection"},
		{name: "restart with new selection", restartWithNewProfile: true},
		{name: "same selection at review expiry", reviewExpiresInThisCycle: true},
		{name: "cold restart with expired selection", reviewExpiresInThisCycle: true, restartAfterExpiry: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, proposal := portfolioProposalFixture(t)
			public, signer, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			store := portfolioReleaseStore{root: d.tuneDataDir, account: "test-account", binary: strings.Repeat("b", 64), trust: public}
			fee := .2
			b := &portfolioRestingBroker{account: store.account}
			b.state = &broker.OrderState{Status: statusWorking}
			b.balance = 10000
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, b, nil)
			ind := strategy.NewSet(strategy.SetConfig{})
			pipeline := portfolioPipeline([]Stock{{Ticker: "SBER"}, {Ticker: "GAZP"}}, 5, 30, 0, 0)
			now := time.Now().In(risk.MSK)
			at := time.Date(now.Year(), now.Month(), now.Day()+1, 11, 0, 0, 0, risk.MSK)
			definition := portfolioFixtureDefinition(t, e, ind, pipeline)
			head := portfolioSelection{}
			var loaded *selectedPortfolioProfile
			if tc.restartWithNewProfile || tc.reviewExpiresInThisCycle {
				first := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"first","flags":{}}`, func(review *portfoliorelease.PortfolioReview) {
					review.ExpiresAt = at.Add(time.Hour)
					if tc.reviewExpiresInThisCycle {
						review.ExpiresAt = at
					}
				})
				head, err = store.switchProfile(head.id(), first, false, now)
				if err != nil {
					t.Fatal(err)
				}
				loaded, err = store.loadSelected(now)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := e.bindPortfolioProfile(store.root, loaded, ind, pipeline); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if err := e.place(ctx, Action{Ticker: "SBER", IsBuy: true, Shares: 5, Price: 100}, nil); err != nil {
				t.Fatal(err)
			}
			addWorking(e, "reduction", "GAZP", false, 1, 110)
			e.pending[1].Protect = true
			e.saveState()
			if changed, err := e.expireWorking(ctx, at.Add(-time.Nanosecond)); changed || err != nil {
				t.Fatal("working entry did not survive its current selection", changed, err)
			}
			working := e.Orders()[0]
			if working.PortfolioSelectionID != e.portfolioSelectionID() {
				t.Fatal("automatic entry lacks its selected profile generation", working.PortfolioSelectionID)
			}
			if !tc.reviewExpiresInThisCycle {
				next := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"second","flags":{}}`,
					func(review *portfoliorelease.PortfolioReview) { review.ExpiresAt = at.Add(time.Hour) })
				if _, err := store.switchProfile(head.id(), next, false, now); err != nil {
					t.Fatal(err)
				}
			} else if err := e.checkPortfolioSelection(); err != nil {
				t.Fatal("test must keep the original selection", err)
			}
			if tc.restartWithNewProfile || tc.restartAfterExpiry {
				loadAt := now
				if tc.restartAfterExpiry {
					loadAt = at
				}
				loaded, err = store.loadSelected(loadAt)
				if err != nil {
					t.Fatal(err)
				}
				e = recoveryEngine(t, path, b, nil)
				e.RestoreState()
				if err := e.bindPortfolioProfile(store.root, loaded, ind, pipeline); err != nil {
					t.Fatal(err)
				}
			}
			if tc.restartAfterExpiry {
				// The fixture's wall clock is still earlier than the simulated
				// expiry. Reloading for recovery must permanently deny entries.
				if err := e.checkEntryRelease(now, Action{Ticker: "GAZP", IsBuy: true, Shares: 1, Price: 100}); err == nil ||
					!strings.Contains(err.Error(), "срок допуска") {
					t.Fatal("a backward clock reopened an expired profile", err)
				}
				d.eng, d.br, d.ind, d.interval, d.history = e, b, ind, 5, 30
				d.stocks = []Stock{{Ticker: "SBER"}, {Ticker: "GAZP"}}
				status := readDashboardPortfolioStatus(t, d, http.StatusOK)
				if status.Selection.State != "recovery_only" || status.Portfolio == nil || status.Portfolio.Matches ||
					status.Portfolio.ID != head.Active || status.ExecutionAuthorized {
					t.Fatal("dashboard did not identify the restored profile as recovery-only", status.Selection, status.Portfolio)
				}
				if _, hold, _ := entryProfileObservation(e, now); hold != "PORTFOLIO_PROFILE_OUTSIDE_APPROVAL_WINDOW" {
					t.Fatal("order status hid the recovery-only entry block", hold)
				}
			}
			if !e.hasExpiredWorkingEntries(at, e.checkPortfolioSelection()) {
				t.Fatal("entry with no current approval would remain active during quote collection")
			}
			b.onCancel = func() {
				b.state = &broker.OrderState{Status: statusCanceled, FilledShares: 2, Price: 100, Commission: &fee}
				b.positions = []broker.Position{{Ticker: "SBER", Qty: 2, AvgPrice: 100}}
				b.balance -= 2*100 + fee
			}
			var quoteReads atomic.Int32
			source := portfolioRestingSource{check: func() {
				quoteReads.Add(1)
				if b.contextualCancel != 1 {
					t.Error("superseded entry was still active at the first quote read")
				}
			}}
			e.cycleWithDecisionClock(ctx, source, ind, []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0, func() time.Time { return at })
			if quoteReads.Load() == 0 || e.CycleObservation().State != "completed" {
				t.Fatal("normal cycle did not complete after retiring the entry", e.CycleObservation())
			}
			if changed, err := e.expireWorking(ctx, at); changed || err != nil || b.contextualCancel != 1 || b.buys != 1 {
				t.Fatal("cancellation repeated or sent another entry", changed, err, b.contextualCancel, b.buys)
			}
			restored := recoveryEngine(t, path, b, nil)
			restored.RestoreState()
			pos := restored.ledger["SBER"]
			if pos == nil || pos.qty != 2 || pos.commission != fee || len(restored.pending) != 1 || !restored.pending[0].Protect {
				t.Fatal("checkpoint lost the late fill, fee or protective reduction", pos, restored.pending)
			}
			message := "профиль"
			if tc.reviewExpiresInThisCycle {
				message = "срок допуска"
			}
			if !slices.ContainsFunc(e.jn.Snapshot(), func(event broker.Entry) bool {
				return event.OrderID == working.OrderID && event.Status == statusCanceled && strings.Contains(event.Message, message)
			}) {
				t.Fatal("journal omitted profile cancellation reason")
			}
			if tc.restartAfterExpiry {
				entry := Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100}
				if err := e.proposeContext(ctx, entry); err == nil || b.buys != 1 {
					t.Fatal("recovery advertised an entry", err, b.buys)
				}
				b.reportedCommission = &fee
				if err := e.place(ctx, Action{Ticker: "SBER", Shares: 2, Price: 110}, nil); err != nil || b.sells != 1 {
					t.Fatal("recovery did not allow reducing the restored position", err, b.sells)
				}
				b.positions = nil
				b.balance += 2*110 - fee
				snapshot, err := e.readReconciledAccount(ctx)
				if err != nil || len(snapshot.Positions) != 0 || fmt.Sprintf("%.2f", snapshot.Cash) != "10019.60" {
					t.Fatal("account did not reconcile after the reduction", snapshot, err)
				}
				closed := recoveryEngine(t, path, b, nil)
				closed.RestoreState()
				if pos := closed.ledger["SBER"]; pos != nil && pos.qty != 0 {
					t.Fatal("sold position reappeared after restart", pos)
				}
			}
		})
	}
}

func TestPortfolioReleaseRefusesTamperingAndIneligibleReview(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store := portfolioReleaseStore{root: d.tuneDataDir, binary: strings.Repeat("b", 64), account: "test-account", trust: pub}
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cfg.RVOLMin = 1.5
	definition := portfolioFixtureDefinition(t, e, strategy.NewSet(strategy.SetConfig{}), portfolioPipeline([]Stock{{Ticker: "SBER"}}, 1, 7, .01, .01))
	now := time.Now().UTC()
	preset := `{"name":"test","flags":{"rvol":"1.5"}}`
	for _, test := range []struct {
		name string
		edit func(*portfoliorelease.PortfolioReview)
	}{
		{"overlap", func(r *portfoliorelease.PortfolioReview) { r.DevelopmentEnd = r.EvaluationStart }},
		{"backdated development boundary", func(r *portfoliorelease.PortfolioReview) { r.DevelopmentEnd = now.AddDate(0, 0, -20) }},
		{"negative", func(r *portfoliorelease.PortfolioReview) { r.FinalEquity = 500 }},
		{"inflated return", func(r *portfoliorelease.PortfolioReview) { r.FinalEquity++ }},
		{"understated costs", func(r *portfoliorelease.PortfolioReview) { r.Costs = 3 }},
		{"understated drawdown", func(r *portfoliorelease.PortfolioReview) { r.MaxDrawdown = 0 }},
		{"wrong data identity", func(r *portfoliorelease.PortfolioReview) { r.DataSHA256 = strings.Repeat("f", 64) }},
		{"expired", func(r *portfoliorelease.PortfolioReview) { r.ExpiresAt = now }},
		{"binary", func(r *portfoliorelease.PortfolioReview) { r.BinarySHA256 = strings.Repeat("c", 64) }},
		{"account", func(r *portfoliorelease.PortfolioReview) { r.AccountSHA256 = strings.Repeat("c", 64) }},
		{"missing proposal", func(r *portfoliorelease.PortfolioReview) { r.ProposalID = strings.Repeat("c", 64) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := signedProfileFixture(t, store, signer, proposal, now, definition, preset, test.edit)
			if _, err := store.switchProfile("none", raw, false, now); err == nil {
				t.Fatal("ineligible release selected")
			}
		})
	}
	raw := signedProfileFixture(t, store, signer, proposal, now, definition, preset, nil)
	var altered portfoliorelease.PortfolioPackage
	if err := json.Unmarshal(raw, &altered); err != nil {
		t.Fatal(err)
	}
	var review portfoliorelease.PortfolioReview
	if err := json.Unmarshal([]byte(altered.Review), &review); err != nil {
		t.Fatal(err)
	}
	empty := altered
	empty.Evaluation, review.EvaluationSHA256 = `{}`, researchstore.Hash([]byte(`{}`))
	if _, err := store.switchProfile("none", signPortfolioFixture(t, signer, review, empty), false, now); err == nil {
		t.Fatal("a correctly signed empty report authorized the profile")
	}
	var invented portfoliorelease.PortfolioEvaluation
	if err := json.Unmarshal([]byte(altered.Evaluation), &invented); err != nil {
		t.Fatal(err)
	}
	invented.Equity[1].Equity = review.InitialEquity
	falseValuation, err := json.Marshal(invented)
	if err != nil {
		t.Fatal(err)
	}
	understated := altered
	understated.Evaluation = string(falseValuation)
	review.EvaluationSHA256, review.MaxDrawdown = researchstore.Hash(falseValuation), 0
	if _, err := store.switchProfile("none", signPortfolioFixture(t, signer, review, understated), false, now); err == nil || !strings.Contains(err.Error(), "расходится с деньгами и открытыми позициями") {
		t.Fatal("a correctly signed but overstated equity mark reached activation", err)
	}
	altered.Preset = strings.ReplaceAll(altered.Preset, "1.5", "1.0")
	tampered, _ := json.Marshal(altered)
	if _, err := store.switchProfile("none", tampered, false, now); err == nil {
		t.Fatal("unsigned changed input selected")
	}
	ownerRisk := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"test","flags":{"risk-max-daily-loss":"0.8"}}`, nil)
	if _, err := store.switchProfile("none", ownerRisk, false, now); err == nil {
		t.Fatal("preset changed owner risk limit")
	}
	h, err := readPortfolioSelection(d.tuneDataDir)
	if err != nil || h != (portfolioSelection{}) {
		t.Fatal("refusals changed the selection", h, err)
	}
}

func TestPortfolioReleasePresetIsAtomicWithOwnerFlags(t *testing.T) {
	old := flag.CommandLine
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	flag.CommandLine = flags
	t.Cleanup(func() { flag.CommandLine = old })
	min := flags.Float64("min-score", .5, "")
	rvol := flags.Float64("rvol", 1, "")
	if err := flags.Parse([]string{"--min-score", "0.6"}); err != nil {
		t.Fatal(err)
	}
	manual := explicitStartupFlags(flags)
	raw := []byte(`{"name":"demo","flags":{"min-score":"0.75","rvol":"1.5"}}`)
	if err := applyPortfolioPreset(raw, manual); err == nil || *rvol != 1 || *min != .6 {
		t.Fatal("partial conflicting preset applied", *min, *rvol, err)
	}
	raw = []byte(`{"name":"demo","flags":{"min-score":"0.6","rvol":"1.5"}}`)
	if err := applyPortfolioPreset(raw, manual); err != nil || *rvol != 1.5 || *min != .6 {
		t.Fatal("complete preset failed", *min, *rvol, err)
	}
}

func TestPortfolioReleasePresetTransfersIntradayMarginsToTradingCycle(t *testing.T) {
	old := flag.CommandLine
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	flag.CommandLine = flags
	t.Cleanup(func() { flag.CommandLine = old })
	entry, profit, exit := registerIntradayMargins(flags)
	min := flags.Float64("min-score", .5, "")
	if err := flags.Parse([]string{"--" + intradayEntryCutoffFlag, "75"}); err != nil {
		t.Fatal(err)
	}
	manual := explicitStartupFlags(flags)
	for _, raw := range []string{
		`{"name":"test","flags":{"intraday-exit-before-min":"76","min-score":"0.8"}}`,
		`{"name":"test","flags":{"intraday-profit-exit-before-min":"19","min-score":"0.8"}}`,
		`{"name":"test","flags":{"intraday-entry-cutoff-min":"80","min-score":"0.8"}}`,
	} {
		if err := applyPortfolioPreset([]byte(raw), manual); err == nil || *entry != 75 || *profit != 20 || *exit != 5 || *min != .5 {
			t.Fatalf("a bad schedule partially applied the profile: %v", err)
		}
	}
	if _, err := decodePortfolioPreset([]byte(`{"name":"test","flags":{"intraday-entry-cutoff-min":"30","intraday-exit-before-min":"60"}}`)); err == nil {
		t.Fatal("contradictory signed margins could be activated")
	}
	raw := []byte(`{"name":"test","flags":{"intraday-entry-cutoff-min":"75","intraday-profit-exit-before-min":"70","intraday-exit-before-min":"60","min-score":"0.8"}}`)
	if err := applyPortfolioPreset(raw, manual); err != nil || *min != .8 {
		t.Fatalf("verified preset did not apply: %v", err)
	}
	cfg, err := readIntradayMargins(nil, flags)
	if err != nil || cfg.EntryCutoff != 75*time.Minute || cfg.ProfitExitBefore != 70*time.Minute || cfg.ExitBefore != time.Hour {
		t.Fatalf("startup changed reviewed margins: %+v %v", cfg, err)
	}
	path := filepath.Join(t.TempDir(), "current.json")
	scheduleTestPublish(t, path, scheduleTestDay(9, 0), scheduleTestDay(19, 0),
		scheduleTestRecord("", scheduleTestDay(18, 0)), scheduleTestRecord("A", scheduleTestDay(18, 0)))
	e := configuredWindowEngine(EngineConfig{})
	e.SetIntraday(intraday.New(cfg))
	snapshot, err := e.captureConfiguration()
	if err != nil {
		t.Fatal(err)
	}
	var effective struct{ Intraday intraday.Config }
	if err := json.Unmarshal(snapshot.Artifact(), &effective); err != nil ||
		effective.Intraday.EntryCutoff != cfg.EntryCutoff || effective.Intraday.ProfitExitBefore != cfg.ProfitExitBefore ||
		effective.Intraday.ExitBefore != cfg.ExitBefore {
		t.Fatalf("effective timing missing from review definition: %+v, %v", effective, err)
	}
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(scheduleTestDay(10, 0))
	for _, tc := range []struct {
		at                  time.Time
		entry, profit, hard bool
	}{
		{scheduleTestDay(16, 45).Add(-time.Nanosecond), true, false, false},
		{scheduleTestDay(16, 45), false, false, false},
		{scheduleTestDay(16, 50), false, true, false},
		{scheduleTestDay(17, 0), false, true, true},
	} {
		clock := e.sessionDecision("A", tc.at)
		if clock.EntryAllowed != tc.entry || clock.ProfitExit != tc.profit || clock.HardExit != tc.hard {
			t.Fatalf("verified phase margins not used at %s: %+v", tc.at, clock)
		}
		actions := e.mandatoryScheduledExits(tc.at, map[string]int{"A": 4}, nil, nil)
		if tc.hard != (len(actions) == 1 && actions[0].EODExit && actions[0].Shares == 4 && !actions[0].IsBuy) {
			t.Fatalf("verified forced-exit time did not reach position reduction: %+v", actions)
		}
	}
}

func TestPortfolioReleaseBindsMarketTapeAndHeldDrawdown(t *testing.T) {
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store := portfolioReleaseStore{root: d.tuneDataDir, binary: strings.Repeat("b", 64), account: "test-account", trust: pub}
	engine := recoveryEngine(t, "", &fakeBroker{}, nil)
	engine.cfg.RVOLMin = 1.5
	definition := portfolioFixtureDefinition(t, engine, strategy.NewSet(strategy.SetConfig{}), portfolioPipeline([]Stock{{Ticker: "SBER"}}, 1, 7, .01, .01))
	now := time.Now().UTC()
	raw := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"test","flags":{"rvol":"1.5"}}`, nil)
	t.Run("build measure and verify compressed archive", func(t *testing.T) {
		var pack portfoliorelease.PortfolioPackage
		var review portfoliorelease.PortfolioReview
		var report portfoliorelease.PortfolioEvaluation
		if json.Unmarshal(raw, &pack) != nil || json.Unmarshal([]byte(pack.Review), &review) != nil || json.Unmarshal([]byte(pack.Evaluation), &report) != nil {
			t.Fatal("invalid fixture package")
		}
		ledger, err := json.Marshal(report.Ledger)
		if err != nil {
			t.Fatal(err)
		}
		var compressed bytes.Buffer
		writer := gzip.NewWriter(&compressed)
		if _, err := writer.Write([]byte(report.MarketTape)); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		folder := t.TempDir()
		ledgerPath, tapePath := filepath.Join(folder, "ledger.json"), filepath.Join(folder, "books.json.gz")
		for name, data := range map[string][]byte{ledgerPath: ledger, tapePath: compressed.Bytes()} {
			if err := os.WriteFile(name, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		var output bytes.Buffer
		args := []string{"--action", "build-evaluation", "--ledger", ledgerPath, "--market-tape", tapePath,
			"--definition-sha256", report.DefinitionSHA256, "--data-sha256", report.DataSHA256}
		if err := runPortfolioRelease(args, &output, io.Discard); err != nil {
			t.Fatal(err)
		}
		compact := bytes.TrimSpace(output.Bytes())
		before, err := portfoliorelease.MeasurePortfolioEvaluation([]byte(pack.Evaluation))
		if err != nil {
			t.Fatal(err)
		}
		after, err := portfoliorelease.MeasurePortfolioEvaluation(compact)
		if err != nil || before.NetPnL != after.NetPnL || before.MaxDrawdown != after.MaxDrawdown ||
			before.MarketCoverage == nil || after.MarketCoverage == nil || *before.MarketCoverage != *after.MarketCoverage {
			t.Fatalf("compressed CLI report changed the financial result: %+v %+v %v", before, after, err)
		}
		pack.Evaluation, review.EvaluationSHA256 = string(compact), researchstore.Hash(compact)
		if _, err := store.verify(signPortfolioFixture(t, signer, review, pack), now, false); err == nil {
			t.Fatal("the signed evidence fingerprint did not distinguish the archive encodings")
		}
		review.MarketTapeSHA256 = after.MarketTapeSHA256
		if _, err := store.verify(signPortfolioFixture(t, signer, review, pack), now, false); err != nil {
			t.Fatal("verified compressed evaluation failed admission", err)
		}
	})
	delayDip := func(e *portfoliorelease.PortfolioEvaluation) {
		t.Helper()
		var tape portfoliorelease.PortfolioMarketTape
		if err := json.Unmarshal([]byte(e.MarketTape), &tape); err != nil {
			t.Fatal(err)
		}
		mark := &e.Equity[2]
		mark.At = mark.At.Add(2 * time.Second)
		mark.Prices["SBER"] = reconciliation.InstrumentMark{At: mark.At, Price: "90.1"}
		tape.OrderBook[1] = portfolioFixtureBook(mark.At, 90, 100000000, 90, 200000000)
		body, err := json.Marshal(tape)
		if err != nil {
			t.Fatal(err)
		}
		e.MarketTape = string(body)
	}
	for _, test := range []struct {
		name string
		want string
		edit func(*portfoliorelease.PortfolioEvaluation)
	}{
		{"omitted dip", "пропущен стакан открытой позиции", func(e *portfoliorelease.PortfolioEvaluation) {
			e.Equity = append(e.Equity[:2], e.Equity[3:]...)
		}},
		{"invented mark and matching equity", "не совпадает с последним полученным bid", func(e *portfoliorelease.PortfolioEvaluation) {
			mark := &e.Equity[2]
			mark.Prices["SBER"] = reconciliation.InstrumentMark{At: mark.At, Price: "90.2"}
			mark.Equity = 9901
		}},
		{"invented fill spread", "расходятся с сохранённым ответом", func(e *portfoliorelease.PortfolioEvaluation) {
			ref := e.FillReferences["buy"]
			ref.Ask = 99.8
			e.FillReferences["buy"] = ref
		}},
		{"benchmark time differs", "нет последнего свежего стакана", func(e *portfoliorelease.PortfolioEvaluation) {
			ref := e.FillReferences["sell"]
			ref.At = ref.At.Add(-time.Second)
			e.FillReferences["sell"] = ref
		}},
		{"stale equity mark with valid retained bid", "в ряду капитала есть устаревшие цены", func(e *portfoliorelease.PortfolioEvaluation) {
			delayDip(e)
			mark := e.Equity[1]
			mark.At = mark.At.Add(broker.TopOfBookBenchmarkMaxAge)
			e.Equity = slices.Insert(e.Equity, 2, mark)
		}},
		{"fresh retained marks with a gap during exposure", "была без свежего стакана", delayDip},
		{"archive cannot be substituted", "не связан с проверяемыми данными", func(e *portfoliorelease.PortfolioEvaluation) {
			e.MarketTape += " "
		}},
		{"older report can be opened only for analysis", "для допуска нужен отчёт", func(e *portfoliorelease.PortfolioEvaluation) {
			e.Schema, e.MarketTape = "tradertip-sandbox-portfolio-evaluation-v2", ""
			e.EntryOrders = nil
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var pack portfoliorelease.PortfolioPackage
			var review portfoliorelease.PortfolioReview
			var report portfoliorelease.PortfolioEvaluation
			if json.Unmarshal(raw, &pack) != nil || json.Unmarshal([]byte(pack.Review), &review) != nil || json.Unmarshal([]byte(pack.Evaluation), &report) != nil {
				t.Fatal("invalid fixture package")
			}
			test.edit(&report)
			evaluation, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			if report.MarketTape == "" {
				measured, err := portfoliorelease.MeasurePortfolioEvaluation(evaluation)
				if err != nil || measured.ValuationBasis != "cash_and_position_prices" || measured.NetPnL != 42 {
					t.Fatal("old report stopped opening in read-only mode", measured, err)
				}
			}
			if test.name == "stale equity mark with valid retained bid" {
				measured, err := portfoliorelease.MeasurePortfolioEvaluation(evaluation)
				coverage := measured.MarketCoverage
				if err != nil || coverage == nil || coverage.BookObservations != 3 || coverage.PositionPrices != 4 ||
					coverage.StalePositionPrices != 1 || coverage.MaxPositionPriceAgeSeconds != 16 || measured.NetPnL != 42 {
					t.Fatal("diagnostic lost the stale mark or changed the measured cash", measured, err)
				}
			}
			if test.name == "fresh retained marks with a gap during exposure" {
				measured, err := portfoliorelease.MeasurePortfolioEvaluation(evaluation)
				coverage := measured.MarketCoverage
				if err != nil || coverage == nil || coverage.StalePositionPrices != 0 ||
					coverage.UnpricedPositionSeconds != 2 || measured.NetPnL != 42 {
					t.Fatal("diagnostic must show precisely the two-second gap and the same cash", measured, err)
				}
			}
			if test.name == "stale equity mark with valid retained bid" || test.name == "fresh retained marks with a gap during exposure" {
				review.MarketTapeSHA256 = researchstore.Hash([]byte(report.MarketTape))
			}
			pack.Evaluation, review.EvaluationSHA256 = string(evaluation), researchstore.Hash(evaluation)
			if _, err := store.switchProfile("none", signPortfolioFixture(t, signer, review, pack), false, now); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("inconsistent market tape reached activation: %v", err)
			}
			if selection, err := readPortfolioSelection(store.root); err != nil || selection.Active != "" {
				t.Fatal("refusal changed selection", selection, err)
			}
		})
	}
}

func TestPortfolioReleaseBuiltBinary(t *testing.T) {
	binary := os.Getenv("TRADERTIP_PORTFOLIO_TEST_BINARY")
	if binary == "" {
		t.Skip("explicit isolated TraderTip binary required")
	}
	binaryBytes, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store := portfolioReleaseStore{root: d.tuneDataDir, binary: researchstore.Hash(binaryBytes), account: "synthetic-test", trust: pub}
	ind := strategy.NewSet(strategy.SetConfig{})
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	pipeline := portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0)
	e.cfg.MinEntryScore, e.cfg.RVOLMin = 0.73, 1.15
	definition := portfolioFixtureDefinition(t, e, ind, pipeline)
	raw := signedProfileFixture(t, store, signer, proposal, time.Now().UTC(), definition, `{"name":"binary-smoke","flags":{"min-score":"0.73","rvol":"1.15"}}`, nil)
	packagePath := filepath.Join(store.root, "profile-package.json")
	if err := os.WriteFile(packagePath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) ([]byte, error) {
		cmd := exec.Command(binary, args...)
		cmd.Dir = store.root
		cmd.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=/private/tmp"}
		return cmd.CombinedOutput()
	}
	result, err := run("--portfolio-release", "--action", "candidate", "--data", store.root, "--proposal", proposal)
	var exported struct {
		ProposalID string `json:"proposalID"`
	}
	if err != nil || json.Unmarshal(result, &exported) != nil || exported.ProposalID != proposal {
		t.Fatalf("native candidate export %v %s", err, result)
	}
	keyHex := hex.EncodeToString(pub)
	var pack portfoliorelease.PortfolioPackage
	if err := json.Unmarshal(raw, &pack); err != nil {
		t.Fatal(err)
	}
	var report portfoliorelease.PortfolioEvaluation
	if err := json.Unmarshal([]byte(pack.Evaluation), &report); err != nil {
		t.Fatal(err)
	}
	write := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(store.root, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	firstFill := &report.Ledger.Operations[0]
	partial := *firstFill
	partial.ID, partial.Quantity, partial.CashDelta = "buy-second-fill", 6, "-600"
	firstFill.Quantity, firstFill.CashDelta = 4, "-400"
	report.Ledger.Operations = slices.Insert(report.Ledger.Operations, 1, partial)
	report.EntryOrders = append(report.EntryOrders, portfolioFixtureEntryOrder(store.account, "cancelled", "SBER",
		partial.At, report.Ledger.Closing.At.Add(time.Minute), 1, 0))
	ledger, err := json.Marshal(report.Ledger)
	if err != nil {
		t.Fatal(err)
	}
	orders, err := json.Marshal(report.EntryOrders)
	if err != nil {
		t.Fatal(err)
	}
	result, err = run("--portfolio-release", "--action", "build-evaluation",
		"--ledger", write("ledger.json", ledger), "--market-tape", write("books.json", []byte(report.MarketTape)),
		"--entry-orders", write("entry-orders.json", orders),
		"--definition-sha256", report.DefinitionSHA256, "--data-sha256", report.DataSHA256)
	if err != nil {
		t.Fatalf("native evaluation build %v %s", err, result)
	}
	evaluationPath := write("evaluation.json", result)
	result, err = run("--portfolio-release", "--action", "evaluate", "--evaluation", evaluationPath)
	var measured portfoliorelease.PortfolioPerformance
	day := report.Ledger.Operations[0].At.In(risk.MSK).Format(time.DateOnly)
	if err != nil || json.Unmarshal(result, &measured) != nil || measured.ValuationBasis != "retained_order_book_bid" || measured.MarketTapeSHA256 == "" ||
		measured.NetPnL != 42 || measured.TradingCosts != 10.5 || measured.AnnualizedReturn <= 0 || measured.AnnualizedReturn >= 2 ||
		measured.Fills != 3 || len(measured.AcceptedEntriesByDay) != 1 || measured.AcceptedEntriesByDay[day] != 2 {
		t.Fatalf("native evaluation %v %s", err, result)
	}
	var review portfoliorelease.PortfolioReview
	if err := json.Unmarshal([]byte(pack.Review), &review); err != nil {
		t.Fatal(err)
	}
	pack.Evaluation = `{}`
	review.EvaluationSHA256 = researchstore.Hash([]byte(pack.Evaluation))
	badPath := filepath.Join(store.root, "empty-evaluation-package.json")
	if err := os.WriteFile(badPath, signPortfolioFixture(t, signer, review, pack), 0600); err != nil {
		t.Fatal(err)
	}
	bad, err := run("--portfolio-release", "--data", store.root, "--action", "activate", "--expected", "none", "--package", badPath,
		"--trusted-public-key", keyHex, "--account", store.account)
	var refused *exec.ExitError
	if !errors.As(err, &refused) || refused.ExitCode() != 2 || !bytes.Contains(bad, []byte("неверный формат отчёта")) {
		t.Fatalf("native empty evaluation refusal %v %s", err, bad)
	}
	originalRisk := e.rk
	e.rk = risk.New(risk.Config{MaxDailyLoss: .005})
	strictRisk := portfolioFixtureDefinition(t, e, ind, portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0))
	breached := signedProfileFixture(t, store, signer, proposal, time.Now().UTC(), strictRisk, `{"name":"binary-risk-breach","flags":{}}`, nil)
	riskPath := filepath.Join(store.root, "breached-risk-package.json")
	if err := os.WriteFile(riskPath, breached, 0600); err != nil {
		t.Fatal(err)
	}
	bad, err = run("--portfolio-release", "--data", store.root, "--action", "activate", "--expected", "none", "--package", riskPath,
		"--trusted-public-key", keyHex, "--account", store.account)
	if !errors.As(err, &refused) || refused.ExitCode() != 2 || !bytes.Contains(bad, []byte("дневной лимит просадки")) {
		t.Fatalf("native risk limit refusal %v %s", err, bad)
	}
	activate := []string{"--portfolio-release", "--data", store.root, "--action", "activate", "--expected", "none", "--package", packagePath,
		"--trusted-public-key", keyHex, "--account", store.account}
	lock, err := lockPortfolioSelection(store.root)
	if err != nil {
		t.Fatal(err)
	}
	output, err := run(activate...)
	lock.Close()
	if !errors.As(err, &refused) || refused.ExitCode() != 2 || !bytes.Contains(output, []byte(errPortfolioSelectionBusy.Error())) {
		t.Fatalf("native CLI crossed the dispatch lock: %v %s", err, output)
	}
	output, err = run(activate...)
	if err != nil || !bytes.Contains(output, []byte(researchstore.Hash(raw))) {
		t.Fatalf("native activation %v %s", err, output)
	}
	start := []string{"--data", store.root, "--portfolio-profile", "--portfolio-profile-key", keyHex, "--account", store.account,
		"--broker", "tinkoff", "--sandbox", "--trade", "--show-risk-config", "--risk-config="}
	output, err = run(start...)
	if err != nil || !bytes.Contains(output, []byte("binary-smoke")) || !bytes.Contains(output, []byte(`"brokerConnected": false`)) {
		t.Fatalf("native startup without broker %v %s", err, output)
	}
	for _, args := range [][]string{{"--min-score", "0.7"}, {"--live"}, {"--account", "different-account"}} {
		output, err = run(append(append([]string(nil), start...), args...)...)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 || bytes.Contains(output, []byte(`"brokerConnected"`)) {
			t.Fatalf("native refusal %v %v %s", args, err, output)
		}
	}
	first, err := readPortfolioSelection(store.root)
	if err != nil || first.Active != researchstore.Hash(raw) {
		t.Fatal("native selection lost the first package", first, err)
	}
	e.rk = originalRisk
	e.cfg.MinEntryScore, e.cfg.RVOLMin = 0.81, 1.25
	nextDefinition := portfolioFixtureDefinition(t, e, ind, pipeline)
	next := signedProfileFixture(t, store, signer, proposal, time.Now().UTC(), nextDefinition, `{"name":"binary-next","flags":{"min-score":"0.81","rvol":"1.25"}}`, nil)
	nextPath := filepath.Join(store.root, "next-package.json")
	if err := os.WriteFile(nextPath, next, 0600); err != nil {
		t.Fatal(err)
	}
	output, err = run("--portfolio-release", "--data", store.root, "--action", "activate", "--expected", first.id(),
		"--package", nextPath, "--trusted-public-key", keyHex, "--account", store.account)
	if err != nil {
		t.Fatalf("native second activation %v %s", err, output)
	}
	second, err := readPortfolioSelection(store.root)
	if err != nil || second.Active != researchstore.Hash(next) || second.Previous != first.Active {
		t.Fatal("native activation lost the rollback version", second, err)
	}
	output, err = run(start...)
	if err != nil || !bytes.Contains(output, []byte("binary-next")) || !bytes.Contains(output, []byte(`"brokerConnected": false`)) {
		t.Fatalf("native startup did not apply the second package %v %s", err, output)
	}
	output, err = run("--portfolio-release", "--data", store.root, "--action", "rollback", "--expected", second.id(),
		"--trusted-public-key", keyHex, "--account", store.account)
	if err != nil {
		t.Fatalf("native rollback %v %s", err, output)
	}
	rolled, err := readPortfolioSelection(store.root)
	if err != nil || rolled.Active != first.Active || rolled.Previous != second.Active || rolled.id() == first.id() {
		t.Fatal("native rollback did not restore the first package in a new generation", rolled, err)
	}
	output, err = run(start...)
	if err != nil || !bytes.Contains(output, []byte("binary-smoke")) || !bytes.Contains(output, []byte(`"brokerConnected": false`)) {
		t.Fatalf("native startup did not load the rolled-back package %v %s", err, output)
	}
	past := time.Now().UTC().Add(-time.Minute)
	e.cfg.MinEntryScore = 0.79
	recoveryDefinition := portfolioFixtureDefinition(t, e, ind, pipeline)
	expired := signedProfileFixture(t, store, signer, proposal, past, recoveryDefinition, `{"name":"binary-recovery","flags":{"min-score":"0.79"}}`,
		func(review *portfoliorelease.PortfolioReview) { review.ExpiresAt = past.Add(30 * time.Second) })
	if _, err := store.switchProfile(rolled.id(), expired, false, past); err != nil {
		t.Fatal("could not stage previously selected release", err)
	}
	output, err = run(start...)
	if err != nil || !bytes.Contains(output, []byte("binary-recovery")) ||
		!bytes.Contains(output, []byte("загружен для восстановления")) ||
		!bytes.Contains(output, []byte(`"brokerConnected": false`)) {
		t.Fatalf("native startup did not load the expired preset for recovery: %v %s", err, output)
	}
}
