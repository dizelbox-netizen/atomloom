package main

// Offline replay and bounded read-only CLI. No broker connection or order path.
import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/strictjson"
)

func verifyEntryPreflight(o *entryPreflightObservation) error {
	if o == nil || o.Schema != entryPreflightSchema && o.Schema != entryPreflightRunSchema || o.StartedAt.IsZero() || o.CompletedAt.Before(o.StartedAt) || o.AccountCheckedAt.Before(o.StartedAt) || o.AccountCheckedAt.After(o.CompletedAt) || o.Ledger == nil || len(o.Ledger) > 4096 || len(o.Account.Positions) > 4096 || len(o.Working.Local) > 4096 || len(o.Working.Broker) > 4096 || len(o.Quotes) == 0 || len(o.Quotes) > 4097 {
		return fmt.Errorf("incomplete or unbounded original entry preflight")
	}
	if !sameObservedRun(o.Schema == entryPreflightRunSchema, o.PositionRunID, o.PositionRunID) {
		return fmt.Errorf("native entry preflight runtime identity/schema unavailable")
	}
	a := o.Action.action()
	if a.Ticker == "" || a.Shares <= 0 || a.Price <= 0 || !finiteReplay(a.Price) || !finiteReplay(a.StopDist) || !manualEntry(a, o.Ledger[a.Ticker].Quantity) {
		return fmt.Errorf("invalid original preflight action")
	}
	if err := o.Account.Validate(o.AccountCheckedAt); err != nil {
		return err
	}
	if o.Account.Valuation != "broker_market" || o.Account.Equity <= 0 {
		return fmt.Errorf("broker market equity unavailable")
	}
	positions := map[string]int{}
	for _, p := range o.Account.Positions {
		positions[p.Ticker] = p.Qty
		if o.Ledger[p.Ticker].Quantity != p.Qty {
			return fmt.Errorf("preflight account differs from original ledger")
		}
	}
	for ticker, p := range o.Ledger {
		if p.Quantity != positions[ticker] {
			return fmt.Errorf("original local position absent at broker")
		}
	}
	if err := risk.VerifyUpdateObservation(o.RiskUpdate); err != nil {
		return err
	}
	if o.RiskUpdate.Equity != o.Account.Equity || o.RiskUpdate.After.Halted || o.RiskUpdate.At.Before(o.StartedAt) || o.RiskUpdate.At.After(o.CompletedAt) {
		return fmt.Errorf("preflight risk equity episode differs")
	}
	if o.StopRisk.At.Before(o.RiskUpdate.At) || o.StopRisk.At.After(o.CompletedAt) || !o.StopRisk.Allowed || entryStopRisk(a, o.Account.Equity, o.StopRisk.Config) != nil {
		return fmt.Errorf("preflight stop risk differs")
	}
	if !reflect.DeepEqual(o.RiskConfig, o.RiskUpdate.Config) || a.IsBuy && !a.Cover && !a.Short && a.StopDist != 0 && !reflect.DeepEqual(o.StopRisk.Config, o.RiskConfig) {
		return fmt.Errorf("native risk configurations differ within preflight")
	}
	leverage := o.RiskConfig.ShortLeverage
	if leverage < 1 {
		leverage = 1
	}
	if o.ShortLeverage != leverage || o.Working.Leverage != leverage || o.Reservations.Leverage != leverage {
		return fmt.Errorf("original leverage observations differ")
	}
	if o.Working.StartedAt.Before(o.StartedAt) || o.Working.CheckedAt.Before(o.Working.StartedAt) || o.Working.CheckedAt.After(o.RiskUpdate.At) {
		return fmt.Errorf("preflight working-order clocks differ")
	}
	reserve, err := entryWorkingReserve(o.Working.Local, o.Working.Broker, o.Working.Costs, o.Working.Leverage)
	if err != nil || reserve != o.Working.Reserve {
		return fmt.Errorf("broker working reserve differs from native calculation")
	}
	local, err := reservationValue(o.Reservations)
	if err != nil || local != o.Reservations.Value || o.Working.Costs != o.Reservations.Costs {
		return fmt.Errorf("local reserve inputs differ")
	}
	if o.Quotes[0].Ticker != a.Ticker {
		return fmt.Errorf("entry quote belongs to another instrument")
	}
	for _, q := range o.Quotes {
		if q.CheckedAt.Before(o.StartedAt) || q.CheckedAt.After(o.CompletedAt) || !broker.ValidEntryQuote(q.Quote, q.CheckedAt) {
			return fmt.Errorf("invalid original broker quote")
		}
		if q.Quote.Book != nil && !q.Quote.Book.MatchReceipt(q.Ticker, o.StartedAt, q.CheckedAt) {
			return fmt.Errorf("original broker order book does not match preflight instrument or clocks")
		}
	}
	price := math.Max(a.Price, o.Quotes[0].Quote.Ask)
	notional := price * float64(a.Shares)
	resulting := (math.Abs(float64(o.Ledger[a.Ticker].Quantity)) + float64(a.Shares)) * price
	limit := o.RiskConfig.MaxPosShare
	if !a.IsBuy {
		limit = o.RiskConfig.MaxShortShare
	}
	if !validFractionFlag(limit, true) || !validFractionFlag(o.MaxOrderShare, true) || !finiteReplay(resulting) || (limit > 0 && resulting > o.Account.Equity*limit) || (o.MaxOrderShare > 0 && notional > o.Account.Equity*o.MaxOrderShare) {
		return fmt.Errorf("entry exceeds original concentration or order limit")
	}
	_, cost := o.Reservations.Costs.TotalCost(price, a.Shares, a.IsBuy)
	costReserve := math.Max(notional*.002, cost)
	shortPrices := map[string]float64{}
	qi := 1
	for _, p := range o.Account.Positions {
		if p.Qty < 0 {
			if qi >= len(o.Quotes) || o.Quotes[qi].Ticker != p.Ticker {
				return fmt.Errorf("collateral quote missing or reordered")
			}
			shortPrices[p.Ticker] = o.Quotes[qi].Quote.Ask
			qi++
		}
	}
	if qi != len(o.Quotes) {
		return fmt.Errorf("unexpected collateral quote")
	}
	sn, sm := broker.ShortCollateral(o.Account.Positions, shortPrices, o.ShortLeverage)
	available := o.Account.Spendable(math.Max(local, reserve), sn, sm)
	if price != o.UpperPrice || notional != o.Notional || resulting != o.ResultingNotional || costReserve != o.CostReserve || sn != o.ShortNotional || sm != o.ShortMargin || available != o.Spendable || !finiteReplay(notional+costReserve) || available < notional+costReserve {
		return fmt.Errorf("preflight cash or collateral differs from native calculation")
	}
	return nil
}

type entryPreflightPair struct{ Prepared, Concluded entryPreflightRecord }

// Only complete, ordered pairs are usable offline. Unfinished requests remain
// evidence of preparation only, never proof of broker execution.
func readEntryPreflights(reader io.Reader, maxBytes int64) ([]entryPreflightPair, error) {
	if maxBytes <= 0 || maxBytes > maxEntryPreflightJournalBytes {
		return nil, fmt.Errorf("invalid preflight read budget")
	}
	raw, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || int64(len(raw)) > maxBytes || raw[len(raw)-1] != '\n' {
		return nil, fmt.Errorf("incomplete or unbounded preflight journal")
	}
	s := bufio.NewScanner(bytes.NewReader(raw))
	s.Buffer(make([]byte, 4096), maxEntryPreflightBytes+1)
	pending := map[string]entryPreflightRecord{}
	done := map[string]bool{}
	var result []entryPreflightPair
	for s.Scan() {
		var r entryPreflightRecord
		if strictjson.Check(s.Bytes()) != nil || decisionStrictJSON(s.Bytes(), &r) != nil || (r.Schema != entryPreflightRecordSchema && r.Schema != entryAdaptivePreflightRecordSchema && r.Schema != entryKellyPreflightRecordSchema) || r.Request.Validate() != nil || r.At.IsZero() || r.CodeID != "" && !decisionValidHash(r.CodeID) || !validDecisionCorrelation(decisionCorrelation{r.CycleID, r.ActionID}) {
			return nil, fmt.Errorf("invalid preflight record")
		}
		if r.Schema != entryKellyPreflightRecordSchema && (r.KellyRequired != nil || r.KellyAdapterGuardRequired != nil || len(r.KellySources) != 0 || len(r.KellyChecks) != 0) {
			return nil, fmt.Errorf("legacy preflight supplied unversioned Kelly observations")
		}
		digest, err := preflightRecordDigest(r)
		if err != nil || r.Digest != digest || done[r.Request.RequestID] {
			return nil, fmt.Errorf("invalid or repeated preflight identity")
		}
		switch r.Phase {
		case "prepared":
			if _, exists := pending[r.Request.RequestID]; exists || r.Preflight == nil || r.Previous != "" || r.Outcome != "" || r.AdapterCalled || r.Response != nil || len(r.Checks) != 0 || len(r.AdaptiveChecks) != 0 || r.Issue != "" || !r.ResponseAt.IsZero() {
				return nil, fmt.Errorf("invalid prepared preflight")
			}
			if err := verifyEntryPreflight(r.Preflight); err != nil {
				return nil, err
			}
			if err := verifyAccountingPrepared(r); err != nil {
				return nil, err
			}
			if r.Schema == entryKellyPreflightRecordSchema {
				if r.KellyRequired == nil || !*r.KellyRequired || r.KellyAdapterGuardRequired == nil {
					return nil, fmt.Errorf("prepared Kelly contract missing")
				}
				if err := verifyKellyEntryChecks(r.Preflight, r.KellySources, r.KellyChecks); err != nil {
					return nil, err
				}
				for _, c := range r.KellyChecks {
					if c.Stage != "pre_intent" || c.Kind != "capital" || c.Outcome != "allowed" || c.CompletedAt.After(r.At) {
						return nil, fmt.Errorf("prepared Kelly receipt did not admit original capital")
					}
				}
			}
			a := r.Preflight.Action
			if a.Ticker != r.Request.Ticker || a.Buy != r.Request.IsBuy || a.Shares != r.Request.Shares || a.Price != r.Request.Limit || r.At.Before(r.Preflight.CompletedAt) {
				return nil, fmt.Errorf("preflight does not bind this original request")
			}
			pending[r.Request.RequestID] = r
		case "concluded":
			first, ok := pending[r.Request.RequestID]
			if !ok || r.Schema != first.Schema || r.Preflight != nil || r.Previous != first.Digest || r.CodeID != first.CodeID || r.CycleID != first.CycleID || r.ActionID != first.ActionID || r.Request != first.Request || r.At.Before(first.At) || r.Issue != "" || len(r.Checks) == 0 || len(r.Checks) > maxEntryEvidenceChecks {
				return nil, fmt.Errorf("incomplete or foreign final preflight checks")
			}
			if err := verifyEntryEvidenceChecks(first.Preflight, r.Checks); err != nil {
				return nil, err
			}
			if _, err := verifyAccountingPreflightPair(first, r); err != nil {
				return nil, err
			}
			if r.Schema == entryAdaptivePreflightRecordSchema || r.Schema == entryKellyPreflightRecordSchema {
				if err := verifyAdaptiveCapitalChecks(first.Preflight, r.AdaptiveChecks, r.Checks); err != nil {
					return nil, err
				}
				for _, check := range r.AdaptiveChecks {
					if check.CompletedAt.After(r.At) {
						return nil, fmt.Errorf("adaptive check recorded after conclusion")
					}
				}
				if r.AdapterCalled {
					last := r.AdaptiveChecks[len(r.AdaptiveChecks)-1]
					if last.StartedAt.Before(first.At) || last.CompletedAt.After(r.ResponseAt) || r.Outcome != "adapter_guard_unsent" && last.Outcome != "allowed_scaled" && last.Outcome != "allowed_unscaled" {
						return nil, fmt.Errorf("adapter lacks a final allowed adaptive capital check")
					}
				}
			} else if len(r.AdaptiveChecks) != 0 {
				return nil, fmt.Errorf("legacy preflight declares unversioned adaptive checks")
			}
			if r.Schema == entryKellyPreflightRecordSchema {
				if _, err := verifyKellyPreflightPair(first, r); err != nil {
					return nil, err
				}
			}
			for _, check := range r.Checks {
				if check.At.After(r.At) || check.StopRisk != nil && check.StopRisk.At.After(r.At) {
					return nil, fmt.Errorf("entry check recorded after its conclusion")
				}
			}
			if r.AdapterCalled {
				last := r.Checks[len(r.Checks)-1]
				if last.At.Before(first.At) || last.At.After(r.ResponseAt) || last.StopRisk != nil && last.StopRisk.At.After(r.ResponseAt) {
					return nil, fmt.Errorf("final financial check does not follow durable preparation")
				}
				if r.Outcome != "adapter_guard_unsent" && last.Outcome != "allowed" {
					return nil, fmt.Errorf("adapter called after denied financial check")
				}
			}
			if !r.AdapterCalled && (r.Outcome != "not_dispatched" || r.Response != nil || !r.ResponseAt.IsZero()) {
				return nil, fmt.Errorf("unsent preflight claimed an adapter response")
			}
			if r.AdapterCalled && (r.ResponseAt.Before(first.At) || r.ResponseAt.After(r.At)) {
				return nil, fmt.Errorf("adapter response outside receipt clocks")
			}
			switch r.Outcome {
			case "not_dispatched", "adapter_guard_unsent", "uncertain_adapter_result", "adapter_rejected":
			case "adapter_returned_ok":
				if _, err := checkedSubmittedOrder(first.Request, r.Response); err != nil {
					return nil, err
				}
			default:
				return nil, fmt.Errorf("unknown adapter outcome")
			}
			result = append(result, entryPreflightPair{first, r})
			delete(pending, r.Request.RequestID)
			done[r.Request.RequestID] = true
		default:
			return nil, fmt.Errorf("unknown preflight phase")
		}
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	if len(pending) > 0 || len(result) == 0 {
		return nil, fmt.Errorf("unfinished preflight journal")
	}
	return result, nil
}

func readEntryPreflightFile(ctx context.Context, path string) ([]entryPreflightPair, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	initial, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !initial.Mode().IsRegular() || initial.Size() > maxEntryPreflightJournalBytes {
		return nil, fmt.Errorf("entry preflight journal is not bounded regular evidence")
	}
	f, err := openEntryPreflightFile(path, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(initial, info) {
		return nil, fmt.Errorf("entry preflight journal changed during open")
	}
	pairs, err := readEntryPreflights(f, maxEntryPreflightJournalBytes)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return pairs, nil
}

type entryPreflightBinding struct {
	KellyFinalControlVerified                 bool                   `json:"kellyFinalControlVerified,omitempty"`
	KellyChecks                               int                    `json:"kellyChecks,omitempty"`
	AdaptiveChecks                            int                    `json:"adaptiveChecks,omitempty"`
	AdaptiveCapitalVerified                   bool                   `json:"adaptiveCapitalVerified,omitempty"`
	RequestID                                 string                 `json:"requestID"`
	CycleID                                   string                 `json:"cycleID,omitempty"`
	ActionID                                  string                 `json:"actionID,omitempty"`
	PreparedID                                string                 `json:"preparedID"`
	ConcludedID                               string                 `json:"concludedID"`
	BrokerOrderID                             string                 `json:"brokerOrderID,omitempty"`
	Outcome                                   string                 `json:"outcome"`
	NativeChecks                              int                    `json:"nativeChecks"`
	Shares                                    int                    `json:"shares"`
	PreflightQuote                            *entryQuoteObservation `json:"preflightQuote,omitempty"`
	PreflightBookIssue                        string                 `json:"preflightBookIssue,omitempty"`
	SpendableRub, NotionalRub, CostReserveRub float64
	StopRiskSpecified                         bool                 `json:"stopRiskSpecified"`
	SubmissionCompleted                       bool                 `json:"submissionCompleted"`
	ExecutionCosts                            *entryExecutionCosts `json:"executionCosts,omitempty"`
	ExecutionCostsIssue                       string               `json:"executionCostsIssue,omitempty"`
	request                                   broker.OrderRequest
	preparedAt, finalCheckAt                  time.Time
	response                                  *broker.Order
}
type entryPreflightResult struct {
	Status              string                      `json:"status"`
	ReadOnly            bool                        `json:"readOnly"`
	Scope               string                      `json:"scope"`
	CodeID              string                      `json:"codeID"`
	PreflightsID        string                      `json:"preflightsID"`
	SubmissionsID       string                      `json:"submissionsID"`
	Bindings            []entryPreflightBinding     `json:"bindings"`
	FillCoverage        *entryExecutionCostCoverage `json:"fillCoverage,omitempty"`
	FullProfileReady    bool                        `json:"fullProfileReady"`
	FullExecutionReady  bool                        `json:"fullExecutionReady"`
	ExecutionAuthorized bool                        `json:"executionAuthorized"`
	LiveApproved        bool                        `json:"liveApproved"`
}

func verifyEntryPreflightBundle(preflights, submissions []byte, code string, maxBytes int64) (entryPreflightResult, error) {
	var result entryPreflightResult
	if !decisionValidHash(code) || maxBytes <= 0 || maxBytes > maxEntryPreflightJournalBytes || int64(len(preflights))+int64(len(submissions)) > maxBytes {
		return result, fmt.Errorf("bounded pinned preflight and submission evidence required")
	}
	pairs, err := readEntryPreflights(bytes.NewReader(preflights), maxBytes)
	if err != nil {
		return result, err
	}
	history, err := parseSubmissionHistory(submissions)
	if err != nil {
		return result, err
	}
	byID := map[string]submissionHistoryRecord{}
	for _, row := range history {
		byID[row.Intent.ID] = row
	}
	for _, pair := range pairs {
		p, c := pair.Prepared, pair.Concluded
		row, ok := byID[p.Request.RequestID]
		if !ok || row.Intent.Request == nil || *row.Intent.Request != p.Request || row.Intent.CycleID != p.CycleID || row.Intent.DecisionActionID != p.ActionID || row.Intent.At.After(p.At) || p.CodeID != code {
			return entryPreflightResult{}, fmt.Errorf("original preflight does not bind this intent and code")
		}
		if row.Completion != nil {
			if !submissionCompletionWithinPreflight(row, p, c) {
				return entryPreflightResult{}, fmt.Errorf("submission completion outside preflight clocks")
			}
			if c.Outcome == "adapter_returned_ok" {
				if c.Response == nil || row.Completion.BrokerOrderID != c.Response.ID || row.Completion.At.Before(c.ResponseAt) {
					return entryPreflightResult{}, fmt.Errorf("broker response differs from original submission completion")
				}
			} else if row.Completion.BrokerOrderID != "" {
				return entryPreflightResult{}, fmt.Errorf("rejected or uncertain preflight claimed broker completion")
			}
		}
		binding := entryPreflightBinding{RequestID: p.Request.RequestID, CycleID: p.CycleID, ActionID: p.ActionID, PreparedID: p.Digest, ConcludedID: c.Digest, Outcome: c.Outcome, NativeChecks: len(c.Checks), Shares: p.Request.Shares, SpendableRub: p.Preflight.Spendable, NotionalRub: p.Preflight.Notional, CostReserveRub: p.Preflight.CostReserve, StopRiskSpecified: p.Preflight.Action.Buy && !p.Preflight.Action.Cover && !p.Preflight.Action.Short && p.Preflight.Action.StopDist > 0, SubmissionCompleted: row.Completion != nil}
		binding.bindExecutionBenchmark(pair)
		if c.Schema == entryAdaptivePreflightRecordSchema || c.Schema == entryKellyPreflightRecordSchema {
			binding.AdaptiveCapitalVerified, binding.AdaptiveChecks = true, len(c.AdaptiveChecks)
		}
		if c.Schema == entryKellyPreflightRecordSchema {
			covered, err := verifyKellyPreflightPair(p, c)
			if err != nil {
				return entryPreflightResult{}, err
			}
			binding.KellyFinalControlVerified, binding.KellyChecks = covered, len(c.KellyChecks)
		}
		if c.Response != nil {
			binding.BrokerOrderID = c.Response.ID
		}
		result.Bindings = append(result.Bindings, binding)
	}
	result.Status = "VERIFIED_NATIVE_ENTRY_PREFLIGHT_INPUTS"
	result.ReadOnly = true
	result.Scope = "financial_preflight_recorded_evidence_checks_adapter_response_and_original_intent_only"
	result.CodeID = code
	result.PreflightsID = researchstore.Hash(preflights)
	result.SubmissionsID = researchstore.Hash(submissions)
	return result, nil
}

func submissionCompletionWithinPreflight(row submissionHistoryRecord, p, c entryPreflightRecord) bool {
	at := row.Completion.At
	account := row.Intent.AccountSHA256
	if at.Before(p.At) || account != "" && (p.Preflight == nil || p.Preflight.Account.AccountID == "" || account != adaptiveSourceHash([]byte(p.Preflight.Account.AccountID))) {
		return false
	}
	if !at.After(c.At) {
		return true
	}
	// Account-bound acceptance seals the original checks before the final
	// engine checkpoint. Its journal acknowledgement can follow a restart.
	return account != "" && c.Outcome == "adapter_returned_ok" && c.Response != nil && c.Response.ID == row.Completion.BrokerOrderID
}

func runEntryPreflightCheck(args []string, out, stderr io.Writer) error {
	f := flag.NewFlagSet("entry-preflight-check", flag.ContinueOnError)
	f.SetOutput(stderr)
	preflights := f.String("preflights", "", "original native entry preflight journal")
	preflightsID := f.String("expected-preflights-sha256", "", "independently pinned preflight identity")
	submissions := f.String("submissions", "", "original durable submission journal")
	submissionsID := f.String("expected-submissions-sha256", "", "independently pinned intent identity")
	fills := f.String("fills", "", "optional original fill journal for preflight execution cost comparison")
	fillsID := f.String("expected-fills-sha256", "", "independently pinned fill journal identity")
	code := f.String("code-sha256", "", "independently pinned code identity")
	mib := f.Int("max-mib", 64, "shared input budget, MiB, 1–64")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *preflights == "" || *submissions == "" || !decisionValidHash(*preflightsID) || !decisionValidHash(*submissionsID) || !decisionValidHash(*code) || *mib < 1 || *mib > 64 {
		return fmt.Errorf("pinned preflights, intents and code required")
	}
	if *fills != "" && !decisionValidHash(*fillsID) || *fills == "" && *fillsID != "" {
		return fmt.Errorf("fill journal and its pinned identity must be supplied together")
	}
	budget := int64(*mib) << 20
	p, err := researchstore.ReadFile(*preflights, int(budget))
	if err != nil {
		return fmt.Errorf("preflight file unavailable")
	}
	remaining := budget - int64(len(p))
	if remaining <= 0 {
		return fmt.Errorf("preflight input budget exhausted")
	}
	s, err := researchstore.ReadFile(*submissions, int(remaining))
	if err != nil || researchstore.Hash(p) != *preflightsID || researchstore.Hash(s) != *submissionsID {
		return fmt.Errorf("preflight input unavailable or identity differs")
	}
	result, err := verifyEntryPreflightBundle(p, s, *code, budget)
	if err != nil {
		return err
	}
	if *fills != "" {
		remaining -= int64(len(s))
		if remaining <= 0 {
			return fmt.Errorf("preflight input budget exhausted before reading fills")
		}
		raw, err := researchstore.ReadFile(*fills, int(remaining))
		if err != nil || researchstore.Hash(raw) != *fillsID {
			return fmt.Errorf("fill journal unavailable or identity differs")
		}
		if err := result.attachExecutionCosts(raw); err != nil {
			return err
		}
	}
	return json.NewEncoder(out).Encode(result)
}

func replayEntryBasis(o *entryPreflightObservation) *brokerEntryEvidence {
	basis := &brokerEntryEvidence{ticker: o.Action.Ticker, buy: o.Action.Buy, shares: o.Action.Shares, price: o.Action.Price, upperPrice: o.UpperPrice, baseFraction: entryCapitalFraction(o.MaxOrderShare, o.RiskConfig.MaxPosShare), stopDist: o.Action.StopDist, startedAt: o.StartedAt, account: o.Account, ledger: map[string]entryLedgerEvidence{}, preflight: o, positionRunID: o.PositionRunID}
	if !o.Action.Buy {
		basis.baseFraction = entryCapitalFraction(o.MaxOrderShare, o.RiskConfig.MaxShortShare)
	}
	for _, q := range o.Quotes {
		basis.quotes = append(basis.quotes, q.Quote)
	}
	return basis
}

func verifyEntryEvidenceChecks(o *entryPreflightObservation, checks []entryEvidenceCheck) error {
	prior := o.StartedAt
	for _, c := range checks {
		if c.Issue != "" || c.Ledger == nil || len(c.Ledger) > 4096 || c.At.Before(prior) || c.Action != o.Action ||
			o.Schema == entryPreflightRunSchema && !validPositionRunID(c.PositionRunID) || o.Schema == entryPreflightSchema && c.PositionRunID != "" {
			return fmt.Errorf("entry check unavailable or reordered")
		}
		prior = c.At
		basis := replayEntryBasis(o)
		outcome := "allowed"
		if err := basis.validate(c.Action.action(), c.At); err != nil {
			outcome = "basis_invalid"
		} else {
			if c.StopRisk == nil || c.StopRisk.At.Before(c.At) || entryStopRisk(c.Action.action(), o.Account.Equity, c.StopRisk.Config) == nil != c.StopRisk.Allowed {
				return fmt.Errorf("native stop recheck inputs missing or inconsistent")
			}
			if !c.StopRisk.Allowed {
				outcome = "stop_risk_denied"
			} else if !sameObservedRun(o.Schema == entryPreflightRunSchema, o.PositionRunID, c.PositionRunID) || c.PositionEpoch != o.PositionEpoch || !reflect.DeepEqual(c.Ledger, o.Ledger) {
				outcome = "ledger_changed"
			}
		}
		if c.Outcome != outcome {
			return fmt.Errorf("entry recheck differs from native inputs")
		}
	}
	return nil
}
