package behavior

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
	"tradertip/internal/moex"
	"tradertip/internal/trades"
)

func runtimeParametersFixture(t *testing.T) *ParametersSnapshot {
	t.Helper()
	raw, policy := behaviorParameterFixture(t)
	var stocks map[string]map[string]any
	if e := json.Unmarshal(raw, &stocks); e != nil {
		t.Fatal(e)
	}
	for _, s := range stocks {
		s["Drawdowns"] = nil
		s["StreakUp"] = nil
		s["Gaps"] = nil
	}
	raw, _ = json.Marshal(stocks)
	p, e := CaptureParameters(raw, policy)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func manualContextFixture(t *testing.T) (*ParametersSnapshot, []moex.Candle, *trades.EntryBehavior) {
	t.Helper()
	p := runtimeParametersFixture(t)
	at := time.Date(2024, 1, 2, 10, 0, 0, 0, time.UTC)
	rows := []moex.Candle{{Open: 100, Close: 100, High: 101, Low: 99, Volume: 100, Begin: at.AddDate(0, 0, -1).Add(-5 * time.Minute)}, {Open: 100, Close: 100, High: 101, Low: 99, Volume: 100, Begin: at.Add(-5 * time.Minute)}}
	// Two explicit, manually known flat days: gap/streak/drawdown/prior are zero.
	raw := []byte(`{"Interval":5,"Days":[{"Day":"2024-01-01","Open":100,"Close":100,"FirstBegin":"2024-01-01T09:55:00Z","LastEnd":"2024-01-01T10:00:00Z","Bars":1},{"Day":"2024-01-02","Open":100,"Close":100,"FirstBegin":"2024-01-02T09:55:00Z","LastEnd":"2024-01-02T10:00:00Z","Bars":1}]}`)
	evidence, e := trades.SealEntryBehavior(trades.EntryBehavior{Ticker: "SBER", MarketDay: "2024-01-02", PassportID: p.PassportID("SBER"), InputsID: parametersHash(raw), At: at, ValidUntil: at.Add(trades.EntrySignalTTL), BarEnd: at, IntervalMinutes: 5, Days: 2})
	if e != nil {
		t.Fatal(e)
	}
	return p, rows, evidence
}
func TestBehaviorContextManualFlatInputsAndCopy(t *testing.T) {
	p, rows, ev := manualContextFixture(t)
	view, e := CaptureContext(p, rows, nil, ev)
	if e != nil {
		t.Fatal(e)
	}
	if view.Evidence().InputsID != ev.InputsID || view.Evidence().GapPct != 0 || view.Evidence().Streak != 0 || view.Evidence().DDPct != 0 {
		t.Fatal(view.Evidence())
	}
	raw := view.Artifact()
	raw[0] = '!'
	copy := view.Evidence()
	copy.MinScoreAdd = 1
	rows[0].Close = 90
	parsed, e := ParseContext(view.Artifact(), p)
	if e != nil {
		t.Fatal("external mutation altered snapshot", e)
	}
	if parsed.ID() != view.ID() || !bytes.Equal(parsed.Artifact(), view.Artifact()) || parsed.Evidence().ID != ev.ID {
		t.Fatal("typed capture differs from strict decoding")
	}
}
func TestBehaviorContextRejectsChangedInputAndResealedOutcome(t *testing.T) {
	p, rows, ev := manualContextFixture(t)
	view, e := CaptureContext(p, rows, nil, ev)
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"close", "duplicate", "future", "scalar-null", "missing-volume", "authority", "outcome", "source-date"} {
		t.Run(name, func(t *testing.T) {
			var d contextDocument
			if json.Unmarshal(view.Artifact(), &d) != nil {
				t.Fatal("decode")
			}
			switch name {
			case "close":
				d.Primary[1].Close = 99
			case "duplicate":
				d.Primary = append(d.Primary, d.Primary[1])
			case "future":
				d.Primary[1].Begin = d.At
			case "outcome":
				copy := *d.Evidence
				copy.MinScoreAdd = .1
				d.Evidence, e = trades.SealEntryBehavior(copy)
				if e != nil {
					t.Fatal(e)
				}
			case "source-date":
				d.At = d.At.Add(-time.Second)
			}
			switch name {
			case "close", "duplicate", "outcome":
				if _, e := CaptureContext(p, d.Primary, d.History, d.Evidence); e == nil {
					t.Fatal("unverified typed context accepted")
				}
			}
			raw, _ := json.Marshal(d)
			switch name {
			case "scalar-null":
				raw = bytes.Replace(raw, []byte(`"Volume":100`), []byte(`"Volume":null`), 1)
			case "missing-volume":
				raw = bytes.Replace(raw, []byte(`"Volume":100,`), nil, 1)
			case "authority":
				raw = bytes.Replace(raw, []byte(`"scope":"closed_inputs_and_prior"`), []byte(`"scope":"closed_inputs_and_prior","executionAuthorized":true`), 1)
			}
			if _, e := ParseContext(raw, p); e == nil {
				t.Fatal("unverified context accepted")
			}
		})
	}
}
func TestBehaviorContextIgnoresOnlyNativeFutureSuffix(t *testing.T) {
	p, rows, ev := manualContextFixture(t)
	base, e := CaptureContext(p, rows, nil, ev)
	if e != nil {
		t.Fatal(e)
	}
	future := rows[1]
	future.Begin = ev.At
	future.Close = 99999
	extended := append(append([]moex.Candle{}, rows...), future)
	actual, e := CaptureContext(p, extended, nil, ev)
	if e != nil || !bytes.Equal(actual.Artifact(), base.Artifact()) {
		t.Fatal("forming/future bar entered consumed inputs", e)
	}
}
