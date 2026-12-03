package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestAccountingOriginalUnreadableJournalCannotAuthorizeRepeatedReduction(t *testing.T) {
	for name, raw := range map[string]string{
		"malformed":           `{"ticker":"A",`,
		"duplicate-flag":      "{\"ticker\":\"A\",\"reason\":\"unknown order\",\"uncertain_order\":true,\"uncertain_order\":false}\n",
		"null-flag":           "{\"ticker\":\"A\",\"reason\":\"unknown order\",\"uncertain_order\":null}\n",
		"unknown-flag":        "{\"ticker\":\"A\",\"reason\":\"unknown order\",\"uncertainOrder\":true}\n",
		"future-version":      "{\"version\":2,\"ticker\":\"A\",\"reason\":\"future rules\"}\n",
		"incomplete-boundary": `{"ticker":"A","reason":"unfinished source"}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, &fakeBroker{}, nil)
			e.RestoreState()
			e.saveState()
			if err := os.WriteFile(path+".holds.jsonl", []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			r := recoveryEngine(t, path, &fakeBroker{}, nil)
			r.RestoreState()
			r.ledger["A"] = &ledgerPos{qty: 5}
			if r.checkAccountingOrder(Action{Ticker: "A", Shares: 2}) == nil {
				t.Error("unreadable hold source permitted a potentially duplicated reduction")
			}
			after, err := os.ReadFile(path + ".holds.jsonl")
			if err != nil || !bytes.Equal(after, []byte(raw)) {
				t.Error("restore changed the invalid original hold source", err)
			}
		})
	}
}

func TestAccountingOriginalValidLegacyHoldClassificationControl(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "engine.json")
		e := recoveryEngine(t, path, &fakeBroker{}, nil)
		e.RestoreState()
		e.saveState()
		flag := ""
		if uncertain {
			flag = `,"uncertain_order":true`
		}
		raw := []byte(`{"ticker":"A","reason":"legacy known hold"` + flag + "}\n")
		if err := os.WriteFile(path+".holds.jsonl", raw, 0600); err != nil {
			t.Fatal(err)
		}
		r := recoveryEngine(t, path, &fakeBroker{}, nil)
		r.RestoreState()
		r.ledger["A"] = &ledgerPos{qty: 5}
		if (r.checkAccountingOrder(Action{Ticker: "A", Shares: 2}) != nil) != uncertain || r.checkAccountingOrder(Action{Ticker: "OTHER", IsBuy: true, Shares: 1}) == nil {
			t.Fatal("valid legacy financial/uncertain distinction changed")
		}
	}
}
