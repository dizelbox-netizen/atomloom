package adaptation

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestAdaptiveRuleIgnoresOutcomesButTracksParameters(t *testing.T) {
	at := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	c := Config{Streak: 2, Scale: .5, MinTrades: 1}
	s := State{Day: at, DatasetSHA256: strings.Repeat("a", 64), Tickers: map[string]Statistic{}, TickerResets: map[string]time.Time{}}
	a, err := Capture(c, s)
	if err != nil {
		t.Fatal(err)
	}
	x, err := a.RuleDefinition()
	if err != nil {
		t.Fatal(err)
	}
	s.Losses, s.LossStreak, s.Observations = 1, 1, 1
	s.LatestOutcomeAt = at
	s.Tickers["A"] = Statistic{N: 1, PnL: -1}
	s.NeedsRebuild = true
	b, err := Capture(c, s)
	if err != nil {
		t.Fatal(err)
	}
	y, err := b.RuleDefinition()
	if err != nil || y.ID() != x.ID() || a.Info().ID == b.Info().ID {
		t.Fatal("history is mixed into parameters", err)
	}
	parsed, err := ParseRuleDefinition(x.Artifact())
	if err != nil || parsed.ID() != x.ID() {
		t.Fatal("rule round trip", err)
	}
	c.Scale = .4
	changed, _ := Capture(c, s)
	z, err := changed.RuleDefinition()
	if err != nil || z.ID() == x.ID() {
		t.Fatal("adaptive parameter omitted", err)
	}
	raw := x.Artifact()
	raw[0] = '!'
	if x.Artifact()[0] != '{' {
		t.Fatal("escaped bytes")
	}
}

func TestAdaptiveRuleAvailabilityIncludesEveryTemporalBoundary(t *testing.T) {
	at := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	for _, name := range []string{"day", "outcome", "reset"} {
		s := State{DatasetSHA256: strings.Repeat("a", 64), Tickers: map[string]Statistic{}, TickerResets: map[string]time.Time{}}
		switch name {
		case "day":
			s.Day = at.Add(time.Second)
		case "outcome":
			s.Observations, s.Losses = 1, 1
			s.LatestOutcomeAt = at.Add(time.Second)
		case "reset":
			s.TickerResets["OTHER"] = at.Add(time.Second)
		}
		v, err := Capture(Config{Scale: .5, MinTrades: 1}, s)
		if err != nil {
			t.Fatal(err)
		}
		if v.AvailableAt(at) || v.AvailableAt(time.Time{}) || !v.AvailableAt(at.Add(time.Second)) {
			t.Fatal("temporal availability", name)
		}
	}
}

func TestAdaptiveRuleRejectsMissingNullAndUnknownFields(t *testing.T) {
	r, err := encodeRule(Config{Scale: .5, MinTrades: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{
		bytes.Replace(r.Artifact(), []byte(`"streak":0`), []byte(`"streak":null`), 1),
		bytes.Replace(r.Artifact(), []byte(`"streak":0,`), nil, 1),
		bytes.Replace(r.Artifact(), []byte(`"config":{`), []byte(`"config":{"new":1,`), 1),
		append(r.Artifact(), '\n'),
	} {
		if got, err := ParseRuleDefinition(raw); err == nil || got != nil {
			t.Fatal("malformed adaptive rule accepted")
		}
	}
}
