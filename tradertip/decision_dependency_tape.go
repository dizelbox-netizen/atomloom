package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/tune"
)

const decisionMaxCalls = 65536

// One ordered transcript, shared by all dependencies. Recording calls the
// supplied observation provider once; replay has no access to that provider.
type decisionTape struct {
	recording   bool
	live        decisionDependencies
	provider    tune.ParamProvider
	calls       []decisionCall
	next, bytes int
	err         error
}

func decisionInvoke[T any](t *decisionTape, method string, request any, live func() T) (result T) {
	if t.err != nil {
		return
	}
	req, err := json.Marshal(request)
	if err != nil {
		t.err = fmt.Errorf("%s request: %w", method, err)
		return
	}
	var response json.RawMessage
	if t.recording {
		if len(t.calls) >= decisionMaxCalls {
			t.err = fmt.Errorf("dependency call budget exceeded")
			return
		}
		response, err = json.Marshal(live())
		if err != nil {
			t.err = fmt.Errorf("%s response: %w", method, err)
			return
		}
		t.bytes += len(req) + len(response) + len(method)
		if t.bytes > decisionEnvelopeMaxBytes {
			t.err = fmt.Errorf("dependency byte budget exceeded")
			return
		}
		t.calls = append(t.calls, decisionCall{Method: method, Request: req, Response: response})
	} else {
		if t.next >= len(t.calls) {
			t.err = fmt.Errorf("missing response for %s", method)
			return
		}
		call := t.calls[t.next]
		// JSON object order/spacing is immaterial, but types and values are exact.
		var expected any
		dec := json.NewDecoder(bytes.NewReader(call.Request))
		dec.UseNumber()
		if err = dec.Decode(&expected); err != nil {
			t.err = err
			return
		}
		canonical, err := json.Marshal(expected)
		var actual any
		dec = json.NewDecoder(bytes.NewReader(req))
		dec.UseNumber()
		if decodeErr := dec.Decode(&actual); decodeErr != nil {
			t.err = decodeErr
			return
		}
		actualRaw, marshalErr := json.Marshal(actual)
		if err != nil || marshalErr != nil || call.Method != method || !bytes.Equal(canonical, actualRaw) {
			t.err = fmt.Errorf("dependency request/order mismatch at %d: expected %s, got %s", t.next, call.Method, method)
			return
		}
		t.next++
		response = call.Response
	}
	if err = decisionStrictJSON(response, &result); err != nil {
		t.err = fmt.Errorf("%s response: %w", method, err)
	}
	return
}

type decisionFilterRequest struct {
	Ticker, Day string
	At          time.Time
	Price       float64
	Direction   int
	AIScore     float64
}
type decisionFilterResponse struct {
	Allowed    bool
	Reason     string
	Branch     *proactive.BranchSnapshot
	Multiplier float64
}
type decisionBranchRequest struct{ Ticker, ID string }
type decisionBranchResponse struct{ Branch *proactive.BranchSnapshot }
type decisionExitRequest struct {
	Branch         *proactive.BranchSnapshot
	Price, Average float64
	Long           bool
	Bars, Step     int
	Volume         float64
}
type decisionExitResponse struct {
	Exit   bool
	Reason string
}
type decisionResistanceRequest struct {
	Ticker string
	Price  float64
}

type decisionProactiveTape struct{ t *decisionTape }

func (p *decisionProactiveTape) Filter(ticker, day string, at time.Time, price float64, dir int, ai float64) (bool, string, *proactive.Branch, float64) {
	r := decisionInvoke(p.t, "proactive.Filter", decisionFilterRequest{ticker, day, at, price, dir, ai}, func() decisionFilterResponse {
		ok, why, b, m := p.t.live.Proactive.Filter(ticker, day, at, price, dir, ai)
		return decisionFilterResponse{ok, why, proactive.SnapshotBranch(b), m}
	})
	return r.Allowed, r.Reason, r.Branch.Restore(), r.Multiplier
}
func (p *decisionProactiveTape) BranchByID(ticker, id string) *proactive.Branch {
	r := decisionInvoke(p.t, "proactive.BranchByID", decisionBranchRequest{ticker, id}, func() decisionBranchResponse {
		return decisionBranchResponse{proactive.SnapshotBranch(p.t.live.Proactive.BranchByID(ticker, id))}
	})
	return r.Branch.Restore()
}
func (p *decisionProactiveTape) ExitCheck(b *proactive.Branch, price, avg float64, long bool, bars, step int, vol float64) (bool, string) {
	r := decisionInvoke(p.t, "proactive.ExitCheck", decisionExitRequest{proactive.SnapshotBranch(b), price, avg, long, bars, step, vol}, func() decisionExitResponse {
		ok, why := p.t.live.Proactive.ExitCheck(b, price, avg, long, bars, step, vol)
		return decisionExitResponse{ok, why}
	})
	return r.Exit, r.Reason
}
func (p *decisionProactiveTape) PlanATR(ticker string) float64 {
	return decisionInvoke(p.t, "proactive.PlanATR", ticker, func() float64 { return p.t.live.Proactive.PlanATR(ticker) })
}
func (p *decisionProactiveTape) ResistAbove(ticker string, price float64) float64 {
	return decisionInvoke(p.t, "proactive.ResistAbove", decisionResistanceRequest{ticker, price}, func() float64 { return p.t.live.Proactive.ResistAbove(ticker, price) })
}

type decisionRulesTape struct{ t *decisionTape }

func (r *decisionRulesTape) Enabled(id string) bool {
	return decisionInvoke(r.t, "rules.Enabled", id, func() bool { return r.t.live.Rules.Enabled(id) })
}
func (r *decisionRulesTape) ScalePct(id string) float64 {
	return decisionInvoke(r.t, "rules.ScalePct", id, func() float64 { return r.t.live.Rules.ScalePct(id) })
}

type decisionTuneTape struct{ t *decisionTape }

func (p *decisionTuneTape) Active(ctx tune.EntryCtx) tune.Thresholds {
	return decisionInvoke(p.t, "tune.Active", ctx, func() tune.Thresholds { return p.t.provider.Active(ctx) })
}

// These operations are outside the decision observation boundary. Fail closed
// if a future decision implementation starts training/reporting through it.
func (p *decisionTuneTape) Observe(tune.EntryCtx, tune.Outcome, time.Time) { p.unsupported("Observe") }
func (p *decisionTuneTape) Report(time.Time, float64, float64)             { p.unsupported("Report") }
func (p *decisionTuneTape) Version() string                                { p.unsupported("Version"); return "" }
func (p *decisionTuneTape) Close()                                         { p.unsupported("Close") }
func (p *decisionTuneTape) unsupported(method string) {
	if p.t.err == nil {
		p.t.err = fmt.Errorf("unsupported decision dependency tune.%s", method)
	}
}
