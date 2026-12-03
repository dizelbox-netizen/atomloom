package main

import (
	"encoding/json"
	"reflect"
	"strings"

	"tradertip/internal/proactive"
)

const (
	rejectedReplayBuy     = "buy_decision"
	rejectedReplayBlocked = "no_buy_decision"
	rejectedReplayUnknown = "unverified"
	rejectedBreadthRule   = "широта"
)

type rejectedRuleReplay struct {
	ticker, rule                         string
	skipped, skipBreadth, skippedBreadth bool
	summaryOnly                          bool
	nextCandidateTag                     string
}

func (r *rejectedRuleReplay) skips(ticker, rule string) bool {
	if r == nil || r.ticker != ticker || r.rule != rule {
		return false
	}
	r.skipped = true
	return true
}

func (r *rejectedRuleReplay) skipsBreadth(ticker string, breadth trendBreadth) bool {
	if r == nil || !r.skipBreadth || r.ticker != ticker || breadth.Total == 0 {
		return false
	}
	r.skippedBreadth = true
	return true
}

type rejectedDecisionReplay struct {
	Status          string  `json:"status"`
	NextReason      string  `json:"nextReason,omitempty"`
	BuyLimit        float64 `json:"buyLimit,omitempty"`
	Shares          int     `json:"shares,omitempty"`
	ProactiveState  string  `json:"proactiveStateID,omitempty"`
	ParameterDigest string  `json:"parameterDigest,omitempty"`
}

// Only the committed parameter journal can supply this evidence to a sampler.
type rejectedProactiveEvidence struct {
	snapshot, parameterDigest string
}

func (e rejectedProactiveEvidence) verifiedState(env *decisionEnvelope) *proactive.RuntimeSnapshot {
	if !env.Services.Proactive || !decisionValidHash(e.parameterDigest) {
		return nil
	}
	state, err := readDecisionProactiveBefore(e.snapshot)
	if err != nil || state.AvailableAt(env.Input.At) != nil {
		return nil
	}
	native, err := state.Restore()
	if err != nil {
		return nil
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return nil
	}
	if _, err := replayDecisionEnvelopeProactive(raw, env.CodeID, native); err != nil {
		return nil
	}
	return state
}

func missingProactiveReplayCall(err error) bool {
	if err == nil {
		return false
	}
	issue := err.Error()
	return strings.HasPrefix(issue, "missing response for proactive.") ||
		strings.HasPrefix(issue, "dependency request/order mismatch") && strings.Contains(issue, "got proactive.")
}

func rejectedReplayVeto(tag, reason string) string {
	if !rejectedReasonMatches(tag, reason) {
		return ""
	}
	switch {
	case reason == "Фильтр боковика закрыл вход":
		return "hard-sideways"
	case tag == rejectedBookTag:
		return "range-score"
	case tag == "min-score" && strings.Contains(reason, "для пилотного входа"):
		return "pilot-score"
	default:
		return tag
	}
}

// A batch verifies its recorded decision and proactive state once. Each
// alternative still restores its own inputs and controller before deciding.
type rejectedReplayCycle struct {
	envelope         *decisionEnvelope
	evidence         rejectedProactiveEvidence
	originalChecked  bool
	originalMatches  bool
	proactiveChecked bool
	proactiveState   *proactive.RuntimeSnapshot
}

func (c *rejectedReplayCycle) verifyOriginal() bool {
	if !c.originalChecked {
		env := c.envelope
		original, err := executeDecisionWitness(env.Input, env.Services, &decisionTape{calls: env.Calls})
		c.originalMatches = err == nil && reflect.DeepEqual(original, env.Output)
		c.originalChecked = true
	}
	return c.originalMatches
}

func (c *rejectedReplayCycle) verifiedProactive() *proactive.RuntimeSnapshot {
	if !c.proactiveChecked {
		c.proactiveState = c.evidence.verifiedState(c.envelope)
		c.proactiveChecked = true
	}
	return c.proactiveState
}

func replayRejectedDecision(env *decisionEnvelope, origin rejectedBookOrigin, evidence rejectedProactiveEvidence) *rejectedDecisionReplay {
	cycle := rejectedReplayCycle{envelope: env, evidence: evidence}
	return cycle.replayDecision(origin)
}

func (c *rejectedReplayCycle) replayDecision(origin rejectedBookOrigin) *rejectedDecisionReplay {
	env := c.envelope
	if env == nil {
		return nil
	}
	unknown := &rejectedDecisionReplay{Status: rejectedReplayUnknown}
	if env.Digest != origin.EnvelopeDigest || env.CodeID != origin.CodeID ||
		!env.Input.At.Equal(origin.DecisionAt) ||
		origin.CandidateIndex < 0 || origin.CandidateIndex >= len(env.Output.Candidates) {
		return unknown
	}
	candidate := env.Output.Candidates[origin.CandidateIndex]
	q, err := candidate.Quote.restore()
	rule := rejectedReplayVeto(origin.Tag, origin.Reason)
	if err != nil || q.Ticker != origin.Ticker || candidate.Tag != origin.Tag || candidate.Direction != "long" ||
		!candidate.At.Equal(origin.DecisionAt) || q.BuyLimit != origin.BuyLimit || q.Score != origin.Score ||
		rule == "" {
		return unknown
	}
	if !c.verifyOriginal() {
		return unknown
	}
	matches := false
	for _, rejection := range env.Output.Rejections {
		if rejection.Ticker == origin.Ticker && rejection.Direction == "лонг" && rejection.Reason == origin.Reason {
			matches = true
		}
	}
	if !matches {
		return unknown
	}
	for _, action := range env.Output.Actions {
		if action.Ticker == origin.Ticker && action.IsBuy && !action.Cover {
			return unknown
		}
	}
	return c.runReplay(origin, rule, false)
}

func (c *rejectedReplayCycle) runReplay(origin rejectedBookOrigin, rule string, skipBreadth bool) *rejectedDecisionReplay {
	env := c.envelope
	unknown := &rejectedDecisionReplay{Status: rejectedReplayUnknown}
	replay := &rejectedRuleReplay{ticker: origin.Ticker, rule: rule, skipBreadth: skipBreadth, summaryOnly: true}
	alternate, err := executeDecisionWitnessWithRejection(env.Input, env.Services, &decisionTape{calls: env.Calls}, nil, replay)
	result := &rejectedDecisionReplay{Status: rejectedReplayBlocked}
	if missingProactiveReplayCall(err) {
		state := c.verifiedProactive()
		if state == nil {
			return unknown
		}
		native, restoreErr := state.Restore()
		if restoreErr != nil {
			return unknown
		}
		calls := make([]decisionCall, 0, len(env.Calls))
		for _, call := range env.Calls {
			if !strings.HasPrefix(call.Method, "proactive.") {
				calls = append(calls, call)
			}
		}
		replay.skipped, replay.skippedBreadth = false, false
		replay.nextCandidateTag = ""
		alternate, err = executeDecisionWitnessWithRejection(env.Input, env.Services, &decisionTape{calls: calls}, native, replay)
		result.ProactiveState, result.ParameterDigest = state.ID(), c.evidence.parameterDigest
	}
	if err != nil || !replay.skipped || skipBreadth && !replay.skippedBreadth {
		return unknown
	}
	var buy *Action
	var otherActions []Action
	for i := range alternate.Actions {
		action := &alternate.Actions[i]
		if action.Ticker == origin.Ticker && action.IsBuy && !action.Cover {
			if buy != nil || action.Shares <= 0 || action.Price <= 0 || !fillNumber(action.Price) {
				return unknown
			}
			buy = action
		} else {
			otherActions = append(otherActions, *action)
		}
	}
	if len(otherActions) != len(env.Output.Actions) || len(otherActions) > 0 && !reflect.DeepEqual(otherActions, env.Output.Actions) {
		return unknown
	}
	if buy != nil {
		result.Status, result.BuyLimit, result.Shares = rejectedReplayBuy, buy.Price, buy.Shares
		return result
	}
	for _, rejection := range alternate.Rejections {
		if rejection.Ticker == origin.Ticker && rejection.Direction == "лонг" {
			result.NextReason = rejection.Reason
			return result
		}
	}
	result.NextReason = replay.nextCandidateTag
	return result
}

// The pair is meaningful only when removing the first refusal reaches the
// numerical breadth check. Missing breadth data is never treated as a veto
// that a counterfactual can remove.
func (c *rejectedReplayCycle) breadthPair(origin rejectedBookOrigin) (first, pair *rejectedDecisionReplay) {
	single := c.replayDecision(origin)
	if single == nil || single.Status != rejectedReplayBlocked || !strings.HasPrefix(single.NextReason, trendBreadthRefusalPrefix) {
		return nil, nil
	}
	both := c.runReplay(origin, rejectedReplayVeto(origin.Tag, origin.Reason), true)
	if both.Status != rejectedReplayBuy {
		return nil, nil
	}
	return single, both
}
