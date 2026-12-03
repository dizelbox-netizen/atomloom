package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"reflect"
	"time"
	"tradertip/internal/ai2runtime"
	"tradertip/internal/executionprofile"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

type ai2RuntimeBinding struct {
	Status                string    `json:"status"`
	ReadOnly              bool      `json:"readOnly"`
	ComponentOnly         bool      `json:"componentOnly"`
	SourceProfileID       string    `json:"sourceProfileID"`
	RuntimeID             string    `json:"runtimeID"`
	RulesID               string    `json:"rulesID"`
	TraceSHA256           string    `json:"traceSHA256"`
	DecisionSHA256        string    `json:"decisionSHA256"`
	CodeID                string    `json:"codeID"`
	At                    time.Time `json:"at"`
	Ticker                string    `json:"ticker"`
	CandidateEligible     bool      `json:"candidateEligible"`
	ReleaseID             string    `json:"releaseID"`
	FullProfileReady      bool      `json:"fullProfileReady"`
	IndependentlyAttested bool      `json:"independentlyAttested"`
	ValidatedOOS          bool      `json:"validatedOOS"`
	ExecutionAuthorized   bool      `json:"executionAuthorized"`
	LiveApproved          bool      `json:"liveApproved"`
}

func verifyAI2RuntimeBinding(profile, traceRaw, decision []byte, expectedCode string) (ai2RuntimeBinding, error) {
	var result ai2RuntimeBinding
	source, err := executionprofile.Parse(profile)
	if err != nil {
		return result, err
	}
	var doc struct {
		Components []struct{ Name, Artifact string }
	}
	if json.Unmarshal(source.Artifact(), &doc) != nil {
		return result, fmt.Errorf("source profile invalid")
	}
	var state *ai2runtime.Snapshot
	for _, part := range doc.Components {
		if part.Name == "ai2" {
			state, err = ai2runtime.Parse([]byte(part.Artifact))
			if err != nil {
				return result, err
			}
		}
	}
	if state == nil {
		return result, fmt.Errorf("AI2 runtime absent")
	}
	if _, err = replayDecisionEnvelope(decision, expectedCode); err != nil {
		return result, err
	}
	var envelope decisionEnvelope
	var trace ai2ProviderTrace
	if err = decisionStrictJSON(decision, &envelope); err != nil {
		return result, err
	}
	if len(traceRaw) > ai2runtime.MaxBytes+1<<20 {
		return result, fmt.Errorf("AI2 trace budget")
	}
	if err = decisionStrictJSON(traceRaw, &trace); err != nil {
		return result, err
	}
	if trace.Issue != "" || trace.At.IsZero() || !trace.At.Equal(envelope.Input.At) || !bytes.Equal([]byte(trace.State), state.Artifact()) {
		return result, fmt.Errorf("AI2 observation differs from profile")
	}
	replayed, err := state.At(trace.Ticker, trace.At)
	if err != nil {
		return result, err
	}
	if !reflect.DeepEqual(trace.Module, replayed.Module) || !reflect.DeepEqual(trace.Forecast, replayed.Forecast) {
		return result, fmt.Errorf("AI2 provider result differs from replay")
	}
	matched := 0
	for _, wire := range envelope.Input.Quotes {
		quote, err := wire.restore()
		if err != nil {
			return result, err
		}
		if quote.Ticker != trace.Ticker {
			continue
		}
		matched++
		for _, p := range []struct {
			r strategy.Result
			i int
		}{{replayed.Module, 13}, {replayed.Forecast, 14}} {
			score, scoreOK := quote.StratsMap[p.r.Name]
			fired, firedOK := quote.StratsFired[p.r.Name]
			if !scoreOK || !firedOK || score != p.r.Score || fired != p.r.Fired {
				return result, fmt.Errorf("decision consumed another AI2 result")
			}
			if len(quote.Strats) != 0 && (len(quote.Strats) != strategy.NStrategies || quote.Strats[p.i] != p.r.Score) {
				return result, fmt.Errorf("AI2 strategy vector differs")
			}
		}
	}
	if matched != 1 {
		return result, fmt.Errorf("unique AI2 consumed ticker required")
	}
	return ai2RuntimeBinding{Status: "VERIFIED_AI2_RUNTIME_BINDING", ReadOnly: true, ComponentOnly: true, SourceProfileID: source.Info().ID, RuntimeID: state.ID(), RulesID: state.Rules().ID(), TraceSHA256: researchstore.Hash(traceRaw), DecisionSHA256: researchstore.Hash(decision), CodeID: envelope.CodeID, At: trace.At, Ticker: trace.Ticker, CandidateEligible: replayed.CandidateEligible, ReleaseID: replayed.ReleaseID}, nil
}
func runAI2RuntimeCheck(args []string, out, stderr io.Writer) error {
	f := flag.NewFlagSet("ai2-runtime-check", flag.ContinueOnError)
	f.SetOutput(stderr)
	p := f.String("profile", "", "captured source profile")
	ps := f.String("expected-profile-sha256", "", "independent profile pin")
	t := f.String("trace", "", "observed provider call")
	ts := f.String("expected-trace-sha256", "", "independent observation pin")
	d := f.String("decision", "", "consumed DecisionEnvelope")
	ds := f.String("expected-decision-sha256", "", "independent decision pin")
	code := f.String("code-sha256", "", "independently expected code identity")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *p == "" || *t == "" || *d == "" || !decisionValidHash(*ps) || !decisionValidHash(*ts) || !decisionValidHash(*ds) || !decisionValidHash(*code) {
		return fmt.Errorf("pinned profile, observation, decision and code required")
	}
	raws := make([][]byte, 3)
	for i, file := range []struct {
		path, pin string
		budget    int
	}{{*p, *ps, executionprofile.MaxBytes}, {*t, *ts, ai2runtime.MaxBytes + 1<<20}, {*d, *ds, decisionEnvelopeMaxBytes}} {
		raw, err := researchstore.ReadFile(file.path, file.budget)
		if err != nil || researchstore.Hash(raw) != file.pin {
			return fmt.Errorf("AI2 input unavailable or identity differs")
		}
		raws[i] = raw
	}
	result, err := verifyAI2RuntimeBinding(raws[0], raws[1], raws[2], *code)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}
