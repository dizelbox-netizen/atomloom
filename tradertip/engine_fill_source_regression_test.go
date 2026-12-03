package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"tradertip/internal/broker"
)

func TestFillSourceRegressionDuplicateMoneyKeyCannotChooseFavourableValue(t *testing.T) {
	r := evidenceRecord("same-order", 10, 10, 100, 1000, 1, 1)
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), `"fee":1`, `"FEE":999,"fee":1`, 1) + "\n")
	path := filepath.Join(t.TempDir(), "fills.jsonl")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readOrderFillJournal(context.Background(), path); err == nil {
		t.Fatal("ambiguous financial key was silently resolved to the favourable last value")
	}
}

func TestFillSourceRegressionJournalSymlinkCannotMasqueradeAsNativeCopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fills.jsonl")
	writeEvidence(t, path, evidenceRecord("same-order", 10, 10, 100, 1000, 1, 1))
	link := filepath.Join(t.TempDir(), "linked.jsonl")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readOrderFillJournal(context.Background(), link); err == nil {
		t.Fatal("native journal identity followed a symlink")
	}
}

func TestFillSourceRegressionFeeAdjustmentCannotLookLikeSettledSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fills.jsonl")
	writeEvidence(t, path, evidenceRecord("adjustment", 5, 5, 100, 500, 1, 1), evidenceRecord("adjustment", 5, 10, 100, 1000, -.5, .5))
	j, err := readOrderFillJournal(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	total := .5
	observed := broker.Order{ID: "adjustment", Ticker: "A", IsBuy: true, Shares: 10, FilledShares: 10, FilledPrice: 100, Commission: &total}
	if comparison := compareOrderFills(j.Orders["adjustment"], observed); comparison != "local_fees_unverified" {
		t.Fatalf("earlier fee adjustment was presented as settled: %s", comparison)
	}
}
