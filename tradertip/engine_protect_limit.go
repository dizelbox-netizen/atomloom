package main

import (
	"context"
	"fmt"
	"math"

	"tradertip/internal/broker"
)

func (e *Engine) protectiveMinimumContext(ctx context.Context, ticker string, minimum float64) (float64, error) {
	if e == nil || ctx == nil {
		return 0, fmt.Errorf("protective engine context required")
	}
	if minimum <= 0 || math.IsNaN(minimum) || math.IsInf(minimum, 0) {
		return 0, fmt.Errorf("invalid protective minimum")
	}
	prepared := minimum
	if source, ok := e.br.(broker.ProtectiveLimitPreparer); ok {
		var err error
		prepared, err = source.ProtectiveSellLimitContext(ctx, ticker, minimum)
		if err != nil {
			return 0, err
		}
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if math.IsNaN(prepared) || math.IsInf(prepared, 0) || prepared < minimum {
		return 0, fmt.Errorf("protective price cannot lower its requested sell minimum")
	}
	return prepared, nil
}
