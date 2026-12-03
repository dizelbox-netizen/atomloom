package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/openingrange"
	"tradertip/internal/portfoliorelease"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func orbCandidateFixture() orbReviewCandidate {
	fixedNet, drawdown, factor := 0.0, .01, 1.2
	scoped := false
	return orbReviewCandidate{
		Schema: orbReviewSchema, ProtocolSHA256: orbReviewProtocol,
		SelectionSHA256: strings.Repeat("c", 64), EvaluationSHA256: strings.Repeat("d", 64),
		DevelopmentTapeSHA256: strings.Repeat("e", 64), IndependentTapeSHA256: strings.Repeat("f", 64),
		Selected: "ORB_IMMEDIATE", Universe: orbReviewUniverse, SealedAt: orbReviewDevelopmentEnd.Add(time.Hour),
		IndependentFrom: orbReviewIndependentFrom, IndependentUntil: orbReviewIndependentUntil,
		InitialRub: 1_000_000, NetRub: 1800, FixedSmallNetRub: &fixedNet, MaxDrawdown: &drawdown,
		AnnualizedNetReturn: math.Expm1(math.Log1p(.0018) * 252 / 10),
		ProfitFactor:        &factor, ProfitFactorState: "finite", CompletedTrades: 15,
		ExecutionAuthorized: &scoped, LiveApproved: &scoped, ValidatedOOS: &scoped,
	}
}

func TestORBPortfolioCandidateRegistrationIsImmutableAndRequiresCompletedDates(t *testing.T) {
	raw, err := json.Marshal(orbCandidateFixture())
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	at := orbReviewIndependentUntil
	if _, err := registerORBReviewCandidate(root, raw, at.Add(-time.Second)); err == nil {
		t.Fatal("candidate registered before the independent dates ended")
	}
	id, err := registerORBReviewCandidate(root, raw, at)
	if err != nil || id != researchstore.Hash(raw) {
		t.Fatal("candidate was not registered by its content", id, err)
	}
	if second, err := registerORBReviewCandidate(root, raw, at); err != nil || second != id {
		t.Fatal("registration was not idempotent", second, err)
	}
	for _, tc := range []struct {
		name string
		edit func(*orbReviewCandidate)
	}{
		{"late selection", func(c *orbReviewCandidate) { c.SealedAt = c.IndependentFrom }},
		{"cash selected", func(c *orbReviewCandidate) { c.Selected = "CASH" }},
		{"scope absent", func(c *orbReviewCandidate) { c.ExecutionAuthorized = nil }},
		{"same data", func(c *orbReviewCandidate) { c.DevelopmentTapeSHA256 = c.IndependentTapeSHA256 }},
		{"no control", func(c *orbReviewCandidate) { c.FixedSmallNetRub = nil }},
		{"too few closes", func(c *orbReviewCandidate) { c.CompletedTrades-- }},
		{"invented annualized result", func(c *orbReviewCandidate) { c.AnnualizedNetReturn = 3 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := orbCandidateFixture()
			tc.edit(&c)
			invalid, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := registerORBReviewCandidate(root, invalid, at); err == nil {
				t.Fatal("ineligible candidate was registered")
			}
		})
	}
	if head, err := readPortfolioSelection(root); err != nil || head.id() != "none" {
		t.Fatal("candidate export affected the running selection", head, err)
	}
}

func TestORBPortfolioCandidateDescriptionUsesVerifiedRegistration(t *testing.T) {
	root := t.TempDir()
	at := orbReviewIndependentUntil
	candidate := orbCandidateFixture()
	raw, err := json.Marshal(candidate)
	if err != nil {
		t.Fatal(err)
	}
	id, err := registerORBReviewCandidate(root, raw, at)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := describeORBPortfolioCandidate(root, id, at, &out); err != nil {
		t.Fatal(err)
	}
	var view struct {
		ProposalID, Source, Status string
		MinDevelopmentEnd          time.Time
		Candidate                  orbReviewCandidate
		PresetDraft                profileSpec
		SandboxLimits              optimizerSandboxLimits
	}
	if err := json.Unmarshal(out.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.ProposalID != id || view.Source != "orb-research" || view.Status != "independent_broker_evaluation_required" ||
		!view.MinDevelopmentEnd.Equal(candidate.SealedAt) || view.Candidate.NetRub != candidate.NetRub ||
		view.Candidate.FixedSmallNetRub == nil || *view.Candidate.FixedSmallNetRub != *candidate.FixedSmallNetRub ||
		view.Candidate.ExecutionAuthorized == nil || *view.Candidate.ExecutionAuthorized ||
		view.PresetDraft.Flags["strategy"] != candidate.Selected || view.PresetDraft.Flags["interval"] != "1" ||
		view.SandboxLimits.AdaptiveScale != .02 || view.SandboxLimits.MaxPositions != 3 {
		t.Fatalf("unexpected candidate view: %s", out.Bytes())
	}
	path, err := orbReviewCandidatePath(root, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	args := []string{"--action", "candidate", "--data", root, "--proposal", id}
	if err := runPortfolioRelease(args, &out, &out); err == nil || !strings.Contains(err.Error(), "изменился") || out.Len() != 0 {
		t.Fatal("candidate CLI accepted changed evidence", err, out.String())
	}
}

func TestORBPortfolioReleaseRequiresSeparateBrokerReviewAndPreservesRecovery(t *testing.T) {
	pub, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	store := portfolioReleaseStore{root: root, binary: strings.Repeat("b", 64), account: "fixture", trust: pub}
	now := orbReviewIndependentUntil.Add(10 * 24 * time.Hour)
	e := recoveryEngine(t, "", &admissionIdentityBroker{account: "fixture"}, nil)
	e.cfg.MaxShare, e.cfg.MinPositionValue, e.cfg.MaxOrderShare = .005, 1000, .10
	e.cfg.MaxPositions, e.cfg.MaxEntriesDay, e.cfg.MaxDailyLosers = 3, 8, 8
	e.cfg.AdvTrialScore, e.cfg.AdvTrialSize = .8, .25
	e.cfg.NoEntryFirstMin, e.cfg.LastEntryMinute = 60, 1000
	intradayClock := intraday.Config{Enabled: true, EntryCutoff: 365 * time.Minute,
		ProfitExitBefore: 345 * time.Minute, ExitBefore: 345 * time.Minute}
	e.SetIntraday(intraday.New(intradayClock))
	e.rk = risk.New(risk.Config{MaxPosShare: .05, PerTradeRisk: .008, MaxDailyLoss: .02, MaxDrawdown: .1, UseVolStop: true})
	e.cost = execution.CostModel{CommissionPct: .0005, SpreadPct: .0005, SlippagePct: .0005}
	e.SetAdaptive(NewAdaptive(adaptiveConfig{Streak: 2, Scale: .02, BlockWR: .3, MinTrades: 7}))
	candidate := orbCandidateFixture()
	raw, err := json.Marshal(candidate)
	if err != nil {
		t.Fatal(err)
	}
	id := researchstore.Hash(raw)
	makePackage := func(variant, dataID string, change ...func(map[string]string)) []byte {
		t.Helper()
		ind := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{variant: true}})
		stocks := []Stock{{Ticker: "SBER"}, {Ticker: "GAZP"}, {Ticker: "LKOH"}}
		definition := portfolioFixtureDefinition(t, e, ind, portfolioPipeline(stocks, 1, 2, 0, 0))
		flags := orbReviewPresetFlags(variant)
		for _, edit := range change {
			edit(flags)
		}
		preset, err := json.Marshal(profileSpec{Name: "ORB", Flags: flags})
		if err != nil {
			t.Fatal(err)
		}
		base := signedProfileFixtureWithSources(t, store, signer, id, now, definition, string(preset), dataID, []string{dataID}, nil)
		var pack portfoliorelease.PortfolioPackage
		var review portfoliorelease.PortfolioReview
		var evaluation portfoliorelease.PortfolioEvaluation
		if json.Unmarshal(base, &pack) != nil || json.Unmarshal([]byte(pack.Review), &review) != nil ||
			json.Unmarshal([]byte(pack.Evaluation), &evaluation) != nil {
			t.Fatal("invalid synthetic portfolio fixture")
		}
		evaluation.Ledger.Opening.Cash, evaluation.Ledger.Closing.Cash = "1000000", "1000042"
		for i := range evaluation.Equity {
			evaluation.Equity[i].Equity += 990000
		}
		bytes, err := json.Marshal(evaluation)
		if err != nil {
			t.Fatal(err)
		}
		pack.Evaluation = string(bytes)
		p, err := portfoliorelease.MeasurePortfolioEvaluation(bytes)
		if err != nil {
			t.Fatal(err)
		}
		review.InitialEquity, review.FinalEquity, review.MaxDrawdown = p.InitialEquity, p.FinalEquity, p.MaxDrawdown
		review.EvaluationSHA256 = researchstore.Hash(bytes)
		return signPortfolioFixture(t, signer, review, pack)
	}
	pack := makePackage("ORB_IMMEDIATE", strings.Repeat("a", 64))
	if _, err := store.verifyApproval(pack, now); err == nil || !strings.Contains(err.Error(), "зарегистрированный результат") {
		t.Fatal("ORB was admitted without registered research", err)
	}
	if _, err := registerORBReviewCandidate(root, raw, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.verifyApproval(makePackage("ORB_DELAY_ONE_BAR", strings.Repeat("a", 64)), now); err == nil ||
		!strings.Contains(err.Error(), "отличаются от кандидата") {
		t.Fatal("another variant used the candidate result", err)
	}
	if _, err := store.verifyApproval(makePackage("ORB_IMMEDIATE", candidate.IndependentTapeSHA256), now); err == nil ||
		!strings.Contains(err.Error(), "повторно использует") {
		t.Fatal("broker review repeated the research data", err)
	}
	independentData := strings.Repeat("a", 64)
	e.cfg.LastEntryMinute = 1080
	laterEntry := makePackage("ORB_IMMEDIATE", independentData, func(flags map[string]string) { flags["last-entry"] = "1080" })
	if _, err := store.verifyApproval(laterEntry, now); err == nil ||
		!strings.Contains(err.Error(), "--last-entry") {
		t.Fatal("a different entry cutoff kept the ORB approval", err)
	}
	e.cfg.LastEntryMinute = 1000
	absentEntry := makePackage("ORB_IMMEDIATE", independentData, func(flags map[string]string) { delete(flags, "last-entry") })
	if _, err := store.verifyApproval(absentEntry, now); err == nil ||
		!strings.Contains(err.Error(), "--last-entry") {
		t.Fatal("the agreed cutoff was omitted from the startup preset", err)
	}
	lateExit := intradayClock
	lateExit.ExitBefore = 300 * time.Minute
	e.SetIntraday(intraday.New(lateExit))
	laterExit := makePackage("ORB_IMMEDIATE", independentData, func(flags map[string]string) { flags[intradayHardExitFlag] = "300" })
	if _, err := store.verifyApproval(laterExit, now); err == nil ||
		!strings.Contains(err.Error(), "--intraday-exit-before-min") {
		t.Fatal("a later exit kept the ORB approval", err)
	}
	overnight := intradayClock
	overnight.HoldOvernight = []string{"SBER"}
	e.SetIntraday(intraday.New(overnight))
	if _, err := store.verifyApproval(makePackage("ORB_IMMEDIATE", independentData), now); err == nil ||
		!strings.Contains(err.Error(), "в течение торгового дня") {
		t.Fatal("an overnight holding kept the ORB approval", err)
	}
	e.SetIntraday(intraday.New(intradayClock))
	e.cfg.MaxShare = .006
	if _, err := store.verifyApproval(makePackage("ORB_IMMEDIATE", strings.Repeat("a", 64)), now); err == nil ||
		!strings.Contains(err.Error(), "лимиты риска") {
		t.Fatal("larger monetary exposure kept the research admission", err)
	}
	selection, err := store.switchProfile("none", pack, false, now)
	if err != nil {
		t.Fatal("valid synthetic ORB profile did not activate", err)
	}
	loaded, err := store.loadSelected(now)
	if err != nil || loaded.RecoveryOnly() || loaded.ID() != selection.Active {
		t.Fatal("approved profile did not load", err)
	}
	t.Run("confirmed limit survives M1 expiry and restart", func(t *testing.T) {
		e.cfg.MaxShare = .005
		ind := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{openingrange.Immediate: true}})
		stocks := []Stock{{Ticker: "SBER"}, {Ticker: "GAZP"}, {Ticker: "LKOH"}}
		pipeline := portfolioPipeline(stocks, 1, 2, 0, 0)
		definition := portfolioFixtureDefinition(t, e, ind, pipeline)
		if err := loaded.CheckDefinition(definition, now); err != nil {
			t.Fatal(err)
		}
		active := &activePortfolioProfile{grant: loaded, startup: definition, strategy: ind, pipeline: pipeline}
		testORBRestingLimit(t, now, store.account, active, e.cfg, intradayClock)
	})
	path, err := orbReviewCandidatePath(root, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.loadSelected(now)
	if err != nil || !loaded.RecoveryOnly() || loaded.ID() != selection.Active {
		t.Fatal("missing proof did not preserve exit-only recovery", err)
	}
}

func testORBRestingLimit(t *testing.T, day time.Time, account string, profile *activePortfolioProfile, cfg EngineConfig, clock intraday.Config) {
	t.Helper()
	const ticker = "SBER"
	day = behaviorMidnight(day)
	open, closeAt := day.Add(10*time.Hour), day.Add(19*time.Hour)
	published := open.Add(-time.Minute)
	board := sessioncalendar.Record{Day: day.Format(time.DateOnly), KnownAt: published, PublishedAt: published,
		SourceURL: "https://www.moex.com/synthetic-test-only", SourceSHA256: researchstore.Hash([]byte("synthetic TQBR notice")),
		Phases: []sessioncalendar.Phase{{From: open, Until: closeAt, Mode: sessioncalendar.Continuous}}}
	instrument := board
	instrument.Ticker = ticker
	dir := t.TempDir()
	schedulePath := filepath.Join(dir, "current.json")
	scheduleTestPublish(t, schedulePath, published, closeAt, board, instrument)
	statePath := filepath.Join(dir, "engine.json")
	b := &portfolioRestingBroker{account: account}
	newEngine := func() *Engine {
		engine := recoveryEngine(t, statePath, b, nil)
		engine.cfg = cfg
		engine.SetIntraday(intraday.New(clock))
		engine.portfolioRoot, engine.portfolioProfile = profile.grant.root, profile
		engine.sessionSchedule = newRuntimeSessionSchedule(schedulePath)
		engine.sessionSchedule.orbAbsoluteClock = true
		engine.sessionSchedule.refreshAt(published)
		return engine
	}
	e := newEngine()
	signalAt := open.Add(3 * time.Hour)
	observed := signalAt.Add(5 * time.Second)
	d, err := trades.SealEntryDecision(trades.EntryDecision{Ticker: ticker, At: observed, Buy: true, Strategy: openingrange.Immediate,
		ReferencePrice: 100, Score: 1, Market: &trades.EntryMarketData{BarBegin: signalAt.Add(-time.Minute), ObservedAt: observed,
			IntervalMinutes: 1, VolumeReceiptID: strings.Repeat("a", 64)}})
	if err != nil {
		t.Fatal(err)
	}
	addWorking(e, "orb", ticker, true, 7, 100)
	p := e.pending[0]
	fee := .15
	b.state = &broker.OrderState{Status: statusPartial, FilledShares: 3, Price: 100, Commission: &fee}
	p.Status, p.Filled, p.FilledNotional, p.FilledCommission, p.FeeSource = statusPartial, 3, 300, fee, "broker"
	p.OrderID, p.ExecutionType, p.EntryDecision = "resting-entry", "limit", d
	p.PortfolioSelectionID, p.Created, p.Updated = profile.grant.selectionID, observed, observed
	position := &ledgerPos{qty: 3, opened: 3, avg: 100, commission: fee}
	position.setEntry(e, ticker, openingrange.Immediate, nil, observed.Add(time.Second), d)
	e.ledger[ticker] = position
	if err := e.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	r := newEngine()
	r.RestoreState()
	p = r.pending[0]
	expiry := signalAt.Add(5 * time.Minute)
	ctx := context.Background()
	if err := r.checkEntryFreshness(Action{Ticker: ticker, EntryDecision: d}, signalAt.Add(time.Minute)); err == nil {
		t.Fatal("the resting window extended the admission deadline")
	}
	if want := r.nextORBWorkingExpiry(observed); !want.Equal(expiry) {
		t.Fatalf("restored expiry = %s, want %s", want, expiry)
	}
	for _, at := range []time.Time{signalAt.Add(time.Minute), expiry.Add(-time.Nanosecond)} {
		if changed, err := r.expireWorking(ctx, at); changed || err != nil {
			t.Fatalf("cancelled early at %s: %v %v", at, changed, err)
		}
	}
	if reason := r.workingEntryCancellationReasonLocked(p, observed, errPortfolioSelectionChanged); reason == "" {
		t.Fatal("the resting window bypassed the selection check")
	}
	if reason := r.workingEntryCancellationReasonLocked(p, observed, nil); reason != "" {
		t.Fatalf("original pending order unexpectedly blocked: %s", reason)
	}
	old, end := board, signalAt.Add(32*time.Minute)
	old.Phases = []sessioncalendar.Phase{{From: open, Until: end, Mode: sessioncalendar.Continuous}}
	instrument = old
	instrument.Ticker = ticker
	scheduleTestPublish(t, schedulePath, published, end, old, instrument)
	shortened := newEngine()
	shortened.pending = []*PendingOrder{p}
	cutoff := end.Add(-30 * time.Minute)
	if planned := shortened.nextORBWorkingExpiry(observed); !planned.Equal(cutoff) ||
		shortened.workingEntryCancellationReasonLocked(p, cutoff, nil) == "" {
		t.Fatalf("shortened phase did not supersede the resting deadline: %s, want %s", planned, cutoff)
	}
	instrument = board
	instrument.Ticker = ticker
	scheduleTestPublish(t, schedulePath, published, closeAt, board, instrument)
	b.onCancel = func() {
		b.state = &broker.OrderState{Status: statusCanceled, FilledShares: 3, Price: 100, Commission: &fee}
	}
	firstClockRead := true
	r.expireORBBeforeTradeCycle(ctx, expiry.Add(10*time.Second), func() time.Time {
		if firstClockRead {
			firstClockRead = false
			return expiry.Add(-time.Nanosecond)
		}
		return expiry
	})
	if changed, err := r.expireWorking(ctx, expiry); changed || err != nil {
		t.Fatal("candle cycle repeated the scheduled cancellation", changed, err)
	}
	r = newEngine()
	r.RestoreState()
	if lp := r.ledger[ticker]; b.contextualCancel != 1 || b.legacyCancel != 0 || lp == nil || lp.qty != 3 || lp.commission != fee ||
		lp.entryDecision == nil || lp.entryDecision.ID != d.ID || !r.nextORBWorkingExpiry(expiry).IsZero() {
		t.Fatalf("terminal partial fill or broker fee applied incorrectly: cancels=%d ledger=%+v", b.contextualCancel, lp)
	}
}
