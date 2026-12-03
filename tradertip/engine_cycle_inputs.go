package main

// One opt-in observation of the original predecision inputs. It is not a replay
// of submissions/fills, nor authority to trade or an exchange-data attestation.
import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/executionprofile"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
)

const cycleInputsSchema = "consumed-cycle-inputs-v1"
const cycleInputsOpeningSchema = "consumed-cycle-inputs-v2-opening"
const cycleInputsRunSchema = "consumed-cycle-inputs-v3-run-position"
const cycleInputsRunOpeningSchema = "consumed-cycle-inputs-v4-run-opening"
const cycleInputsAuditSchema = "decision-parameter-audit-v3"
const maxCycleInputsBytes = 4 << 20

type cycleLedgerPosition struct {
	Quantity                      int
	Average, Commission, Realized float64
	Life, Revision                uint64
}

type cycleAccountObservation struct {
	openingBytes           []byte // pending native capture, omitted from the serialized observation
	StartedAt, CompletedAt time.Time
	Snapshot               broker.AccountSnapshot
	PositionEpoch          uint64
	PositionRunID          string `json:",omitempty"`
	Ledger                 map[string]cycleLedgerPosition
	OpeningID              string `json:"openingID,omitempty"`
	Issue                  string `json:",omitempty"`
}

type cycleReservationOrder struct {
	ID, OrderID, Status string
	Shares, Filled      int
	Price               float64
	IsBuy, Short        bool
}

type cycleReservationObservation struct {
	Costs    execution.CostModel
	Leverage float64
	Orders   []cycleReservationOrder
	Value    float64
	Issue    string `json:",omitempty"`
}

type cycleInputsObservation struct {
	experienceObservation                                string // original read, stored separately in the parameter sidecar
	adaptiveObservation                                  string // original blocking read; later sizing stays independent
	ConsumedAt                                           time.Time
	RiskReceivedAt                                       time.Time
	Schema                                               string
	DecisionAt                                           time.Time
	Account                                              *cycleAccountObservation
	Reservations                                         cycleReservationObservation
	ShortPrices                                          map[string]float64
	ShortLeverage, ShortNotional, ShortMargin, Spendable float64
	RiskUpdate                                           risk.UpdateObservation
	RiskEntry                                            risk.EntryObservation
	CheckpointStatus                                     string
	Issue                                                string `json:",omitempty"`
}

type cycleInputsBinding struct {
	DecisionArgumentAt      time.Time `json:"decisionArgumentAt"`
	InputsCapturedAt        time.Time `json:"inputsCapturedAt"`
	Status                  string    `json:"status"`
	ObservationID           string    `json:"observationID"`
	AccountSnapshotID       string    `json:"accountSnapshotID"`
	RiskUpdateID            string    `json:"riskUpdateID"`
	RiskEntryID             string    `json:"riskEntryID"`
	BrokerValuationVerified bool      `json:"brokerValuationVerified"`
	ReconciledPositions     int       `json:"reconciledPositions"`
	RiskEntryAllowed        bool      `json:"riskEntryAllowed"`
	CheckpointStatus        string    `json:"checkpointStatus"`
	SpendableRub            float64   `json:"spendableRub"`
	FreshQuoteTimings       int       `json:"freshQuoteTimings"`
	MissingQuoteTimings     int       `json:"missingQuoteTimings"`
	Scope                   string    `json:"scope"`
	FullProfileReady        bool      `json:"fullProfileReady"`
	ExecutionAuthorized     bool      `json:"executionAuthorized"`
	LiveApproved            bool      `json:"liveApproved"`
}

func (e *Engine) accountCycleObservation(snapshot broker.AccountSnapshot, started time.Time) *cycleAccountObservation {
	result := &cycleAccountObservation{StartedAt: started, Snapshot: snapshot}
	if len(snapshot.Positions) > 4096 {
		result.Snapshot.Positions = nil
		result.Issue = "account_positions_over_budget"
		return result
	}
	result.Snapshot = snapshot.Clone()
	e.mu.Lock()
	defer e.mu.Unlock()
	result.PositionEpoch = e.positionEpoch
	result.PositionRunID = e.positionSigner.prefix
	if !e.positionSigner.ready || !validPositionRunID(result.PositionRunID) {
		result.Issue = "account_runtime_identity_unavailable"
	}
	if len(e.ledger) > 4096 {
		result.Issue = "account_ledger_over_budget"
		return result
	}
	result.Ledger = make(map[string]cycleLedgerPosition, len(e.ledger))
	for ticker, p := range e.ledger {
		if p == nil {
			result.Issue = "account_ledger_unavailable"
			continue
		}
		version := e.positionVersions[ticker]
		result.Ledger[ticker] = cycleLedgerPosition{p.qty, p.avg, p.commission, p.realized, version.Life, version.Revision}
	}
	result.CompletedAt = time.Now()
	return result
}

func (observation *cycleReservationObservation) append(p *PendingOrder) {
	if len(observation.Orders) >= 4096 {
		observation.Issue = "reservation_orders_over_budget"
		return
	}
	observation.Orders = append(observation.Orders, cycleReservationOrder{p.ID, p.OrderID, p.Status, p.Shares, p.Filled, p.Price, p.IsBuy, p.Short})
}

func encodeCycleInputs(observation *cycleInputsObservation) string {
	if observation == nil {
		return ""
	}
	observation.Schema = cycleInputsSchema
	if observation.Account != nil {
		if observation.Account.OpeningID != "" {
			observation.Schema = cycleInputsOpeningSchema
		}
		if observation.Account.PositionRunID != "" {
			observation.Schema = cycleInputsRunSchema
			if observation.Account.OpeningID != "" {
				observation.Schema = cycleInputsRunOpeningSchema
			}
		}
	}
	raw, err := json.Marshal(observation)
	if err == nil && len(raw) <= maxCycleInputsBytes {
		return string(raw)
	}
	// An unavailable observation cannot become a successful reduced snapshot.
	raw, _ = json.Marshal(cycleInputsObservation{Schema: cycleInputsSchema, Issue: "cycle_inputs_unavailable_or_over_budget"})
	return string(raw)
}

func cycleValueID(value any) string { raw, _ := json.Marshal(value); return researchstore.Hash(raw) }

func reservationValue(observation cycleReservationObservation) (float64, error) {
	if observation.Issue != "" || len(observation.Orders) > 4096 {
		return 0, fmt.Errorf("reservation observation unavailable")
	}
	var value float64
	for _, p := range observation.Orders {
		working := p.Status == statusWorking || p.Status == statusPartial
		if working && (p.OrderID == "" || p.Shares <= 0 || p.Filled < 0 || p.Filled > p.Shares || p.Price <= 0 || !finiteReplay(p.Price)) {
			return 0, fmt.Errorf("invalid working-order reservation inputs")
		}
		if p.Shares <= 0 || p.Price <= 0 {
			continue
		}
		if (p.Status != statusWorking && p.Status != statusPartial) || p.OrderID == "" {
			continue
		}
		remaining := p.Shares - p.Filled
		if remaining <= 0 {
			continue
		}
		if p.IsBuy {
			value += float64(remaining) * p.Price * (1 + observation.Costs.CommissionPct + observation.Costs.SpreadPct + observation.Costs.SlippagePct)
		} else if p.Short {
			cost := observation.Costs.CommissionPct + observation.Costs.SpreadPct + observation.Costs.SlippagePct
			value += float64(remaining) * p.Price * (1/observation.Leverage + cost)
		}
	}
	if !finiteReplay(value) || value < 0 {
		return 0, fmt.Errorf("invalid calculated working-order reserve")
	}
	return value, nil
}

func verifyCycleInputs(profile []byte, envelope *decisionEnvelope, raw string) (*cycleInputsBinding, error) {
	if envelope == nil {
		return nil, fmt.Errorf("cycle decision unavailable")
	}
	if raw == "" && envelope.Input.CycleInputsID == "" {
		return nil, nil
	}
	if len(raw) > maxCycleInputsBytes || researchstore.Hash([]byte(raw)) != envelope.Input.CycleInputsID {
		return nil, fmt.Errorf("cycle observation identity differs from decision")
	}
	var observation cycleInputsObservation
	if decisionStrictJSON([]byte(raw), &observation) != nil || observation.Schema != cycleInputsSchema && observation.Schema != cycleInputsOpeningSchema && observation.Schema != cycleInputsRunSchema && observation.Schema != cycleInputsRunOpeningSchema || observation.Issue != "" || !observation.DecisionAt.Equal(envelope.Input.At) || observation.Account == nil || observation.ConsumedAt.IsZero() || observation.ConsumedAt.Before(observation.DecisionAt) || observation.RiskReceivedAt.IsZero() || observation.RiskReceivedAt.Before(observation.DecisionAt) || observation.RiskReceivedAt.After(observation.ConsumedAt) {
		return nil, fmt.Errorf("cycle observation incomplete")
	}
	if envelope.Input.ReviewedSession != nil && !observation.RiskEntry.ReviewedOpen {
		return nil, fmt.Errorf("decision and risk used different opening evidence")
	}
	account := observation.Account
	nativeRun := observation.Schema == cycleInputsRunSchema || observation.Schema == cycleInputsRunOpeningSchema
	if nativeRun && !validPositionRunID(account.PositionRunID) || !nativeRun && account.PositionRunID != "" {
		return nil, fmt.Errorf("cycle native runtime identity or schema unavailable")
	}
	if (observation.Schema == cycleInputsOpeningSchema || observation.Schema == cycleInputsRunOpeningSchema) != (account.OpeningID != "") || account.OpeningID != "" && !decisionValidHash(account.OpeningID) {
		return nil, fmt.Errorf("opening capture identity or cycle-input version unavailable")
	}
	if account.Issue != "" || len(account.Snapshot.Positions) > 4096 || len(account.Ledger) > 4096 || account.Ledger == nil || account.PositionEpoch == 0 ||
		account.StartedAt.IsZero() || account.CompletedAt.IsZero() || account.CompletedAt.Before(account.StartedAt) || account.CompletedAt.After(observation.DecisionAt) || account.Snapshot.RetrievedAt.After(account.CompletedAt) {
		return nil, fmt.Errorf("account observation unavailable or outside decision clocks")
	}
	if err := account.Snapshot.Validate(observation.ConsumedAt); err != nil {
		return nil, err
	}
	if account.Snapshot.Valuation != "broker_market" && account.Snapshot.Valuation != "entry_cost" {
		return nil, fmt.Errorf("account valuation source unknown")
	}
	positions := map[string]int{}
	averages := map[string]float64{}
	for _, p := range account.Snapshot.Positions {
		local, ok := account.Ledger[p.Ticker]
		if !ok || local.Quantity != p.Qty || math.Abs(local.Average-p.AvgPrice) > .01 {
			return nil, fmt.Errorf("account and observed local ledger differ")
		}
		positions[p.Ticker] = p.Qty
		averages[p.Ticker] = p.AvgPrice
	}
	for ticker, p := range account.Ledger {
		if p.Quantity != 0 && positions[ticker] != p.Quantity {
			return nil, fmt.Errorf("local position absent from account observation")
		}
	}
	if !reflect.DeepEqual(positions, envelope.Input.State.Positions) || !reflect.DeepEqual(averages, envelope.Input.State.Average) || account.Snapshot.Equity != envelope.Input.Equity {
		return nil, fmt.Errorf("decision consumed different account values")
	}
	parsed, err := executionprofile.Parse(profile)
	if err != nil {
		return nil, err
	}
	var document struct {
		Components []struct{ Name, Artifact string }
	}
	if json.Unmarshal(parsed.Artifact(), &document) != nil {
		return nil, fmt.Errorf("cycle source profile unavailable")
	}
	var configuration struct {
		Risk  risk.Config
		Costs execution.CostModel
	}
	found := false
	for _, component := range document.Components {
		if component.Name == "configuration" {
			found = json.Unmarshal([]byte(component.Artifact), &configuration) == nil
		}
	}
	if !found || !reflect.DeepEqual(configuration.Risk, observation.RiskUpdate.Config) || !reflect.DeepEqual(configuration.Risk, observation.RiskEntry.Config) || configuration.Costs != observation.Reservations.Costs {
		return nil, fmt.Errorf("consumed risk or reservation configuration differs from profile")
	}
	if err := risk.VerifyUpdateObservation(observation.RiskUpdate); err != nil {
		return nil, err
	}
	if err := risk.VerifyEntryObservation(observation.RiskEntry); err != nil {
		return nil, err
	}
	// Preserve both clocks; do not certify a gate that expired during model work.
	currentEntry := observation.RiskEntry
	currentEntry.At = observation.ConsumedAt
	if err := risk.VerifyEntryObservation(currentEntry); err != nil {
		return nil, fmt.Errorf("risk entry predicate expired before decision capture")
	}
	if !observation.RiskUpdate.At.Equal(observation.DecisionAt) || !observation.RiskEntry.At.Equal(observation.DecisionAt) || observation.RiskUpdate.Equity != account.Snapshot.Equity || !risk.EqualObservedState(observation.RiskUpdate.After, observation.RiskEntry.State) {
		return nil, fmt.Errorf("risk observation is not the consumed equity episode")
	}
	if observation.CheckpointStatus != "PERSISTED" && observation.CheckpointStatus != "NOT_CONFIGURED" {
		return nil, fmt.Errorf("risk checkpoint not retained")
	}
	reserve, err := reservationValue(observation.Reservations)
	if err != nil || reserve != observation.Reservations.Value {
		return nil, fmt.Errorf("working-order reservation differs from native calculation")
	}
	leverage := configuration.Risk.ShortLeverage
	if leverage < 1 {
		leverage = 1
	}
	if observation.ShortLeverage != leverage || observation.Reservations.Leverage != leverage || len(observation.ShortPrices) > 4096 {
		return nil, fmt.Errorf("short collateral inputs differ from risk configuration")
	}
	notional, margin := broker.ShortCollateral(account.Snapshot.Positions, observation.ShortPrices, observation.ShortLeverage)
	spendable := account.Snapshot.Spendable(reserve, notional, margin)
	if notional != observation.ShortNotional || margin != observation.ShortMargin || spendable != observation.Spendable || spendable != envelope.Input.Free {
		return nil, fmt.Errorf("decision cash differs from account and collateral calculation")
	}
	result := &cycleInputsBinding{DecisionArgumentAt: observation.DecisionAt, InputsCapturedAt: observation.ConsumedAt, Status: "VERIFIED_PREDECISION_INPUTS", ObservationID: envelope.Input.CycleInputsID, AccountSnapshotID: cycleValueID(account.Snapshot),
		RiskUpdateID: cycleValueID(observation.RiskUpdate), RiskEntryID: cycleValueID(observation.RiskEntry), BrokerValuationVerified: account.Snapshot.Valuation == "broker_market",
		ReconciledPositions: len(positions), RiskEntryAllowed: observation.RiskEntry.Result.Allow, CheckpointStatus: observation.CheckpointStatus, SpendableRub: spendable,
		Scope: "account_position_match_reservation_equity_risk_update_entry_and_received_quote_timing_only"}
	for _, wire := range envelope.Input.Quotes {
		q, err := wire.restore()
		if err != nil {
			return nil, err
		}
		if q.EntryMarket == nil {
			result.MissingQuoteTimings++
			continue
		}
		if err := q.EntryMarket.ValidateFreshness(observation.ConsumedAt); err != nil {
			if q.EntryDataIssue == "" {
				return nil, err
			}
			continue
		}
		result.FreshQuoteTimings++
	}
	return result, nil
}
