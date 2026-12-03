package reconciliation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"tradertip/internal/evidence"
	"tradertip/internal/filljournal"
)

// Links address exact records within one retained observation. Operation IDs
// are not order IDs and are never joined by ticker, price or nearby timestamps.
// Instrument aliases are supplied comparison inputs, not an attested registry.
type SourceBindings struct {
	Version        int               `json:"version"`
	ManifestSHA256 string            `json:"manifestSHA256"`
	Links          []SourceLink      `json:"links"`
	Instruments    map[string]string `json:"instruments"`
}

type SourceLink struct {
	ExportID       string `json:"exportId"`
	DocumentSHA256 string `json:"documentSHA256"`
	OperationID    string `json:"operationId"`
	TradeNumber    string `json:"tradeNumber,omitempty"`
}

type SourceReport struct {
	ProjectionScope         string              `json:"projectionScope"` // monetary operation records, not historical boundary balances
	Version                 int                 `json:"version"`
	Status                  string              `json:"status"`
	ReadOnly                bool                `json:"readOnly"`
	MayClearHolds           bool                `json:"mayClearHolds"`
	SourceProjectionMatched bool                `json:"sourceProjectionMatched"`
	NativeProjectionMatched bool                `json:"nativeProjectionMatched"`
	Capture                 evidence.Inspection `json:"capture"`
	FillJournalSHA256       string              `json:"fillJournalSHA256,omitempty"`
	FillJournalBytes        int64               `json:"fillJournalBytes"`
	NativeOrders            int                 `json:"nativeOrders"`
	UncomparedNativeOrders  int                 `json:"uncomparedNativeOrders"`
	LegacyFillRecords       int                 `json:"legacyFillRecords"`
	ObservedOperations      int                 `json:"observedOperations"`
	ObservedFills           int                 `json:"observedFills"`
	ComparedOperations      int                 `json:"comparedOperations"`
	Differences             []Difference        `json:"differences"`
	Blockers                []string            `json:"blockers"`
	Arithmetic              Report              `json:"-"`
}

type observedOperation struct {
	document      string
	op            *pb.OperationItem
	used          map[string]bool
	cashReference bool
}

// CheckSources verifies locally retained bytes and exact monetary projections.
// It is an isolated reader: no brokerage calls, checkpoint writes, repairs,
// hold releases or final-fee certification can be reached from here.
func CheckSources(ctx context.Context, x Export, capturePath, fillsPath string, bindings SourceBindings) (SourceReport, error) {
	r := SourceReport{ProjectionScope: "operation_records_only", Version: 1, Status: "REQUIRES_RECONCILIATION", ReadOnly: true, Differences: []Difference{}, Blockers: []string{}}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if bindings.Version != 1 || len(bindings.Links) > 200000 || len(bindings.Instruments) > 10000 {
		return r, fmt.Errorf("invalid bounded source binding schema")
	}
	var err error
	r.Arithmetic, err = Check(x)
	if err != nil {
		return r, err
	}
	observation, err := evidence.Load(capturePath)
	if err != nil {
		return r, err
	}
	r.Capture = observation.Inspection
	if bindings.ManifestSHA256 != r.Capture.ManifestSHA256 {
		return r, fmt.Errorf("source manifest binding mismatch")
	}
	accountHash := sha256.Sum256([]byte(x.Account))
	if hex.EncodeToString(accountHash[:]) != r.Capture.AccountSHA256 {
		return r, fmt.Errorf("export and captured account differ")
	}
	if !x.Opening.At.Equal(r.Capture.From) || !x.Closing.At.Equal(r.Capture.To) {
		return r, fmt.Errorf("export and captured history intervals differ")
	}
	block := map[string]bool{}
	add := func(s string) { block[s] = true }
	for _, s := range r.Arithmetic.Blockers {
		add("arithmetic:" + s)
	}
	for _, s := range r.Capture.AccountingBlockers {
		add(s)
	}
	add("native_journal_not_financial_checkpoint")
	if x.FeesFinal {
		add("export_final_fees_not_attested_by_capture")
	}
	if x.CoverageComplete {
		add("export_economic_coverage_not_attested_by_capture")
	}
	diff := func(kind, ref, expected, observed string) {
		r.Differences = append(r.Differences, Difference{Kind: kind, Reference: ref, Expected: expected, Observed: observed})
	}
	sourceOK := r.Capture.Status == "OBSERVATION_COMPLETE"
	if !sourceOK {
		add("capture_not_complete_and_consistent")
	}
	rawOps := map[string]*observedOperation{}
	pages := map[string]bool{}
	for _, doc := range observation.Documents {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if doc.Reference.Kind != "operations" {
			continue
		}
		pages[doc.Reference.SHA256] = true
		var page pb.GetOperationsByCursorResponse
		if err := protojson.Unmarshal(doc.Body, &page); err != nil {
			return r, fmt.Errorf("invalid retained operations page")
		}
		for _, op := range page.Items {
			if op == nil || op.Id == "" || rawOps[op.Id] != nil {
				sourceOK = false
				add("source_operation_identity_invalid")
				continue
			}
			cashReference := evidence.SandboxDepositReference(r.Capture.Environment, op)
			rawOps[op.Id] = &observedOperation{document: doc.Reference.SHA256, op: op, used: map[string]bool{}, cashReference: cashReference}
			r.ObservedOperations++
			if !cashReference {
				r.ObservedFills += len(op.GetTradesInfo().GetTrades())
			}
		}
	}
	declared := map[string]bool{}
	for _, hash := range x.SourceSHA256 {
		if declared[hash] || !pages[hash] {
			sourceOK = false
			add("export_source_page_set_mismatch")
		}
		declared[hash] = true
	}
	for hash := range pages {
		if !declared[hash] {
			sourceOK = false
			add("export_source_page_set_mismatch")
		}
	}
	links := map[string]SourceLink{}
	for _, link := range bindings.Links {
		if link.ExportID == "" || links[link.ExportID].ExportID != "" {
			return r, fmt.Errorf("duplicate or empty export source link")
		}
		links[link.ExportID] = link
	}
	// A source operation ID is not an exchange order ID. Several projected
	// orders can share one operation; its aggregate fee then remains unallocated.
	operationOrders := map[string]map[string]bool{}
	for _, op := range x.Operations {
		if op.Kind != "BUY" && op.Kind != "SELL" {
			continue
		}
		if link, ok := links[op.ID]; ok {
			if operationOrders[link.OperationID] == nil {
				operationOrders[link.OperationID] = map[string]bool{}
			}
			operationOrders[link.OperationID][op.OrderID] = true
		}
	}
	for _, op := range x.Operations {
		link, ok := links[op.ID]
		if !ok {
			sourceOK = false
			add("export_operation_source_link_missing:" + op.ID)
			continue
		}
		delete(links, op.ID)
		source := rawOps[link.OperationID]
		if source == nil || source.document != link.DocumentSHA256 {
			sourceOK = false
			add("source_operation_reference_invalid:" + op.ID)
			continue
		}
		if source.used[link.TradeNumber] {
			sourceOK = false
			add("source_record_used_more_than_once:" + op.ID)
			continue
		}
		source.used[link.TradeNumber] = true
		problem := compareSourceOperation(op, link, source.op, operationOrders)
		if problem != "" {
			sourceOK = false
			diff("source_operation", op.ID, "exact retained monetary record", problem)
		} else {
			r.ComparedOperations++
		}
	}
	if len(links) != 0 {
		sourceOK = false
		add("source_links_without_export_operations")
	}
	for id, source := range rawOps {
		op := source.op
		if len(op.ChildOperations) != 0 {
			sourceOK = false
			add("source_child_operations_unresolved:" + id)
		}
		if op.State == pb.OperationState_OPERATION_STATE_CANCELED {
			continue
		}
		if op.State != pb.OperationState_OPERATION_STATE_EXECUTED {
			sourceOK = false
			add("source_operation_state_unresolved:" + id)
			continue
		}
		kind := sourceKind(op.Type)
		if kind == "" {
			sourceOK = false
			add("unsupported_source_operation:" + id)
			continue
		}
		if kind == "BUY" || kind == "SELL" {
			if issue := validateSourceTrade(op); issue != "" {
				sourceOK = false
				add(issue + ":" + id)
			}
			for _, fill := range op.GetTradesInfo().GetTrades() {
				if fill == nil || !source.used[fill.Num] {
					sourceOK = false
					add("source_fill_not_projected:" + id)
				}
			}
		} else {
			if len(op.GetTradesInfo().GetTrades()) != 0 && !source.cashReference {
				sourceOK = false
				add("source_cash_nested_trades_unresolved:" + id)
			}
			if !source.used[""] {
				sourceOK = false
				add("source_cash_flow_not_projected:" + id)
			}
		}
	}
	r.SourceProjectionMatched = sourceOK
	journal, err := filljournal.Read(ctx, fillsPath)
	if err != nil {
		return r, err
	}
	r.FillJournalSHA256, r.FillJournalBytes = journal.SourceSHA256, journal.SourceBytes
	r.NativeOrders, r.LegacyFillRecords = len(journal.Orders), journal.LegacyRecords
	nativeOK := journal.Available && journal.LegacyRecords == 0
	if !journal.Available {
		add("native_fill_journal_missing")
	}
	if journal.LegacyRecords != 0 {
		add("native_unattributed_fills")
	}
	if len(journal.Orders) > 0 {
		add("local_instrument_aliases_not_attested")
	}
	compared := map[string]bool{}
	for _, local := range x.LocalOrders {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		row, ok := journal.Orders[local.OrderID]
		if !ok {
			nativeOK = false
			add("native_order_missing:" + local.OrderID)
			continue
		}
		compared[local.OrderID] = true
		if !row.CoverageComplete || row.Overfilled {
			nativeOK = false
			add("native_order_coverage_unresolved:" + local.OrderID)
		}
		if !row.FeesConfirmed {
			nativeOK = false
			add("native_order_fees_unverified:" + local.OrderID)
		}
		if row.HasFeeAdjustments {
			nativeOK = false
			add("native_fee_adjustments_require_allocation_review:" + local.OrderID)
		}
		instrument, ok := bindings.Instruments[row.Ticker]
		if !ok || instrument == "" || instrument != local.Instrument || (row.Buy && local.Side != "BUY") || (!row.Buy && local.Side != "SELL") || int64(row.CumulativeShares) != local.Quantity {
			nativeOK = false
			diff("native_execution", local.OrderID, "native quantity, side and supplied instrument alias", "normalized local execution differs")
		}
		for _, item := range []struct{ kind, actual, declared string }{
			{"native_notional", strconv.FormatFloat(row.CumulativeNotional, 'f', -1, 64), local.Notional},
			{"native_fee", strconv.FormatFloat(row.CumulativeCommission, 'f', -1, 64), local.Fee},
		} {
			actual, ae := money(item.actual)
			declared, de := money(item.declared)
			if ae != nil || de != nil {
				nativeOK = false
				add("native_money_precision_requires_review:" + local.OrderID)
				continue
			}
			if actual.Cmp(declared) != 0 {
				nativeOK = false
				diff(item.kind, local.OrderID, item.actual, item.declared)
			}
		}
	}
	for id := range journal.Orders {
		if !compared[id] {
			nativeOK = false
			r.UncomparedNativeOrders++
			add("native_order_not_scoped_for_comparison:" + id)
		}
	}
	r.NativeProjectionMatched = nativeOK
	for s := range block {
		r.Blockers = append(r.Blockers, s)
	}
	sort.Strings(r.Blockers)
	sort.Slice(r.Differences, func(i, j int) bool {
		a, b := r.Differences[i], r.Differences[j]
		if a.Kind == b.Kind {
			return a.Reference < b.Reference
		}
		return a.Kind < b.Kind
	})
	return r, nil
}

func sourceKind(t pb.OperationType) string {
	switch t {
	case pb.OperationType_OPERATION_TYPE_BUY:
		return "BUY"
	case pb.OperationType_OPERATION_TYPE_SELL:
		return "SELL"
	case pb.OperationType_OPERATION_TYPE_BROKER_FEE, pb.OperationType_OPERATION_TYPE_SERVICE_FEE:
		return "FEE"
	case pb.OperationType_OPERATION_TYPE_INPUT:
		return "DEPOSIT"
	case pb.OperationType_OPERATION_TYPE_OUTPUT:
		return "WITHDRAWAL"
	case pb.OperationType_OPERATION_TYPE_DIVIDEND:
		return "DIVIDEND"
	case pb.OperationType_OPERATION_TYPE_TAX, pb.OperationType_OPERATION_TYPE_DIVIDEND_TAX:
		return "TAX"
	default:
		return ""
	}
}

func sourceMoney(v *pb.MoneyValue) (*big.Rat, error) {
	if v == nil || strings.ToUpper(v.Currency) != "RUB" || v.Nano <= -1_000_000_000 || v.Nano >= 1_000_000_000 || v.Units > 0 && v.Nano < 0 || v.Units < 0 && v.Nano > 0 {
		return nil, fmt.Errorf("invalid source RUB money")
	}
	n := new(big.Int).Mul(big.NewInt(v.Units), big.NewInt(1_000_000_000))
	n.Add(n, big.NewInt(int64(v.Nano)))
	return new(big.Rat).SetFrac(n, big.NewInt(1_000_000_000)), nil
}

func compareSourceOperation(op Operation, link SourceLink, source *pb.OperationItem, orders map[string]map[string]bool) string {
	if source.State != pb.OperationState_OPERATION_STATE_EXECUTED || sourceKind(source.Type) != op.Kind {
		return "source kind/state differs"
	}
	if op.Kind == "BUY" || op.Kind == "SELL" {
		if link.TradeNumber == "" || op.Instrument == "" || source.InstrumentUid != op.Instrument {
			return "source instrument or trade reference differs"
		}
		var matched *pb.OperationItemTrade
		for _, fill := range source.GetTradesInfo().GetTrades() {
			if fill != nil && fill.Num == link.TradeNumber {
				if matched != nil {
					return "ambiguous source trade number"
				}
				matched = fill
			}
		}
		if matched == nil || matched.Date == nil || matched.Date.CheckValid() != nil || !matched.Date.AsTime().Equal(op.At) || matched.Quantity != op.Quantity {
			return "source fill quantity/time differs"
		}
		price, err := sourceMoney(matched.Price)
		if err != nil {
			return "source fill price invalid"
		}
		declared, err := money(op.Price)
		if err != nil || declared.Cmp(price) != 0 {
			return "source fill price differs"
		}
		// Check already verifies signed quantity*price against CashDelta. The
		// source operation's payment is checked separately over every fill.
		return ""
	}
	if link.TradeNumber != "" || source.Date == nil || source.Date.CheckValid() != nil || !source.Date.AsTime().Equal(op.At) {
		return "source cash operation time/reference differs"
	}
	amount, err := sourceMoney(source.Payment)
	if err != nil {
		return "source cash payment invalid"
	}
	declared, err := money(op.CashDelta)
	if err != nil || declared.Cmp(amount) != 0 {
		return "source cash payment differs"
	}
	if op.Kind == "FEE" && op.OrderID != "" {
		if source.ParentOperationId == "" || len(orders[source.ParentOperationId]) != 1 || !orders[source.ParentOperationId][op.OrderID] {
			return "source fee parent does not identify the projected trade operation"
		}
	} else if op.OrderID != "" {
		return "cash operation has an unsupported order association"
	}
	return ""
}

func validateSourceTrade(op *pb.OperationItem) string {
	if op.InstrumentUid == "" || len(op.GetTradesInfo().GetTrades()) == 0 {
		return "source_trade_details_missing"
	}
	notional := new(big.Rat)
	seen := map[string]bool{}
	var quantity int64
	for _, fill := range op.GetTradesInfo().GetTrades() {
		if fill == nil || fill.Num == "" || seen[fill.Num] || fill.Quantity <= 0 {
			return "source_trade_identity_or_quantity_invalid"
		}
		seen[fill.Num] = true
		var err error
		quantity, err = addQuantity(quantity, fill.Quantity)
		if err != nil {
			return "source_trade_quantity_overflow"
		}
		price, err := sourceMoney(fill.Price)
		if err != nil || price.Sign() <= 0 {
			return "source_trade_price_invalid"
		}
		notional.Add(notional, new(big.Rat).Mul(price, new(big.Rat).SetInt64(fill.Quantity)))
	}
	if op.QuantityDone != quantity || op.QuantityRest < 0 || op.Quantity <= 0 || op.QuantityDone > op.Quantity || op.QuantityRest != op.Quantity-op.QuantityDone {
		return "source_trade_quantity_totals_unverified"
	}
	if sourceKind(op.Type) == "BUY" {
		notional.Neg(notional)
	}
	payment, err := sourceMoney(op.Payment)
	if err != nil || payment.Cmp(notional) != 0 {
		return "source_trade_payment_semantics_unresolved"
	}
	return ""
}
