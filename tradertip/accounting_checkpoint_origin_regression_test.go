package main

import (
	"bytes"
	"os"
	"testing"
)

func TestAccountingCheckpointOriginMissingPrefixCannotAllowRepeatedReduction(t *testing.T) {
	for _, kind := range []string{"deleted", "empty", "foreign", "truncated-prefix"} {
		t.Run(kind, func(t *testing.T) {
			e, path := originalHoldEngine(t)
			e.mu.Lock()
			e.accountingHaltLocked("A", "known financial hold")
			e.accountingHaltLocked("C", "second required prefix row")
			e.mu.Unlock()
			e.saveState()
			if st, err := LoadEngineState(path); err != nil || st == nil {
				t.Fatal("native checkpoint positive control unavailable", err)
			}
			prefix, err := os.ReadFile(path + ".holds.jsonl")
			if err != nil {
				t.Fatal(err)
			}
			e.mu.Lock()
			e.uncertainExecutionLocked("A", "later-unresolved-reduction")
			e.mu.Unlock()
			var replacement []byte
			switch kind {
			case "deleted":
				err = os.Remove(path + ".holds.jsonl")
			case "foreign":
				replacement = []byte("{\"ticker\":\"OTHER\",\"reason\":\"foreign financial source\"}\n")
			case "truncated-prefix":
				replacement = append(bytes.SplitN(prefix, []byte{'\n'}, 2)[0], '\n')
			}
			if kind != "deleted" {
				err = os.WriteFile(path+".holds.jsonl", replacement, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			r := recoveryEngine(t, path, &fakeBroker{}, nil)
			r.RestoreState()
			r.ledger["A"] = &ledgerPos{qty: 5}
			if r.checkAccountingOrder(Action{Ticker: "A", Shares: 2}) == nil {
				t.Error("lost checkpointed prefix permitted a potentially repeated reduction")
			}
			after, readErr := os.ReadFile(path + ".holds.jsonl")
			if kind == "deleted" {
				if !os.IsNotExist(readErr) {
					t.Error("restore invented a missing original source", readErr)
				}
			} else if readErr != nil || !bytes.Equal(after, replacement) {
				t.Error("restore rewrote the damaged original source", readErr)
			}
		})
	}
}
