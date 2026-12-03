package proactive

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestResearchControllerCannotReadOrCreateSuppliedRegistry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "owner.jsonl")
	c := NewIsolated(Cfg{RegistryPath: path})
	if c.Config().RegistryPath != "" || c.regPath != "" {
		t.Fatal("isolated controller retained a registry path")
	}
	if err := c.LoadRegistry(); err != nil {
		t.Fatalf("isolated controller tried reading missing registry: %v", err)
	}
	br := &Branch{ID: "fixture", Kind: "breakoutHigh", Dir: 1}
	c.OnEntry("A", br)
	c.OnClose("A", "2026-01-12", 10, br, 1)
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("isolated controller created supplied directory: %v", err)
	}
	if c.Stats().ApprovedPL != 10 || br.Stats.PnL != 10 {
		t.Fatalf("isolation suppressed in-memory learning: %+v", c.Stats())
	}
}

func TestResearchControllerSeparatesCashBudgetFromFullOutcome(t *testing.T) {
	c := NewIsolated(Cfg{})
	c.BeginDay("2026-01-12")
	c.SetBudget(.005, 10000)
	br := &Branch{ID: "fixture", Kind: "breakoutHigh", Dir: 1}
	c.OnEntry("A", br)
	c.OnRealized(-1)
	c.OnRealized(49.45)
	if math.Abs(c.Stats().DayPnL-48.45) > 1e-10 || c.Stats().ApprovedPL != 0 {
		t.Fatalf("partial budget counted as completed outcome: %+v", c.Stats())
	}
	c.OnCloseSettled("A", "2026-01-12", -51.95, -100.4, br, 1)
	s := c.Stats()
	if math.Abs(s.DayPnL+51.95) > 1e-10 || s.ApprovedPL != -51.95 || s.FullPL != -51.95 || s.FullN != 1 || br.Stats.PnL != -51.95 {
		t.Fatalf("full outcome/cash effects double counted: %+v", s)
	}
	if ok, _ := c.EntryBudgetAllowed(); ok {
		t.Fatal("realized day budget failed to block new risk")
	}
}

func TestResearchControllerFirstFeedPreservesOpeningBudget(t *testing.T) {
	c := NewIsolated(Cfg{MaxTradesPerDay: 1})
	c.BeginDay("2026-01-12")
	c.OnEntry("A", nil)
	c.OnRealized(-1)
	c.Feed("A", "2026-01-12", time.Date(2026, 1, 12, 10, 0, 0, 0, time.UTC), 100, 100, nil)
	if ok, _ := c.EntryBudgetAllowed(); ok || c.Stats().DayPnL != -1 {
		t.Fatalf("first feed erased opening state: %+v", c.Stats())
	}
	c.BeginDay("2026-01-13")
	if ok, _ := c.EntryBudgetAllowed(); !ok || c.Stats().DayPnL != 0 {
		t.Fatal("new session did not reset budget")
	}
}

func TestResearchControllerPersistentLegacyAPIStillAppendsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.jsonl")
	c := New(Cfg{RegistryPath: path})
	br := &Branch{ID: "fixture", Kind: "breakoutHigh", Dir: 1}
	c.OnEntry("A", br)
	c.OnClose("A", "2026-01-12", 10, br, 1)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, b := range raw {
		if b == '\n' {
			lines++
		}
	}
	if lines != 1 || c.Config().RegistryPath != path || c.Stats().DayPnL != 10 || c.Stats().ApprovedPL != 10 {
		t.Fatalf("legacy persistence/accounting changed: lines=%d stats=%+v", lines, c.Stats())
	}
}

func TestResearchControllerPriorityTiesHaveStableOrder(t *testing.T) {
	c := NewIsolated(Cfg{})
	for i := 0; i < 100; i++ {
		c.SetPriorities(map[string]float64{"B": 1, "A": 1})
		if c.rankOf("A") != 0 || c.rankOf("B") != 1 {
			t.Fatal("equal priority depends on map iteration")
		}
	}
}
