// Package adaptation contains detached, read-only adaptive feedback views.
// It does not learn, choose owner limits, load history or authorize trading.
package adaptation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"tradertip/internal/strictjson"
)

type Config struct {
	Streak    int     `json:"streak"`
	Scale     float64 `json:"scale"`
	BlockWR   float64 `json:"blockWR"`
	MinTrades int     `json:"minTrades"`
}
type Statistic struct {
	N    int     `json:"n"`
	Wins int     `json:"wins"`
	PnL  float64 `json:"pnl"`
}
type State struct {
	Day             time.Time            `json:"day"`
	LossStreak      int                  `json:"lossStreak"`
	Wins            int                  `json:"wins"`
	Losses          int                  `json:"losses"`
	Observations    int                  `json:"observations"`
	NeedsRebuild    bool                 `json:"needsRebuild"`
	ConfigInvalid   bool                 `json:"configInvalid"`
	DatasetSHA256   string               `json:"datasetSHA256"`
	LatestOutcomeAt time.Time            `json:"latestOutcomeAt"`
	Tickers         map[string]Statistic `json:"tickers"`
	TickerResets    map[string]time.Time `json:"tickerResets"`
}
type artifact struct {
	Version int    `json:"version"`
	Scope   string `json:"scope"`
	Config  Config `json:"config"`
	State   State  `json:"state"`
}
type Snapshot struct {
	id, raw string
	state   artifact
}
type Info struct {
	FeedbackPolicyVersion int       `json:"feedbackPolicyVersion,omitempty"`
	ID                    string    `json:"id"`
	Scope                 string    `json:"scope"`
	Observations          int       `json:"observations"`
	DatasetSHA256         string    `json:"datasetSHA256"`
	LatestOutcomeAt       time.Time `json:"latestOutcomeAt"`
	EntryBlocked          bool      `json:"entryBlocked"`
}
type Decision struct {
	Scale   float64
	Blocked bool
	Reason  string
}

func hash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func finite(x float64) bool  { return !math.IsNaN(x) && !math.IsInf(x, 0) }
func validate(a artifact) error {
	c, s := a.Config, a.State
	h, err := hex.DecodeString(s.DatasetSHA256)
	if a.Version != 1 && a.Version != FeedbackPolicyVersion || a.Scope != "adaptive_feedback" || !finite(c.Scale) || !finite(c.BlockWR) || c.Scale <= 0 || c.Scale > 1 || c.BlockWR > 1 || c.MinTrades <= 0 ||
		s.Observations < 0 || s.Observations > 10000 || s.Wins < 0 || s.Losses < 0 || s.Wins > s.Observations || s.Losses != s.Observations-s.Wins || s.LossStreak < 0 || s.LossStreak > s.Losses ||
		err != nil || len(h) != 32 || hex.EncodeToString(h) != s.DatasetSHA256 || s.Tickers == nil || s.TickerResets == nil || len(s.Tickers) > 10000 || len(s.TickerResets) > 10000 ||
		(s.Observations > 0 && s.LatestOutcomeAt.IsZero()) || (s.Observations == 0 && !s.LatestOutcomeAt.IsZero()) {
		return fmt.Errorf("invalid adaptive snapshot state or lineage")
	}
	total, totalWins := 0, 0
	for ticker, v := range s.Tickers {
		if strings.TrimSpace(ticker) == "" || v.N < 0 || v.N > s.Observations || v.Wins < 0 || v.Wins > v.N || !finite(v.PnL) {
			return fmt.Errorf("invalid adaptive ticker aggregate")
		}
		total += v.N
		totalWins += v.Wins
	}
	if total > s.Observations || totalWins > s.Wins || total-totalWins > s.Losses {
		return fmt.Errorf("adaptive aggregates exceed admitted history")
	}
	for ticker, at := range s.TickerResets {
		if strings.TrimSpace(ticker) == "" || at.IsZero() {
			return fmt.Errorf("invalid adaptive reset")
		}
	}
	return nil
}

func Capture(config Config, state State) (*Snapshot, error) {
	return captureVersion(1, config, state)
}

func captureVersion(version int, config Config, state State) (*Snapshot, error) {
	a := artifact{Version: version, Scope: "adaptive_feedback", Config: config, State: state}
	if err := validate(a); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(a)
	if err != nil || len(raw) > 8<<20 {
		return nil, fmt.Errorf("adaptive snapshot exceeds budget")
	}
	var owned artifact
	if json.Unmarshal(raw, &owned) != nil {
		return nil, fmt.Errorf("cannot own adaptive snapshot")
	}
	return &Snapshot{id: hash(raw), raw: string(raw), state: owned}, nil
}

func Parse(raw []byte) (*Snapshot, error) {
	if len(raw) == 0 || len(raw) > 8<<20 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid adaptive artifact")
	}
	var a artifact
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&a) != nil {
		return nil, fmt.Errorf("invalid adaptive artifact schema")
	}
	s, err := captureVersion(a.Version, a.Config, a.State)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(raw, s.Artifact()) {
		return nil, fmt.Errorf("adaptive artifact is not canonical")
	}
	return s, nil
}

func (s *Snapshot) Artifact() []byte {
	if s == nil {
		return nil
	}
	return []byte(s.raw)
}
func (s *Snapshot) Info() Info {
	if s == nil {
		return Info{Scope: "adaptive_feedback", EntryBlocked: true}
	}
	a := s.state
	policy := 0
	if a.Version == FeedbackPolicyVersion {
		policy = FeedbackPolicyVersion
	}
	return Info{FeedbackPolicyVersion: policy, ID: s.id, Scope: a.Scope, Observations: a.State.Observations, DatasetSHA256: a.State.DatasetSHA256, LatestOutcomeAt: a.State.LatestOutcomeAt, EntryBlocked: a.State.NeedsRebuild || a.State.ConfigInvalid}
}
func (s *Snapshot) Evaluate(ticker string, at time.Time) Decision {
	if s == nil || at.IsZero() || s.state.State.LatestOutcomeAt.After(at) || s.state.State.Day.After(at) {
		return Decision{Blocked: true, Reason: "adaptive_outcome_not_available"}
	}
	for _, reset := range s.state.State.TickerResets {
		if reset.After(at) {
			return Decision{Blocked: true, Reason: "adaptive_reset_not_available"}
		}
	}
	a := s.state
	c, st := a.Config, a.State
	if st.NeedsRebuild || st.ConfigInvalid {
		return Decision{Blocked: true, Reason: "adaptive_history_quarantined"}
	}
	d := Decision{Scale: 1}
	if c.Streak > 0 && st.LossStreak >= c.Streak {
		d.Scale = c.Scale
	}
	v, ok := st.Tickers[ticker]
	if ok && c.BlockWR > 0 && v.N-v.Wins >= c.MinTrades && v.PnL < 0 && v.N > 0 && float64(v.Wins)/float64(v.N) < c.BlockWR {
		d.Blocked = true
		d.Reason = "adaptive_ticker_blocked"
	}
	return d
}
