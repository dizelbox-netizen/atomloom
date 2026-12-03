package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/filljournal"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

type openingFeeBroker struct{ *executionOriginBroker }

type openingUnfilledBroker struct{ *runtimePartialBroker }

func (b *openingUnfilledBroker) SubmitOrder(req broker.OrderRequest) (*broker.Order, error) {
	rows := readSubmissionEvents(b.t, b.path)
	if len(rows) == 0 || rows[len(rows)-1].Request == nil || *rows[len(rows)-1].Request != req {
		b.t.Fatal("unfilled order has no native intent")
	}
	b.requests = append(b.requests, req)
	b.orderMu.Lock()
	defer b.orderMu.Unlock()
	b.order = broker.Order{ID: "exchange-" + req.RequestID, Ticker: req.Ticker, IsBuy: req.IsBuy, Shares: req.Shares, Price: req.Limit, Status: broker.StatusWorking}
	copy := b.order
	return &copy, nil
}

func (b *openingUnfilledBroker) WorkingOrders() ([]broker.Order, error) {
	b.orderMu.Lock()
	defer b.orderMu.Unlock()
	if b.order.ID != "" && (b.order.Status == broker.StatusWorking || b.order.Status == broker.StatusPartial) {
		return []broker.Order{b.order}, nil
	}
	return []broker.Order{}, nil
}

func (b *openingUnfilledBroker) OrderState(string) (*broker.OrderState, error) {
	b.orderMu.Lock()
	defer b.orderMu.Unlock()
	price := 0.0
	if b.order.FilledShares > 0 {
		price = b.order.Price
	} // complete() executed precisely this price in the synthetic broker
	return &broker.OrderState{Status: b.order.Status, FilledShares: b.order.FilledShares, Price: price, Commission: b.order.Commission}, nil
}

func (b *openingFeeBroker) SubmitOrder(r broker.OrderRequest) (*broker.Order, error) {
	o, err := b.executionOriginBroker.SubmitOrder(r)
	if o != nil && o.FilledShares > 0 {
		fee := .5
		b.workflowTestBroker.mu.Lock()
		b.workflowTestBroker.cash -= fee
		b.workflowTestBroker.mu.Unlock()
		o.Commission = &fee
	}
	return o, err
}

func runtimeOpeningFixture(t *testing.T, partial bool, modes ...string) runtimeChainInputs {
	t.Helper()
	var in runtimeChainInputs
	duringTestSession(t, func(t *testing.T) {
		in = captureRuntimeOpening(t, partial, modes...)
	})
	return in
}

func captureRuntimeOpening(t *testing.T, partial bool, modes ...string) runtimeChainInputs {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "engine.json")
	// Five shares stay below the 5% position cap after the partial fill fee.
	b := &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10_010}, t: t, path: path}
	var actual broker.Broker = &openingFeeBroker{b}
	var pending *runtimePartialBroker
	if partial {
		pending = &runtimePartialBroker{executionOriginBroker: b}
		actual = pending
		if len(modes) > 0 && modes[0] == "unfilled" {
			actual = &openingUnfilledBroker{pending}
		}
	}
	store, err := trades.NewStore(filepath.Join(root, "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, path, actual, store)
	e.cfg.MaxShare = .1
	e.RestoreState()
	cycle := func(signal strategy.Signal) {
		time.Sleep(time.Millisecond) // distinct successive account snapshots under the virtual clock
		e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{signal}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	}
	cycle(strategy.Buy)
	if len(b.requests) != 1 {
		t.Fatal("old entry did not dispatch", len(b.requests))
	}
	var history []trades.Trade
	if !partial {
		cycle(strategy.Sell)
		if len(b.requests) != 2 {
			t.Fatal("old close did not dispatch", len(b.requests))
		}
		history, err = store.All()
		if err != nil || len(history) != 1 || history[0].PnL != -1 {
			t.Fatal(history, err)
		}
		a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
		a.account(history[0])
		e.SetAdaptive(a)
	}
	audit := filepath.Join(root, "audit")
	if err := configureDecisionAudit(e, audit, decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	cycle(strategy.Hold)
	if partial {
		pending.complete(t)
		if len(modes) > 0 && modes[0] == "unfilled" {
			// The shared partial fixture charges .3 on completion after an
			// earlier .2. Here there was no earlier execution or fee: charge
			// that remaining .2 so actual synthetic cash agrees with its .5
			// cumulative broker commission, without changing the checker.
			b.workflowTestBroker.mu.Lock()
			b.workflowTestBroker.cash -= .2
			b.workflowTestBroker.mu.Unlock()
		}
	}
	last := strategy.Hold
	if len(modes) > 0 && modes[0] == "new-order" {
		last = strategy.Buy
	}
	cycle(last)
	if last == strategy.Buy {
		cycle(strategy.Hold)
	} // retain an actual account observation after dispatch
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	read := func(p string) []byte {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	in := runtimeChainInputs{Events: read(filepath.Join(audit, "events.jsonl")), Profiles: read(filepath.Join(audit, "parameter-profiles.jsonl")),
		Preflights: read(path + ".entry-preflights.jsonl"), Submissions: read(path + ".submissions.jsonl"), Fills: read(path + ".fills.jsonl"), Checkpoint: read(path), Opening: read(filepath.Join(audit, "opening.json")), CodeID: decisionParametersCode()}
	if !partial {
		in.OutcomeHistories = runtimeOutcomeCatalogueBytes(t, history)
	}
	if len(modes) > 1 && modes[1] == "original-source" {
		a := e.adaptiveSource()
		journal, ref, err := a.sourceEvidence()
		if err != nil {
			t.Fatal(err)
		}
		in.AdaptiveSources, err = json.Marshal(runtimeAdaptiveSources{Schema: runtimeAdaptiveSourcesSchema,
			Epochs: []runtimeAdaptiveEpoch{{Epoch: ref.Epoch, Journal: string(journal)}}})
		if err != nil {
			t.Fatal(err)
		}
		in.AdaptiveSourceReplay = true
	}
	return in
}

func TestRuntimeOpeningClosedHistoryMatchesConsumedOutcomesWithoutDoubleFees(t *testing.T) {
	in := runtimeOpeningFixture(t, false)
	r, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	if r.Opening == nil || r.Opening.PrefixOrders != 2 || r.Opening.ArchivedRequests != 2 || r.Requests != 0 || r.OrderFills != 0 || !r.ClosingAccountMatched || !r.Opening.AccountLedgerMatched || !r.Opening.PrefixMatched {
		t.Fatal(r)
	}
	if len(r.OutcomeEvidence) != 2 {
		t.Fatal(r.OutcomeEvidence)
	}
	for _, b := range r.OutcomeEvidence {
		if !b.ObservedSourcesMatched || b.CashMatched != 1 || b.EntryRiskMatched != 1 || b.EntryDecisionMatched != 1 {
			t.Fatal(b)
		}
	}
	if r.FullProfileReady || r.ValidatedOOS || r.ExecutionAuthorized || r.LiveApproved {
		t.Fatal("archive source matching became authority")
	}
	if r.Inputs["opening"] != researchstore.Hash(in.Opening) || r.Schema != "recorded-runtime-chain-v3-opening-boundary" {
		t.Fatal(r)
	}
	again, err := verifyRuntimeChain(in)
	if err != nil || !reflect.DeepEqual(r, again) {
		t.Fatal("non-deterministic opening review", err)
	}
	exportRuntimeChain(t, in, r, "opening-closed")
}

func TestRuntimeOpeningInheritedPartialAddsOnlyNewSharesAndFees(t *testing.T) {
	in := runtimeOpeningFixture(t, true)
	r, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	if r.Opening == nil || r.Opening.OpeningPending != 1 || r.Opening.PrefixOrders != 1 || r.OrderFills != 1 || r.Requests != 0 || !r.ClosingAccountMatched || r.ReconciledPositions != 1 || len(r.Opening.CarriedFills) != 1 {
		t.Fatal(r)
	}
	f := r.Opening.CarriedFills[0]
	if f.OpeningShares != 2 || f.AddedShares != 3 || f.AddedNotionalRub != 300 || f.AddedCommissionRub != .3 || !f.OriginalPendingPlanMatched {
		t.Fatal(f)
	}
	state, _ := decodeEngineCheckpoint(in.Checkpoint)
	if state.Ledger["SBER"].Qty != 5 || state.Ledger["SBER"].Commission != .5 {
		t.Fatal(state.Ledger)
	}
	exportRuntimeChain(t, in, r, "opening-partial")
}

func TestRuntimeOpeningInheritedUnfilledOrderUsesOriginalRequestAndPlan(t *testing.T) {
	in := runtimeOpeningFixture(t, true, "unfilled")
	r, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	if r.Opening.PrefixOrders != 0 || r.Opening.PrefixBytes != 0 || r.Opening.OpeningPending != 1 || r.OrderFills != 1 || !r.ClosingAccountMatched || len(r.Opening.CarriedFills) != 1 {
		t.Fatal(r)
	}
	f := r.Opening.CarriedFills[0]
	if f.OpeningShares != 0 || f.AddedShares != 5 || f.AddedNotionalRub != 500 || f.AddedCommissionRub != .5 || !f.OriginalPendingPlanMatched {
		t.Fatal(f)
	}
	exportRuntimeChain(t, in, r, "opening-unfilled")
}

func TestRuntimeOpeningArchivesCannotBeGuessedWithoutBoundary(t *testing.T) {
	in := runtimeOpeningFixture(t, true)
	in.Opening = nil
	if _, err := verifyRuntimeChain(in); err == nil {
		t.Fatal("archive joined without original opening boundary")
	}
}

func TestRuntimeOpeningRejectsSubmissionFromAnotherAccount(t *testing.T) {
	in := runtimeOpeningFixture(t, true)
	var archiveBytes int
	var replacement []byte
	changed := editOpening(t, in, func(doc *runtimeOpeningEvidence, _ *engineStateJSON) {
		archiveBytes = len(doc.Submissions)
		replacement = firstRuntimeSubmissionAccount(t, []byte(doc.Submissions), "different-fixture-account")
		doc.Submissions = string(replacement)
	})
	changed.Submissions = append(append([]byte(nil), replacement...), in.Submissions[archiveBytes:]...)
	if _, err := verifyRuntimeChain(changed); err == nil || !strings.Contains(err.Error(), "archived submission belongs to another account") {
		t.Fatal("foreign archived submission was accepted", err)
	}
}

func editOpening(t *testing.T, in runtimeChainInputs, edit func(*runtimeOpeningEvidence, *engineStateJSON)) runtimeChainInputs {
	t.Helper()
	var doc runtimeOpeningEvidence
	if json.Unmarshal(in.Opening, &doc) != nil {
		t.Fatal("opening fixture")
	}
	state, err := decodeEngineCheckpoint([]byte(doc.Checkpoint))
	if err != nil {
		t.Fatal(err)
	}
	edit(&doc, state)
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	doc.Checkpoint = string(raw)
	in.Opening, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return rebindOpeningForTest(t, in)
}

// Negative controls also rebind the recorded hash chains, so the independent
// ledger/plan/clock predicates must reject the changed original declarations.
// This is test-only resealing, never a migration of real observations.
func rebindOpeningForTest(t *testing.T, in runtimeChainInputs) runtimeChainInputs {
	t.Helper()
	var profiles []decisionParameterAuditRecord
	for _, line := range bytes.Split(bytes.TrimSpace(in.Profiles), []byte{'\n'}) {
		var row decisionParameterAuditRecord
		if json.Unmarshal(line, &row) != nil {
			t.Fatal("profile fixture")
		}
		profiles = append(profiles, row)
	}
	var observation cycleInputsObservation
	if json.Unmarshal([]byte(profiles[0].CycleObservation), &observation) != nil {
		t.Fatal("account fixture")
	}
	observation.Account.OpeningID = researchstore.Hash(in.Opening)
	observation.Schema = cycleInputsOpeningSchema
	if observation.Account.PositionRunID != "" {
		observation.Schema = cycleInputsRunOpeningSchema
	}
	raw, _ := json.Marshal(observation)
	profiles[0].CycleObservation = string(raw)
	cycleID := profiles[0].Cycle
	in.Events = runtimeRechain(t, in.Events, func(records []decisionAuditRecord) []decisionAuditRecord {
		for i := range records {
			if records[i].Stage == "decision" && records[i].Cycle == cycleID {
				records[i].Envelope.Input.CycleInputsID = researchstore.Hash(raw)
				records[i].Envelope.Digest, _ = decisionEnvelopeDigest(records[i].Envelope)
				profiles[0].DecisionDigest = records[i].Envelope.Digest
			}
		}
		return records
	})
	previous := ""
	in.Profiles = nil
	for _, row := range profiles {
		row.Previous = previous
		row.Digest, _ = parameterAuditDigest(row)
		previous = row.Digest
		raw, _ := json.Marshal(row)
		in.Profiles = append(in.Profiles, append(raw, '\n')...)
	}
	if _, err := verifyDecisionParameterAudit(in.Events, in.Profiles, in.CodeID, runtimeChainMaxBytes); err != nil {
		t.Fatal("negative control must first pass scoped parameter audit", err)
	}
	return in
}

func TestRuntimeOpeningRejectsResealedBoundaryAndPendingPlanChanges(t *testing.T) {
	in := runtimeOpeningFixture(t, true)
	for _, kind := range []string{"session", "account", "capture-clock", "checkpoint-clock", "cursor-hash", "cursor-bytes", "quantity", "average", "commission", "missing-request", "request-reuse", "missing-pending", "pending-stop", "pending-price", "pending-watermark", "archive-prefix", "preflight-prefix"} {
		t.Run(kind, func(t *testing.T) {
			changed := editOpening(t, in, func(doc *runtimeOpeningEvidence, s *engineStateJSON) {
				switch kind {
				case "session":
					doc.Session = "foreign"
				case "account":
					doc.AccountObservationID = decisionTestCode
				case "capture-clock":
					doc.CapturedAt = doc.CapturedAt.AddDate(0, 0, 1)
				case "checkpoint-clock":
					s.SavedAt = s.SavedAt.AddDate(0, 0, 1)
				case "cursor-hash":
					s.FillJournal.SHA256 = decisionTestCode
				case "cursor-bytes":
					s.FillJournal.Bytes--
				case "quantity":
					p := s.Ledger["SBER"]
					p.Qty++
					s.Ledger["SBER"] = p
				case "average":
					p := s.Ledger["SBER"]
					p.Avg++
					s.Ledger["SBER"] = p
				case "commission":
					p := s.Ledger["SBER"]
					p.Commission++
					s.Ledger["SBER"] = p
				case "missing-request":
					doc.Submissions = ""
				case "request-reuse":
					doc.Submissions += doc.Submissions
				case "missing-pending":
					s.Pending = nil
				case "pending-stop":
					s.Pending[0].StopDist = .1
				case "pending-price":
					s.Pending[0].Price++
				case "pending-watermark":
					s.Pending[0].FilledNotional++
				case "archive-prefix":
					doc.Submissions = doc.Submissions[:len(doc.Submissions)-1]
				case "preflight-prefix":
					doc.Preflights = doc.Preflights[:len(doc.Preflights)-1]
				}
			})
			if _, err := verifyRuntimeChain(changed); err == nil {
				t.Fatal("reshaped archive source accepted", kind)
			}
		})
	}
}

func TestRuntimeOpeningCLIRequiresPinAndRejectsTradingFlags(t *testing.T) {
	in := runtimeOpeningFixture(t, true)
	root := t.TempDir()
	args := []string{"--code-sha256", in.CodeID}
	for name, raw := range map[string][]byte{"audit": in.Events, "profiles": in.Profiles, "preflights": in.Preflights, "submissions": in.Submissions, "fills": in.Fills, "checkpoint": in.Checkpoint, "opening": in.Opening} {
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
	for _, extra := range [][]string{{"--trade"}, {"--live"}, {"--sandbox"}, {"--expected-opening-sha256", decisionTestCode}, {"--max-mib", "0"}} {
		out.Reset()
		if err := runRuntimeChainCheck(append(append([]string(nil), args...), extra...), &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("invalid opening review accepted", extra)
		}
	}
}

func TestRuntimeOpeningMissingArchivedPreflightRemainsExplicit(t *testing.T) {
	in := runtimeOpeningFixture(t, true)
	in = editOpening(t, in, func(d *runtimeOpeningEvidence, _ *engineStateJSON) { d.Preflights = "" })
	in.Preflights = []byte{}
	r, err := verifyRuntimeChain(in)
	if err != nil || !r.ClosingAccountMatched || r.FullProfileReady {
		t.Fatal(r, err)
	}
	found := false
	for _, gap := range r.MissingBindings {
		found = found || gap == "inherited_order_original_preflight_unavailable"
	}
	if !found {
		t.Fatal("missing archived plan became verified coverage", r)
	}
}

func TestRuntimeOpeningNegativeStopCannotBecomeMatchedWithoutPreflight(t *testing.T) {
	in := runtimeOpeningFixture(t, true)
	in = editOpening(t, in, func(d *runtimeOpeningEvidence, s *engineStateJSON) { d.Preflights = ""; s.Pending[0].StopDist = -.05 })
	in.Preflights = []byte{}
	if _, err := verifyRuntimeChain(in); err == nil {
		t.Fatal("negative pending stop acquired original-plan match")
	}
}

func TestRuntimeOpeningMixesArchivedAndNewOrdersOnOneAccount(t *testing.T) {
	in := runtimeOpeningFixture(t, false, "new-order")
	r, err := verifyRuntimeChain(in)
	if err != nil {
		t.Fatal(err)
	}
	if r.Requests != 1 || r.OrderFills != 1 || r.Opening.ArchivedRequests != 2 || !r.ClosingAccountMatched || r.ReconciledPositions != 1 {
		t.Fatal(r)
	}
	exportRuntimeChain(t, in, r, "opening-mixed")
}

func TestOpeningCapturePreservesExistingArtifactAndTradingMode(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "engine.json")
	b := &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxShare = .1
	e.SetManual(true)
	e.RestoreState()
	audit := filepath.Join(root, "audit")
	if err := configureDecisionAudit(e, audit, decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(audit, "opening.json")
	original := []byte("existing evidence must stay\n")
	if err := os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	e.Cycle(context.Background(), workflowTestSource{}, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if err := e.closeDecisionAudit(); err == nil {
		t.Fatal("opening write failure was hidden")
	}
	retained, _ := os.ReadFile(file)
	if !bytes.Equal(retained, original) || len(e.PendingOrders()) != 1 || len(b.requests) != 0 {
		t.Fatal("optional observation changed proposal, sent an order or replaced source")
	}
}

func TestRuntimeOpeningPostFillCannotBeMovedBeforeOriginalAccount(t *testing.T) {
	in := runtimeOpeningFixture(t, true)
	var row decisionParameterAuditRecord
	firstLine := bytes.Split(bytes.TrimSpace(in.Profiles), []byte{'\n'})[0]
	if json.Unmarshal(firstLine, &row) != nil {
		t.Fatal("profile fixture")
	}
	var observation cycleInputsObservation
	if json.Unmarshal([]byte(row.CycleObservation), &observation) != nil {
		t.Fatal("account fixture")
	}
	lines := bytes.Split(bytes.TrimSuffix(in.Fills, []byte{'\n'}), []byte{'\n'})
	var fill filljournal.Record
	if json.Unmarshal(lines[len(lines)-1], &fill) != nil {
		t.Fatal("fill fixture")
	}
	fill.At = observation.Account.CompletedAt.Add(-time.Nanosecond)
	changed, _ := json.Marshal(fill)
	lines[len(lines)-1] = changed
	in.Fills = append(bytes.Join(lines, []byte{'\n'}), '\n')
	state, _ := decodeEngineCheckpoint(in.Checkpoint)
	state.FillJournal.Bytes = int64(len(in.Fills))
	state.FillJournal.SHA256 = researchstore.Hash(in.Fills)
	in.Checkpoint, _ = json.Marshal(state)
	if _, err := verifyRuntimeChain(in); err == nil || !strings.Contains(err.Error(), "wrong side") {
		t.Fatal("post execution crossed opening boundary", err)
	}
}

func TestRuntimeOpeningClosingCheckpointCannotPredateOpeningWithoutNewFills(t *testing.T) {
	in := runtimeOpeningFixture(t, false)
	var doc runtimeOpeningEvidence
	_ = json.Unmarshal(in.Opening, &doc)
	opening, _ := decodeEngineCheckpoint([]byte(doc.Checkpoint))
	state, _ := decodeEngineCheckpoint(in.Checkpoint)
	state.SavedAt = opening.SavedAt.Add(-time.Nanosecond)
	in.Checkpoint, _ = json.Marshal(state)
	if _, err := verifyRuntimeChain(in); err == nil {
		t.Fatal("older closing checkpoint acquired valid archived-prefix coverage")
	}
}

func TestRuntimeOpeningRepinnedFileCannotReplaceOriginalConsumedCapture(t *testing.T) {
	in := runtimeOpeningFixture(t, true)
	var doc runtimeOpeningEvidence
	_ = json.Unmarshal(in.Opening, &doc)
	doc.Checkpoint += " " // same JSON values, different exact native bytes
	in.Opening, _ = json.Marshal(doc)
	if _, err := verifyRuntimeChain(in); err == nil {
		t.Fatal("new input pin replaced original consumed opening capture")
	}
}

func TestOpeningCaptureCycleReceiptCannotBeDowngraded(t *testing.T) {
	for _, kind := range []string{"schema", "identity", "missing"} {
		envelope, row, observation := cycleInputsFixture(t)
		if observation.Schema != cycleInputsRunOpeningSchema || observation.Account.OpeningID == "" {
			t.Fatal("original capture was not linked at the native boundary")
		}
		switch kind {
		case "schema":
			observation.Schema = cycleInputsRunSchema
		case "identity":
			observation.Account.OpeningID = "invalid"
		case "missing":
			observation.Account.OpeningID = ""
		}
		raw, _ := json.Marshal(observation)
		envelope.Input.CycleInputsID = researchstore.Hash(raw)
		if _, err := verifyCycleInputs([]byte(row.Profile), envelope, string(raw)); err == nil {
			t.Fatal("downgraded opening receipt accepted", kind)
		}
	}
}
