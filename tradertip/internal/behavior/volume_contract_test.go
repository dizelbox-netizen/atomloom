package behavior

import (
	"bytes"
	"encoding/json"
	"testing"

	"tradertip/internal/moex"
)

func TestBehaviorVolumeContractCanonicalShareWitness(t *testing.T) {
	p, rows, evidence := manualContextFixture(t)
	got, err := CaptureContext(p, rows, nil, evidence)
	if err != nil {
		t.Fatal("legacy canonical share witness rejected", err)
	}
	if bytes.Contains(got.Artifact(), []byte("volumeUnit")) || bytes.Contains(got.Artifact(), []byte("tradedValue")) {
		t.Fatal("legacy share witness byte contract changed")
	}
	if again, err := ParseContext(got.Artifact(), p); err != nil || again.ID() != got.ID() {
		t.Fatal("canonical legacy roundtrip changed", err)
	}
}

func TestBehaviorVolumeContractKeepsObservedTurnoverWithOlderBars(t *testing.T) {
	p, rows, evidence := manualContextFixture(t)
	rows[1].TradedValue = 10000
	view, err := CaptureContext(p, rows, nil, evidence)
	if err != nil {
		t.Fatal("mixed old and new candles rejected", err)
	}
	if bytes.Count(view.Artifact(), []byte(`"tradedValue":10000`)) != 1 || view.Evidence().InputsID != evidence.InputsID {
		t.Fatal("cash turnover was lost or altered the behavior decision inputs")
	}
	replayed, err := ParseContext(view.Artifact(), p)
	if err != nil || replayed.ID() != view.ID() {
		t.Fatal("cash turnover did not survive replay", err)
	}
}

func TestBehaviorVolumeContractStrictRequiredFields(t *testing.T) {
	_, rows, _ := manualContextFixture(t)
	raw, err := json.Marshal(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	var c moex.Candle
	if err := strictContextJSON(raw, &c, ContextMaxBytes); err != nil {
		t.Fatal("canonical share candle must parse", err)
	}
	for _, field := range []string{"Open", "Close", "High", "Low", "Volume", "Begin"} {
		var values map[string]json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			t.Fatal(err)
		}
		delete(values, field)
		missing, _ := json.Marshal(values)
		if err := strictContextJSON(missing, &c, ContextMaxBytes); err == nil {
			t.Fatal("missing required field accepted", field)
		}
		values[field] = json.RawMessage("null")
		null, _ := json.Marshal(values)
		if err := strictContextJSON(null, &c, ContextMaxBytes); err == nil {
			t.Fatal("null required field accepted", field)
		}
	}
	for _, field := range []string{"volumeUnit", "tradedValue", "foreign"} {
		var values map[string]json.RawMessage
		_ = json.Unmarshal(raw, &values)
		values[field] = json.RawMessage("null")
		bad, _ := json.Marshal(values)
		if err := strictContextJSON(bad, &c, ContextMaxBytes); err == nil {
			t.Fatal("null optional scalar or unknown field admitted", field)
		}
	}
}

func TestBehaviorVolumeContractRejectsUnconvertedUnits(t *testing.T) {
	_, rows, _ := manualContextFixture(t)
	for _, unit := range []string{"lots", "unknown"} {
		c := rows[0]
		c.VolumeUnit = unit
		if validContextBar(c) {
			t.Fatal("unconverted unit admitted to canonical context", unit)
		}
	}
}
