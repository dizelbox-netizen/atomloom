package portfoliorelease

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/encoding/protojson"
	"tradertip/internal/broker"
	"tradertip/internal/filljournal"
	"tradertip/internal/risk"
	"tradertip/internal/strictjson"
)

// AttachEntryOrders validates an archive of terminal BUY states from
// GetSandboxOrderState. The independent reviewer attests admission coverage.
// A cancelled order with zero fills still consumes a slot on its creation day.
func (e *PortfolioEvaluation) AttachEntryOrders(raw []byte) error {
	var docs []broker.EvidenceDocument
	if len(raw) == 0 || len(raw) > PortfolioEvaluationMaxBytes || decodePortfolio(raw, &docs) != nil || len(docs) == 0 {
		return fmt.Errorf("нужен архив состояний принятых заявок Sandbox")
	}
	draft := *e
	draft.EntryOrders = docs
	if _, err := draft.entryOrderCounts(); err != nil {
		return err
	}
	e.EntryOrders = docs
	return nil
}

func (e PortfolioEvaluation) entryOrderCounts() (map[string]int, error) {
	if e.Schema != PortfolioEvaluationSchema || len(e.EntryOrders) == 0 || len(e.EntryOrders) > 200000 {
		return nil, fmt.Errorf("нужен архив состояний принятых заявок Sandbox")
	}
	orders := make(map[string]*pb.OrderState, len(e.EntryOrders))
	daily := make(map[string]int)
	first, last := e.Ledger.Opening.At, e.Ledger.Closing.At
	for _, doc := range e.EntryOrders {
		var request pb.GetOrderStateRequest
		var state pb.OrderState
		if doc.Kind != pb.SandboxService_GetSandboxOrderState_FullMethodName || doc.RequestedAt.Before(last) ||
			doc.ReceivedAt.Before(doc.RequestedAt) ||
			strictjson.Check(doc.Request) != nil || strictjson.Check(doc.Response) != nil ||
			protojson.Unmarshal(doc.Request, &request) != nil || protojson.Unmarshal(doc.Response, &state) != nil ||
			request.AccountId != e.Ledger.Account ||
			request.GetOrderIdType() != pb.OrderIdType_ORDER_ID_TYPE_UNSPECIFIED && request.GetOrderIdType() != pb.OrderIdType_ORDER_ID_TYPE_EXCHANGE ||
			request.OrderId != state.OrderId || strings.TrimSpace(state.OrderId) == "" || strings.TrimSpace(state.OrderId) != state.OrderId ||
			state.OrderDate == nil || state.OrderDate.CheckValid() != nil || state.Direction != pb.OrderDirection_ORDER_DIRECTION_BUY ||
			state.GetFigi() == "" && state.GetInstrumentUid() == "" || state.LotsRequested <= 0 ||
			state.LotsExecuted < 0 || !terminalAdmittedBuy(&state) {
			return nil, fmt.Errorf("состояние принятой покупки не связано со счётом, поручением или периодом Sandbox")
		}
		at := state.OrderDate.AsTime()
		if _, exists := orders[state.OrderId]; exists || at.Before(first) || !at.Before(last) {
			return nil, fmt.Errorf("повтор или дата принятой покупки вне проверяемого периода")
		}
		orders[state.OrderId] = &state
		daily[at.In(risk.MSK).Format(time.DateOnly)]++
	}
	type executionTotal struct {
		shares int64
		cash   float64
	}
	executed := make(map[string]executionTotal)
	for _, op := range e.Ledger.Operations {
		if op.Kind != "BUY" {
			continue
		}
		state, ok := orders[op.OrderID]
		if !ok || state.LotsExecuted == 0 || op.At.Before(state.OrderDate.AsTime()) ||
			op.Instrument != state.GetFigi() && op.Instrument != state.GetInstrumentUid() {
			return nil, fmt.Errorf("покупка %s в денежном журнале не связана с принятой заявкой", op.ID)
		}
		total := executed[op.OrderID]
		if op.Quantity <= 0 || total.shares > math.MaxInt64-op.Quantity {
			return nil, fmt.Errorf("некорректное количество в исполнении покупки %s", op.ID)
		}
		total.shares += op.Quantity
		if state.LotsExecuted > state.LotsRequested {
			delta, err := strconv.ParseFloat(op.CashDelta, 64)
			if err != nil || !filljournal.Finite(delta) || delta >= 0 {
				return nil, fmt.Errorf("некорректная сумма исполнения покупки %s", op.ID)
			}
			total.cash -= delta
		}
		executed[op.OrderID] = total
	}
	for id, state := range orders {
		total := executed[id]
		if state.LotsExecuted > 0 && total.shares == 0 {
			return nil, fmt.Errorf("у принятой заявки %s есть исполнение вне денежного журнала", id)
		}
		if state.LotsExecuted > state.LotsRequested {
			price := state.GetExecutedOrderPrice()
			if total.shares > math.MaxInt || !broker.SandboxFullFillReportedInShares(state, int(total.shares)) ||
				!filljournal.SameAmount(total.cash, float64(price.GetUnits())+float64(price.GetNano())/1e9) {
				return nil, fmt.Errorf("полное исполнение заявки %s не сходится с количеством и суммой в денежном журнале", id)
			}
		} else if state.LotsExecuted > 0 && total.shares%state.LotsExecuted != 0 {
			return nil, fmt.Errorf("исполненные лоты заявки %s не сходятся с количеством акций в денежном журнале", id)
		}
	}
	return daily, nil
}

func terminalAdmittedBuy(state *pb.OrderState) bool {
	switch state.ExecutionReportStatus {
	case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL:
		return state.LotsExecuted >= state.LotsRequested
	case pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_CANCELLED:
		return state.LotsExecuted <= state.LotsRequested
	default:
		return false
	}
}
