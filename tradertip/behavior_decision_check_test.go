package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/moex"
	"tradertip/internal/researchstore"
	"tradertip/internal/trades"
)

func actualBehaviorDecisionFixture(t *testing.T, kind string) ([]byte, []byte, decisionArguments, string) {
	t.Helper()
	at := behNow()
	a := decisionTestArguments()
	a.At = at
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	e.cfg = a.Config
	passport := behaviorFixturePassport(at)
	if kind == "primary-veto" || kind == "history-veto" {
		passport.Drawdowns = []behavior.DDStat{{Bucket: 1, N: 100, Up5: .2, Stable: true}}
	}
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": passport})
	switch kind {
	case "unobserved":
	case "primary-veto":
		e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 21, 92)}, at, 5)
	case "history-veto":
		src := historySource(at, 20)
		src.fn = func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
			bars := historyFixture(at, 20)
			bars[0].Close, bars[0].High = 120, 121
			return bars, nil
		}
		loader, _ := historyLoaderAt(at)
		loader.snapshot(context.Background(), src, e.behConfigGeneration, []string{"SBER"}, at)
		waitHistory(t, loader)
		batch := loader.snapshot(context.Background(), src, e.behConfigGeneration, []string{"SBER"}, at)
		primary := []moex.Candle{{Begin: at.Add(-5 * time.Minute), Open: 102, High: 109, Low: 101, Close: 108, Volume: 100}}
		if err := e.behaviorUpdateWithHistoryContext(context.Background(), map[string][]moex.Candle{"SBER": primary}, at, 5, &batch); err != nil {
			t.Fatal(err)
		}
	default:
		e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 100)}, at, 5)
	}
	if kind == "expired" {
		a.At = at.Add(trades.EntrySignalTTL)
	}
	source, err := e.captureCandidateProfileAt(a.At)
	if err != nil {
		t.Fatal(err)
	}
	if c := candidatePart(t, source, "behavior"); c.State != "CAPTURED" {
		e.mu.Lock()
		r := e.behRuntime["SBER"]
		e.mu.Unlock()
		t.Fatal("runtime witness unavailable", c, r.contextIssue)
	}
	e.mu.Lock()
	a.Config = e.cfg
	a.Config.BehaviorPriors = e.behaviorPriorsAtLocked(a.At)
	e.mu.Unlock()
	e.attachBehaviorQuotes(a.Quotes, a.At)
	a.Instruments["SBER"] = decisionInstrument{Lot: 10, Tick: .01, KnownAt: a.At.Add(-time.Hour), Source: "synthetic-test-only"}
	code := os.Getenv("TRADERTIP_BEHAVIOR_RUNTIME_CODE_ID")
	if code == "" {
		code = decisionTestCode
	}
	_, envelope, err := observeDecision(a, code, func(string) int { return 10 }, decisionDependencies{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if kind == "primary-ready" && len(envelope.Output.Actions) != 1 {
		t.Fatal("neutral control should propose one synthetic buy", envelope.Output.Actions)
	}
	if kind != "primary-ready" && len(envelope.Output.Actions) != 0 {
		t.Fatal("blocked or vetoed context proposed a buy", kind, envelope.Output.Actions)
	}
	if b.buys+b.sells+b.cancels != 0 {
		t.Fatal("binding touched broker")
	}
	return source.Artifact(), raw, a, code
}
func TestBehaviorRuntimeActualDecisionChain(t *testing.T) {
	for _, kind := range []string{"primary-ready", "primary-veto", "history-veto", "unobserved", "expired"} {
		t.Run(kind, func(t *testing.T) {
			profile, decision, _, code := actualBehaviorDecisionFixture(t, kind)
			result, err := verifyBehaviorDecisionBinding(profile, decision, code)
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != "VERIFIED_BEHAVIOR_DECISION_BINDING" || !result.ComponentOnly || result.ExecutionAuthorized || result.LiveApproved || result.FullProfileReady || result.IndependentlyAttested {
				t.Fatal(result)
			}
			if result.Ready != (map[string]int{"primary-ready": 1, "primary-veto": 1, "history-veto": 1, "unobserved": 0, "expired": 0})[kind] {
				t.Fatal(kind, result)
			}
			if folder := os.Getenv("TRADERTIP_BEHAVIOR_RUNTIME_EXPORT"); folder != "" {
				if err := os.MkdirAll(folder, 0700); err != nil {
					t.Fatal(err)
				}
				for suffix, raw := range map[string][]byte{"profile.json": profile, "decision.json": decision} {
					if err := os.WriteFile(filepath.Join(folder, kind+"-"+suffix), raw, 0600); err != nil {
						t.Fatal(err)
					}
				}
				raw, _ := json.Marshal(result)
				if err := os.WriteFile(filepath.Join(folder, kind+"-result.json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
func TestBehaviorRuntimeBindingRejectsConsistentButForeignDecision(t *testing.T) {
	for _, kind := range []string{"primary-ready", "primary-veto"} {
		t.Run(kind, func(t *testing.T) {
			profile, _, args, code := actualBehaviorDecisionFixture(t, kind)
			// Create a fully self-consistent native decision, including a correct digest,
			// but consume a foreign prior. Decision replay alone cannot catch this.
			if kind == "primary-ready" {
				args.Config.BehaviorPriors = map[string]behavior.Prior{"SBER": {VetoLong: true, Why: "foreign"}}
			} else {
				args.Config.BehaviorPriors = map[string]behavior.Prior{"SBER": {}}
			}
			_, envelope, err := observeDecision(args, code, func(string) int { return 10 }, decisionDependencies{}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(envelope)
			if _, err := replayDecisionEnvelope(raw, code); err != nil {
				t.Fatal("negative fixture is not a consistent decision", err)
			}
			if _, err := verifyBehaviorDecisionBinding(profile, raw, code); err == nil {
				t.Fatal("consistent foreign prior accepted")
			}
		})
	}
}
func TestBehaviorRuntimeBindingRejectsQuoteAndCodeSwap(t *testing.T) {
	profile, _, args, code := actualBehaviorDecisionFixture(t, "primary-ready")
	args.Quotes[0].BehaviorStateID = strings.Repeat("b", 64)
	_, envelope, err := observeDecision(args, code, func(string) int { return 10 }, decisionDependencies{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(envelope)
	if _, err := verifyBehaviorDecisionBinding(profile, raw, code); err == nil {
		t.Fatal("foreign quote state accepted")
	}
	if _, err := verifyBehaviorDecisionBinding(profile, raw, strings.Repeat("c", 64)); err == nil {
		t.Fatal("foreign code accepted")
	}
}
func TestBehaviorRuntimeCLIRequiresIndependentPins(t *testing.T) {
	profile, decision, _, code := actualBehaviorDecisionFixture(t, "primary-ready")
	dir := t.TempDir()
	p, d := filepath.Join(dir, "profile.json"), filepath.Join(dir, "decision.json")
	if err := os.WriteFile(p, profile, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d, decision, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--profile", p, "--expected-profile-sha256", researchstore.Hash(profile), "--decision", d, "--expected-decision-sha256", researchstore.Hash(decision), "--code-sha256", code}
	var out, stderr bytes.Buffer
	if err := runBehaviorDecisionCheck(args, &out, &stderr); err != nil {
		t.Fatal(err)
	}
	var result behaviorDecisionBinding
	if json.Unmarshal(out.Bytes(), &result) != nil || !result.ReadOnly || !result.ComponentOnly {
		t.Fatal(out.String())
	}
	for _, bad := range [][]string{{}, {"--trade"}, {"--live"}, args[:len(args)-2], append(append([]string{}, args...), "extra")} {
		out.Reset()
		stderr.Reset()
		if err := runBehaviorDecisionCheck(bad, &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("invalid CLI accepted", bad)
		}
	}
	args[3] = strings.Repeat("b", 64)
	out.Reset()
	if err := runBehaviorDecisionCheck(args, &out, &stderr); err == nil || out.Len() != 0 {
		t.Fatal("wrong pin accepted")
	}
}

func TestBehaviorRuntimeSchemaDescriptorExport(t *testing.T) {
	var out bytes.Buffer
	if err := describeDecisionSchema(nil, &out); err != nil {
		t.Fatal(err)
	}
	var descriptor struct {
		Version, SchemaID, RootPackage string
		ReadOnly                       bool
	}
	if json.Unmarshal(out.Bytes(), &descriptor) != nil || descriptor.SchemaID != decisionSchemaID() || !descriptor.ReadOnly {
		t.Fatal(out.String())
	}
	if err := describeDecisionSchema([]string{"--trade"}, &out); err == nil {
		t.Fatal("schema probe accepted trading flags")
	}
	if folder := os.Getenv("TRADERTIP_BEHAVIOR_RUNTIME_EXPORT"); folder != "" {
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "schema-description.json"), out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBehaviorRuntimeSchemaRejectsOlderEnvelopeWithoutReinterpretation(t *testing.T) {
	profile, raw, _, code := actualBehaviorDecisionFixture(t, "primary-ready")
	var old decisionEnvelope
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	old.Version = "decision-envelope-v2"
	old.Digest, _ = decisionEnvelopeDigest(&old)
	changed, _ := json.Marshal(old)
	if _, err := verifyBehaviorDecisionBinding(profile, changed, code); err == nil {
		t.Fatal("older envelope silently interpreted with new schema")
	}
}
