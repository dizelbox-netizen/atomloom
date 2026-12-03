package backtest

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func policyHandOrigin() BasketPolicyOrigin {
	return BasketPolicyOrigin{SelectionID: strings.Repeat("1", 64), AttemptID: "00000000-0000-4000-8000-000000000001", CodeID: strings.Repeat("2", 64), TerminalHash: strings.Repeat("3", 64), SelectedThrough: time.Date(2026, 1, 12, 9, 59, 0, 0, msk)}
}

func TestBasketPolicyHandEngineeringEvidence(t *testing.T) {
	if os.Getenv("SP1_HAND_EVIDENCE") != "1" {
		t.Skip("explicit isolated hand evidence")
	}
	stocks, p := policyHandFixture(t)
	base := policyHandRun(t, stocks, p)
	policy := policyHandRegister(t, stocks, p, false, []BasketEntryRule{{Ticker: "A", Forbid: true}})
	p.EntryPolicy = policy
	candidate := policyHandRun(t, stocks, p)
	p.EntryPolicy = nil
	cashPolicy := policyHandRegister(t, stocks, p, true, nil)
	p.EntryPolicy = cashPolicy
	cash := policyHandRun(t, stocks, p)
	metadata := map[string][]json.RawMessage{}
	for _, s := range stocks {
		for _, m := range s.Metadata {
			metadata[s.Ticker] = append(metadata[s.Ticker], m.Artifact())
		}
	}
	encoded, e := json.Marshal(map[string]interface{}{"synthetic": true, "stocks": stocks, "metadata": metadata, "base": base, "candidate": candidate, "cash": cash, "policy": policy, "cash_policy": cashPolicy})
	if e != nil {
		t.Fatal(e)
	}
	t.Log("SP1_HAND_EVIDENCE=" + string(encoded))
}
func policyHandRegister(t *testing.T, stocks []BasketStock, p BasketParams, cash bool, rules []BasketEntryRule) *BasketEntryPolicy {
	t.Helper()
	from := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	policy, e := RegisterBasketEntryPolicy(stocks, p, policyHandOrigin(), from, from.Add(time.Hour), cash, rules)
	if e != nil {
		t.Fatal(e)
	}
	return policy
}
func policyHandRun(t *testing.T, stocks []BasketStock, p BasketParams) *BasketResult {
	t.Helper()
	profile, e := RegisterBasketResearch(policyHandControl{}, stocks, p)
	if e != nil {
		t.Fatal(e)
	}
	p.ResearchProfile = profile
	r := RunBasket(policyHandControl{}, stocks, p)
	if r.Full.InputError != "" {
		t.Fatal(r.Full.InputError)
	}
	return r
}
func TestBasketPolicySharedCapitalCannotBeComputedByDroppingTrades(t *testing.T) {
	stocks, p := policyHandFixture(t)
	base := policyHandRun(t, stocks, p)
	policy := policyHandRegister(t, stocks, p, false, []BasketEntryRule{{Ticker: "A", Forbid: true}})
	p.EntryPolicy = policy
	r := policyHandRun(t, stocks, p)
	// Base A spends the only 1000, blocks B, then loses100. Forbidding A frees
	// funds/position capacity for B: buy10 at100, sell10 at120, final1200.
	if len(base.Trades) != 1 || base.Trades[0].Ticker != "A" || base.Cash != 900 || len(r.Trades) != 1 || r.Trades[0].Ticker != "B" || r.Cash != 1200 || r.Full.Capital != 1200 || r.Accounting.ClosedNetPnL != 200 || r.EntryPolicy.Rejected["ticker_forbidden"] == 0 {
		t.Fatalf("shared capital base=%+v policy=%+v", base, r)
	}
	p.EntryPolicy = nil
	p.EntryPolicy = policyHandRegister(t, stocks, p, true, nil)
	cash := policyHandRun(t, stocks, p)
	if cash.Cash != 1000 || cash.Full.Capital != 1000 || cash.Accounting.Turnover != 0 || len(cash.Positions) != 0 || len(cash.Trades) != 0 || cash.EntryPolicy.Info.LiveAuthorized {
		t.Fatal("cash baseline or authority invalid")
	}
}
func TestBasketPolicyRestrictionsNeverBlockExistingExit(t *testing.T) {
	stocks, p := policyHandFixture(t)
	base := policyHandRun(t, stocks, p)
	p.EntryPolicy = policyHandRegister(t, stocks, p, false, []BasketEntryRule{{Ticker: "A", MinScoreAdd: .3, CompositeGateSub: .15}})
	r := policyHandRun(t, stocks, p)
	if len(r.Trades) != 1 || r.Trades[0].ExitTime != base.Trades[0].ExitTime || r.Cash != base.Cash || len(r.ExitEvents) != len(base.ExitEvents) || len(r.Positions) != 0 {
		t.Fatal("entry policy interfered with reductions")
	}
}
func TestBasketPolicyImmutableRoundTripAndAllGates(t *testing.T) {
	stocks, p := policyHandFixture(t)
	p.MinScore = .5
	p.RVOLMin = .5
	p.CompositeGate = .25
	rules := []BasketEntryRule{{Ticker: "A", MinScoreAdd: .1, RVOLAdd: .2, CompositeGateSub: .15}}
	policy := policyHandRegister(t, stocks, p, false, rules)
	rules[0].Forbid = true
	artifact := policy.Artifact()
	artifact[0] = 'x'
	parsed, e := ParseBasketEntryPolicy(policy.Artifact())
	if e != nil || parsed.Info().ID != policy.Info().ID {
		t.Fatal("roundtrip", e)
	}
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	for _, c := range []struct {
		score, comp, rvol float64
		reason            string
	}{{.9, 0, 1, ""}, {.55, 0, 1, "min_score"}, {.9, 0, .6, "rvol"}, {.9, -.1, 1, "composite"}, {math.NaN(), 0, 1, "feature_unavailable"}} {
		if reason := policy.screen("A", at, c.score, c.comp, c.rvol, p); reason != c.reason {
			t.Fatalf("gate got %q want %q", reason, c.reason)
		}
	}
	if policy.screen("B", at, 1, 0, 1, p) != "" || policy.screen("A", at.Add(2*time.Hour), 1, 0, 1, p) != "outside_policy_window" {
		t.Fatal("policy ticker/window scope")
	}
	raw, e := json.Marshal(struct{ Policy *BasketEntryPolicy }{policy})
	if e != nil {
		t.Fatal(e)
	}
	var round struct{ Policy *BasketEntryPolicy }
	if json.Unmarshal(raw, &round) != nil || !bytes.Equal(round.Policy.Artifact(), policy.Artifact()) {
		t.Fatal("policy parameter snapshot lost")
	}
}
func TestBasketPolicyChangedConfigurationOrDataFailsBeforeSignal(t *testing.T) {
	for _, kind := range []string{"price", "risk", "cost", "cutoff", "unknown_ticker", "negative_rule"} {
		stocks, p := policyHandFixture(t)
		policy := policyHandRegister(t, stocks, p, false, []BasketEntryRule{{Ticker: "A", Forbid: true}})
		switch kind {
		case "price":
			stocks[0].Candles[0].Volume++
		case "risk":
			p.Risk.MaxDailyLoss = .75
		case "cost":
			p.Cost.CommissionPct = .001
		case "cutoff":
			origin := policyHandOrigin()
			origin.SelectedThrough = origin.SelectedThrough.Add(24 * time.Hour)
			_, e := RegisterBasketEntryPolicy(stocks, p, origin, origin.SelectedThrough.Add(-time.Hour), origin.SelectedThrough.Add(time.Hour), false, nil)
			if e == nil {
				t.Fatal("future-derived policy accepted")
			}
			continue
		case "unknown_ticker":
			_, e := RegisterBasketEntryPolicy(stocks, p, policyHandOrigin(), policy.doc.From, policy.doc.Until, false, []BasketEntryRule{{Ticker: "MISSING", Forbid: true}})
			if e == nil {
				t.Fatal("unknown ticker ignored")
			}
			continue
		case "negative_rule":
			_, e := RegisterBasketEntryPolicy(stocks, p, policyHandOrigin(), policy.doc.From, policy.doc.Until, false, []BasketEntryRule{{Ticker: "A", MinScoreAdd: -.1}})
			if e == nil {
				t.Fatal("loosening accepted")
			}
			continue
		}
		p.EntryPolicy = policy
		if a := ValidateBasketInputs(stocks, p); a.FatalCount == 0 {
			t.Fatalf("changed %s accepted", kind)
		}
		if r := RunBasket(policyHandControl{}, stocks, p); r.Full.InputError == "" || r.Dates != 0 {
			t.Fatalf("changed %s reached strategy", kind)
		}
	}
}

func TestBasketPolicyRejectsOldCacheInsteadOfRebinding(t *testing.T) {
	// Both values and schema changed with full-precision scores. An old binding
	// must not be relabelled as the new execution model by a caller.
	raw := []byte(`{"ByTk":{},"Binding":{"Schema":"basket-signal-cache-binding-v2","DataID":"` + strings.Repeat("1", 64) + `","DefinitionID":"` + strings.Repeat("2", 64) + `","ValuesID":"` + strings.Repeat("3", 64) + `","EvalWindow":0}}`)
	var cache SignalCache
	if json.Unmarshal(raw, &cache) != nil {
		t.Fatal("old fixture")
	}
	stocks, p := policyHandFixture(t)
	for _, s := range stocks {
		cache.ByTk[s.Ticker] = make([]CachedBar, len(s.Candles))
	}
	p.Signals = &cache
	if a := ValidateBasketInputs(stocks, p); a.FailureCodes["cache_binding_missing_or_invalid"] == 0 {
		t.Fatal("old cache silently accepted")
	}
}
