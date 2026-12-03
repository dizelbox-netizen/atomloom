package adaptation

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) *Snapshot {
	t.Helper()
	s, err := Capture(Config{Streak: 2, Scale: .5, BlockWR: .5, MinTrades: 2}, State{LossStreak: 2, Losses: 2, Observations: 2, DatasetSHA256: strings.Repeat("a", 64), LatestOutcomeAt: time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), Tickers: map[string]Statistic{"A": {N: 2, PnL: -20}}, TickerResets: map[string]time.Time{}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSnapshotExactRoundTripNoSharedMutableState(t *testing.T) {
	s := fixture(t)
	p, err := Parse(s.Artifact())
	if err != nil || p.Info() != s.Info() {
		t.Fatal("roundtrip", err)
	}
	raw := s.Artifact()
	raw[0] = '!'
	if s.Artifact()[0] != '{' {
		t.Fatal("mutable bytes escaped")
	}
	st := s.state.State
	st.Tickers = map[string]Statistic{"A": {N: 2, PnL: -20}}
	x, err := Capture(s.state.Config, st)
	if err != nil {
		t.Fatal(err)
	}
	st.Tickers["A"] = Statistic{N: 2, Wins: 2, PnL: 100}
	if !x.Evaluate("A", time.Date(2026, 1, 3, 10, 0, 0, 0, time.UTC)).Blocked {
		t.Fatal("input map mutated frozen decision")
	}
}

func TestSnapshotCausalTimeAndQuarantine(t *testing.T) {
	s := fixture(t)
	at := s.state.State.LatestOutcomeAt
	if d := s.Evaluate("A", at); !d.Blocked || d.Scale != .5 || d.Reason != "adaptive_ticker_blocked" {
		t.Fatal(d)
	}
	if d := s.Evaluate("B", at); d.Blocked || d.Scale != .5 {
		t.Fatal(d)
	}
	if d := s.Evaluate("B", at.Add(-time.Nanosecond)); !d.Blocked {
		t.Fatal("future outcome used")
	}
	for _, change := range []func(*State){func(st *State) { st.NeedsRebuild = true }, func(st *State) { st.ConfigInvalid = true }, func(st *State) { st.TickerResets["A"] = at.Add(time.Hour) }, func(st *State) { st.Day = at.Add(time.Hour) }} {
		st := s.state.State
		st.TickerResets = map[string]time.Time{}
		change(&st)
		q, err := Capture(s.state.Config, st)
		if err != nil {
			t.Fatal(err)
		}
		if !q.Evaluate("B", at).Blocked {
			t.Fatal("quarantine or future state accepted")
		}
	}
}

func TestSnapshotRejectsInvalidOrAmbiguousArtifacts(t *testing.T) {
	s := fixture(t)
	for _, change := range []func(*artifact){
		func(a *artifact) { a.Config.Scale = math.NaN() }, func(a *artifact) { a.Config.BlockWR = math.Inf(1) },
		func(a *artifact) { a.State.DatasetSHA256 = "unverified" }, func(a *artifact) { a.State.LossStreak = 3 },
		func(a *artifact) { a.State.Tickers = map[string]Statistic{"A": {N: 2}, "B": {N: 2}} },
	} {
		a := s.state
		change(&a)
		if got, err := Capture(a.Config, a.State); err == nil || got != nil {
			t.Fatal("invalid capture accepted")
		}
	}
	for _, raw := range [][]byte{append(s.Artifact(), '\n'), bytes.Replace(s.Artifact(), []byte(`"version":1`), []byte(`"version":1,"version":1`), 1), bytes.Replace(s.Artifact(), []byte(`"scope":`), []byte(`"liveAuthorized":true,"scope":`), 1), []byte(`null`)} {
		if got, err := Parse(raw); err == nil || got != nil {
			t.Fatal("ambiguous artifact accepted", string(raw))
		}
	}
	raw, err := json.Marshal(s.state)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(raw); err != nil {
		t.Fatal(err)
	}
}
