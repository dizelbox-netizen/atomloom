package proactive

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writerRow() regLine {
	return regLine{Date: "2026-01-12", Ticker: "SBER", Branch: "node", Kind: "pullbackLevel", Dir: 1, PnL: -7}
}

func TestRegistryWriterRegressionKnownFailureDoesNotBecomeCompletePrefix(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "parent")
	if err := os.WriteFile(parent, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(parent, "branches.jsonl")
	c := New(Cfg{RegistryPath: p})
	c.appendRegistry(writerRow())
	if err := os.Remove(parent); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(historyRow("999", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := c.RegistryHistory()
	if err == nil || h.Status != "REVIEW_REQUIRED" || h.Rows != nil || h.PnL != nil {
		t.Fatal("known missed outcome became apparently complete prefix", h, err)
	}
}

func TestRegistryWriterRegressionDoesNotAppendToDamagedHistory(t *testing.T) {
	p := historyWrite(t, historyRow("10", 1)+"broken\n")
	before, _ := os.ReadFile(p)
	c := New(Cfg{RegistryPath: p})
	c.appendRegistry(writerRow())
	after, _ := os.ReadFile(p)
	if !bytes.Equal(before, after) {
		t.Fatal("writer changed damaged evidence")
	}
}

func TestRegistryWriterRegressionPendingSurvivesControllerRestart(t *testing.T) {
	p := historyWrite(t, historyRow("10", 1))
	before, _ := os.ReadFile(p)
	if err := os.WriteFile(p+".pending", []byte("interrupted append\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c := New(Cfg{RegistryPath: p})
	c.appendRegistry(writerRow())
	after, _ := os.ReadFile(p)
	h, err := ReadRegistryHistory(p, time.Now())
	if !bytes.Equal(before, after) || err == nil || h.Status != "REVIEW_REQUIRED" || h.Rows != nil {
		t.Fatal("interrupted append was ignored or retried", h, err)
	}
}

func TestRegistryWriterRegressionMarshalFailureIsNotEmptySuccess(t *testing.T) {
	p := historyWrite(t, historyRow("10", 1))
	before, _ := os.ReadFile(p)
	c := New(Cfg{RegistryPath: p})
	l := writerRow()
	l.PnL = math.NaN()
	c.appendRegistry(l)
	after, _ := os.ReadFile(p)
	h, err := New(Cfg{RegistryPath: p}).RegistryHistory()
	if !bytes.Equal(before, after) || err == nil || h.Available || h.Rows != nil {
		t.Fatal("invalid outcome was silently dropped across restart", h, err)
	}
}
