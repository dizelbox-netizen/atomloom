package evidence

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"tradertip/internal/strictjson"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Inspection verifies local bytes and protocol continuity, not broker
// authenticity, historical balances, economic completeness or profitability.
type Inspection struct {
	Version                int            `json:"version"`
	ManifestSHA256         string         `json:"manifestSHA256"`
	Status                 string         `json:"status"`
	Environment            string         `json:"environment"`
	From                   time.Time      `json:"from"`
	To                     time.Time      `json:"to"`
	Documents              int            `json:"documents"`
	OperationPages         int            `json:"operationPages"`
	Operations             int            `json:"operations"`
	TradeRecords           int            `json:"tradeRecords"`
	CashTransferReferences int            `json:"cashTransferReferences,omitempty"`
	MissingTradeFees       int            `json:"missingTradeFees"`
	Types                  map[string]int `json:"types"`
	States                 map[string]int `json:"states"`
	Issues                 []string       `json:"issues"`
	AccountingBlockers     []string       `json:"accountingBlockers"`
	MayClearHolds          bool           `json:"mayClearHolds"`
	HistoricalBalances     bool           `json:"historicalBalancesVerified"`
	BrokerAuthenticated    bool           `json:"brokerAuthenticated"`
	AccountSHA256          string         `json:"accountSHA256"`
}

func readRegular(path string, limit int64) ([]byte, error) {
	s, err := os.Lstat(path)
	if err != nil || !s.Mode().IsRegular() || s.Size() > limit {
		return nil, fmt.Errorf("evidence file missing, nonregular or over budget")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open evidence file")
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(s, actual) {
		return nil, fmt.Errorf("evidence file changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, fmt.Errorf("cannot read bounded evidence file")
	}
	return raw, nil
}

func validTime(t *timestamppb.Timestamp) bool { return t != nil && t.CheckValid() == nil }
func validMoney(m *pb.MoneyValue) bool {
	return m != nil && m.Currency != "" && m.Nano > -1_000_000_000 && m.Nano < 1_000_000_000 &&
		!(m.Units > 0 && m.Nano < 0) && !(m.Units < 0 && m.Nano > 0)
}

// The Sandbox API emits {} for inapplicable or unavailable MoneyValue fields.
// This carries no currency and is not evidence of a zero monetary amount.
// Nonzero numbers without a currency remain malformed.
func unavailableMoney(m *pb.MoneyValue) bool {
	return m == nil || (m.Currency == "" && m.Units == 0 && m.Nano == 0)
}

// SandboxDepositReference recognizes the transfer receipt placed in TradesInfo
// by Sandbox for a RUB balance top-up. The nested row repeats the operation's
// identity and carries no execution amounts.
func SandboxDepositReference(environment string, op *pb.OperationItem) bool {
	if environment != "SANDBOX" || op == nil || op.Type != pb.OperationType_OPERATION_TYPE_INPUT ||
		op.State != pb.OperationState_OPERATION_STATE_EXECUTED || op.Figi != "RUB000UTSTOM" ||
		op.Id == "" || !validTime(op.Date) || !validMoney(op.Payment) || !strings.EqualFold(op.Payment.Currency, "rub") ||
		(op.Payment.Units <= 0 && op.Payment.Nano <= 0) || op.Quantity != 0 || op.QuantityRest != 0 || op.QuantityDone != 0 ||
		!unavailableMoney(op.Price) || !unavailableMoney(op.Commission) {
		return false
	}
	records := op.GetTradesInfo().GetTrades()
	if len(records) != 1 || records[0] == nil {
		return false
	}
	ref := records[0]
	return ref.Num == op.Id && validTime(ref.Date) && ref.Date.AsTime().Equal(op.Date.AsTime()) &&
		ref.Quantity == 0 && unavailableMoney(ref.Price) && unavailableMoney(ref.Yield) &&
		ref.YieldRelative.GetUnits() == 0 && ref.YieldRelative.GetNano() == 0
}

// Inspect never guesses cash flows from mutable operation IDs or fees. It can
// inspect a partial capture and preserves the reason further accounting blocks.
func Inspect(path string) (Inspection, error) {
	return inspect(path, nil)
}

// Observation contains the exact locally verified bytes used by Inspection.
// It does not attest authenticity, final fees or historical boundary balances.
type Observation struct {
	Inspection Inspection
	Documents  []ObservedDocument
}

type ObservedDocument struct {
	Reference DocumentRef
	Body      json.RawMessage
}

func Load(path string) (Observation, error) {
	out := Observation{Documents: []ObservedDocument{}}
	r, err := inspect(path, func(ref DocumentRef, body []byte) {
		out.Documents = append(out.Documents, ObservedDocument{Reference: ref, Body: append(json.RawMessage(nil), body...)})
	})
	if err != nil {
		return Observation{}, err
	}
	out.Inspection = r
	return out, nil
}

func inspect(path string, visit func(DocumentRef, []byte)) (Inspection, error) {
	r := Inspection{Version: 1, Types: map[string]int{}, States: map[string]int{}, Issues: []string{},
		AccountingBlockers: []string{"historical_boundary_balances_missing", "snapshots_not_atomic", "fees_not_final", "order_operation_mapping_unverified", "cash_flow_semantics_unverified", "local_files_not_broker_authenticated"}}
	if filepath.Base(filepath.Dir(path)) != "captures" {
		return r, fmt.Errorf("manifest must be in a captures directory")
	}
	raw, err := readRegular(path, 1<<20)
	if err != nil {
		return r, err
	}
	if err := strictjson.Check(raw); err != nil {
		return r, err
	}
	var m Manifest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&m) != nil {
		return r, fmt.Errorf("invalid manifest schema")
	}
	c := m.Capture
	if c.Version != 1 || len(m.Documents) > 24 || len(c.Documents) != 0 || c.StartedAt.IsZero() || c.FinishedAt.Before(c.StartedAt) || m.MayClearHolds || c.FeesFinal || c.AtomicSnapshot {
		return r, fmt.Errorf("invalid capture metadata or unsupported certification")
	}
	r.ManifestSHA256, r.Environment, r.From, r.To = digest(raw), c.Environment, c.From, c.To
	r.AccountSHA256 = digest([]byte(c.AccountID))
	issues := map[string]bool{}
	issue := func(s string) {
		if !issues[s] {
			r.Issues = append(r.Issues, s)
			issues[s] = true
		}
	}
	if c.AccountID == "" || (c.Environment != "SANDBOX" && c.Environment != "LIVE_READ_ONLY") {
		issue("account_or_environment_missing")
	}
	if c.From.IsZero() || !c.To.After(c.From) || c.To.Sub(c.From) > 31*24*time.Hour || c.To.After(c.StartedAt.Add(time.Second)) {
		issue("invalid_capture_period")
	}
	if (c.Complete && c.Failure != "") || (!c.Complete && c.Failure == "") {
		issue("inconsistent_completion_metadata")
	}
	stage, total, cursor := 0, 0, ""
	seenCursors, seenIDs := map[string]bool{"": true}, map[string]bool{}
	previous := c.StartedAt
	for _, doc := range m.Documents {
		hash, err := hex.DecodeString(doc.SHA256)
		if err != nil || len(hash) != 32 || hex.EncodeToString(hash) != doc.SHA256 || doc.Bytes < 0 || doc.Bytes > 8<<20 {
			return r, fmt.Errorf("invalid object reference")
		}
		total += doc.Bytes
		if total > 64<<20 {
			return r, fmt.Errorf("capture byte budget exceeded")
		}
		body, err := readRegular(filepath.Join(filepath.Dir(filepath.Dir(path)), "objects", doc.SHA256+".json"), 8<<20)
		if err != nil {
			return r, err
		}
		if len(body) != doc.Bytes || digest(body) != doc.SHA256 {
			return r, fmt.Errorf("object integrity mismatch")
		}
		if visit != nil {
			visit(doc, body)
		}
		r.Documents++
		if doc.RequestedAt.Before(previous) || doc.ReceivedAt.Before(doc.RequestedAt) || doc.ReceivedAt.After(c.FinishedAt) {
			issue("nonsequential_observation_times")
		}
		previous = doc.ReceivedAt
		switch doc.Kind {
		case "portfolio_before", "portfolio_after":
			want := 0
			if doc.Kind == "portfolio_after" {
				want = 3
			}
			if stage != want {
				issue("snapshot_or_page_sequence_invalid")
			}
			stage = want + 1
			var req pb.PortfolioRequest
			var res pb.PortfolioResponse
			if protojson.Unmarshal(doc.Request, &req) != nil || protojson.Unmarshal(body, &res) != nil {
				issue("portfolio_schema_invalid")
				continue
			}
			if req.AccountId != c.AccountID || res.AccountId != c.AccountID || req.Currency == nil || req.GetCurrency() != pb.PortfolioRequest_RUB {
				issue("portfolio_account_or_currency_mismatch")
			}
		case "positions_before", "positions_after":
			want := 1
			if doc.Kind == "positions_after" {
				want = 4
			}
			if stage != want {
				issue("snapshot_or_page_sequence_invalid")
			}
			stage = want + 1
			var req pb.PositionsRequest
			var res pb.PositionsResponse
			if protojson.Unmarshal(doc.Request, &req) != nil || protojson.Unmarshal(body, &res) != nil {
				issue("positions_schema_invalid")
				continue
			}
			if req.AccountId != c.AccountID || (res.AccountId != "" && res.AccountId != c.AccountID) || res.LimitsLoadingInProgress {
				issue("positions_unverified")
			}
		case "operations":
			r.OperationPages++
			if stage != 2 || r.OperationPages > 20 {
				issue("snapshot_or_page_sequence_invalid")
			}
			var req pb.GetOperationsByCursorRequest
			var res pb.GetOperationsByCursorResponse
			if protojson.Unmarshal(doc.Request, &req) != nil || protojson.Unmarshal(body, &res) != nil {
				issue("operations_schema_invalid")
				continue
			}
			if req.AccountId != c.AccountID || req.InstrumentId != nil || len(req.OperationTypes) != 0 || req.State != nil || req.GetWithoutCommissions() || req.GetWithoutTrades() || req.GetWithoutOvernights() {
				issue("history_request_filtered_or_wrong_account")
			}
			if !validTime(req.From) || !validTime(req.To) || !req.From.AsTime().Equal(c.From) || !req.To.AsTime().Equal(c.To) {
				issue("history_period_mismatch")
			}
			if req.GetCursor() != cursor || req.GetLimit() != 500 || len(res.Items) > 500 {
				issue("page_request_mismatch")
			}
			for _, op := range res.Items {
				if op == nil {
					issue("nil_operation")
					continue
				}
				r.Operations++
				r.Types[op.Type.String()]++
				r.States[op.State.String()]++
				if op.Id == "" || seenIDs[op.Id] || op.BrokerAccountId != c.AccountID {
					issue("invalid_or_duplicate_operation_identity")
				}
				seenIDs[op.Id] = true
				if !validTime(op.Date) || op.Date.AsTime().Before(c.From) || op.Date.AsTime().After(c.To) {
					issue("operation_time_invalid")
				}
				if _, ok := pb.OperationType_name[int32(op.Type)]; !ok || op.Type == pb.OperationType_OPERATION_TYPE_UNSPECIFIED {
					issue("unknown_operation_type")
				}
				if _, ok := pb.OperationState_name[int32(op.State)]; !ok || op.State == pb.OperationState_OPERATION_STATE_UNSPECIFIED {
					issue("unknown_operation_state")
				}
				for _, money := range []*pb.MoneyValue{op.Payment, op.Price, op.Commission} {
					if !unavailableMoney(money) && !validMoney(money) {
						issue("invalid_operation_money")
					}
				}
				trade := op.Type == pb.OperationType_OPERATION_TYPE_BUY || op.Type == pb.OperationType_OPERATION_TYPE_SELL || op.Type == pb.OperationType_OPERATION_TYPE_BUY_CARD
				if trade && op.State == pb.OperationState_OPERATION_STATE_EXECUTED {
					if !validMoney(op.Commission) {
						r.MissingTradeFees++
					}
					if !validMoney(op.Payment) || !validMoney(op.Price) || op.TradesInfo == nil || len(op.TradesInfo.Trades) == 0 {
						issue("executed_trade_details_missing")
					}
				}
				if SandboxDepositReference(c.Environment, op) {
					r.CashTransferReferences++
					continue
				}
				for _, fill := range op.GetTradesInfo().GetTrades() {
					r.TradeRecords++
					if fill == nil || fill.Num == "" || fill.Quantity <= 0 || !validTime(fill.Date) || !validMoney(fill.Price) {
						issue("invalid_trade_record")
					}
				}
			}
			if res.HasNext {
				if res.NextCursor == "" || seenCursors[res.NextCursor] {
					issue("pagination_did_not_advance")
				}
				cursor = res.NextCursor
				seenCursors[cursor] = true
			} else {
				stage = 3
			}
		default:
			issue("unknown_document_kind")
		}
	}
	if c.Complete && stage != 5 {
		issue("complete_capture_missing_documents")
	}
	if r.MissingTradeFees > 0 {
		r.AccountingBlockers = append(r.AccountingBlockers, "trade_commission_missing")
	}
	if !c.Complete {
		r.Status = "INCOMPLETE"
		r.AccountingBlockers = append(r.AccountingBlockers, "capture_incomplete")
	} else {
		r.Status = "OBSERVATION_COMPLETE"
	}
	if len(r.Issues) > 0 {
		r.Status = "INCONSISTENT"
		r.AccountingBlockers = append(r.AccountingBlockers, "observation_inconsistent")
	}
	return r, nil
}
