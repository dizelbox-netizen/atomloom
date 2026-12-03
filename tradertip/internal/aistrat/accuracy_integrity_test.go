package aistrat

import (
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestAccuracyIntegrityFaultLatchesUntilVerifiedRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	store := NewTickerAccuracyStore(path)
	if err := store.MergeChecked(map[string]TickerAccStat{"SBER": {Hits: 8, Total: 10}}, .7); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	bad := []byte(`{"SBER":null}`)
	if err = os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if store.Load() == nil || store.IntegrityIssue() == "" {
		t.Fatal("bad load was not latched")
	}
	if _, _, ok := store.Get("SBER"); ok {
		t.Fatal("last-good memory advertised as valid after load failure")
	}
	if store.MergeChecked(map[string]TickerAccStat{"SBER": {Hits: 1, Total: 1}}, .7) == nil || store.Save() == nil {
		t.Fatal("training erased failed-load evidence")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(bad) {
		t.Fatal("corrupt source overwritten")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if store.Load() == nil || store.IntegrityIssue() == "" {
		t.Fatal("deletion silently cleared corruption")
	}
	if err = os.WriteFile(path, good, 0600); err != nil {
		t.Fatal(err)
	}
	if err = store.Load(); err != nil || store.IntegrityIssue() != "" {
		t.Fatal("valid explicit recovery failed", err)
	}
	if acc, n, ok := store.Get("SBER"); !ok || n != 10 || acc != .8 {
		t.Fatal("last-good values lost")
	}
}

func TestAccuracyIntegrityMergeRejectsOverflowAndBadBatchAtomically(t *testing.T) {
	for _, kind := range []string{"overflow", "negative", "nan", "infinite"} {
		t.Run(kind, func(t *testing.T) {
			store := NewTickerAccuracyStore(filepath.Join(t.TempDir(), "accuracy.json"))
			maxInt := int(^uint(0) >> 1)
			initial := TickerAccStat{Hits: 3, Total: 4}
			if kind == "overflow" {
				initial = TickerAccStat{Hits: maxInt, Total: maxInt}
			}
			if err := store.MergeChecked(map[string]TickerAccStat{"SBER": initial}, .7); err != nil {
				t.Fatal(err)
			}
			batch := map[string]TickerAccStat{"NEW": {Hits: 1, Total: 1}, "SBER": {Hits: 1, Total: 1}}
			decay := .7
			if kind == "overflow" {
				batch["SBER"] = TickerAccStat{Hits: maxInt, Total: maxInt}
			}
			if kind == "negative" {
				batch["SBER"] = TickerAccStat{Hits: -1, Total: 1}
			}
			if kind == "nan" {
				decay = math.NaN()
			}
			if kind == "infinite" {
				decay = math.Inf(1)
			}
			if store.MergeChecked(batch, decay) == nil {
				t.Fatal("invalid merge accepted")
			}
			if len(store.stats) != 1 || store.stats["SBER"] != initial {
				t.Fatal("failed batch partially changed memory")
			}
		})
	}
}

func TestAccuracyIntegrityConcurrentSavesRemainDurable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models", "accuracy.json")
	store := NewTickerAccuracyStore(path)
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for role := 0; role < 3; role++ {
		wg.Add(1)
		go func(role int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				if role == 0 {
					if err := store.MergeChecked(map[string]TickerAccStat{"SBER": {Hits: 1, Total: 2}}, .7); err != nil {
						t.Error(err)
					}
				} else if err := store.Save(); err != nil {
					t.Error(err)
				}
			}
		}(role)
	}
	wg.Wait()
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded := NewTickerAccuracyStore(path)
	if err := reloaded.Load(); err != nil {
		t.Fatal(err)
	}
	a, n, ok := store.Get("SBER")
	b, m, yes := reloaded.Get("SBER")
	if !ok || !yes || a != b || n != m {
		t.Fatal("persisted counters differ")
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("durable file mode", err)
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".checkpoint-*"))
	if len(left) != 0 {
		t.Fatal("abandoned temporary snapshots")
	}
}

func TestAccuracyIntegrityBlocksInputsAndParameterCapture(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	dir, err := cfg.Dir("models")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "ticker_accuracy.json"), []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	ai := NewAIStrategy(cfg, nil)
	if ai.Info().AccuracyStorageError == "" {
		t.Fatal("accuracy integrity hidden in metadata")
	}
	if _, err = ai.ReadTradeInputs("SBER", nil); err == nil {
		t.Fatal("bad store treated as missing accuracy")
	}
	if _, err = ai.SnapshotParameters(); err == nil {
		t.Fatal("corrupt accuracy component entered a captured profile")
	}
	ai.ApplyTickerAccuracy(&EvalResult{N: 1, PerTicker: map[string]TickerAccStat{"SBER": {Hits: 1, Total: 1}}})
	raw, _ := os.ReadFile(filepath.Join(dir, "ticker_accuracy.json"))
	if string(raw) != "null" {
		t.Fatal("research update erased corrupt evidence")
	}
}

func TestAccuracyIntegritySaveFailureCanRetryWithoutLosingCounters(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "models")
	if err := os.WriteFile(parent, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	store := NewTickerAccuracyStore(filepath.Join(parent, "accuracy.json"))
	store.Merge(map[string]TickerAccStat{"SBER": {Hits: 1, Total: 2}}, .7)
	if store.Save() == nil || store.IntegrityIssue() == "" {
		t.Fatal("write failure not latched")
	}
	if err := os.Remove(parent); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(); err != nil || store.IntegrityIssue() != "" {
		t.Fatal("valid persistence retry failed", err)
	}
	if acc, n, ok := store.Get("SBER"); !ok || n != 2 || acc != .5 {
		t.Fatal("retry lost valid memory")
	}
}
