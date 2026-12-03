package backtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"tradertip/internal/strictjson"
)

const BasketEntryPolicySchema = "basket-entry-policy-v1"

type BasketPolicyOrigin struct {
	SelectionID, AttemptID, CodeID, TerminalHash string
	SelectedThrough                              time.Time // historical information cutoff, not wall-clock creation
}
type BasketEntryRule struct {
	Ticker                                 string
	Forbid                                 bool
	MinScoreAdd, RVOLAdd, CompositeGateSub float64
}
type basketEntryPolicyDocument struct {
	Schema, Mode, DataID, BaselineConfigID string
	Origin                                 BasketPolicyOrigin
	From, Until                            time.Time
	NoTrade                                bool
	Rules                                  []BasketEntryRule
}

// Immutable research-only input, with no broker, risk override or publisher.
type BasketEntryPolicy struct {
	artifact string
	doc      basketEntryPolicyDocument
}
type BasketEntryPolicyInfo struct {
	ID, Scope, DataID, BaselineConfigID string
	Origin                              BasketPolicyOrigin
	From, Until                         time.Time
	NoTrade                             bool
	Rules                               int
	LiveAuthorized, EconomicsValidated  bool
}
type BasketEntryPolicyEvent struct {
	Ticker, Reason              string
	At                          time.Time
	EntryScore, Composite, RVOL *float64
}
type BasketEntryPolicyAudit struct {
	Info               BasketEntryPolicyInfo
	Evaluated, Allowed int
	Rejected           map[string]int
	Events             []BasketEntryPolicyEvent
}

func RegisterBasketEntryPolicy(stocks []BasketStock, p BasketParams, origin BasketPolicyOrigin, from, until time.Time, noTrade bool, rules []BasketEntryRule) (*BasketEntryPolicy, error) {
	if p.EntryPolicy != nil {
		return nil, fmt.Errorf("unmodified baseline parameters required")
	}
	parameters, e := basketResearchParameters(p)
	if e != nil {
		return nil, e
	}
	d := basketEntryPolicyDocument{Schema: BasketEntryPolicySchema, Mode: "BACKTEST", DataID: signalCacheDataID(stocks), BaselineConfigID: basketDigest(parameters), Origin: origin, From: from.UTC(), Until: until.UTC(), NoTrade: noTrade, Rules: append([]BasketEntryRule(nil), rules...)}
	d.Origin.SelectedThrough = d.Origin.SelectedThrough.UTC()
	sort.Slice(d.Rules, func(i, j int) bool { return d.Rules[i].Ticker < d.Rules[j].Ticker })
	raw, e := json.Marshal(d)
	if e != nil {
		return nil, e
	}
	policy, e := ParseBasketEntryPolicy(raw)
	if e != nil {
		return nil, e
	}
	p.EntryPolicy = policy
	if a := ValidateBasketInputs(stocks, p); a.FatalCount > 0 {
		return nil, fmt.Errorf("%s", a.RejectionReason())
	}
	return policy, nil
}

func ParseBasketEntryPolicy(raw []byte) (*BasketEntryPolicy, error) {
	if len(raw) == 0 || len(raw) > 1<<20 || strictjson.Check(raw) != nil {
		return nil, fmt.Errorf("invalid entry policy")
	}
	var d basketEntryPolicyDocument
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || d.Schema != BasketEntryPolicySchema || d.Mode != "BACKTEST" || !basketValidDigest(d.DataID) || !basketValidDigest(d.BaselineConfigID) || !basketValidDigest(d.Origin.SelectionID) || !basketValidDigest(d.Origin.CodeID) || !basketValidDigest(d.Origin.TerminalHash) || d.Origin.SelectedThrough.IsZero() || d.From.IsZero() || !d.Until.After(d.From) || d.Origin.SelectedThrough.After(d.From) {
		return nil, fmt.Errorf("entry policy schema, binding or information cutoff rejected")
	}
	id, e := uuid.Parse(d.Origin.AttemptID)
	if e != nil || id.String() != d.Origin.AttemptID {
		return nil, fmt.Errorf("entry policy selection receipt ID required")
	}
	previous := ""
	for _, r := range d.Rules {
		if strings.TrimSpace(r.Ticker) == "" || strings.TrimSpace(r.Ticker) != r.Ticker || r.Ticker <= previous {
			return nil, fmt.Errorf("entry policy rules must be unique and ordered")
		}
		previous = r.Ticker
		for i, v := range []float64{r.MinScoreAdd, r.RVOLAdd, r.CompositeGateSub} {
			if !finiteBasketValue(v) || v < 0 || v > []float64{.3, .5, .15}[i]+1e-12 {
				return nil, fmt.Errorf("entry policy can only tighten declared stock thresholds")
			}
		}
	}
	if d.NoTrade && len(d.Rules) > 0 {
		return nil, fmt.Errorf("cash policy cannot contain ambiguous ticker overrides")
	}
	canonical, e := json.Marshal(d)
	if e != nil || !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("entry policy must be canonical")
	}
	return &BasketEntryPolicy{artifact: string(raw), doc: d}, nil
}
func (p *BasketEntryPolicy) MarshalJSON() ([]byte, error) {
	if p == nil {
		return []byte("null"), nil
	}
	if p.artifact == "" {
		return nil, fmt.Errorf("unregistered entry policy")
	}
	return p.Artifact(), nil
}
func (p *BasketEntryPolicy) UnmarshalJSON(raw []byte) error {
	parsed, e := ParseBasketEntryPolicy(raw)
	if e != nil {
		return e
	}
	*p = *parsed
	return nil
}
func (p *BasketEntryPolicy) Artifact() []byte {
	if p == nil {
		return nil
	}
	return []byte(p.artifact)
}
func (p *BasketEntryPolicy) Info() BasketEntryPolicyInfo {
	if p == nil {
		return BasketEntryPolicyInfo{}
	}
	return BasketEntryPolicyInfo{ID: basketDigest(p.Artifact()), Scope: "backtest_entry_restriction_not_release", DataID: p.doc.DataID, BaselineConfigID: p.doc.BaselineConfigID, Origin: p.doc.Origin, From: p.doc.From, Until: p.doc.Until, NoTrade: p.doc.NoTrade, Rules: len(p.doc.Rules)}
}
func (p *BasketEntryPolicy) timeAllowed(at time.Time) bool {
	return p == nil || (!at.Before(p.doc.From) && at.Before(p.doc.Until))
}
func (p *BasketEntryPolicy) screen(ticker string, at time.Time, entryScore, composite, rvol float64, base BasketParams) string {
	if p == nil {
		return ""
	}
	if !p.timeAllowed(at) {
		return "outside_policy_window"
	}
	if p.doc.NoTrade {
		return "no_trade"
	}
	i := sort.Search(len(p.doc.Rules), func(i int) bool { return p.doc.Rules[i].Ticker >= ticker })
	if i >= len(p.doc.Rules) || p.doc.Rules[i].Ticker != ticker {
		return ""
	}
	r := p.doc.Rules[i]
	if r.Forbid {
		return "ticker_forbidden"
	}
	if !finiteBasketValue(entryScore) || !finiteBasketValue(composite) || !finiteBasketValue(rvol) || rvol < 0 {
		return "feature_unavailable"
	}
	if entryScore < base.MinScore+r.MinScoreAdd {
		return "min_score"
	}
	if floor := base.RVOLMin + r.RVOLAdd; floor > 0 && rvol < floor {
		return "rvol"
	}
	if base.CompositeGate > 0 && composite <= -math.Max(.05, base.CompositeGate-r.CompositeGateSub) {
		return "composite"
	}
	return ""
}
func validateBasketEntryPolicy(a *BasketInputAudit, stocks []BasketStock, p BasketParams) {
	if p.EntryPolicy == nil {
		return
	}
	policy, e := ParseBasketEntryPolicy(p.EntryPolicy.Artifact())
	if e != nil {
		a.note("", -1, "entry_policy_invalid", true)
		return
	}
	if len(stocks) == 0 {
		return
	} // standalone profile parsing has no source tape
	base := p
	base.EntryPolicy = nil
	parameters, e := basketResearchParameters(base)
	if e != nil || basketDigest(parameters) != policy.doc.BaselineConfigID {
		a.note("", -1, "entry_policy_baseline_mismatch", true)
		return
	}
	if policy.doc.DataID != signalCacheDataID(stocks) {
		a.note("", -1, "entry_policy_data_mismatch", true)
		return
	}
	tickers := map[string]bool{}
	for _, s := range stocks {
		tickers[s.Ticker] = true
		if s.IntervalMinutes <= 0 || s.IntervalMinutes > 1440 {
			a.note(s.Ticker, -1, "entry_policy_clock_unavailable", true)
			continue
		}
		for i, c := range s.Candles {
			if i < s.WarmupBars {
				continue
			}
			if !policy.timeAllowed(c.Begin.Add(time.Duration(s.IntervalMinutes) * time.Minute)) {
				a.note(s.Ticker, i, "entry_policy_window_mismatch", true)
			}
		}
	}
	for _, r := range policy.doc.Rules {
		if !tickers[r.Ticker] {
			a.note(r.Ticker, -1, "entry_policy_unknown_ticker", true)
		}
	}
}
