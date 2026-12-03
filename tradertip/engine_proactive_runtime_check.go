package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"
	"tradertip/internal/executionprofile"
	"tradertip/internal/proactive"
	"tradertip/internal/researchstore"
)

// Recompute each actual controller method and compare against the tape. Other
// dependencies remain separately recorded; this is a component binding only.
type verifiedRuntimeProactive struct {
	native   decisionProactive
	recorded decisionProactive
	tape     *decisionTape
}

func (p *verifiedRuntimeProactive) check(a, b any) {
	if !reflect.DeepEqual(a, b) {
		p.tape.err = fmt.Errorf("proactive response differs from captured controller state")
	}
}
func (p *verifiedRuntimeProactive) Filter(ticker, date string, at time.Time, price float64, dir int, ai float64) (bool, string, *proactive.Branch, float64) {
	a, b, c, d := p.native.Filter(ticker, date, at, price, dir, ai)
	x, y, z, w := p.recorded.Filter(ticker, date, at, price, dir, ai)
	p.check(decisionFilterResponse{a, b, proactive.SnapshotBranch(c), d}, decisionFilterResponse{x, y, proactive.SnapshotBranch(z), w})
	return a, b, c, d
}
func (p *verifiedRuntimeProactive) BranchByID(ticker, id string) *proactive.Branch {
	a := p.native.BranchByID(ticker, id)
	b := p.recorded.BranchByID(ticker, id)
	p.check(proactive.SnapshotBranch(a), proactive.SnapshotBranch(b))
	return a
}
func (p *verifiedRuntimeProactive) ExitCheck(br *proactive.Branch, price, average float64, long bool, bars, step int, volume float64) (bool, string) {
	a, b := p.native.ExitCheck(br, price, average, long, bars, step, volume)
	x, y := p.recorded.ExitCheck(br, price, average, long, bars, step, volume)
	p.check(decisionExitResponse{a, b}, decisionExitResponse{x, y})
	return a, b
}
func (p *verifiedRuntimeProactive) PlanATR(ticker string) float64 {
	a := p.native.PlanATR(ticker)
	b := p.recorded.PlanATR(ticker)
	p.check(a, b)
	return a
}
func (p *verifiedRuntimeProactive) ResistAbove(ticker string, price float64) float64 {
	a := p.native.ResistAbove(ticker, price)
	b := p.recorded.ResistAbove(ticker, price)
	p.check(a, b)
	return a
}

type proactiveRuntimeBinding struct {
	Status                string    `json:"status"`
	ReadOnly              bool      `json:"readOnly"`
	ComponentOnly         bool      `json:"componentOnly"`
	SourceProfileID       string    `json:"sourceProfileID"`
	BeforeID              string    `json:"beforeID"`
	AfterID               string    `json:"afterID"`
	RulesID               string    `json:"rulesID"`
	DecisionSHA256        string    `json:"decisionSHA256"`
	CodeID                string    `json:"codeID"`
	At                    time.Time `json:"at"`
	CallsVerified         int       `json:"callsVerified"`
	FullProfileReady      bool      `json:"fullProfileReady"`
	IndependentlyAttested bool      `json:"independentlyAttested"`
	ValidatedOOS          bool      `json:"validatedOOS"`
	ExecutionAuthorized   bool      `json:"executionAuthorized"`
	LiveApproved          bool      `json:"liveApproved"`
}

func verifyProactiveRuntimeBinding(profile, afterRaw, decision []byte, code string) (proactiveRuntimeBinding, error) {
	var result proactiveRuntimeBinding
	source, e := executionprofile.Parse(profile)
	if e != nil {
		return result, e
	}
	var doc struct {
		Components []struct{ Name, Artifact string }
	}
	if json.Unmarshal(source.Artifact(), &doc) != nil {
		return result, fmt.Errorf("source profile invalid")
	}
	var before *proactive.RuntimeSnapshot
	for _, part := range doc.Components {
		if part.Name == "proactive" {
			before, e = proactive.ParseRuntime([]byte(part.Artifact))
			if e != nil {
				return result, e
			}
		}
	}
	if before == nil {
		return result, fmt.Errorf("proactive runtime absent")
	}
	after, e := proactive.ParseRuntime(afterRaw)
	if e != nil {
		return result, e
	}
	var envelope decisionEnvelope
	if e = decisionStrictJSON(decision, &envelope); e != nil {
		return result, e
	}
	if e = before.AvailableAt(envelope.Input.At); e != nil {
		return result, e
	}
	native, e := before.Restore()
	if e != nil {
		return result, e
	}
	if _, e = replayDecisionEnvelopeProactive(decision, code, native); e != nil {
		return result, e
	}
	replayed, e := native.TrySnapshotRuntime()
	if e != nil {
		return result, e
	}
	if !bytes.Equal(replayed.Artifact(), after.Artifact()) {
		return result, fmt.Errorf("proactive post-decision state differs from actual transition")
	}
	verified := 0
	for _, call := range envelope.Calls {
		if strings.HasPrefix(call.Method, "proactive.") {
			verified++
		}
	}
	if verified == 0 {
		return result, fmt.Errorf("no consumed proactive calls")
	}
	return proactiveRuntimeBinding{Status: "VERIFIED_PROACTIVE_RUNTIME_BINDING", ReadOnly: true, ComponentOnly: true, SourceProfileID: source.Info().ID, BeforeID: before.ID(), AfterID: after.ID(), RulesID: before.Rules().ID(), DecisionSHA256: researchstore.Hash(decision), CodeID: envelope.CodeID, At: envelope.Input.At, CallsVerified: verified}, nil
}
func runProactiveRuntimeCheck(args []string, out, stderr io.Writer) error {
	f := flag.NewFlagSet("proactive-runtime-check", flag.ContinueOnError)
	f.SetOutput(stderr)
	p := f.String("profile", "", "captured source profile")
	ps := f.String("expected-profile-sha256", "", "independent source pin")
	a := f.String("after", "", "actual post-decision controller state")
	as := f.String("expected-after-sha256", "", "independent post-state pin")
	d := f.String("decision", "", "consumed DecisionEnvelope")
	ds := f.String("expected-decision-sha256", "", "independent decision pin")
	code := f.String("code-sha256", "", "independently expected code identity")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 || *p == "" || *a == "" || *d == "" || !decisionValidHash(*ps) || !decisionValidHash(*as) || !decisionValidHash(*ds) || !decisionValidHash(*code) {
		return fmt.Errorf("pinned source, post-state, decision and code required")
	}
	raws := make([][]byte, 3)
	for i, file := range []struct {
		path, pin string
		budget    int
	}{{*p, *ps, executionprofile.MaxBytes}, {*a, *as, proactive.RuntimeMaxBytes}, {*d, *ds, decisionEnvelopeMaxBytes}} {
		raw, e := researchstore.ReadFile(file.path, file.budget)
		if e != nil || researchstore.Hash(raw) != file.pin {
			return fmt.Errorf("proactive input unavailable or identity differs")
		}
		raws[i] = raw
	}
	result, e := verifyProactiveRuntimeBinding(raws[0], raws[1], raws[2], *code)
	if e != nil {
		return e
	}
	return json.NewEncoder(out).Encode(result)
}
