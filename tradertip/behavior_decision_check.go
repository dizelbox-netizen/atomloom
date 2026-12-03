package main

// Read-only component binding check. It replays the recorded decision and
// reconstructs behavior from inputs. It does not call the broker or authorize it.
import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/executionprofile"
	"tradertip/internal/researchstore"
)

type behaviorDecisionBinding struct {
	Status                   string    `json:"status"`
	ReadOnly                 bool      `json:"readOnly"`
	ComponentOnly            bool      `json:"componentOnly"`
	SourceProfileID          string    `json:"sourceProfileID"`
	RuntimeID                string    `json:"runtimeID"`
	ParametersID             string    `json:"parametersID"`
	DecisionSHA256           string    `json:"decisionSHA256"`
	DecisionDigest           string    `json:"decisionDigest"`
	CodeID                   string    `json:"codeID"`
	At                       time.Time `json:"at"`
	Tickers                  int       `json:"tickers"`
	Ready                    int       `json:"ready"`
	MissingOrExpiredContexts int       `json:"missingOrExpiredContexts"`
	FullProfileReady         bool      `json:"fullProfileReady"`
	IndependentlyAttested    bool      `json:"independentlyAttested"`
	ExecutionAuthorized      bool      `json:"executionAuthorized"`
	LiveApproved             bool      `json:"liveApproved"`
}

func behaviorComponent(raw []byte) (*behavior.RuntimeSnapshot, error) {
	source, e := executionprofile.Parse(raw)
	if e != nil {
		return nil, e
	}
	var doc struct {
		Components []struct {
			Name     string `json:"name"`
			Artifact string `json:"artifact"`
		} `json:"components"`
	}
	if json.Unmarshal(source.Artifact(), &doc) != nil {
		return nil, fmt.Errorf("behavior source profile invalid")
	}
	for _, part := range doc.Components {
		if part.Name == "behavior" {
			return behavior.ParseRuntime([]byte(part.Artifact))
		}
	}
	return nil, fmt.Errorf("behavior runtime binding absent")
}
func normalizedBehaviorPassports(raw []byte) ([]byte, error) {
	var passports map[string]*behavior.StockBehavior
	if e := decisionStrictJSON(raw, &passports); e != nil {
		return nil, e
	}
	for _, p := range passports {
		if p == nil {
			return nil, fmt.Errorf("behavior decision passport absent")
		}
		p.First = p.First.UTC().Round(0)
		p.Last = p.Last.UTC().Round(0)
	}
	return json.Marshal(passports)
}
func verifyBehaviorDecisionBinding(profile, decision []byte, expectedCode string) (behaviorDecisionBinding, error) {
	var result behaviorDecisionBinding
	source, e := executionprofile.Parse(profile)
	if e != nil {
		return result, e
	}
	state, e := behaviorComponent(profile)
	if e != nil {
		return result, e
	}
	if _, e = replayDecisionEnvelope(decision, expectedCode); e != nil {
		return result, e
	}
	var envelope decisionEnvelope
	if e = decisionStrictJSON(decision, &envelope); e != nil {
		return result, e
	}
	priors, ids, e := state.PriorsAt(envelope.Input.At)
	if e != nil {
		return result, e
	}
	if e = state.Parameters().CheckAvailableAt(envelope.Input.At); e != nil {
		return result, e
	}
	actual, e := normalizedBehaviorPassports(envelope.Input.Config["Behavior"])
	if e != nil {
		return result, e
	}
	expected, e := normalizedBehaviorPassports(state.Parameters().NativePassportsArtifact())
	if e != nil || !bytes.Equal(actual, expected) {
		return result, fmt.Errorf("behavior decision parameters differ from source profile")
	}
	var consumed map[string]behavior.Prior
	if e = decisionStrictJSON(envelope.Input.Config["BehaviorPriors"], &consumed); e != nil {
		return result, e
	}
	actual, _ = json.Marshal(consumed)
	expected, _ = json.Marshal(priors)
	if !bytes.Equal(actual, expected) {
		return result, fmt.Errorf("behavior decision prior differs from reconstructed market context")
	}
	for _, wire := range envelope.Input.Quotes {
		q, e := wire.restore()
		if e != nil {
			return result, e
		}
		if q.BehaviorStateID != ids[q.Ticker] {
			return result, fmt.Errorf("behavior quote is bound to another context")
		}
	}
	ready := 0
	for _, id := range ids {
		if id != "" {
			ready++
		}
	}
	result = behaviorDecisionBinding{Status: "VERIFIED_BEHAVIOR_DECISION_BINDING", ReadOnly: true, ComponentOnly: true, SourceProfileID: source.Info().ID, RuntimeID: state.ID(), ParametersID: state.Parameters().Info().ID, DecisionSHA256: researchstore.Hash(decision), DecisionDigest: envelope.Digest, CodeID: envelope.CodeID, At: envelope.Input.At, Tickers: len(ids), Ready: ready, MissingOrExpiredContexts: len(ids) - ready}
	return result, nil
}
func runBehaviorDecisionCheck(args []string, out, stderr io.Writer) error {
	f := flag.NewFlagSet("behavior-decision-check", flag.ContinueOnError)
	f.SetOutput(stderr)
	profile := f.String("profile", "", "exact captured source profile")
	expectedProfile := f.String("expected-profile-sha256", "", "required source profile identity")
	decision := f.String("decision", "", "exact DecisionEnvelope file")
	expectedDecision := f.String("expected-decision-sha256", "", "required decision file identity")
	code := f.String("code-sha256", "", "required independently expected replay code identity")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 || *profile == "" || *decision == "" || !decisionValidHash(*expectedProfile) || !decisionValidHash(*expectedDecision) || !decisionValidHash(*code) {
		return fmt.Errorf("pinned profile, decision and code identities required")
	}
	p, e := researchstore.ReadFile(*profile, executionprofile.MaxBytes)
	if e != nil {
		return fmt.Errorf("behavior profile file unavailable")
	}
	d, e := researchstore.ReadFile(*decision, decisionEnvelopeMaxBytes)
	if e != nil {
		return fmt.Errorf("decision file unavailable")
	}
	if researchstore.Hash(p) != *expectedProfile || researchstore.Hash(d) != *expectedDecision {
		return fmt.Errorf("behavior input identity differs")
	}
	result, e := verifyBehaviorDecisionBinding(p, d, *code)
	if e != nil {
		return e
	}
	return json.NewEncoder(out).Encode(result)
}
