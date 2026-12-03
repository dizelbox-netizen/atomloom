package main

import "testing"

func TestAccountingChainRehashedForeignReadsCannotPassCommonVerifier(t *testing.T) {
	for _, kind := range []string{"action", "held", "omit-final", "reorder"} {
		t.Run(kind, func(t *testing.T) {
			in := runtimeChainFixture(t, true)
			if _, err := verifyRuntimeChain(in); err != nil {
				t.Fatal("native positive control failed", err)
			}
			changed := false
			in.Preflights = runtimeRehashPreflights(t, in.Preflights, func(r *entryPreflightRecord) {
				if len(r.AccountingChecks) == 0 {
					return
				}
				switch kind {
				case "action":
					for i := range r.AccountingChecks {
						r.AccountingChecks[i].Action.Ticker = "FOREIGN"
					}
					changed = true
				case "held":
					for i := range r.AccountingChecks {
						r.AccountingChecks[i].Held = 999
					}
					changed = true
				case "omit-final":
					if r.Phase == "concluded" {
						r.AccountingChecks = r.AccountingChecks[:len(r.AccountingChecks)-1]
						changed = true
					}
				case "reorder":
					if r.Phase == "concluded" && len(r.AccountingChecks) >= 3 {
						r.AccountingChecks[1], r.AccountingChecks[2] = r.AccountingChecks[2], r.AccountingChecks[1]
						changed = true
					}
				}
			})
			if !changed {
				t.Fatal("native fixture lacks original accounting checks")
			}
			if _, err := verifyRuntimeChain(in); err == nil {
				t.Fatal("coherent foreign or missing accounting read accepted", kind)
			}
		})
	}
}
