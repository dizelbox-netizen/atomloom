package broker

import (
	"context"
	"fmt"
	"math"

	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"github.com/russianinvestments/invest-api-go-sdk/retry"
	"google.golang.org/grpc"
)

// The SDK otherwise discovers/opens a sandbox account inside NewClient, even
// before application policy can decide what is allowed. This sentinel is only
// connection configuration and is never used as an RPC account ID.
func sdkConnectionAccount(selected string) string {
	if selected != "" {
		return selected
	}
	return "tradertip-explicit-account-selection"
}

type sandboxAdministration struct {
	open func(context.Context, *pb.OpenSandboxAccountRequest) (*pb.OpenSandboxAccountResponse, error)
	fund func(context.Context, *pb.SandboxPayInRequest) (*pb.SandboxPayInResponse, error)
}

func newSandboxAdministration(conn grpc.ClientConnInterface) sandboxAdministration {
	c := pb.NewSandboxServiceClient(conn)
	return sandboxAdministration{
		open: func(ctx context.Context, r *pb.OpenSandboxAccountRequest) (*pb.OpenSandboxAccountResponse, error) {
			return c.OpenSandboxAccount(ctx, r, retry.WithMax(0))
		},
		fund: func(ctx context.Context, r *pb.SandboxPayInRequest) (*pb.SandboxPayInResponse, error) {
			return c.SandboxPayIn(ctx, r, retry.WithMax(0))
		},
	}
}

type UncertainSandboxActionError struct {
	Action, Account string
	Cause           error
}

func (e *UncertainSandboxActionError) Error() string {
	return fmt.Sprintf("sandbox %s outcome unknown for account %s; inspect accounts/balance before retrying: %v", e.Action, e.Account, e.Cause)
}
func (e *UncertainSandboxActionError) Unwrap() error { return e.Cause }

func (t *Tinkoff) selectAccountContext(parent context.Context, selected string) error {
	ctx, cancel, err := t.operationContext(parent)
	if err != nil {
		return err
	}
	defer cancel()
	if selected != "" {
		t.accID = selected
		return nil
	}
	accounts, err := t.AccountsContext(ctx)
	if err != nil {
		return fmt.Errorf("account discovery failed; no account will be opened: %w", err)
	}
	if len(accounts) > 0 {
		t.accID = accounts[0].ID
		return nil
	}
	if !t.sandbox {
		return fmt.Errorf("no open production account; automatic creation prohibited")
	}
	if t.sandboxAdmin.open == nil {
		return fmt.Errorf("sandbox account creation unavailable")
	}
	if err := t.waitRateLimit(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	response, err := t.sandboxAdmin.open(ctx, &pb.OpenSandboxAccountRequest{})
	if err != nil {
		return &UncertainSandboxActionError{Action: "open", Cause: err}
	}
	if response == nil || response.AccountId == "" {
		return &UncertainSandboxActionError{Action: "open", Cause: fmt.Errorf("missing acknowledgement")}
	}
	// Keep the known created ID even if the caller has just cancelled. Funding
	// remains a distinct operation and must pass its own pre-send checks.
	t.accID = response.AccountId
	if err := t.sandboxTopUpContext(ctx, sandboxPayInRub); err != nil {
		return fmt.Errorf("sandbox account %s created but funding not confirmed: %w", t.accID, err)
	}
	return nil
}

func (t *Tinkoff) sandboxTopUpContext(parent context.Context, rub float64) error {
	if t == nil || !t.sandbox {
		return fmt.Errorf("funding is available only in broker sandbox")
	}
	if !finite(rub) || rub <= 0 || rub*100 > 1<<53-1 {
		return fmt.Errorf("invalid sandbox RUB amount")
	}
	kopecks := int64(math.Round(rub * 100))
	if kopecks <= 0 || math.Abs(float64(kopecks)/100-rub) > 1e-8 {
		return fmt.Errorf("sandbox amount must be a whole number of kopecks")
	}
	ctx, cancel, err := t.operationContext(parent)
	if err != nil {
		return err
	}
	defer cancel()
	t.mu.RLock()
	account := t.accID
	t.mu.RUnlock()
	if account == "" || t.sandboxAdmin.fund == nil {
		return fmt.Errorf("sandbox account and funding service required")
	}
	if err := t.waitRateLimit(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	response, err := t.sandboxAdmin.fund(ctx, &pb.SandboxPayInRequest{AccountId: account, Amount: &pb.MoneyValue{Currency: "rub", Units: kopecks / 100, Nano: int32(kopecks%100) * 10_000_000}})
	if err != nil {
		return &UncertainSandboxActionError{Action: "fund", Account: account, Cause: err}
	}
	if response == nil {
		return &UncertainSandboxActionError{Action: "fund", Account: account, Cause: fmt.Errorf("missing acknowledgement")}
	}
	balance, err := checkedMoney(response.Balance, "rub")
	if err != nil || balance < 0 {
		return &UncertainSandboxActionError{Action: "fund", Account: account, Cause: fmt.Errorf("invalid funding acknowledgement")}
	}
	// A valid mutation acknowledgement survives late caller cancellation.
	return nil
}
