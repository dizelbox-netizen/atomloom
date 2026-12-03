package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"tradertip/internal/risk"
)

func TestAdaptiveCapitalTightestConfiguredLimitCannotBeBypassed(t *testing.T) {
	// Existing owner limits: position 10%, order 20%. After a loss, the
	// existing .5 scale must leave at most 500 RUB on 10000 RUB equity.
	// At ask 100.1, four shares fit and five already exceed that bound.
	for _, quantity := range []int{4, 5, 9} {
		t.Run(fmt.Sprint(quantity), func(t *testing.T) {
			b := validSnapshotBroker()
			e := recoveryEngine(t, "", b, nil)
			e.cfg.MaxShare = .2
			rc := e.rk.Config()
			rc.MaxPosShare = .1
			e.rk = risk.New(rc)
			e.SetAdaptive(adaptiveLosses(1))
			err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: quantity, Price: 100}, time.Now()), nil)
			if quantity == 4 {
				if err != nil || b.buys != 1 {
					t.Fatal("valid already-scaled order rejected", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "adaptive capital cap") || b.buys != 0 {
				t.Fatal("larger order cap bypassed tighter scaled position limit", err, b.buys)
			}
		})
	}
}
