package main

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

type aiReleaseDispatchBroker struct {
	researchPortfolioBroker
	beforeGuard func()
}

func (*aiReleaseDispatchBroker) SubmitOrder(broker.OrderRequest) (*broker.Order, error) {
	return nil, errors.New("expected the context-aware broker adapter")
}

func (b *aiReleaseDispatchBroker) SubmitOrderContext(ctx context.Context, order broker.OrderRequest) (*broker.Order, error) {
	if b.beforeGuard != nil {
		b.beforeGuard()
	}
	if err := broker.CheckSubmissionGuard(ctx, order); err != nil {
		return nil, err
	}
	return b.Buy(order.Ticker, order.Shares, order.Limit)
}

func TestPortfolioReleaseChecksOriginalAIProvidersAndRevocation(t *testing.T) {
	e, ai, _, _ := aiRecommendationCycleFixture(t)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	br := &aiReleaseDispatchBroker{researchPortfolioBroker: researchPortfolioBroker{
		snapshotBroker: validSnapshotBroker(), account: admissionFixtureScope.Account,
	}}
	br.snapshot.AccountID = br.account
	e.br = br

	base := time.Now().Truncate(time.Second).Add(-time.Minute)
	record := releaseAuthorityRecord(base)
	for i, price := range []float64{100, 102, 104, 106} {
		record.Forecast = append(record.Forecast, AI2Point{Time: base.Add(time.Duration(i+1) * 30 * time.Second), Price: price})
	}
	ai2 := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": record}, base)
	buffer := newForecastBuffer()
	buffer.refreshAI2(ai2, "SBER", 100, base)
	if task := buffer.tasks["SBER"]; task == nil || task.ai2ReleaseID == "" {
		t.Fatal("the synthetic published AI2 path did not form a buffered forecast")
	}
	e.SetAI2Store(ai2)
	e.SetForecastBuffer(buffer)
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{
		strategy.AIStrategyName: true, strategy.AIProgName: true, strategy.AI2StrategyName: true, strategy.AI2ProgName: true,
	}})
	set.SetNativeAISignal(aiStrategySignal(ai, true))
	set.SetNativeAIProgSignal(aiProgSignal(ai, buffer, true), true)
	set.SetNativeAI2Signals(ai2Signals(ai2, true))

	rows := set.EvaluateAllForTicker(nil, "SBER")
	q := clientFreshnessQuote(time.Now())
	q.Ticker, q.Strategy = "SBER", strategy.AIProgName
	q.Strats, q.StratsMap, q.StratsFired = set.ScoresFrom(rows), set.ScoreMapFrom(rows), set.FiredMapFrom(rows)
	q.ProviderIssues = set.ProviderIssuesFrom(rows)
	q.aiObservation, q.aiClassifierModel = set.AIRecommendationObservationFrom(rows)
	q.forecastObservation, q.forecastParameters = set.ForecastObservationFrom(rows)
	q.ai2Observation = set.AI2ObservationFrom(rows)
	q.aiObservationID, q.forecastObservationID, q.ai2ObservationID = ai2ObservationHash(q.aiObservation),
		ai2ObservationHash(q.forecastObservation), ai2ObservationHash(q.ai2Observation)
	for _, name := range []string{strategy.AIProgName, strategy.AI2StrategyName} {
		if !q.StratsFired[name] {
			t.Fatal("synthetic provider signal unavailable", name, rows)
		}
	}
	if q.StratsFired[strategy.AI2ProgName] {
		t.Fatal("legacy buffered path became a verified point forecast")
	}
	quotes := []Quote{q}
	e.stampAITradeInputs(quotes, time.Now(), true)
	now := time.Now()

	d, proposal := portfolioProposalFixture(t)
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := newPortfolioReleaseStore(d.tuneDataDir, br.account, hex.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	pipeline := portfolioPipeline([]Stock{{Ticker: "SBER"}}, 5, 30, 0, 0)
	e.cfg.MinEntryScore = 0.60
	definition := portfolioFixtureDefinition(t, e, set, pipeline)
	raw := signedProfileFixture(t, store, signer, proposal, now, definition, `{"name":"ai","flags":{"min-score":"0.6"}}`, nil)
	if _, err := store.switchProfile("none", raw, false, now); err != nil {
		t.Fatal(err)
	}
	grant, err := store.loadSelected(now)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.bindPortfolioProfile(store.root, grant, set, pipeline); err != nil {
		t.Fatal(err)
	}
	// Include the classifier's auxiliary read even if the synthetic classifier
	// emits HOLD. The other positive scores still come from native providers.
	acts := []Action{{Ticker: "SBER", IsBuy: true, Shares: 1, Price: q.Price, Strategy: q.Strategy, Strats: q.Strats, AIConfirm: true}}
	e.recordCycleEntryDecisions(acts, nil, e.entryDecisionInputs(quotes, now, nil), quotes)
	entry := acts[0]
	if err := e.proposeContext(context.Background(), entry); err != nil {
		t.Fatal("the original calls did not support the signed proposal", err)
	}
	proposals := e.PendingOrders()
	if len(proposals) != 1 {
		t.Fatal("expected one signed proposal", proposals)
	}
	if err := e.checkSubmissionRisk(entry, proposals[0], time.Now()); err != nil {
		t.Fatal("confirmation rejected the original calls", err)
	}
	expires := grant.Review().ExpiresAt
	nearExpiry := expires.Add(-time.Second)
	timedEntry := freshnessAction(t, entry, nearExpiry)
	transport, cancel, err := e.submissionContextAt(context.Background(), timedEntry, timedEntry.Price, 0, nil, nearExpiry, nearExpiry)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if deadline, ok := transport.Deadline(); !ok || !deadline.Equal(expires) {
		t.Fatal("transport could outlive the signed profile", deadline)
	}
	if observed := e.entryAIForQuote(quotes[0], true); observed == nil || observed.ID != entry.EntryDecision.ID {
		t.Fatal("preparation could not find the original decision")
	}
	market := &dashboard{br: br, eng: e, ai2: ai2, quotes: quotes}
	marketAI2 := func() prepResp {
		t.Helper()
		w := httptest.NewRecorder()
		market.apiMarketHandler(w, httptest.NewRequest(http.MethodGet, "/api/market", nil))
		var view marketResp
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &view) != nil || len(view.Prep) != 1 {
			t.Fatalf("market AI2 snapshot unavailable: %s", w.Body.String())
		}
		return view.Prep[0]
	}
	if row := marketAI2(); !row.AI2CandidateEligible || !row.AI2ExecutionEligible || row.AI2ExecutionIssue != "" ||
		row.AI2PublishedAt == nil || !row.AI2PublishedAt.Equal(base) || row.AI2ValidUntil == nil ||
		!row.AI2ValidUntil.Equal(record.ValidUntil) || row.AI2ProgReturnPct != nil || row.AI2ProgIssue == "" {
		t.Fatalf("market did not bind the current publication to the approved cycle decision: %+v", row)
	}
	for _, result := range prepList(quotes, 10000, e, time.Now()) {
		for _, gate := range result.Gates {
			if gate.Name == "independent_release" {
				t.Fatal("preparation rejected the same original provider calls", gate)
			}
		}
	}
	witness := e.entryAIObservations[entry.EntryDecision.ID]
	for _, remove := range []func(*entryAIObservation){
		func(r *entryAIObservation) { r.classifier = "" },
		func(r *entryAIObservation) { r.parameters = "" },
		func(r *entryAIObservation) { r.ai2 = "" },
	} {
		damaged := witness
		remove(&damaged)
		e.entryAIObservations[entry.EntryDecision.ID] = damaged
		if err := e.checkEntryRelease(time.Now(), entry); !errors.Is(err, errResearchForecastRelease) {
			t.Fatal("missing original model or calculation passed the entry check", err)
		}
		if row := marketAI2(); !row.AI2CandidateEligible || row.AI2ExecutionEligible || row.AI2ExecutionIssue != "ai2_entry_unverified" {
			t.Fatalf("market accepted the incomplete cycle evidence: %+v", row)
		}
	}
	e.entryAIObservations[entry.EntryDecision.ID] = witness
	for _, change := range []func(*trades.EntryDecision){
		func(d *trades.EntryDecision) { d.AIRecommendationID = strings.Repeat("a", 64) },
		func(d *trades.EntryDecision) { d.AIForecastID = "" },
		func(d *trades.EntryDecision) { d.AI2ObservationID = strings.Repeat("b", 64) },
	} {
		d := *entry.EntryDecision
		change(&d)
		foreign := entry
		foreign.EntryDecision, err = trades.SealEntryDecision(d)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.checkEntryRelease(time.Now(), foreign); !errors.Is(err, errResearchForecastRelease) {
			t.Fatal("replacement provider evidence survived resealing", err)
		}
	}
	reachedAdapter := false
	br.beforeGuard = func() {
		reachedAdapter = true
		if err := os.Remove(ai2.release.certificate); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Confirm(context.Background(), proposals[0].ID, proposals[0].Revision); !reachedAdapter ||
		err == nil || !strings.Contains(err.Error(), "допуск изменились") {
		t.Fatal("revocation was not checked at the broker adapter boundary", reachedAdapter, err)
	}
	if err := e.checkSubmissionRisk(entry, proposals[0], time.Now()); !errors.Is(err, errResearchForecastRelease) || !strings.Contains(err.Error(), "допуск изменились") {
		t.Fatal("revocation did not stop the prepared entry", err)
	}
	if row := marketAI2(); row.AI2CandidateEligible || row.AI2ExecutionEligible || row.AI2ReleaseReason != "independent_release_not_verified" {
		t.Fatalf("market gave permission after certificate revocation: %+v", row)
	}
	if br.buys != 0 || br.sells != 0 {
		t.Fatal("the local release checks submitted an order")
	}
}
