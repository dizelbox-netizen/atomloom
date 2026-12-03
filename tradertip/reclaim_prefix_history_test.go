package main

// Export only closed-prefix strategy evaluations. No portfolio simulation,
// request submission, application startup or broker calls are performed.
import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"tradertip/internal/backtest"
	"tradertip/internal/researchstore"
	"tradertip/internal/sessionstrategy"
)

func TestReclaimPrefixHistoryExport(t *testing.T) {
	root := os.Getenv("VW3_PREFIX_ROOT")
	if root == "" {
		t.Skip("explicit isolated prefix export required")
	}
	raw, err := researchstore.ReadFile(filepath.Join(root, "request.json"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseVWAPReclaimHistoryRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	x, _, err := vwapReclaimHistoryLoad(root, r, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range r.Windows {
		stocks, err := entryEconomicsSlice(x.Stocks, x.Fine, w)
		if err != nil {
			t.Fatal(err)
		}
		stocks, err = prepareBasketSources(x.Parsed, stocks)
		if err != nil {
			t.Fatal(err)
		}
		p, err := vwapReclaimHistoryParams(entryEconomicsClock(r.Parameters, x.Parsed.Liquidity), "vwap_reclaim")
		if err != nil {
			t.Fatal(err)
		}
		s, err := sessionstrategy.NewVWAPReclaim(r.Reclaim)
		if err != nil {
			t.Fatal(err)
		}
		stocks, p, err = prepareBasketExperiment(x.Declaration, s, stocks, p)
		if err != nil {
			t.Fatal(err)
		}
		definition, err := s.ResearchDefinition()
		if err != nil {
			t.Fatal(err)
		}
		var declared struct{ Schema string }
		if json.Unmarshal(definition, &declared) != nil || declared.Schema != "vwap-sma-reclaim-long-v3" {
			t.Fatal("exact SMA version required")
		}
		cache := backtest.PrecomputeSignals(s, stocks, p)
		if cache == nil || cache.InputError != "" || cache.Binding == nil {
			t.Fatal("closed-prefix cache rejected", cache)
		}
		if cache.Binding.DefinitionID != researchstore.Hash(definition) {
			t.Fatal("definition binding differs")
		}
		out := map[string]interface{}{"schema": "reclaim-closed-prefix-export-v1", "window": w, "stocks": stocks,
			"parameters": p, "config": r.Reclaim, "definition": json.RawMessage(definition), "signals": cache,
			"declared_code_id": r.CodeID, "request_sha256": researchstore.Hash(raw),
			"financial_history_runs": 0, "validated_oos": false, "live_authorized": false}
		if err := openingRangeWrite(root, "prefix-"+w.ID+".json", out); err != nil {
			t.Fatal(err)
		}
		t.Log(fmt.Sprintf("PREFIX_EXPORTED=%s", w.ID))
	}
}
