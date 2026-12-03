package proactive

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func historyClock() time.Time { return time.Date(2026, 1, 13, 12, 0, 0, 0, time.UTC) }
func historyRow(pnl string, dir int) string {
	return `{"date":"2026-01-12","ticker":"SBER","branch":"SBER|pullbackLevel|node|100","kind":"pullbackLevel","dir":` + map[int]string{-1: "-1", 0: "0", 1: "1"}[dir] + `,"pnl":` + pnl + "}\n"
}
func historyWrite(t *testing.T, raw string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "branches.jsonl")
	if err := os.WriteFile(p, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func assertHistoryNoAuthority(t *testing.T, h RegistryHistory) {
	t.Helper()
	if !h.ReadOnly || h.UniqueTradeIDsAvailable || h.BrokerReconciled || h.TrainingEligible || h.ExecutionAuthorized || h.ValidatedOOS || h.LiveApproved {
		t.Fatal("history gained authority", h)
	}
}

func TestRegistryHistoryEmptyIsObservedAndMissingIsUnknown(t *testing.T) {
	p := historyWrite(t, "")
	h, err := ReadRegistryHistory(p, historyClock())
	if err != nil || !h.Available || h.Rows == nil || *h.Rows != 0 || h.PnL == nil || *h.PnL != 0 || h.SourceSHA256 == nil {
		t.Fatal(h, err)
	}
	assertHistoryNoAuthority(t, h)
	for _, path := range []string{"", filepath.Join(t.TempDir(), "missing.jsonl")} {
		h, _ = ReadRegistryHistory(path, historyClock())
		if h.Available || h.Rows != nil || h.PnL != nil {
			t.Fatal("unknown became zeros", h)
		}
		assertHistoryNoAuthority(t, h)
	}
}

func TestRegistryHistoryKeepsIdenticalRowsAndSeparatesDirections(t *testing.T) {
	raw := historyRow("0.1", 1) + historyRow("0.2", 1) + historyRow("0.1", 1) + historyRow("-7", -1)
	p := historyWrite(t, raw)
	h, err := ReadRegistryHistory(p, historyClock())
	if err != nil || !h.Available || *h.Rows != 4 || *h.PnL != -6.6 || *h.IdenticalValueRows != 1 || len(h.Groups) != 2 {
		t.Fatal(h, err)
	}
	if h.Groups[0].Dir != -1 || h.Groups[0].Rows != 1 || h.Groups[0].PnL != -7 || h.Groups[1].PnL != .4 || h.Groups[1].Rows != 3 {
		t.Fatal("groups merged directions or lost precision", h.Groups)
	}
	if h.Recent[0].Dir != -1 {
		t.Fatal("append order lost")
	}
	assertHistoryNoAuthority(t, h)
	after, _ := os.ReadFile(p)
	if string(after) != raw {
		t.Fatal("reader mutated legacy history")
	}
}

func TestRegistryHistoryBeforePlansAndReloadDoNotImportCounters(t *testing.T) {
	p := historyWrite(t, historyRow("99", 1))
	c := New(Cfg{RegistryPath: p})
	if err := c.LoadRegistry(); err != nil {
		t.Fatal(err)
	}
	if len(c.plans) != 0 {
		t.Fatal("history invented a plan")
	}
	h, err := c.RegistryHistory()
	if err != nil || !h.Available || *h.Rows != 1 {
		t.Fatal("startup history was discarded", h, err)
	}
	c.BeginSession("2026-01-12")
	c.RecordAdmission("2026-01-12", "SBER", nil, false)
	c.ObserveCash("2026-01-12", -5)
	br := &Branch{ID: "current", Ticker: "SBER", Kind: "pullbackLevel", Stats: BranchStats{Fires: 2, Trades: 3, PnL: -8}}
	c.plans["SBER"] = &PlanDay{Ticker: "SBER", Date: "2026-01-12", Branches: []*Branch{br}}
	budget, stats, branch := c.BudgetState(), c.Stats(), br.Stats
	if err := c.LoadRegistry(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(budget, c.BudgetState()) || !reflect.DeepEqual(stats, c.Stats()) || br.Stats != branch {
		t.Fatal("legacy outcomes overwrote current execution state")
	}
	copy := h
	copy.Groups[0].PnL = 12345
	fresh, _ := c.RegistryHistory()
	if fresh.Groups[0].PnL != 99 {
		t.Fatal("caller owns controller history")
	}
}

func TestRegistryHistoryRejectsPartialMalformedAmbiguousAndInvalidRows(t *testing.T) {
	valid := historyRow("1", 1)
	for name, raw := range map[string]string{
		"truncated": strings.TrimSuffix(valid, "\n"), "bad-tail": valid + "broken\n", "null": strings.Replace(valid, `"pnl":1`, `"pnl":null`, 1),
		"duplicate": strings.Replace(valid, `"pnl":1`, `"pnl":1,"PnL":2`, 1), "unknown": strings.Replace(valid, `"pnl":1`, `"pnl":1,"authorized":true`, 1),
		"missing": strings.Replace(valid, `"pnl":1`, `"extra":1`, 1), "string-number": strings.Replace(valid, `"pnl":1`, `"pnl":"1"`, 1),
		"future": strings.Replace(valid, "2026-01-12", "2026-01-14", 1), "direction": strings.Replace(valid, `"dir":1`, `"dir":1.2`, 1),
		"oversized-number": historyRow("1e999", 1), "oversized-line": strings.Repeat(" ", 4097) + valid, "blank-row": valid + " \n",
	} {
		t.Run(name, func(t *testing.T) {
			p := historyWrite(t, raw)
			h, err := ReadRegistryHistory(p, historyClock())
			if err == nil || h.Available || h.Rows != nil || h.PnL != nil || len(h.Groups) != 0 || len(h.Recent) != 0 {
				t.Fatal("invalid history reported as valid", h, err)
			}
			assertHistoryNoAuthority(t, h)
			after, _ := os.ReadFile(p)
			if !bytes.Equal(after, []byte(raw)) {
				t.Fatal("bad source was repaired")
			}
		})
	}
}

func TestRegistryHistoryRejectsSymlinkNonregularAndOversizedFiles(t *testing.T) {
	p := historyWrite(t, historyRow("1", 1))
	link := filepath.Join(t.TempDir(), "link.jsonl")
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	large := filepath.Join(t.TempDir(), "large.jsonl")
	f, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	err = f.Truncate(registryMaxBytes + 1)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, t.TempDir(), large} {
		h, err := ReadRegistryHistory(path, historyClock())
		if err == nil || h.Available || h.Rows != nil {
			t.Fatal(path, h, err)
		}
	}
}

func TestRegistryHistoryPersistentWriterIsObservedAfterStartup(t *testing.T) {
	p := historyWrite(t, historyRow("1", 1))
	c := New(Cfg{RegistryPath: p})
	if err := c.LoadRegistry(); err != nil {
		t.Fatal(err)
	}
	c.OnClose("SBER", "2026-01-12", -2, &Branch{ID: "SBER|pullbackLevel|node|100", Kind: "pullbackLevel", Dir: 1}, 1)
	h, err := c.RegistryHistory()
	if err != nil || *h.Rows != 2 || *h.PnL != -1 {
		t.Fatal("reader froze startup state", h, err)
	}
	var doc map[string]any
	raw, _ := json.Marshal(h)
	if json.Unmarshal(raw, &doc) != nil || doc["trainingEligible"] != false {
		t.Fatal("history contract differs")
	}
}
