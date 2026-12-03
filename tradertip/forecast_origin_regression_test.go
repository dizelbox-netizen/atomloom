package main

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/aistrat"
)

// Native refresh uses a separately selected current Sandbox generation. A
// historical research request is intentionally not a native admission fixture.
func TestForecastOriginRegressionNativeRefreshRetainsCalculationID(t *testing.T) {
	duringTestSession(t, checkNativeForecastRefresh)
}

func checkNativeForecastRefresh(t *testing.T) {
	t.Helper()
	ai := staleAIProviderFixture(t)
	bindAISandboxForTest(t, ai, "TEST")
	at := time.Now().In(mskZone)
	end := at.Truncate(time.Minute)
	var bars []aistrat.Bar
	for i := 0; i < 400; i++ {
		bars = append(bars, aistrat.Bar{Time: end.Add(time.Duration(i-400) * time.Minute), DurationMinutes: 1, Open: 100, High: 100.1, Low: 99.9, Close: 100, Volume: 1000})
	}
	if r := ai.ProcessCandlesAt("TEST", bars, 1, at); r == nil || r.Action != "BUY" {
		t.Fatal("native synthetic BUY control absent")
	}
	if origin, err := ai.ForecastOriginAt(at, "TEST", at); err != nil || origin.Plan() == nil || origin.Plan().Signal != "BUY" {
		t.Fatalf("selected native origin has no controlled BUY: error=%v origin=%+v", err, origin)
	}
	b := newForecastBuffer()
	b.refresh(ai, "TEST", at, at)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		b.mu.Lock()
		task := b.tasks["TEST"]
		raw, _ := json.Marshal(bufferTaskView(task))
		b.mu.Unlock()
		if task != nil {
			var view struct {
				OriginID string `json:"originID"`
			}
			if json.Unmarshal(raw, &view) != nil {
				t.Fatal("invalid task view")
			}
			id, err := hex.DecodeString(view.OriginID)
			if err != nil || len(id) != 32 {
				t.Fatal("native refresh discarded original forecast calculation identity")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("native refresh did not produce controlled task")
}

func TestForecastOriginRegressionRestoreRejectsMismatchedTicker(t *testing.T) {
	b := newForecastBuffer()
	path := filepath.Join(t.TempDir(), "aibuf.json")
	b.SetStatePath(path)
	b.feedPlan("SBER", fcPlan("BUY", .8, 12*60+5, 15*60), atMin(12, 0))
	b.save()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if json.Unmarshal(raw, &wire) != nil {
		t.Fatal("fixture JSON")
	}
	wire["tasks"].(map[string]any)["SBER"].(map[string]any)["ticker"] = "GAZP"
	raw, _ = json.Marshal(wire)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	restored := newForecastBuffer()
	restored.SetStatePath(path)
	restored.restore()
	if _, _, _, offered := restored.offerEntry("SBER", atMin(12, 5)); offered {
		t.Fatal("restored another ticker's plan as a SBER entry")
	}
}
