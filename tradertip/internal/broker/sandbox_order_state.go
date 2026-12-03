package broker

import (
	"math"

	"github.com/google/uuid"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"google.golang.org/protobuf/proto"
)

const sandboxFullFillShares = "sandbox_full_fill_shares_v1"
const sandboxFullFillExecutionReference = "sandbox_full_fill_execution_reference_v1"

// Observed GetSandboxOrderState contract anomaly: a terminal full fill reports
// requested LOTS but executed SHARES. Never guess a partial quantity, rewrite a
// production response or use a new/unbound instrument reference. The stated RUB
// amounts must agree with exactly the requested share quantity.
func normalizeSandboxFullFill(s *pb.OrderState, info figiInfo, allowed bool) (*pb.OrderState, bool) {
	if !allowed || s == nil || info.Lot <= 1 || s.Figi != info.Figi {
		return nil, false
	}
	n, err := checkedLotShares(s.LotsRequested, info.Lot)
	if err != nil || !SandboxFullFillReportedInShares(s, n) {
		return nil, false
	}
	normalized := proto.Clone(s).(*pb.OrderState)
	normalized.LotsExecuted = s.LotsRequested
	return normalized, true
}

// SandboxFullFillReportedInShares verifies the known Sandbox response variant
// against a share quantity established separately by instrument or fill records.
func SandboxFullFillReportedInShares(s *pb.OrderState, shares int) bool {
	if s == nil || s.LotsRequested <= 0 || s.LotsExecuted <= s.LotsRequested ||
		s.LotsExecuted != int64(shares) || int64(shares)%s.LotsRequested != 0 {
		return false
	}
	id, err := uuid.Parse(s.OrderRequestId)
	if err != nil || id == uuid.Nil || id.String() != s.OrderRequestId {
		return false
	}
	return sandboxFullFillCashConsistent(s, shares)
}

// One Sandbox response must be internally consistent before treating its
// InitialSecurityPrice as an execution reference, including conventional lot1.
func sandboxFullFillCashConsistent(s *pb.OrderState, n int) bool {
	if s == nil || n <= 0 || len(s.Stages) != 0 || s.ExecutionReportStatus != pb.OrderExecutionReportStatus_EXECUTION_REPORT_STATUS_FILL {
		return false
	}
	unit, err := checkedRUB(s.AveragePositionPrice)
	if err != nil || unit <= 0 {
		return false
	}
	initial, err := checkedRUB(s.InitialSecurityPrice)
	if err != nil || initial <= 0 {
		return false
	}
	total, err := checkedRUB(s.ExecutedOrderPrice)
	if err != nil || total <= 0 {
		return false
	}
	amount, err := checkedRUB(s.TotalOrderAmount)
	if err != nil || amount <= 0 {
		return false
	}
	fee, err := checkedOrderFee(s.ExecutedCommission)
	if err != nil || fee == nil {
		return false
	}
	tolerance := math.Max(.01, float64(n)*1e-9)
	if math.Abs(unit*float64(n)-total) > tolerance || math.Abs(amount-total) > tolerance || math.Abs(initial-unit) > 1e-9 {
		return false
	}
	return true
}
