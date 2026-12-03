package broker

import (
	"context"
	"errors"
	"fmt"
)

type submissionGuardKey struct{}

// Process-local revalidation, never a persisted permit or a client JSON field.
// Copy the request by value so a guard cannot authorise a changed order.
type submissionGuard struct {
	request OrderRequest
	check   func(context.Context) error
}

// UnsentSubmissionError is a local refusal before a mutation starts. It must
// not count as a broker rejection or an unknown execution of this request.
type UnsentSubmissionError struct{ Cause error }

func (e *UnsentSubmissionError) Error() string {
	return fmt.Sprintf("submission not sent: %v", e.Cause)
}
func (e *UnsentSubmissionError) Unwrap() error { return e.Cause }

func markUnsentSubmissionContextError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return &UnsentSubmissionError{Cause: err}
	}
	return err
}

// WithSubmissionGuard binds the engine's final safety check to one durable
// request. It neither renews evidence nor grants additional trading rights.
func WithSubmissionGuard(ctx context.Context, request OrderRequest, check func(context.Context) error) (context.Context, error) {
	if ctx == nil || check == nil {
		return nil, fmt.Errorf("submission guard requires a context and safety check")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := request.Validate(); err != nil {
		return nil, err
	}
	if ctx.Value(submissionGuardKey{}) != nil {
		return nil, fmt.Errorf("submission guard is already bound")
	}
	return context.WithValue(ctx, submissionGuardKey{}, submissionGuard{request, check}), nil
}

// CheckSubmissionGuard runs after adapter waits and before starting a mutation.
// Legacy direct adapter callers have no engine guard; their existing adapter
// preflight remains mandatory. A present guard must match the complete request.
// The callback runs synchronously: it must not acquire order/trade locks or make
// broker calls. Cancellation during a slow callback still denies the mutation.
func CheckSubmissionGuard(ctx context.Context, request OrderRequest) (err error) {
	defer func() {
		if err != nil {
			err = &UnsentSubmissionError{Cause: err}
		}
	}()
	if ctx == nil {
		return fmt.Errorf("submission context required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	g, ok := ctx.Value(submissionGuardKey{}).(submissionGuard)
	if !ok {
		return nil
	}
	if g.request != request {
		return fmt.Errorf("submission guard does not match the durable request")
	}
	if err := g.check(ctx); err != nil {
		return fmt.Errorf("submission safety recheck: %w", err)
	}
	return ctx.Err()
}
