package main

import (
	"errors"
	"flag"

	"tradertip/internal/backtest"
)

// Explicit legacy flags are rejected before configuration or account startup.
// Never infer a RELATIVE strategy or its missing risk limits from these flags.
func rejectLegacyCrossSectionalFlags(flags *flag.FlagSet) error {
	if flags == nil {
		return errors.New(backtest.LegacyCrossSectionalError)
	}
	requested := false
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "cs-backtest", "cs-lookback", "cs-rebalance", "cs-topk", "cs-bottomk", "cs-grid", "cs-oos":
			requested = true
		}
	})
	if requested {
		return errors.New(backtest.LegacyCrossSectionalError)
	}
	return nil
}
