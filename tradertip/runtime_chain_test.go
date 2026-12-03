package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/broker"
	"tradertip/internal/executionprofile"
	"tradertip/internal/model"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func runtimeChainFixture(t *testing.T, trade bool, modes ...string) runtimeChainInputs {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "engine.json")
	b := &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}
	mode := ""
	if len(modes) > 0 {
		mode = modes[0]
	}
	var actual broker.Broker = b
	var partial *runtimePartialBroker
	if mode == "partial" {
		partial = &runtimePartialBroker{executionOriginBroker: b}
		actual = partial
	}
	if mode == "legacy-price" {
		actual = &runtimeLegacyPriceBroker{executionOriginBroker: b}
	}
	if mode == "round-trip" {
		actual = &runtimeRoundTripBroker{executionOriginBroker: b}
	}
	if strings.HasPrefix(mode, "marked-") {
		actual = &runtimeMarkedBroker{runtimeRoundTripBroker: &runtimeRoundTripBroker{executionOriginBroker: b}, mode: mode}
	}
	e := recoveryEngine(t, path, actual, nil)
	e.cfg.MaxShare = .1
	e.RestoreState()
	if strings.HasPrefix(mode, "accounting-") {
		e.br = &preflightContextBroker{executionOriginBroker: b, beforeGuard: func() {
			switch mode {
			case "accounting-financial":
				e.mu.Lock()
				e.accountingHaltLocked("SBER", "native runtime late accounting hold")
				e.mu.Unlock()
			case "accounting-uncertain":
				e.mu.Lock()
				e.uncertainExecutionLocked("SBER", "native-runtime-late-request")
				e.mu.Unlock()
			case "accounting-risk":
				e.rk.SetState(risk.State{Day: time.Now(), Halted: true, HaltReason: "native late risk hold"})
			}
		}}
	}
	if mode == "kelly-losses" || mode == "kelly-unavailable" {
		e.br = &preflightContextBroker{executionOriginBroker: b}
		e.cfg.KellyCap = true
		if mode == "kelly-losses" {
			e.SetTrades(kellyRawStore(t, kellyTenLosses(time.Now())))
		}
	}
	if mode == "adaptive-capital" || mode == "adaptive-late-capital" {
		a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .25, BlockWR: .5, MinTrades: 10})
		a.onDayStart(time.Now())
		if mode == "adaptive-capital" {
			a.account(admittedLearningTrade("capital-runtime-prior", -10, time.Now().Add(-time.Minute)))
		}
		e.SetAdaptive(a)
		if mode == "adaptive-late-capital" {
			wrapped := &preflightContextBroker{executionOriginBroker: b, beforeGuard: func() {
				e.accountAdaptiveOutcome(admittedLearningTrade("capital-runtime-late", -10, time.Now().Add(-time.Second)))
			}}
			e.br = wrapped
		}
	}
	if mode == "experience-hold" {
		an, _ := model.NewAnalyzer("")
		e.SetModel(an)
	}
	if mode == "adaptive-blocking" {
		e.SetAdaptive(consumedAdaptiveLosses())
	}
	if mode == "manual" {
		e.SetManual(true)
	}
	if err := configureDecisionAudit(e, filepath.Join(root, "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	first := strategy.Hold
	if trade {
		first = strategy.Buy
	}
	var indicator, second any = mandatoryChoiceIndicator{first}, mandatoryChoiceIndicator{strategy.Hold}
	var firstSource CandleSource = workflowTestSource{}
	if mode == "round-trip" {
		indicator = strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{"объёмы": true}})
		firstSource = runtimeRoundTripSource{}
		second = mandatoryChoiceIndicator{strategy.Sell}
	}
	var definition *executionprofile.Definition
	if mode == "native-hold" || mode == "native-ai" {
		set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{"моментум": true}})
		if mode == "native-ai" {
			ai := staleAIProviderFixture(t)
			bindAISandboxForTest(t, ai, "SBER")
			at := time.Now()
			end := at.Truncate(5 * time.Minute)
			var bars []aistrat.Bar
			for i := 0; i < 400; i++ {
				bars = append(bars, aistrat.Bar{Time: end.Add(time.Duration(i-400) * time.Minute), DurationMinutes: 1, Open: 100, High: 100.1, Low: 99.9, Close: 100, Volume: 1000})
			}
			if r := ai.ProcessCandlesAt("SBER", bars, 1, at); r == nil || r.Action != "BUY" {
				t.Fatal("native AI positive control absent")
			}
			e.SetAI(ai)
			set = strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AIStrategyName: true}})
			set.SetNativeAISignal(aiStrategySignal(ai, true))
		}
		pipeline := executionprofile.Pipeline{IntervalMinutes: 1, HistoryDays: 2, Universe: []string{"SBER"}}
		_, definition, _ = captureDefinitionForTest(t, e, set, pipeline, time.Now())
		indicator, second = set, set
	}
	e.Cycle(context.Background(), firstSource, indicator, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if partial != nil {
		partial.complete(t)
	}
	if mode == "manual" {
		pending := e.PendingOrders()
		if len(pending) != 1 {
			t.Fatal("manual proposal absent")
		}
		if err := e.Confirm(context.Background(), pending[0].ID, pending[0].Revision); err != nil {
			t.Fatal(err)
		}
	}
	e.Cycle(context.Background(), workflowTestSource{}, second, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if mode == "round-trip" {
		e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	}
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	read := func(path string, optional bool) []byte {
		raw, err := os.ReadFile(path)
		if optional && os.IsNotExist(err) {
			return []byte{}
		}
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	dispatch := trade && mode != "native-ai" && mode != "experience-hold" && mode != "adaptive-late-capital" && mode != "kelly-unavailable" &&
		mode != "accounting-financial" && mode != "accounting-uncertain" && mode != "accounting-risk"
	in := runtimeChainInputs{Events: read(filepath.Join(root, "audit/events.jsonl"), false), Profiles: read(filepath.Join(root, "audit/parameter-profiles.jsonl"), false), Preflights: read(path+".entry-preflights.jsonl", !dispatch), Submissions: read(path+".submissions.jsonl", !dispatch), Fills: read(path+".fills.jsonl", !dispatch), Checkpoint: read(path, false), CodeID: decisionParametersCode(), Definition: definition}
	if mode == "round-trip" || mode == "hold-cash" || strings.HasPrefix(mode, "marked-") {
		in.Opening = read(filepath.Join(root, "audit/opening.json"), false)
	}
	if strings.HasPrefix(mode, "accounting-") {
		journal, _, err := e.accountingOriginalEvidence()
		if err != nil {
			t.Fatal(err)
		}
		records, err := readDecisionAudit(bytes.NewReader(in.Events), runtimeChainMaxBytes)
		if err != nil || len(records) == 0 {
			t.Fatal(err)
		}
		in.AccountingSources, err = json.Marshal(runtimeAccountingCatalogue{Schema: "runtime-original-accounting-v1", Session: records[0].Session, Journal: string(journal)})
		if err != nil {
			t.Fatal(err)
		}
		in.AccountingReplay = true
	}
	wantRequests := 0
	if dispatch {
		wantRequests = 1
		if mode == "round-trip" {
			wantRequests = 2
		}
	}
	if len(b.requests) != wantRequests {
		t.Fatal("actual native fixture dispatch differs", len(b.requests))
	}
	return in
}

type runtimeRoundTripBroker struct{ *executionOriginBroker }

type runtimeMarkedBroker struct {
	*runtimeRoundTripBroker
	mode string
}

func (b *runtimeMarkedBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	s, err := b.workflowTestBroker.AccountSnapshot()
	if err != nil || len(s.Positions) == 0 {
		return s, err
	}
	s.Equity = s.Cash + float64(s.Positions[0].Qty)*105
	switch b.mode {
	case "marked-valid":
		s.MarketPricesRUB = map[string]float64{"SBER": 105}
	case "marked-inconsistent":
		s.MarketPricesRUB = map[string]float64{"SBER": 102}
	}
	return s, nil
}

type runtimeRoundTripSource struct{}

func (runtimeRoundTripSource) Candles(ctx context.Context, ticker string, interval int, from, to time.Time) ([]moex.Candle, error) {
	rows, err := (workflowTestSource{}).Candles(ctx, ticker, interval, from, to)
	for i := range rows[:len(rows)-1] {
		rows[i].Open, rows[i].High, rows[i].Low, rows[i].Close = 99, 99, 99, 99
	}
	rows[len(rows)-1].Volume = 4000
	return rows, err
}

func (b *runtimeRoundTripBroker) Quote(ticker string) (broker.Quote, error) {
	requested := time.Now()
	quote, err := b.workflowTestBroker.Quote(ticker)
	quote.Bid = 99.98
	quote.Book = &broker.TopOfBook{Ticker: ticker, FIGI: "FIXTURE-L1", LotSize: 1, Depth: 1, BidLevels: 1, AskLevels: 1,
		BidLots: 10, AskLots: 15, RequestedAt: requested, ReceivedAt: time.Now()}
	return quote, err
}

func (b *runtimeRoundTripBroker) SubmitOrder(req broker.OrderRequest) (*broker.Order, error) {
	order, err := b.executionOriginBroker.SubmitOrder(req)
	if err != nil {
		return nil, err
	}
	fee := .75
	if req.IsBuy {
		fee = .5
	}
	b.mu.Lock()
	b.cash -= fee
	b.mu.Unlock()
	order.Commission = &fee
	return order, nil
}

type runtimePartialBroker struct {
	*executionOriginBroker
	orderMu sync.Mutex
	order   broker.Order
}

type runtimeLegacyPriceBroker struct{ *executionOriginBroker }

func (b *runtimeLegacyPriceBroker) SubmitOrder(req broker.OrderRequest) (*broker.Order, error) {
	order, err := b.executionOriginBroker.SubmitOrder(req)
	if order != nil {
		order.FilledPrice = 0
	} // supported native contract: executed average in Price
	return order, err
}

func TestRuntimeChainUsesNativeSubmittedPriceContract(t *testing.T) {
	in := runtimeChainFixture(t, true, "legacy-price")
	result, err := verifyRuntimeChain(in)
	if err != nil || result.Requests != 1 || result.OrderFills != 1 || !result.ClosingAccountMatched {
		t.Fatal("supported native executed Price contract was rejected", err)
	}
	exportRuntimeChain(t, in, result, "legacy-price")
}

func (b *runtimePartialBroker) SubmitOrder(req broker.OrderRequest) (*broker.Order, error) {
	rows := readSubmissionEvents(b.t, b.path)
	if len(rows) == 0 || rows[len(rows)-1].Request == nil || *rows[len(rows)-1].Request != req {
		b.t.Fatal("partial request had no durable original intent")
	}
	b.requests = append(b.requests, req)
	result, err := b.workflowTestBroker.fill(req.Ticker, 2, req.Limit, req.IsBuy)
	if err != nil {
		return nil, err
	}
	fee := .2
	b.workflowTestBroker.mu.Lock()
	b.cash -= fee
	b.workflowTestBroker.mu.Unlock()
	result.ID = "exchange-" + req.RequestID
	result.Shares = req.Shares
	result.Status = broker.StatusPartial
	result.Commission = &fee
	b.orderMu.Lock()
	b.order = *result
	b.orderMu.Unlock()
	return result, nil
}
func (b *runtimePartialBroker) complete(t *testing.T) {
	t.Helper()
	b.orderMu.Lock()
	defer b.orderMu.Unlock()
	remaining := b.order.Shares - b.order.FilledShares
	if _, err := b.workflowTestBroker.fill(b.order.Ticker, remaining, b.order.Price, b.order.IsBuy); err != nil {
		t.Fatal(err)
	}
	b.workflowTestBroker.mu.Lock()
	b.cash -= .3
	b.workflowTestBroker.mu.Unlock()
	fee := .5
	b.order.FilledShares = b.order.Shares
	b.order.Status = broker.StatusFilled
	b.order.Commission = &fee
}
func (b *runtimePartialBroker) WorkingOrders() ([]broker.Order, error) {
	b.orderMu.Lock()
	defer b.orderMu.Unlock()
	if b.order.ID != "" && b.order.Status == broker.StatusPartial {
		return []broker.Order{b.order}, nil
	}
	return []broker.Order{}, nil
}
func (b *runtimePartialBroker) OrderState(string) (*broker.OrderState, error) {
	b.orderMu.Lock()
	defer b.orderMu.Unlock()
	return &broker.OrderState{Status: b.order.Status, FilledShares: b.order.FilledShares, Price: b.order.FilledPrice, Commission: b.order.Commission}, nil
}

func TestRuntimeChainActualPartialFillsAndCumulativeFeesReconcileOnce(t *testing.T) {
	in := runtimeChainFixture(t, true, "partial")
	result, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	a := result.Cycles[0].Actions[0]
	if result.Requests != 1 || result.OrderFills != 1 || a.FilledShares != 5 || a.FilledNotionalRub != 500 || a.CommissionRub != .5 || !result.ClosingAccountMatched {
		t.Fatal("2+3 shares / .2+.3 fees did not reconcile once", result)
	}
	if result.CashReturn != nil || result.CashReturnIssue != "positions_open_at_period_boundary" {
		t.Fatal("open position was treated as a cash-to-cash result")
	}
	exportRuntimeChain(t, in, result, "partial")
}

func TestRuntimeChainClosedRoundTripReconcilesNetReturnAndEntryCosts(t *testing.T) {
	in := runtimeChainFixture(t, true, "round-trip")
	result, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	if r := result.CashReturn; r == nil || r.OpeningCapitalRub != 10000 || r.ClosingCapitalRub != 9998.75 || r.NetPnLRub != -1.25 ||
		r.Return != -.000125 || r.CommissionRub != 1.25 || result.CashReturnIssue != "" || len(result.Cycles) != 3 || result.OrderFills != 2 || result.ValidatedOOS {
		t.Fatalf("closed account result missing or inconsistent: %+v (%s)", r, result.CashReturnIssue)
	}
	entry, exit := result.Cycles[0].Actions[0], result.Cycles[1].Actions[0]
	if c := entry.ExecutionCosts; entry.Strategy != "объёмы" || entry.Side != "BUY" || entry.ExecutionCostsIssue != "" ||
		c == nil || !sameFillAmount(c.SpreadRub, .05) || c.CommissionRub != .5 || c.SlippageRub != 0 || c.FilledShares != 5 {
		t.Fatalf("entry cost lost its verified order or original strategy: %+v", entry)
	}
	if exit.Side != "SELL" || exit.ExecutionCosts != nil || exit.ExecutionCostsIssue != "order_book_not_captured" || exit.CommissionRub != .75 {
		t.Fatalf("exit without book was assigned execution costs: %+v", exit)
	}
	exportRuntimeChain(t, in, result, "round-trip")
	in.Opening = nil
	withoutOpening, err := verifyRuntimeChain(in)
	if err != nil || withoutOpening.CashReturn != nil || withoutOpening.CashReturnIssue != "original_opening_capture_not_supplied" {
		t.Fatal("return was published without its original opening account capture", err)
	}
}

func TestRuntimeChainReportsReconciledMarketReturnWithOpenPosition(t *testing.T) {
	for _, mode := range []string{"marked-valid", "marked-missing", "marked-inconsistent"} {
		t.Run(mode, func(t *testing.T) {
			in := runtimeChainFixture(t, true, mode)
			result, err := verifyRuntimeChain(in)
			if err != nil || !result.ClosingAccountMatched || result.CashReturn != nil ||
				result.CashReturnIssue != "positions_open_at_period_boundary" || result.OrderFills != 1 {
				t.Fatalf("native account reconciliation failed: %+v %v", result, err)
			}
			got := result.MarketReturn
			if mode != "marked-valid" {
				if got != nil || result.MarketReturnIssue != "closing_market_equity_not_reconciled" {
					t.Fatalf("reported unsupported market total: %+v %s", got, result.MarketReturnIssue)
				}
				exportRuntimeChain(t, in, result, mode)
				return
			}
			if got == nil || result.MarketReturnIssue != "" || got.OpeningCapitalRub != 10000 || got.ClosingCapitalRub != 10024.5 ||
				got.NetPnLRub != 24.5 || got.Return != .00245 || got.CommissionRub != .5 ||
				got.ClosingCashRub != 9499.5 || got.OpeningPositions != 0 || got.ClosingPositions != 1 ||
				got.Valuation != "broker_reported_rub_marks" || result.ValidatedOOS || result.ExecutionAuthorized {
				t.Fatalf("open position result differs from 9499.5 + 5 * 105: %+v (%s)", got, result.MarketReturnIssue)
			}
			exportRuntimeChain(t, in, result, mode)
			in.Opening = nil
			withoutOpening, err := verifyRuntimeChain(in)
			if err != nil || withoutOpening.MarketReturn != nil || withoutOpening.MarketReturnIssue != "original_opening_capture_not_supplied" {
				t.Fatalf("market return published without original opening snapshot: %+v %v", withoutOpening.MarketReturn, err)
			}
		})
	}
}

func TestRuntimeChainRejectsPreflightFromAnotherAccount(t *testing.T) {
	in := runtimeChainFixture(t, true)
	pairs, err := readEntryPreflights(bytes.NewReader(in.Preflights), maxEntryPreflightJournalBytes)
	if err != nil || len(pairs) != 1 {
		t.Fatal("missing native preflight", err)
	}
	pairs[0].Prepared.Preflight.Account.AccountID = "different-fixture-account"
	in.Preflights = reencodeKellyPair(t, pairs[0])
	if _, err := verifyEntryPreflightBundle(in.Preflights, in.Submissions, in.CodeID, maxEntryPreflightJournalBytes); err != nil {
		t.Fatal("preflight must remain locally consistent for the account mismatch check", err)
	}
	if _, err := verifyRuntimeChain(in); err == nil || !strings.Contains(err.Error(), "runtime preflight belongs to another account") {
		t.Fatal("preflight was accepted for a different account", err)
	}
}

func firstRuntimeSubmissionAccount(t *testing.T, raw []byte, account string) []byte {
	t.Helper()
	first, rest, ok := bytes.Cut(raw, []byte{'\n'})
	var event submissionEvent
	if !ok || json.Unmarshal(first, &event) != nil || event.Done || event.Request == nil {
		t.Fatal("missing native submission fixture")
	}
	event.AccountSHA256 = researchstore.Hash([]byte(account))
	row, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return append(append(row, '\n'), rest...)
}

func TestRuntimeChainRejectsSubmissionFromAnotherAccountWithoutPreflight(t *testing.T) {
	in := runtimeChainFixture(t, true)
	in.Preflights = nil
	if _, err := verifyRuntimeChain(in); err != nil {
		t.Fatal("control should remain inspectable without preflight", err)
	}
	in.Submissions = firstRuntimeSubmissionAccount(t, in.Submissions, "different-fixture-account")
	if _, err := verifyRuntimeChain(in); err == nil || !strings.Contains(err.Error(), "runtime submission belongs to another account") {
		t.Fatal("foreign submission was accepted without preflight", err)
	}
}

func TestRuntimeChainActualManualConfirmationRetainsOriginalCycle(t *testing.T) {
	in := runtimeChainFixture(t, true, "manual")
	result, err := verifyRuntimeChain(in)
	if err != nil || result.Requests != 1 || !result.ClosingAccountMatched || result.Cycles[0].Actions[0].Outcome != "manual_proposal" || result.Cycles[0].Actions[0].FilledShares != 5 {
		t.Fatal("delayed original manual request was lost or invented", err)
	}
	exportRuntimeChain(t, in, result, "manual")
}

func TestRuntimeChainNativeDefinitionsAndAIRefusalKeepAuthoritySeparate(t *testing.T) {
	for _, mode := range []string{"native-hold", "native-ai"} {
		t.Run(mode, func(t *testing.T) {
			in := runtimeChainFixture(t, mode == "native-ai", mode)
			result, err := verifyRuntimeChain(in)
			if err != nil || result.DefinitionID != in.Definition.Info().ID || result.Requests != 0 || !result.ClosingAccountMatched || result.FullProfileReady || result.ExecutionAuthorized {
				t.Fatal("native definition or checked refusal failed", err)
			}
			if mode == "native-ai" && result.RecordedExecutionLinked {
				t.Fatal("generic placement error without intent invented verified dispatch")
			}
			exportRuntimeChain(t, in, result, mode)
		})
	}
}

func TestRuntimeChainActualCyclesJoinDecisionMoneyRequestFillAndCheckpoint(t *testing.T) {
	in := runtimeChainFixture(t, true)
	result, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Cycles) != 2 || result.Requests != 1 || result.OrderFills != 1 || !result.RecordedExecutionLinked || !result.ClosingAccountMatched || !result.CheckpointFillCursorMatched || result.ReconciledPositions != 1 || result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved {
		t.Fatal("incomplete native chain or forged release", result)
	}
	a := result.Cycles[0].Actions[0]
	if a.RequestID == "" || a.BrokerOrderID == "" || a.PreflightID == "" || a.FilledShares != 5 || a.FilledNotionalRub != 500 || a.CommissionRub != 0 {
		t.Fatal("hand-computed 10000 - 5*100 = 9500 control differs", a)
	}
	again, err := verifyRuntimeChain(in)
	if err != nil || !reflect.DeepEqual(result, again) {
		t.Fatal("runtime inspection is not deterministic", err)
	}
	exportRuntimeChain(t, in, result, "automatic")
}

func exportRuntimeChain(t *testing.T, in runtimeChainInputs, result runtimeChainResult, name string) {
	t.Helper()
	if root := os.Getenv("TRADERTIP_RUNTIME_CHAIN_EXPORT"); root != "" {
		root = filepath.Join(root, name)
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		files := map[string][]byte{"audit.jsonl": in.Events, "profiles.jsonl": in.Profiles, "preflights.jsonl": in.Preflights, "submissions.jsonl": in.Submissions, "fills.jsonl": in.Fills, "checkpoint.json": in.Checkpoint}
		if in.OutcomeHistories != nil {
			files["outcome-histories.json"] = in.OutcomeHistories
		}
		if in.Opening != nil {
			files["opening.json"] = in.Opening
		}
		if in.AdaptiveSources != nil {
			files["adaptive-sources.json"] = in.AdaptiveSources
		}
		if in.AccountingSources != nil {
			files["accounting-sources.json"] = in.AccountingSources
		}
		if in.Definition != nil {
			files["definition.json"] = in.Definition.Artifact()
		}
		raw, _ := json.Marshal(result)
		files["result.json"] = append(raw, '\n')
		for name, raw := range files {
			if err := os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestRuntimeChainActualNoTradeIsCompleteZeroDispatchNotProfit(t *testing.T) {
	in := runtimeChainFixture(t, false, "hold-cash")
	result, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Cycles) != 2 || result.Requests != 0 || result.OrderFills != 0 || !result.ClosingAccountMatched || len(result.Cycles[0].Actions) != 0 || result.ValidatedOOS ||
		result.CashReturn == nil || result.CashReturn.NetPnLRub != 0 || result.CashReturn.Return != 0 {
		t.Fatal("NO_TRADE confused with execution or trading advantage")
	}
	exportRuntimeChain(t, in, result, "hold")
}

func runtimeRechain(t *testing.T, raw []byte, edit func([]decisionAuditRecord) []decisionAuditRecord) []byte {
	t.Helper()
	records, err := readDecisionAudit(bytes.NewReader(raw), runtimeChainMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	records = edit(records)
	out := []byte{}
	previous := ""
	for i := range records {
		r := &records[i]
		r.Sequence = uint64(i + 1)
		r.Previous = previous
		r.Digest, err = decisionAuditDigest(*r)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(r)
		out = append(out, append(data, '\n')...)
		previous = r.Digest
	}
	return out
}

func TestRuntimeChainRejectsIndividuallyValidForeignSessionJournals(t *testing.T) {
	a, b := runtimeChainFixture(t, true), runtimeChainFixture(t, true)
	if _, err := verifyDecisionParameterAudit(a.Events, a.Profiles, a.CodeID, runtimeChainMaxBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyEntryPreflightBundle(b.Preflights, b.Submissions, b.CodeID, maxEntryPreflightJournalBytes); err != nil {
		t.Fatal(err)
	}
	a.Preflights, a.Submissions, a.Fills, a.Checkpoint = b.Preflights, b.Submissions, b.Fills, b.Checkpoint
	if _, err := verifyRuntimeChain(a); err == nil {
		t.Fatal("two separately valid but foreign sessions were stitched together")
	}
}

func TestRuntimeChainRejectsResealedMissingReorderedOrRepeatedStages(t *testing.T) {
	in := runtimeChainFixture(t, true)
	for _, kind := range []string{"missing-outcome", "duplicate-candidates", "wrong-index", "changed-origin", "incomplete-attempt", "repeat-return", "fabricated-candidate", "unknown-refusal"} {
		t.Run(kind, func(t *testing.T) {
			changed := in
			changed.Events = runtimeRechain(t, in.Events, func(rows []decisionAuditRecord) []decisionAuditRecord {
				out := []decisionAuditRecord{}
				for _, r := range rows {
					if kind == "unknown-refusal" && r.Outcome == "placement_returned_success" {
						continue
					}
					if kind == "unknown-refusal" && r.Outcome == "placement_attempt" {
						r.Outcome = "invented_bypass"
					}
					if kind == "missing-outcome" && r.Stage == "execution_outcome" {
						continue
					}
					if kind == "incomplete-attempt" && r.Outcome == "placement_returned_success" {
						continue
					}
					if r.Stage == "execution_outcome" && kind == "wrong-index" {
						r.ActionIndex++
					}
					if r.Stage == "execution_outcome" && kind == "changed-origin" {
						r.Actions[0].Ticker = "OTHER"
					}
					if kind == "fabricated-candidate" && len(r.Actions) > 0 && (r.Stage == "execution_candidates" || r.Stage == "execution_outcome") {
						r.Actions[0].Ticker = "OTHER"
					}
					out = append(out, r)
					if kind == "duplicate-candidates" && r.Stage == "execution_candidates" || kind == "repeat-return" && r.Outcome == "placement_returned_success" {
						out = append(out, r)
					}
				}
				return out
			})
			if _, err := verifyDecisionParameterAudit(changed.Events, changed.Profiles, in.CodeID, runtimeChainMaxBytes); err != nil {
				t.Fatal("negative control should pass scoped parameter audit first", err)
			}
			if _, err := verifyRuntimeChain(changed); err == nil {
				t.Fatal("reshaped execution chain accepted", kind)
			}
		})
	}
}

func runtimeRehashPreflights(t *testing.T, raw []byte, edit func(*entryPreflightRecord)) []byte {
	t.Helper()
	out := []byte{}
	previous := ""
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte{'\n'}) {
		var r entryPreflightRecord
		if json.Unmarshal(line, &r) != nil {
			t.Fatal("fixture preflight")
		}
		edit(&r)
		if r.Phase == "concluded" {
			r.Previous = previous
		}
		var err error
		r.Digest, err = preflightRecordDigest(r)
		if err != nil {
			t.Fatal(err)
		}
		previous = r.Digest
		data, _ := json.Marshal(r)
		out = append(out, append(data, '\n')...)
	}
	return out
}

func TestRuntimeChainRejectsLocallyValidChangedFinancialPolicy(t *testing.T) {
	in := runtimeChainFixture(t, true)
	for _, kind := range []string{"order-limit", "costs"} {
		t.Run(kind, func(t *testing.T) {
			changed := in
			changed.Preflights = runtimeRehashPreflights(t, in.Preflights, func(r *entryPreflightRecord) {
				if p := r.Preflight; p != nil {
					if kind == "order-limit" {
						p.MaxOrderShare = .2
					} else {
						p.Working.Costs.CommissionPct = .001
						p.Reservations.Costs.CommissionPct = .001
					}
				}
			})
			if _, err := verifyEntryPreflightBundle(changed.Preflights, changed.Submissions, in.CodeID, maxEntryPreflightJournalBytes); err != nil {
				t.Fatal("negative control should pass standalone financial preflight", err)
			}
			if _, err := verifyRuntimeChain(changed); err == nil {
				t.Fatal("changed risk/cost policy accepted across decision and dispatch")
			}
		})
	}
}

func TestRuntimeChainRejectsCheckpointAndFillSubstitution(t *testing.T) {
	in := runtimeChainFixture(t, true)
	for _, kind := range []string{"cursor", "quantity", "cash-fill-deletion", "orphan-fill", "checkpoint-clock"} {
		t.Run(kind, func(t *testing.T) {
			changed := in
			state, err := decodeEngineCheckpoint(in.Checkpoint)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "cursor":
				state.FillJournal.SHA256 = decisionTestCode
			case "checkpoint-clock":
				state.SavedAt = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
			case "quantity":
				p := state.Ledger["SBER"]
				p.Qty++
				state.Ledger["SBER"] = p
			case "cash-fill-deletion":
				changed.Fills = []byte{}
				state.FillJournal.Bytes = 0
				state.FillJournal.SHA256 = researchstore.Hash(changed.Fills)
			case "orphan-fill":
				changed.Fills = bytes.ReplaceAll(changed.Fills, []byte("exchange-"), []byte("foreign-"))
				state.FillJournal.SHA256 = researchstore.Hash(changed.Fills)
			}
			changed.Checkpoint, _ = json.Marshal(state)
			if _, err := verifyRuntimeChain(changed); err == nil {
				t.Fatal("substituted checkpoint or fills accepted", kind)
			}
		})
	}
}

func TestRuntimeChainCLIRequiresAllPinsAndRejectsTradingFlags(t *testing.T) {
	in := runtimeChainFixture(t, false)
	root := t.TempDir()
	args := []string{"--code-sha256", in.CodeID}
	for name, raw := range map[string][]byte{"audit": in.Events, "profiles": in.Profiles, "preflights": in.Preflights, "submissions": in.Submissions, "fills": in.Fills, "checkpoint": in.Checkpoint} {
		path := filepath.Join(root, name+".json")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--"+name, path, "--expected-"+name+"-sha256", researchstore.Hash(raw))
	}
	var out, stderr bytes.Buffer
	if err := runRuntimeChainCheck(args, &out, &stderr); err != nil {
		t.Fatal(err)
	}
	for _, extra := range [][]string{{"--trade"}, {"--live"}, {"--sandbox"}, {"--max-mib", "0"}, {"--definition", "missing"}} {
		out.Reset()
		stderr.Reset()
		if err := runRuntimeChainCheck(append(append([]string(nil), args...), extra...), &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("incomplete or trading arguments accepted", extra)
		}
	}
}
